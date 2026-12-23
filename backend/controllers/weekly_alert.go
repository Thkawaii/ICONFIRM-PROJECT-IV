package controllers

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/mailer"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// อีเมลแจ้งเตือนรายสัปดาห์ = ภาพเดียวกับที่คนเห็นบนหน้าเว็บ
//
// กติกาเดียวของไฟล์นี้: "อีเมลไม่มีกติกาของตัวเอง"
//
// ทุกรายการและทุกสถานะในจดหมาย คัดลอกมาจากสองหน้าจอที่ผู้ใช้ดูอยู่จริง
//
//	ตารางใบอนุญาตนำเข้า  ← แท็บ "ใบอนุญาตนำเข้า" (buildLicenseOverview)
//	ตารางใบอนุญาตนำออก  ← แท็บ "ใบอนุญาตนำออก" (loadLicenseRenewals + ใบที่กดปิดเอง)
//
// ของเดิมอีเมลคิดเองอีกชุดหนึ่ง จึงได้ตัวเลขคนละชุดกับการ์ดสรุปบนหน้าเว็บ:
//
//  1. ฝั่งนำเข้าอ่านจากตารางเครื่องรายตัวโดยเอาเฉพาะเครื่องที่ยังไม่ติ๊กเสร็จสิ้น
//     ใบที่เครื่องถูกติ๊กครบแล้วแต่หน้าเว็บยังขึ้นว่าหมดอายุ จึงหายไปจากจดหมาย
//  2. ฝั่งนำเข้ายังถูกกรองซ้ำด้วย completedExportImportRefs() ซึ่งเป็นกติกาที่
//     ไม่มีอยู่บนหน้าเว็บเลย ใบนำเข้าที่ใบนำออกของมันจบแล้วจึงเงียบไปข้างเดียว
//  3. ฝั่งนำออกอ่านจาก buildLicenseOverview ซึ่งถือว่าใบที่ REMAIN = 0 คือ
//     "เสร็จสิ้น" แต่การ์ดบนแท็บใบนำออกนับทุกใบที่เลยวันหมดอายุว่า "หมดอายุแล้ว"
//     ตัวเลขสองฝั่งจึงต่างกันหลายสิบใบ
//  4. ช่วง "ใกล้หมดอายุ" ใช้เลขจาก .env (15/15 วัน) คนละเลขกับหน้าเว็บ
//     (นำเข้า 30 วัน · นำออก 14 วัน) ใบที่เหลือ 16–30 วันจึงแดงบนจอแต่เงียบในเมล
//
// ตอนนี้ตัดทั้งสี่ข้อออกหมดแล้ว — ไฟล์นี้ไม่ตัดสินใจเองว่าใบไหนจบหรือไม่จบ
// มีหน้าที่แค่หยิบแถวที่หน้าเว็บขึ้นว่า "ใกล้หมดอายุ" หรือ "หมดอายุแล้ว" มาเรียงลงจดหมาย
//
// แปลว่าถ้าตัวเลขบนหน้าเว็บผิด จดหมายจะผิดตามแบบเดียวกัน ซึ่งเป็นสิ่งที่ต้องการ:
// คนอ่านเทียบจดหมายกับหน้าจอแล้วต้องได้เลขเดียวกันเสมอ
// ---------------------------------------------------------------------------

