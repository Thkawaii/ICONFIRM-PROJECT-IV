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

func BuildWeeklyReport(w mailer.WeeklyConfig, now time.Time) mailer.WeeklyReport {
	loc := w.Location
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	// ค่าสำรองเมื่อตั้งค่าไว้ไม่ถูกต้อง — ใช้ 15 วันเท่ากับค่าเริ่มต้นใน config
	// ถ้าปล่อยเป็นคนละเลขกับ config เวลามีคนตั้ง .env ผิดจะได้พฤติกรรมที่อธิบายไม่ได้
	importWithin := w.ImportWithinDays
	if importWithin <= 0 {
		importWithin = 15
	}
	exportWithin := w.ExportWithinDays
	if exportWithin <= 0 {
		exportWithin = 15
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

	// ใช้ความจริงชุดเดียวกับตารางบนหน้าเว็บ
	alertIdx := buildLicenseAlertIndex()
	report.Import, report.ImportCounts, report.ImportTracked = buildImportRows(today, importWithin, alertIdx)
	report.Export, report.ExportCounts, report.ExportTracked = buildExportRows(today, exportWithin, alertIdx)
	linkImportExportRefs(&report)

	return report
}

// linkImportExportRefs เติมเลขใบนำเข้าอ้างอิงให้แถวใบนำออกที่ยังไม่มี โดยอาศัยเลขใบนำออก
// ที่ใบนำเข้าเองประกาศไว้ล่วงหน้าแล้ว (คอลัมน์ท้ายไฟล์อัปโหลดใบนำเข้า: เลขใบอนุญาตนำออก/
// วันที่ออก/ส่งออกไปประเทศ) เผื่อกรณีตอนอัปโหลดไฟล์ใบนำออก ไม่ได้กรอกเลขใบนำเข้าอ้างอิงไว้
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
// เชื่อมการแจ้งเตือนเข้ากับหน้า License Overview
//
// เดิมอีเมลแจ้งเตือนอ่านจากตารางรายการเครื่องตรง ๆ คนละทางกับตารางบนเว็บ
// จึงเพี้ยนได้ 3 แบบ:
//  1. ใบที่ต่ออายุไปแล้ว ยังถูกแจ้งว่าหมดอายุ ทั้งที่มีใบใหม่มาแทนแล้ว
//  2. ใบที่ชีตต่ออายุเขียนว่า Completed ยังถูกแจ้ง ทั้งที่ปิดงานไปแล้ว
//  3. ใบที่รู้จักจากชีตต่ออายุอย่างเดียว (ไม่มีรายการเครื่อง) ไม่เคยถูกแจ้งเลย
//
// ตอนนี้ใช้ buildLicenseOverview() เป็นความจริงชุดเดียวกับที่คนเห็นบนหน้าเว็บ
// ---------------------------------------------------------------------------
type licenseAlertIndex struct {
	// skip[type|normalized no] = ใบนี้ไม่ต้องแจ้ง (ปิดงานแล้ว หรือต่ออายุไปแล้ว)
	skip map[string]bool
	// extra = ใบที่ต้องแจ้ง แต่ไม่มีรายการเครื่องในระบบ จึงไม่โผล่ในวิธีเดิม
	extra []LicenseOverviewRow
	// info[type|normalized no] = แถวเดียวกับที่คนเห็นบนหน้า License Overview
	// ใช้เป็นต้นฉบับของจำนวนเครื่องและวันหมดอายุ ตัวเลขในอีเมลจะได้ตรงกับบนเว็บ
	info map[string]LicenseOverviewRow
	// rows = ทุกแถวบนหน้า License Overview ตามลำดับเดิม
	// เก็บเป็นสไลซ์ด้วย เพราะ map ไม่มีลำดับ และอีเมลต้องเรียงให้คงที่ทุกสัปดาห์
	rows []LicenseOverviewRow
}

// rowsOfType: ทุกแถวของใบอนุญาตประเภทนั้น ตามลำดับบนหน้า License Overview
func (x licenseAlertIndex) rowsOfType(licenseType string) []LicenseOverviewRow {
	out := []LicenseOverviewRow{}
	for _, r := range x.rows {
		if r.LicenseType == licenseType {
			out = append(out, r)
		}
	}
	return out
}

func (x licenseAlertIndex) skipped(licenseType, licenseNo string) bool {
	return x.skip[licenseType+"|"+NormalizeCodeValue(licenseNo)]
}

// overview: แถวบนหน้า License Overview ของใบอนุญาตใบนั้น
func (x licenseAlertIndex) overview(licenseType, licenseNo string) (LicenseOverviewRow, bool) {
	r, ok := x.info[licenseType+"|"+NormalizeCodeValue(licenseNo)]
	return r, ok
}

func buildLicenseAlertIndex() licenseAlertIndex {
	idx := licenseAlertIndex{
		skip: map[string]bool{},
		info: map[string]LicenseOverviewRow{},
	}
	if config.DB == nil {
		return idx
	}
	for _, r := range buildLicenseOverview() {
		idx.info[r.LicenseType+"|"+NormalizeCodeValue(r.CurrentLicenseNo)] = r
		idx.rows = append(idx.rows, r)

		// ใบเก่าทุกใบในโซ่ถูกแทนที่ด้วยใบปัจจุบันแล้ว ไม่ต้องแจ้งซ้ำ
		for _, prev := range r.PreviousLicenseNos {
			idx.skip[r.LicenseType+"|"+NormalizeCodeValue(prev)] = true
		}
		if r.Completed {
			idx.skip[r.LicenseType+"|"+NormalizeCodeValue(r.CurrentLicenseNo)] = true
			continue
		}
		if r.Items == 0 &&
			(r.Status == models.LicenseStatusExpired || r.Status == models.LicenseStatusExpiring) {
			idx.extra = append(idx.extra, r)
		}
	}

	// ใบนำเข้าที่ใบนำออกซึ่งอ้างอิงถึงมันเสร็จสิ้นครบทุกเครื่องแล้ว ก็ถือว่าใบนำเข้านั้นเสร็จงานไปด้วย
	// (ของถูกนำออกหมดแล้ว ไม่ต้องแจ้งเตือนฝั่งนำเข้าซ้ำอีก)
	for ref := range completedExportImportRefs() {
		idx.skip[models.LicenseTypeImport+"|"+ref] = true
	}

	return idx
}

// alertExtraRows: ใบที่ต้องแจ้งของประเภทนั้น ซึ่งไม่มีรายการเครื่องในระบบ
func (x licenseAlertIndex) alertExtraRows(licenseType string) []LicenseOverviewRow {
	out := []LicenseOverviewRow{}
	for _, r := range x.extra {
		if r.LicenseType == licenseType {
			out = append(out, r)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// กติกา "เสร็จสิ้นแล้ว" — ต้องตรงกับที่หน้าเว็บใช้ ไม่งั้นอีเมลจะแจ้งใบที่ปิดงานไปแล้ว
//
// หน้าเว็บ (isLicenseCompleted ฝั่ง frontend และ buildLicenseOverview ฝั่ง backend)
// ถือว่าเสร็จเมื่อ "คอลัมน์ completed เป็นจริง หรือ ช่องหมายเหตุมีคำว่าเสร็จสิ้น"
//
// ตอนนี้การแก้หมายเหตุในตารางตั้งคอลัมน์ completed ให้อัตโนมัติอยู่แล้ว
// แต่ข้อมูลที่อัปโหลดไว้ก่อนหน้านั้นยังมีคอลัมน์เป็นเท็จทั้งที่หมายเหตุเขียนว่าเสร็จแล้ว
// จึงต้องอ่านหมายเหตุเป็นทางสำรองเหมือนที่หน้าเว็บทำ
// ---------------------------------------------------------------------------

// overviewMachines: จำนวนเครื่องแบบเดียวกับคอลัมน์ "จำนวนเครื่อง" บนหน้า License Overview
//
// หน้าเว็บใช้จำนวนรายการเครื่องจริงเป็นหลัก แต่ใบที่รู้จักจากชีตต่ออายุอย่างเดียว
// (ยังไม่มีไฟล์รายการเครื่อง) จะไม่มีรายการให้นับ จึงใช้ TOTAL หรือโควต้าแทน
// ถ้าอีเมลรู้จักแค่รายการเครื่อง ใบกลุ่มนี้จะขึ้นเป็น 0 ทั้งที่บนเว็บมีตัวเลข
func overviewMachines(r LicenseOverviewRow) int {
	if r.Items > 0 {
		return r.Items
	}
	if r.Quota > 0 {
		return r.Quota
	}
	return 0
}

// alertExpiryDay: วันหมดอายุที่จะใช้ในอีเมล
//
// ยึดวันเดียวกับที่แสดงบนหน้า License Overview เป็นหลัก เพราะหน้านั้นรวมใบทั้งโซ่
// (รวมใบที่ต่ออายุแล้ว) และเลือกวันที่ช้าที่สุดของกลุ่ม ซึ่งคือใบที่ใช้อยู่จริง
// ถ้าใบนั้นไม่มีบนหน้าเว็บ ค่อยคำนวณเองจากวันที่ออกใบอนุญาตตามเดิม
func alertExpiryDay(ov LicenseOverviewRow, hasOverview bool, issue *time.Time, validityMonths int, today time.Time) (time.Time, bool) {
	if hasOverview && ov.ExpiryDate != nil {
		e := *ov.ExpiryDate
		return time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, today.Location()), true
	}
	if issue == nil {
		return time.Time{}, false
	}
	e := issue.AddDate(0, validityMonths, 0)
	return time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, today.Location()), true
}

// completedExportImportRefs คืนเลขที่ใบนำเข้า (normalize แล้ว) ที่ใบนำออกซึ่งอ้างอิงถึง
// เสร็จสิ้นครบทุกเครื่องแล้ว (ไม่มีเครื่องค้างแม้แต่เครื่องเดียวในใบนำออกเลขนั้น)
//
// ถ้าใบนำเข้าใบเดียวถูกอ้างอิงโดยหลายใบนำออก และยังมีใบนำออกบางใบที่ยังไม่เสร็จ
// จะยังไม่ถือว่าใบนำเข้านั้นเสร็จงาน
//
// อ่านจากตาราง license_items — เครื่องหนึ่งแถวรู้ทั้งเลขใบนำเข้าและเลขใบนำออก
// ของตัวเอง จึงจับคู่สองฝั่งได้จากตารางเดียว ไม่ต้องมีตารางใบนำออกแยก
func completedExportImportRefs() map[string]bool {
	refs := map[string]bool{}
	if config.DB == nil {
		return refs
	}

	var items []models.LicenseItem
	if err := config.DB.Find(&items).Error; err != nil {
		return refs
	}

	type group struct {
		pending bool
		refs    map[string]bool
	}
	groups := map[string]*group{}

	for _, it := range items {
		key := strings.TrimSpace(it.ExportLicenseNo)
		if key == "" {
			// เครื่องที่ยังไม่มีใบนำออก = งานยังไม่จบ แต่ไม่รู้ว่าอยู่ใบนำออกใบไหน
			// จึงไม่มีกลุ่มให้ค้าง ปล่อยให้ฝั่งใบนำเข้าตัดสินเองจากจำนวนเครื่องที่ปิดแล้ว
			continue
		}
		g, ok := groups[key]
		if !ok {
			g = &group{refs: map[string]bool{}}
			groups[key] = g
		}
		if ref := strings.TrimSpace(it.LicenseNo); ref != "" {
			g.refs[NormalizeCodeValue(ref)] = true
		}
		if !importItemDone(it) {
			g.pending = true
		}
	}

	for _, g := range groups {
		if g.pending {
			continue
		}
		for ref := range g.refs {
			refs[ref] = true
		}
	}
	return refs
}

func importItemDone(it models.LicenseItem) bool {
	return it.Completed || models.NoteMeansCompleted(it.Remark)
}

func buildImportRows(today time.Time, withinDays int, alertIdx licenseAlertIndex) ([]mailer.ImportRow, mailer.Counts, int) {
	var counts mailer.Counts
	rows := []mailer.ImportRow{}

	if config.DB == nil {
		return rows, counts, 0
	}

	var items []models.LicenseItem
	if err := config.DB.Where("completed IS NOT TRUE").Order("id asc").Find(&items).Error; err != nil {
		return rows, counts, 0
	}

	type group struct {
		row   mailer.ImportRow
		index int
	}
	groups := map[string]*group{}
	order := []string{}

	for _, it := range items {
		// หน้าเว็บถือว่าเสร็จสิ้นเมื่อ "ติ๊กเสร็จแล้ว หรือ พิมพ์คำว่าเสร็จสิ้นในช่องหมายเหตุ"
		// อีเมลต้องใช้กติกาเดียวกัน ไม่งั้นแถวที่ปิดงานด้วยหมายเหตุจะยังถูกแจ้งซ้ำ
		if importItemDone(it) {
			continue
		}

		// เครื่องที่ไม่มีเลขใบนำเข้าแล้ว ไม่ใช่ใบอนุญาตนำเข้าใบหนึ่ง
		//
		// เกิดได้เมื่อใบนำเข้าถูกลบไปแล้วแต่เครื่องยังผูกกับใบนำออกอยู่ จึงถูกเก็บไว้
		// โดยล้างเฉพาะช่องฝั่งนำเข้า (ดู deleteImportLicenseItems)
		// ปล่อยผ่านจะได้แถวแจ้งเตือนที่ช่องเลขใบอนุญาตว่างเปล่า อ่านแล้วไม่รู้ว่าใบไหน
		//
		// ตอนนี้รอดมาได้เพราะวันที่ออกใบถูกล้างไปด้วย แล้ว alertExpiryDay คืน false
		// แต่นั่นคือรอดโดยบังเอิญ ไม่ใช่เพราะมีใครตั้งใจกัน จึงกันไว้ตรงนี้ให้ชัด
		if strings.TrimSpace(it.LicenseNo) == "" {
			continue
		}

		key := it.LicenseNo + "\x00" + it.InvoiceNo
		g, ok := groups[key]
		if !ok {
			g = &group{row: mailer.ImportRow{
				LicenseNo:     it.LicenseNo,
				InvoiceNo:     it.InvoiceNo,
				DeclarationNo: it.DeclarationNo,
				Brand:         it.Brand,
				Model:         it.Model,
			}, index: len(order)}
			groups[key] = g
			order = append(order, key)
		}

		g.row.Machines++
		if it.ConfirmStatus == models.LicenseItemConfirmed {
			g.row.Confirmed++
		}
		if g.row.DeclarationNo == "" {
			g.row.DeclarationNo = it.DeclarationNo
		}
		if g.row.Model == "" {
			g.row.Model = it.Model
		}
		if g.row.Brand == "" {
			g.row.Brand = it.Brand
		}
		if g.row.ExportLicenseNo == "" && strings.TrimSpace(it.ExportLicenseNo) != "" {
			g.row.ExportLicenseNo = strings.TrimSpace(it.ExportLicenseNo)
		}
		if it.IssueDate != nil && (g.row.IssueDate == nil || it.IssueDate.Before(*g.row.IssueDate)) {
			g.row.IssueDate = it.IssueDate
		}
	}

	tracked := len(order)

	for _, key := range order {
		row := groups[key].row

		// ปิดงานแล้ว หรือต่ออายุไปแล้ว → ไม่ต้องแจ้ง (ตรงกับที่เห็นบนหน้าเว็บ)
		if alertIdx.skipped(models.LicenseTypeImport, row.LicenseNo) {
			continue
		}

		ov, hasOverview := alertIdx.overview(models.LicenseTypeImport, row.LicenseNo)

		// จำนวนเครื่องต้องเป็นเลขเดียวกับคอลัมน์ "จำนวนเครื่อง" บนหน้า License Overview
		// หน้าเว็บนับทุกเครื่องที่อยู่บนใบอนุญาตใบนั้น รวมเครื่องที่ปิดงานไปแล้วด้วย
		if hasOverview {
			if n := overviewMachines(ov); n > 0 {
				row.Machines = n
			}
		}

		expDay, ok := alertExpiryDay(ov, hasOverview, row.IssueDate, LicenseValidityMonths, today)
		if !ok {
			continue
		}
		row.ExpiryDate = &expDay
		row.DaysLeft = models.DaysBetween(today, expDay)

		switch {
		case row.DaysLeft < 0:
			row.Status = mailer.StatusExpired
			counts.Expired++
		case row.DaysLeft <= withinDays:
			row.Status = mailer.StatusExpiring
			counts.Expiring++
		default:
			continue
		}

		rows = append(rows, row)
	}

	// ใบนำเข้าที่รู้จักจากชีตต่ออายุอย่างเดียว — ไม่มีรายการเครื่อง แต่ก็ต้องแจ้งเตือน
	for _, r := range alertIdx.alertExtraRows(models.LicenseTypeImport) {
		row := mailer.ImportRow{
			LicenseNo:  r.CurrentLicenseNo,
			Model:      r.Model,
			ExpiryDate: r.ExpiryDate,
			// ใบกลุ่มนี้ยังไม่มีไฟล์รายการเครื่อง จำนวนจึงมาจากโควต้าในชีตต่ออายุ
			Machines: overviewMachines(r),
		}
		if r.DaysLeft != nil {
			row.DaysLeft = *r.DaysLeft
		}
		if r.Status == models.LicenseStatusExpired {
			row.Status = mailer.StatusExpired
			counts.Expired++
		} else {
			row.Status = mailer.StatusExpiring
			counts.Expiring++
		}
		tracked++
		rows = append(rows, row)
	}

	sortImportRows(rows)
	return rows, counts, tracked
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

// buildExportRows: ตารางใบอนุญาตนำออกในอีเมล
//
// อ่านจากหน้า License Overview ซึ่งรวมข้อมูลจาก "ชีตต่ออายุ" (license_renewals)
// เป็นหลัก — ชีตเดียวกับที่ผู้ใช้อัปผ่านปุ่ม Upload License อยู่แล้ว
//
// ของเดิมอ่านจาก export_license_items ซึ่งมีข้อมูลก็ต่อเมื่อมีคนไปอัปไฟล์
// Serial Allocation ที่หน้าใบอนุญาตนำออกแยกอีกหนึ่งไฟล์ ถ้าไม่ได้อัป ตารางใบนำออก
// ในอีเมลจะว่างทั้งที่ชีตต่ออายุมีข้อมูลครบอยู่แล้ว
//
// ตอนนี้ใบนำออกทุกใบที่อยู่ในชีตต่ออายุจะถูกแจ้งเตือน ไม่ว่าจะมีไฟล์รายการเครื่อง
// หรือไม่ ถ้ามีไฟล์รายการเครื่องอยู่ด้วย จำนวนเครื่องจะใช้ยอดนับจริงจากไฟล์นั้น
// (overviewMachines ดูที่ Items ก่อน แล้วค่อยถอยไปใช้โควต้าในชีตต่ออายุ)
func buildExportRows(today time.Time, withinDays int, alertIdx licenseAlertIndex) ([]mailer.ExportRow, mailer.Counts, int) {
	var counts mailer.Counts
	rows := []mailer.ExportRow{}
	tracked := 0

	for _, r := range alertIdx.rowsOfType(models.LicenseTypeExport) {
		tracked++

		// ปิดงานแล้ว หรือต่ออายุไปแล้ว → ไม่ต้องแจ้ง (ตรงกับที่เห็นบนหน้าเว็บ)
		if alertIdx.skipped(models.LicenseTypeExport, r.CurrentLicenseNo) {
			continue
		}
		if r.ExpiryDate == nil {
			continue
		}

		exp := *r.ExpiryDate
		expDay := time.Date(exp.Year(), exp.Month(), exp.Day(), 0, 0, 0, 0, today.Location())

		row := mailer.ExportRow{
			ExportLicenseNo: r.CurrentLicenseNo,
			IssueDate:       r.IssueDate,
			Machines:        overviewMachines(r),
			ExpiryDate:      &expDay,
			DaysLeft:        models.DaysBetween(today, expDay),
		}

		// แจ้งเฉพาะใบที่หมดอายุแล้วหรือใกล้หมดอายุ ใบที่ยังเหลือเวลาอีกนานไม่ต้องรบกวน
		switch {
		case row.DaysLeft < 0:
			row.Status = mailer.StatusExpired
		case row.DaysLeft <= withinDays:
			row.Status = mailer.StatusExpiring
		default:
			continue
		}

		// นับ 15 วันปฏิทินจากวันออกใบนำออก ให้ตรงกับที่หน้าเว็บแสดง
		// ถ้าสองที่คิดคนละแบบ เมลจะบอกวันหนึ่ง หน้าจอบอกอีกวัน
		//
		// r คือแถวใบนำออกจากหน้า overview โดยตรง r.IssueDate จึงเป็นวันออกใบนำออก
		// ไม่ใช่ของใบนำเข้า
		//
		// ไม่มีวันออกใบ = คิดกำหนดยื่นไม่ได้ ข้ามไป ดีกว่าเดาจากวันหมดอายุ
		// เพราะเดือนยาวไม่เท่ากัน เดาแล้วจะคลาดกับหน้าเว็บ
		if r.IssueDate != nil {
			issDay := time.Date(r.IssueDate.Year(), r.IssueDate.Month(), r.IssueDate.Day(), 0, 0, 0, 0, today.Location())
			leadDay := issDay.AddDate(0, 0, models.ExportLicenseLeadDays)
			row.LeadDate = &leadDay
			row.LeadDaysLeft = models.DaysBetween(today, leadDay)
			if row.LeadDaysLeft < 0 {
				row.LeadStatus = mailer.LeadOverdue
				counts.LeadOverdue++
			} else {
				row.LeadStatus = mailer.LeadDue
				row.LeadUrgent = row.LeadDaysLeft <= models.ExportLicenseLeadWarnDays
				if row.LeadUrgent {
					counts.LeadDueSoon++
				}
			}
		} else {
			// ไม่มีวันออกใบในไฟล์ = คิดกำหนดยื่นไม่ได้
			// ยังส่งแถวนี้ในเมล เพราะเรื่องวันหมดอายุยังต้องแจ้ง
			// แค่เว้นช่องกำหนดยื่นไว้ ดีกว่าเดาจากวันหมดอายุแล้วคลาดกับหน้าเว็บ
			row.LeadStatus = mailer.LeadNoDate
		}

		if row.Status == mailer.StatusExpired {
			counts.Expired++
		} else {
			counts.Expiring++
		}

		rows = append(rows, row)
	}

	sortExportRows(rows)
	return rows, counts, tracked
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
