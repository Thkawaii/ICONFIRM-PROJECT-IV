package controllers

import (
	"sort"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// ลงทะเบียนใบอนุญาตนำออกจากคอลัมน์ท้ายของบัญชีแสดงหมายเลขเครื่อง
//
// ไฟล์บัญชีใบอนุญาตนำเข้ามีสามคอลัมน์ท้ายอยู่แล้ว: เลขใบอนุญาตนำออก /
// วันที่ออกใบอนุญาตนำออก / ส่งออกไปประเทศ กรอกไว้ครบรายเครื่อง
//
// ของเดิมอ่านสามคอลัมน์นี้ไปติดไว้กับเครื่องเท่านั้น ไม่ได้สร้างใบนำออกในชีตต่ออายุ
// คนอัปไฟล์เสร็จจึงต้องมานั่งกรอกฟอร์มเพิ่มใบอนุญาตนำออกซ้ำอีกรอบ
// ด้วยข้อมูลชุดเดียวกับที่เพิ่งอัปเข้าไป ทั้งที่ระบบมีครบแล้ว
//
// ที่นี่จึงสร้างให้เลย ใบละแถว แยกตามเลขใบนำออก
//
// สร้างเฉพาะใบที่ยังไม่มีในระบบ ใบที่ลงทะเบียนไว้แล้วไม่แตะ เพราะยอดคงเหลือ
// กับประวัติการต่ออายุของใบนั้นเดินไปไกลกว่าที่ไฟล์รู้แล้ว อัปไฟล์เดิมซ้ำ
// จึงไม่รีเซ็ตอะไรทั้งนั้น
// ---------------------------------------------------------------------------

// exportLicenseSyncResult = ผลการลงทะเบียน สำหรับเอาไปบอกคนอัปไฟล์
type exportLicenseSyncResult struct {
	Created []string // เลขใบที่เพิ่งลงทะเบียนให้
	Skipped []string // มีอยู่แล้ว ไม่ได้แตะ
}

// syncExportLicensesFromItems: อ่านบัญชีเครื่องของใบนำเข้าที่ระบุ แล้วสร้างใบนำออกที่ยังขาด
func syncExportLicensesFromItems(importNos []string, userID uint, userName string) exportLicenseSyncResult {
	var out exportLicenseSyncResult

	seenImport := map[string]bool{}
	for _, no := range importNos {
		key := NormalizeCodeValue(no)
		if key == "" || seenImport[key] {
			continue
		}
		seenImport[key] = true

		items := findLicenseItems(no, "")
		if len(items) == 0 {
			continue
		}

		// โควต้าของใบนำเข้า = จำนวนเครื่องทั้งใบ ใช้ค่าเดียวกันทุกสาย
		// เป็นตัวบอกว่าใบนำเข้าใบนี้มีของกี่เครื่อง ไม่ใช่ของสายใดสายหนึ่ง
		total := len(items)

		// จัดกลุ่มรายเครื่องตามเลขใบนำออก — ใบนำเข้าใบเดียวแบ่งออกได้หลายใบ
		// เช่น E05036903112 = อินโดนีเซีย 50 (ใบหนึ่ง) + มาเลเซีย 10 (อีกใบ)
		byExport := map[string]*exportGroup{}
		var order []string
		for i := range items {
			exportNo := strings.TrimSpace(items[i].ExportLicenseNo)
			if exportNo == "" {
				continue
			}
			key := NormalizeCodeValue(exportNo)
			g, ok := byExport[key]
			if !ok {
				g = &exportGroup{exportNo: exportNo}
				byExport[key] = g
				order = append(order, key)
			}
			g.count++

			// ประเทศกับวันที่ออกใบ เอาค่าแรกที่กรอกไว้ของใบนั้น
			// ทุกแถวของใบเดียวกันกรอกเหมือนกันอยู่แล้ว
			if g.country == "" {
				g.country = strings.TrimSpace(items[i].ExportCountry)
			}
			if g.issue == nil && items[i].ExportIssueDate != nil {
				g.issue = items[i].ExportIssueDate
			}
		}

		sort.Strings(order)
		for _, key := range order {
			g := byExport[key]

			// ไม่มีวันที่ออกใบ = ยังลงทะเบียนไม่ได้ เพราะวันหมดอายุคิดจากวันนี้
			// ใบที่ไม่มีวันหมดอายุจะไม่เข้าเงื่อนไขแจ้งเตือนใด ๆ เลย
			if g.issue == nil {
				out.Skipped = append(out.Skipped, g.exportNo+" (ไม่มีวันที่ออกใบในไฟล์)")
				continue
			}

			// มีในระบบแล้วไม่แตะ ยอดคงเหลือกับประวัติต่ออายุของใบนั้นเดินไปแล้ว
			if _, taken := exportLicenseNoTaken(g.exportNo, 0); taken {
				out.Skipped = append(out.Skipped, g.exportNo)
				continue
			}

			expire := models.AddMonthsClamped(*g.issue, models.ExportLicenseValidityMonths)
			row := models.LicenseRenewal{
				ImportLicenseNo: strings.TrimSpace(items[0].LicenseNo),
				ExportLicenseNo: g.exportNo,
				Country:         strings.ToUpper(g.country),
				Total:           total,

				// สต็อกของใบนี้ = จำนวนเครื่องที่ไฟล์ระบุว่าออกไปกับใบนี้
				// ไม่ใช่ยอดรวมทั้งใบนำเข้า ไม่งั้นทุกประเทศจะได้โควต้าเต็มคนละชุด
				Stock:     g.count,
				Remain:    g.count,
				HasRemain: true,

				IssueDate:  g.issue,
				ExpireDate: &expire,

				// ไม่ผูกกับชื่อไฟล์ และนับเป็นแถวที่ไม่ถูกลบอัตโนมัติ
				// เพราะตัวลบอัตโนมัติของชีตต่ออายุลบแถวที่มาจาก "ไฟล์ชื่อเดียวกัน"
				// แถวพวกนี้มาจากไฟล์บัญชีเครื่อง คนละไฟล์กัน ปล่อยให้ถูกลบจะหายทั้งที่ยังใช้อยู่
				ManualEntry: true,
				FileName:    "",
				UploadDate:  time.Now(),
				UserID:      userID,
				SortOrder:   nextRenewalSortOrder(),
			}

			if err := config.DB.Create(&row).Error; err != nil {
				out.Skipped = append(out.Skipped, g.exportNo+" ("+err.Error()+")")
				continue
			}
			CreateAuditLog("LICENSE_RENEWAL", row.ID, "create_from_import",
				row.ExportLicenseNo, userID, userName)
			out.Created = append(out.Created, g.exportNo)
		}
	}
	return out
}

// exportGroup = เครื่องทั้งหมดที่ออกไปกับใบนำออกใบเดียวกัน
type exportGroup struct {
	exportNo string
	country  string
	issue    *time.Time
	count    int
}