func BuildWeeklyReport(w mailer.WeeklyConfig, now time.Time) mailer.WeeklyReport {
	loc := w.Location
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	// ช่วง "ใกล้หมดอายุ" ต้องเป็นเลขเดียวกับหน้าเว็บ ไม่ใช่เลขจาก .env
	//
	// หน้าเว็บใช้ค่าคงที่สองตัวนี้ตัดสินสีของป้ายและตัวเลขบนการ์ดสรุป
	// ถ้าอีเมลใช้เลขอื่น ใบที่อยู่ระหว่างสองเลขจะแดงบนจอแต่เงียบในจดหมาย
	// (หรือกลับกัน) ซึ่งคือสาเหตุหลักที่ยอด "ใกล้หมดอายุ" ไม่เคยตรงกัน
	importWithin := ImportLicenseExpiringWithinDays
	exportWithin := ExportLicenseExpiringWithinDays

	if w.ImportWithinDays > 0 && w.ImportWithinDays != importWithin {
		log.Printf("[weekly-alert] ไม่ใช้ WEEKLY_ALERT_IMPORT_WITHIN_DAYS=%d — ยึด %d วันตามหน้า License Overview เพื่อให้ตัวเลขในเมลตรงกับหน้าเว็บ",
			w.ImportWithinDays, importWithin)
	}
	if w.ExportWithinDays > 0 && w.ExportWithinDays != exportWithin {
		log.Printf("[weekly-alert] ไม่ใช้ WEEKLY_ALERT_EXPORT_WITHIN_DAYS=%d — ยึด %d วันตามแท็บใบอนุญาตนำออก เพื่อให้ตัวเลขในเมลตรงกับหน้าเว็บ",
			w.ExportWithinDays, exportWithin)
	}

	weekStart, weekEnd := mailer.WeekBounds(now)
	weekYear, weekNo := now.ISOWeek()

	report := mailer.WeeklyReport{
		GeneratedAt:      now,
		WeekKey:          mailer.ISOWeekKey(now),
		WeekNo:           weekNo,
		WeekYear:         weekYear,
		PeriodStart:      weekStart,
		PeriodEnd:        weekEnd,
		ImportWithinDays: importWithin,
		ExportWithinDays: exportWithin,
		LeadDays:         models.ExportLicenseLeadDays,
		LeadWarnDays:     models.ExportLicenseLeadWarnDays,
		MaxRows:          w.MaxRows,
		BuddhistEra:      w.BuddhistEra,
		AppURL:           w.AppURL,
		Greeting:         w.Greeting,
		Org:              w.Org,
		Dept:             w.Dept,
		LogoWidth:        w.LogoWidth,
		Import:           []mailer.ImportRow{},
		Export:           []mailer.ExportRow{},
	}

	// ความจริงชุดเดียวกับหน้าเว็บ — อ่านครั้งเดียวแล้วใช้ทั้งสองตาราง
	overview := loadLicenseOverviewRows()

	report.Import, report.ImportCounts, report.ImportTracked = buildImportRows(today, overview)
	report.Export, report.ExportCounts, report.ExportTracked = buildExportRows(today, overview)
	linkImportExportRefs(&report)

	return report
}

// loadLicenseOverviewRows: แถวบนหน้า License Overview — ว่างเมื่อยังไม่มีฐานข้อมูล
func loadLicenseOverviewRows() []LicenseOverviewRow {
	if config.DB == nil {
		return nil
	}
	return buildLicenseOverview()
}

// linkImportExportRefs เติมเลขใบนำเข้าอ้างอิงให้แถวใบนำออกที่ยังไม่มี โดยอาศัยเลขใบนำออก
// ที่ใบนำเข้าเองประกาศไว้ล่วงหน้าแล้ว (คอลัมน์ท้ายไฟล์อัปโหลดใบนำเข้า: เลขใบอนุญาตนำออก/
// วันที่ออก/ส่งออกไปประเทศ) เผื่อกรณีชีตต่ออายุไม่ได้กรอกเลขใบนำเข้าอ้างอิงไว้
// — ใบนำเข้าเป็นฝั่งที่มักจะรู้ความสัมพันธ์นี้ก่อน เพราะคอลัมน์นี้มากับไฟล์อัปโหลดใบนำเข้าเอง
func linkImportExportRefs(report *mailer.WeeklyReport) {
	forward := map[string]mailer.ImportRow{}
	for _, imp := range report.Import {
		if imp.ExportLicenseNo != "" {
			forward[imp.ExportLicenseNo] = imp
		}
	}

	for i := range report.Export {
		if report.Export[i].ImportLicenseNo != "" {
			continue
		}
		if imp, ok := forward[report.Export[i].ExportLicenseNo]; ok {
			report.Export[i].ImportLicenseNo = imp.LicenseNo
			report.Export[i].ImportExpiryDate = imp.ExpiryDate
		}
	}
}

// ---------------------------------------------------------------------------
// ตัวแปลสถานะ — หน้าเว็บพูดอะไร จดหมายพูดตามนั้น
// ---------------------------------------------------------------------------

// alertStatusOf: สถานะบนหน้าเว็บ → สถานะของแถวในจดหมาย
//
// แจ้งเฉพาะสองสถานะที่การ์ดสรุปบนหน้าเว็บนับไว้ คือ "ใกล้หมดอายุ" กับ "หมดอายุแล้ว"
// สถานะอื่น (ปกติ · เสร็จสิ้น · นำออกแล้ว · ปิดโดยผู้ใช้ · ยังไม่ออกใบ · ไม่มีวันหมดอายุ ·
// ข้อมูลไม่ถูกต้อง) ไม่ได้ถูกนับบนการ์ด จดหมายจึงไม่แจ้งเช่นกัน
//
// ไม่ต้องเทียบจำนวนวันซ้ำอีกชั้น เพราะหน้าเว็บตัดสินมาแล้วด้วยช่วงวันของมันเอง
// การคิดใหม่ในอีเมลคือต้นเหตุที่ทำให้สองฝั่งไม่ตรงกันมาตลอด
func alertStatusOf(status string) (string, bool) {
	switch status {
	case models.LicenseStatusExpired:
		return mailer.StatusExpired, true
	case models.LicenseStatusExpiring:
		return mailer.StatusExpiring, true
	}
	return "", false
}

// overviewMachines: จำนวนเครื่องแบบเดียวกับคอลัมน์ "จำนวนเครื่อง" บนหน้า License Overview
//
// หน้าเว็บใช้จำนวนรายการเครื่องจริงเป็นหลัก แต่ใบที่รู้จักจากชีตต่ออายุอย่างเดียว
// (ยังไม่มีไฟล์รายการเครื่อง) จะไม่มีรายการให้นับ จึงใช้ TOTAL หรือโควต้าแทน
func overviewMachines(r LicenseOverviewRow) int {
	if r.Items > 0 {
		return r.Items
	}
	if r.Quota > 0 {
		return r.Quota
	}
	return 0
}

// overviewDaysLeft: จำนวนวันที่หน้าเว็บแสดงไว้ในคอลัมน์ "สถานะ / จำนวนวัน"
func overviewDaysLeft(r LicenseOverviewRow, today time.Time) int {
	if r.DaysLeft != nil {
		return *r.DaysLeft
	}
	if r.ExpiryDate == nil {
		return 0
	}
	return models.DaysBetween(today, *r.ExpiryDate)
}

func importItemDone(it models.LicenseItem) bool {
	return it.Completed || models.NoteMeansCompleted(it.Remark)
}

// ---------------------------------------------------------------------------
// ตารางใบอนุญาตนำเข้า = แท็บ "ใบอนุญาตนำเข้า" บนหน้า License Overview
// ---------------------------------------------------------------------------

// buildImportRows: หยิบแถวใบนำเข้าที่หน้าเว็บขึ้นว่าใกล้หมดอายุหรือหมดอายุแล้ว
//
// 1 แถวในจดหมาย = 1 แถวในตารางบนหน้าเว็บ (1 โซ่ใบอนุญาต) ไม่ได้จัดกลุ่มใหม่
// ตามเลขอินวอยซ์เหมือนของเดิม ซึ่งทำให้ใบเดียวแตกเป็นหลายแถวจนนับไม่ตรงกับการ์ด
//
// tracked = จำนวนใบนำเข้าทั้งหมดที่ตรวจ ตรงกับการ์ด "ใบอนุญาตนำเข้า" บนหน้าเว็บ
func buildImportRows(today time.Time, overview []LicenseOverviewRow) ([]mailer.ImportRow, mailer.Counts, int) {
	var counts mailer.Counts
	rows := []mailer.ImportRow{}
	tracked := 0

	details := importItemDetails()

	for _, r := range overview {
		if r.LicenseType != models.LicenseTypeImport {
			continue
		}
		tracked++

		status, alert := alertStatusOf(r.Status)
		if !alert {
			continue
		}

		row := mailer.ImportRow{
			LicenseNo:  r.CurrentLicenseNo,
			InvoiceNo:  strings.TrimSpace(r.InvoiceNo),
			Model:      strings.TrimSpace(r.Model),
			Machines:   overviewMachines(r),
			IssueDate:  r.IssueDate,
			ExpiryDate: r.ExpiryDate,
			DaysLeft:   overviewDaysLeft(r, today),
			Status:     status,
		}

		// คอลัมน์ที่หน้าเว็บไม่ได้แสดงในตาราง แต่จดหมายมีช่องให้ (ใบขนสินค้า ·
		// ตราอักษร · ยืนยันแล้ว) เติมจากทะเบียนเครื่อง — เป็นข้อมูลประกอบอย่างเดียว
		// ไม่มีผลว่าใบไหนจะถูกแจ้งหรือไม่ถูกแจ้ง
		if d, ok := details[NormalizeCodeValue(r.CurrentLicenseNo)]; ok {
			row.DeclarationNo = d.DeclarationNo
			row.Brand = d.Brand
			row.Confirmed = d.Confirmed
			row.ExportLicenseNo = d.ExportLicenseNo
			if row.InvoiceNo == "" {
				row.InvoiceNo = d.InvoiceNo
			}
			if row.Model == "" {
				row.Model = d.Model
			}
		}

		if status == mailer.StatusExpired {
			counts.Expired++
		} else {
			counts.Expiring++
		}

		rows = append(rows, row)
	}

	sortImportRows(rows)
	return rows, counts, tracked
}

// importItemDetail = ข้อมูลประกอบของใบนำเข้าใบหนึ่ง ที่มีอยู่เฉพาะในทะเบียนเครื่อง
type importItemDetail struct {
	InvoiceNo       string
	DeclarationNo   string
	Brand           string
	Model           string
	Confirmed       int
	ExportLicenseNo string
}

// importItemDetails: อ่านทะเบียนเครื่องมาเติมคอลัมน์ประกอบของตารางใบนำเข้า
//
// อ่านทุกแถว ไม่ได้กรองเครื่องที่ติ๊กเสร็จสิ้นออก เพราะคอลัมน์พวกนี้เป็นข้อมูลของ
// "ใบ" ไม่ใช่ของ "งานที่ค้าง" — ใบที่เครื่องปิดครบแล้วก็ยังต้องมีเลขใบขนสินค้าให้อ่าน
func importItemDetails() map[string]importItemDetail {
	out := map[string]importItemDetail{}
	if config.DB == nil {
		return out
	}

	var items []models.LicenseItem
	if err := config.DB.Order("sort_order asc, id asc").Find(&items).Error; err != nil {
		return out
	}

	for _, it := range items {
		key := NormalizeCodeValue(it.LicenseNo)
		if key == "" {
			continue
		}
		d := out[key]
		if d.InvoiceNo == "" {
			d.InvoiceNo = strings.TrimSpace(it.InvoiceNo)
		}
		if d.DeclarationNo == "" {
			d.DeclarationNo = strings.TrimSpace(it.DeclarationNo)
		}
		if d.Brand == "" {
			d.Brand = strings.TrimSpace(it.Brand)
		}
		if d.Model == "" {
			d.Model = strings.TrimSpace(it.Model)
		}
		if d.ExportLicenseNo == "" {
			d.ExportLicenseNo = strings.TrimSpace(it.ExportLicenseNo)
		}
		if it.ConfirmStatus == models.LicenseItemConfirmed {
			d.Confirmed++
		}
		out[key] = d
	}
	return out
}

func sortImportRows(rows []mailer.ImportRow) {
	rank := func(status string) int {
		if status == mailer.StatusExpired {
			return 0
		}
		return 1
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rank(rows[i].Status) != rank(rows[j].Status) {
			return rank(rows[i].Status) < rank(rows[j].Status)
		}
		return rows[i].DaysLeft < rows[j].DaysLeft
	})
}

// ---------------------------------------------------------------------------
// ตารางใบอนุญาตนำออก = แท็บ "ใบอนุญาตนำออก" (การ์ดสรุป + ตารางด้านล่าง)
//
// หน้านั้นไม่ได้อ่านจาก buildLicenseOverview แต่อ่านจากชีตต่ออายุโดยตรง
// (GET /license-renewal → loadLicenseRenewals) แล้วย่อให้เหลือ "ใบปัจจุบันของแต่ละสาย"
// ฝั่งจอ จากนั้นติดป้ายสถานะตาม licenseRenewalStatus และทับด้วย "ปิดโดยผู้ใช้" ถ้ามี
//
// จดหมายจึงต้องเดินทางเดียวกันทุกขั้น ไม่งั้นยอด "หมดอายุแล้ว" จะคนละเลขกับการ์ด
// (เคยต่างกันถึง 33 ใบ เทียบกับ 1 ใบ เพราะ overview ถือว่าใบที่ REMAIN = 0 จบแล้ว
// แต่การ์ดบนหน้านั้นนับทุกใบที่เลยวันหมดอายุ)
// ---------------------------------------------------------------------------

// exportBranch = 1 สาย (ใบนำเข้า + ประเทศ) พร้อมสถานะที่แสดงบนตารางจริง
type exportBranch struct {
	Row    models.LicenseRenewal
	Status string
}

// currentExportBranches: ย่อชีตต่ออายุให้เหลือใบปัจจุบันของแต่ละสาย
//
// ลอกลำดับขั้นมาจากหน้าเว็บตรง ๆ (currentBranches + statusOf ใน ExportLicensePanel):
//
//	คีย์ของสาย   = เลขใบนำเข้า + ประเทศ (ตัวพิมพ์ใหญ่) · ใบที่ไม่มีเลขใบนำเข้าแล้ว
//	               แยกเป็นสายของตัวเองตามเลขใบนำออก เพื่อไม่ให้ใบคนละใบปนสายกัน
//	ใบปัจจุบัน    = แถวที่ "ใหม่ที่สุด" ของสาย (วันออกใบ → ลำดับในไฟล์ → id)
//	สถานะ        = สถานะของแถวนั้น ทับด้วย "นำออกแล้ว (ปิดโดยผู้ใช้)" ถ้าคนกดอนุมัติปิดไว้
func currentExportBranches() []exportBranch {
	if config.DB == nil {
		return nil
	}

	rows := loadLicenseRenewals()
	closed := closedExportLicenseNos()

	type branch struct{ latest models.LicenseRenewal }
	byKey := map[string]*branch{}
	order := []string{}

	for i := range rows {
		imp := strings.TrimSpace(rows[i].ImportLicenseNo)
		exp := strings.TrimSpace(rows[i].ExportLicenseNo)
		if imp == "" && exp == "" {
			continue
		}

		key := "\x00orphan|" + strings.ToUpper(exp)
		if imp != "" {
			key = strings.ToUpper(imp) + "|" + strings.ToUpper(strings.TrimSpace(rows[i].Country))
		}

		cur, ok := byKey[key]
		if !ok {
			byKey[key] = &branch{latest: rows[i]}
			order = append(order, key)
			continue
		}
		if renewalRowIsNewer(rows[i], cur.latest) {
			cur.latest = rows[i]
		}
	}

	out := make([]exportBranch, 0, len(order))
	for _, k := range order {
		r := byKey[k].latest
		status := r.Status
		if closed[NormalizeCodeValue(r.ExportLicenseNo)] {
			// ป้ายบนหน้าเว็บคือ "นำออกแล้ว" — ไม่ใช่รายการที่ต้องดำเนินการ
			status = models.LicenseStatusCompleted
		}
		out = append(out, exportBranch{Row: r, Status: status})
	}
	return out
}

// closedExportLicenseNos: ใบนำออกที่มีคนกดอนุมัติปิดเอง (เทียบเลขแบบ normalize
// เหมือนที่หน้าเว็บทำ เพราะเลขใบในไฟล์คนละรอบเขียนขีดและเว้นวรรคไม่เหมือนกัน)
func closedExportLicenseNos() map[string]bool {
	out := map[string]bool{}
	for _, mc := range loadManualCloses() {
		if mc.LicenseType != models.LicenseTypeExport {
			continue
		}
		if k := NormalizeCodeValue(mc.LicenseNo); k != "" {
			out[k] = true
		}
	}
	return out
}

// renewalRowIsNewer: แถวไหนใหม่กว่ากันในสายเดียวกัน — กติกาเดียวกับ isNewer บนหน้าเว็บ
func renewalRowIsNewer(a, b models.LicenseRenewal) bool {
	switch {
	case a.IssueDate != nil && b.IssueDate != nil && !a.IssueDate.Equal(*b.IssueDate):
		return a.IssueDate.After(*b.IssueDate)
	case a.IssueDate != nil && b.IssueDate == nil:
		return true
	case a.IssueDate == nil && b.IssueDate != nil:
		return false
	}
	if a.SortOrder != b.SortOrder {
		return a.SortOrder > b.SortOrder
	}
	return a.ID > b.ID
}

// branchMachines: จำนวนเครื่องบนใบนำออกใบนั้น ตามที่กรอกไว้ในชีตต่ออายุ
//
// STOCK คือยอดที่อยู่บนใบใบนี้ (คอลัมน์เดียวกับที่การ์ด "จำนวนเครื่องทั้งหมด" รวมไว้)
// ใบที่ยังไม่ได้กรอก STOCK ถอยไปใช้ TOTAL ซึ่งเป็นโควต้าของใบนำเข้า
func branchMachines(r models.LicenseRenewal) int {
	if r.Stock > 0 {
		return r.Stock
	}
	if r.Total > 0 {
		return r.Total
	}
	return 0
}

// renewalDaysLeft: จำนวนวันที่ป้ายสถานะบนหน้าเว็บแสดงไว้
func renewalDaysLeft(r models.LicenseRenewal, today time.Time) int {
	if r.DaysLeft != nil {
		return *r.DaysLeft
	}
	if r.ExpireDate == nil {
		return 0
	}
	return models.DaysBetween(today, *r.ExpireDate)
}

// buildExportRows: ตารางใบอนุญาตนำออกในจดหมาย
//
// tracked = จำนวนสายทั้งหมด ตรงกับการ์ด "ใบอนุญาตนำออก" บนหน้าเว็บ
func buildExportRows(today time.Time, overview []LicenseOverviewRow) ([]mailer.ExportRow, mailer.Counts, int) {
	var counts mailer.Counts
	rows := []mailer.ExportRow{}

	importExpiry := importExpiryByNo(overview)
	branches := currentExportBranches()

	for _, b := range branches {
		status, alert := alertStatusOf(b.Status)
		if !alert {
			continue
		}

		r := b.Row
		row := mailer.ExportRow{
			ExportLicenseNo: strings.TrimSpace(r.ExportLicenseNo),
			ImportLicenseNo: strings.TrimSpace(r.ImportLicenseNo),
			Machines:        branchMachines(r),
			IssueDate:       r.IssueDate,
			ExpiryDate:      r.ExpireDate,
			DaysLeft:        renewalDaysLeft(r, today),
			Status:          status,
		}
		if exp, ok := importExpiry[NormalizeCodeValue(row.ImportLicenseNo)]; ok {
			row.ImportExpiryDate = exp
		}

		fillExportLeadFields(&row, today, &counts)

		if status == mailer.StatusExpired {
			counts.Expired++
		} else {
			counts.Expiring++
		}

		rows = append(rows, row)
	}

	sortExportRows(rows)
	return rows, counts, len(branches)
}

// importExpiryByNo: วันหมดอายุของใบนำเข้าแต่ละใบ ตามที่หน้าเว็บแสดง
// ใช้เติมคอลัมน์ "วันหมดอายุใบนำเข้า" ในไฟล์แนบของจดหมาย
func importExpiryByNo(overview []LicenseOverviewRow) map[string]*time.Time {
	out := map[string]*time.Time{}
	for i := range overview {
		if overview[i].LicenseType != models.LicenseTypeImport {
			continue
		}
		if k := NormalizeCodeValue(overview[i].CurrentLicenseNo); k != "" {
			out[k] = overview[i].ExpiryDate
		}
	}
	return out
}

// fillExportLeadFields: ช่อง "กำหนดยื่น กสทช." ของแถวใบนำออก
//
// นับ 15 วันปฏิทินจากวันออกใบ ตรงกับที่หน้า License Overview แสดง (fillExportLeadDate)
// ไม่มีวันออกใบ = คิดกำหนดยื่นไม่ได้ เว้นช่องไว้ ดีกว่าเดาจากวันหมดอายุแล้วคลาดกับหน้าเว็บ
//
// ตัวเลขสองตัวนี้ไม่ถูกนับเป็น "รายการที่ต้องดำเนินการ" อีกแล้ว — ใบหนึ่งใบนับหนึ่งรายการ
// ตามจำนวนใบบนหน้าเว็บ ส่วนกำหนดยื่นเป็นรายละเอียดของใบนั้น ไม่ใช่รายการเพิ่มอีกหนึ่ง
func fillExportLeadFields(row *mailer.ExportRow, today time.Time, counts *mailer.Counts) {
	if row.IssueDate == nil {
		row.LeadStatus = mailer.LeadNoDate
		return
	}

	iss := *row.IssueDate
	issDay := time.Date(iss.Year(), iss.Month(), iss.Day(), 0, 0, 0, 0, today.Location())
	leadDay := issDay.AddDate(0, 0, models.ExportLicenseLeadDays)

	row.LeadDate = &leadDay
	row.LeadDaysLeft = models.DaysBetween(today, leadDay)

	if row.LeadDaysLeft < 0 {
		row.LeadStatus = mailer.LeadOverdue
		counts.LeadOverdue++
		return
	}

	row.LeadStatus = mailer.LeadDue
	row.LeadUrgent = row.LeadDaysLeft <= models.ExportLicenseLeadWarnDays
	if row.LeadUrgent {
		counts.LeadDueSoon++
	}
}

func sortExportRows(rows []mailer.ExportRow) {
	rank := func(r mailer.ExportRow) int {
		if r.Status == mailer.StatusExpired {
			return 0
		}
		return 1
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rank(rows[i]) != rank(rows[j]) {
			return rank(rows[i]) < rank(rows[j])
		}
		return rows[i].DaysLeft < rows[j].DaysLeft
	})
}

func loadWeeklyLogo(w mailer.WeeklyConfig) (mailer.Attachment, bool) {
	path := strings.TrimSpace(w.LogoPath)
	if path == "" {
		return mailer.Attachment{}, false
	}

	logo, err := mailer.LoadInlineImage(path, mailer.LogoContentID)
	if err != nil {
		log.Printf("[weekly-alert] อ่านไฟล์โลโก้ %s ไม่ได้ (%v) — จะส่งจดหมายโดยไม่มีโลโก้", path, err)
		return mailer.Attachment{}, false
	}
	return logo, true
}

func personalGreeting(email string, names map[string]string, fallback string) string {
	name := strings.TrimSpace(names[strings.ToLower(strings.TrimSpace(email))])
	if name == "" {
		return fallback
	}
	return "คุณ" + name
}

func BuildWeeklyMessages(report mailer.WeeklyReport, w mailer.WeeklyConfig, cfg mailer.Config, names map[string]string) []mailer.Message {
	var shared []mailer.Attachment
	if logo, ok := loadWeeklyLogo(w); ok {
		report.LogoSrc = "cid:" + logo.ContentID
		shared = append(shared, logo)
	}
	if w.AttachCSV && !report.IsEmpty() {
		if strings.EqualFold(w.AttachFormat, "csv") {
			shared = append(shared, mailer.BuildCSV(report))
		} else {
			shared = append(shared, mailer.BuildXLSX(report))
		}
	}

	msgs := make([]mailer.Message, 0, len(report.Recipients))
	for _, to := range report.Recipients {
		r := report
		r.Greeting = personalGreeting(to, names, w.Greeting)

		msg := mailer.Message{
			FromEmail: cfg.FromEmail,
			FromName:  cfg.FromName,
			To:        []string{to},
			CC:        cfg.CC,
			BCC:       cfg.BCC,
			Subject:   r.Subject(),
			HTML:      mailer.RenderHTML(r),
			Text:      mailer.RenderText(r),
		}
		msg.Attachments = append(msg.Attachments, shared...)
		msgs = append(msgs, msg)
	}

	return msgs
}

func SendWeeklyAlert(ctx context.Context, mode, triggeredBy string, overrideTo []string) (*models.WeeklyAlertLog, error) {
	w := mailer.LoadWeeklyConfig()
	cfg := LoadEffectiveMailConfig()

	if len(overrideTo) > 0 {
		cfg.To = overrideTo
	}

	report := BuildWeeklyReport(w, time.Now())
	report.Recipients = cfg.To

	entry := &models.WeeklyAlertLog{
		WeekKey:     report.WeekKey,
		Mode:        mode,
		Subject:     report.Subject(),
		Recipients:  strings.Join(cfg.To, ", "),
		ItemCount:   report.TotalActions(),
		ExpiredCnt:  report.ImportCounts.Expired + report.ExportCounts.Expired,
		ExpiringCnt: report.ImportCounts.Expiring + report.ExportCounts.Expiring,
		LeadCnt:     report.ExportCounts.LeadOverdue + report.ExportCounts.LeadDueSoon,
		Provider:    cfg.Provider,
		SentAt:      time.Now(),
	}

	if mode == models.WeeklyAlertAuto && report.IsEmpty() && !w.SendWhenEmpty {
		entry.Status = models.WeeklyAlertSkipped
		saveWeeklyAlertLog(entry)
		return entry, nil
	}

	names := ActiveMailRecipientNames(models.MailRecipientTo)
	// จดหมาย 1 ฉบับต่อผู้รับ 1 คน — คำขึ้นต้น "เรียน คุณ…" จึงเป็นชื่อของคนนั้นจริง ๆ
	msgs := BuildWeeklyMessages(report, w, cfg, names)

	if len(msgs) == 0 {
		entry.Status = models.WeeklyAlertFailed
		entry.Error = "ยังไม่ได้ตั้งผู้รับอีเมล — ตั้ง WEEKLY_ALERT_TO ในไฟล์ .env หรือเพิ่มผู้รับจากหน้า Admin"
		entry.TriggeredBy = triggeredBy
		saveWeeklyAlertLog(entry)
		return entry, fmt.Errorf("%s", entry.Error)
	}

	var failed []string
	var lastErr error
	for _, msg := range msgs {
		if err := mailer.Send(ctx, cfg, msg); err != nil {
			to := "?"
			if len(msg.To) > 0 {
				to = msg.To[0]
			}
			failed = append(failed, fmt.Sprintf("%s: %v", to, err))
			lastErr = err
		}
	}

	entry.TriggeredBy = triggeredBy

	if len(failed) == len(msgs) {
		entry.Status = models.WeeklyAlertFailed
		entry.Error = truncate(strings.Join(failed, "; "), 990)
		saveWeeklyAlertLog(entry)
		return entry, lastErr
	}

	entry.Status = models.WeeklyAlertSent
	if len(failed) > 0 {
		entry.Error = truncate("ส่งไม่สำเร็จบางส่วน: "+strings.Join(failed, "; "), 990)
	}
	saveWeeklyAlertLog(entry)
	return entry, nil
}

func SendWeeklyAlertToNewRecipient(ctx context.Context, email, name, triggeredBy string) (*models.WeeklyAlertLog, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil, fmt.Errorf("ไม่ได้ระบุอีเมลผู้รับ")
	}

	w := mailer.LoadWeeklyConfig()
	cfg := LoadEffectiveMailConfig()

	cfg.To = []string{email}
	cfg.CC = nil
	cfg.BCC = nil

	report := BuildWeeklyReport(w, time.Now())
	report.Recipients = cfg.To

	entry := &models.WeeklyAlertLog{
		WeekKey:     report.WeekKey,
		Mode:        models.WeeklyAlertManual,
		Subject:     report.Subject(),
		Recipients:  email,
		ItemCount:   report.TotalActions(),
		ExpiredCnt:  report.ImportCounts.Expired + report.ExportCounts.Expired,
		ExpiringCnt: report.ImportCounts.Expiring + report.ExportCounts.Expiring,
		LeadCnt:     report.ExportCounts.LeadOverdue + report.ExportCounts.LeadDueSoon,
		Provider:    cfg.Provider,
		TriggeredBy: triggeredBy,
		SentAt:      time.Now(),
	}

	if report.IsEmpty() && !w.SendWhenEmpty {
		entry.Status = models.WeeklyAlertSkipped
		saveWeeklyAlertLog(entry)
		return entry, nil
	}

	names := map[string]string{}
	if n := strings.TrimSpace(name); n != "" {
		names[email] = n
	}

	msgs := BuildWeeklyMessages(report, w, cfg, names)
	if len(msgs) == 0 {
		entry.Status = models.WeeklyAlertFailed
		entry.Error = "สร้างอีเมลไม่สำเร็จ"
		saveWeeklyAlertLog(entry)
		return entry, fmt.Errorf("%s", entry.Error)
	}

	for _, msg := range msgs {
		if err := mailer.Send(ctx, cfg, msg); err != nil {
			entry.Status = models.WeeklyAlertFailed
			entry.Error = truncate(err.Error(), 990)
			saveWeeklyAlertLog(entry)
			return entry, err
		}
	}

	entry.Status = models.WeeklyAlertSent
	saveWeeklyAlertLog(entry)
	return entry, nil
}

func saveWeeklyAlertLog(entry *models.WeeklyAlertLog) {
	if config.DB == nil || entry == nil {
		return
	}
	config.DB.Create(entry)
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func WeeklyAlertSentThisWeek(weekKey string) bool {
	if config.DB == nil {
		return false
	}
	var count int64
	config.DB.Model(&models.WeeklyAlertLog{}).
		Where("week_key = ? AND mode = ? AND status IN ?",
			weekKey, models.WeeklyAlertAuto,
			[]string{models.WeeklyAlertSent, models.WeeklyAlertSkipped}).
		Count(&count)
	return count > 0
}
