package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// ลบใบนำออก โดยไม่ให้ใบนำเข้าหายตามไปด้วย
//
// แถวในทะเบียน (license_renewals) ถือข้อมูลสองฝั่งอยู่ในแถวเดียวกัน
//
//	ฝั่งใบนำออก : เลขใบนำออก วันออก วันหมดอายุ STOCK REMAIN ขั้นตอนขอต่ออายุ
//	ฝั่งใบนำเข้า : เลขใบนำเข้า ประเทศปลายทาง TOTAL (โควต้า) NO. รุ่น IT controller
//
// ลบทั้งแถวจึงพาฝั่งใบนำเข้าหายไปด้วย ถ้าแถวนั้นเป็นร่องรอยสุดท้ายของใบนำเข้านั้น
// ใบนำเข้าจะหายออกจากหน้าภาพรวม หายจากช่องค้นหา และหายจากตัวเลือกตอนเพิ่มใบนำออก
// = ออกใบนำออกใบใหม่ใต้ใบนำเข้าเดิมไม่ได้อีกเลย ทั้งที่ผู้ใช้สั่งลบแค่ใบนำออก
//
// วิธีแก้ใช้แนวเดียวกับ clearExportColumns ของทะเบียนเครื่อง (license_items)
// คือ "ล้างเฉพาะฝั่งนำออก ไม่ลบทั้งแถว" แต่ทำเฉพาะแถวที่เป็นร่องรอยสุดท้ายเท่านั้น
// แถวอื่นยังลบทิ้งตามปกติ หน้าตาการใช้งานจึงไม่เปลี่ยนในกรณีทั่วไป
//
// แถวที่เหลือไว้เป็นแถวไม่มีเลขใบนำออก ซึ่งระบบรองรับอยู่แล้วทุกที่
// (groupLicenseRenewals · collectBaseLicenses · GetImportLicenseOptions
// ต่างข้ามแถวที่เลขใบนำออกว่างเวลานับจำนวนใบ แต่ยังอ่านเลขใบนำเข้าไปใช้)
// ---------------------------------------------------------------------------

// clearLedgerExportColumns: ค่าที่ต้องล้างเมื่อเอาเฉพาะฝั่งใบนำออกออกจากแถวทะเบียน
//
// เก็บไว้: เลขใบนำเข้า · ประเทศ · TOTAL · NO. · รุ่น IT controller
//
//	ทั้งหมดเป็นของใบนำเข้า ไม่ใช่ของใบนำออกที่ถูกลบ
//
// ล้างทิ้ง: เลขใบนำออก · วันออก/วันหมดอายุของใบนั้น · STOCK/REMAIN · ขั้นตอนขอต่ออายุ
//
//	STOCK กับ REMAIN คือของที่อยู่บนใบนำออกใบนั้น ใบหายแล้วยอดต้องหายด้วย
//	ไม่งั้นโควต้าที่ใช้ไปแล้วจะถูกนับค้างไว้ แล้วออกใบใหม่ได้ไม่เต็มจำนวน
func clearLedgerExportColumns() map[string]interface{} {
	return map[string]interface{}{
		"export_license_no": "",
		"issue_date":        nil,
		"expire_date":       nil,
		"stock":             0,
		"remain":            0,
		"has_remain":        false,
		"email_date":        nil,
		"payment_date":      nil,
		"received_date":     nil,

		// ติดธงว่าแถวนี้ระบบถือไว้เอง ไม่ใช่แถวที่อ่านมาจากไฟล์แล้ว
		//
		// การซิงก์ไฟล์ Excel ลบแถวที่มาจากไฟล์ชื่อเดียวกันแต่ไม่อยู่ในไฟล์รอบนี้
		// (ดู mergeLicenseRegister) แถวที่เหลือไว้มีคีย์ไม่ตรงกับแถวไหนในไฟล์แล้ว
		// เพราะเลขใบนำออกถูกล้างไป ถ้าไม่ติดธงนี้ อัปไฟล์รอบหน้าแถวจะถูกลบ
		// แล้วใบนำเข้าก็หายไปอยู่ดี — ที่อุตส่าห์เก็บไว้ก็เสียเปล่า
		"manual_entry": true,
	}
}

// importLicenseKeptBy: ใบนำเข้าใบนี้ยังมีที่อยู่อื่นนอกจากแถวที่กำลังจะลบหรือไม่
//
// มีสองที่ที่นับว่าใบนำเข้ายังอยู่ในระบบ:
//
//  1. แถวอื่นในทะเบียน (ใบนำเข้าใบเดียวออกใบนำออกได้หลายใบ หลายประเทศ)
//  2. ทะเบียนเครื่อง license_items (บัญชีแสดงหมายเลขเครื่องของใบนำเข้านั้น)
//
// เจอที่ใดที่หนึ่ง = ลบแถวนี้ทิ้งได้ ใบนำเข้าไม่หายไปไหน
func importLicenseKeptBy(tx *gorm.DB, importNo string, removing map[uint]bool) bool {
	key := NormalizeCodeValue(importNo)
	if key == "" {
		// ไม่มีเลขใบนำเข้าให้รักษา ลบได้ตามปกติ
		return true
	}

	var ledger []models.LicenseRenewal
	if err := tx.Model(&models.LicenseRenewal{}).
		Select("id", "import_license_no").
		Where("import_license_no <> ''").Find(&ledger).Error; err != nil {
		// อ่านไม่ได้ = ไม่รู้ว่าปลอดภัยไหม ถือว่าไม่ปลอดภัยไว้ก่อน
		return false
	}
	for i := range ledger {
		if removing[ledger[i].ID] {
			continue
		}
		if NormalizeCodeValue(ledger[i].ImportLicenseNo) == key {
			return true
		}
	}

	var nos []string
	if err := tx.Model(&models.LicenseItem{}).
		Where("license_no <> ''").
		Distinct().Pluck("license_no", &nos).Error; err != nil {
		return false
	}
	for _, no := range nos {
		if NormalizeCodeValue(no) == key {
			return true
		}
	}
	return false
}

// deleteExportLedgerRows: ลบแถวทะเบียนฝั่งใบนำออกตาม id ที่ส่งมา
//
// คืนจำนวนแถวที่ลบจริง และเลขใบนำเข้าที่ถูกเก็บไว้แทนการลบทั้งแถว
// ตัดสินใจทีละแถวโดยมองภาพรวมของทั้งชุดที่กำลังลบ (removing) พร้อมกัน
// ไม่งั้นลบสองแถวสุดท้ายพร้อมกัน แถวแรกจะเห็นแถวที่สองแล้วคิดว่ายังมีคนอื่นอยู่
func deleteExportLedgerRows(tx *gorm.DB, ids []uint) (int64, []string, error) {
	if len(ids) == 0 {
		return 0, nil, nil
	}

	removing := make(map[uint]bool, len(ids))
	for _, id := range ids {
		removing[id] = true
	}

	var rows []models.LicenseRenewal
	if err := tx.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return 0, nil, err
	}

	var (
		deletable []uint
		kept      []string
		seenKept  = map[string]bool{}
	)
	for i := range rows {
		if importLicenseKeptBy(tx, rows[i].ImportLicenseNo, removing) {
			deletable = append(deletable, rows[i].ID)
			continue
		}
		// แถวสุดท้ายของใบนำเข้านี้ — เก็บแถวไว้ ล้างเฉพาะฝั่งใบนำออก
		if err := tx.Model(&models.LicenseRenewal{}).
			Where("id = ?", rows[i].ID).
			Updates(clearLedgerExportColumns()).Error; err != nil {
			return 0, nil, err
		}
		// แถวนี้ไม่ถูกลบแล้ว แถวอื่นในชุดเดียวกันจึงนับมันเป็นที่อยู่ของใบนำเข้าได้
		removing[rows[i].ID] = false
		no := strings.ToUpper(strings.TrimSpace(rows[i].ImportLicenseNo))
		if no != "" && !seenKept[no] {
			seenKept[no] = true
			kept = append(kept, no)
		}
	}

	var deleted int64
	for _, part := range chunkSlice(deletable, dbInListChunk) {
		res := tx.Where("id IN ?", part).Delete(&models.LicenseRenewal{})
		if res.Error != nil {
			return deleted, kept, res.Error
		}
		deleted += res.RowsAffected
	}
	return deleted, kept, nil
}

// deleteExportLedgerRowsDB: เรียกใช้นอกธุรกรรม
func deleteExportLedgerRowsDB(ids []uint) (int64, []string, error) {
	return deleteExportLedgerRows(config.DB, ids)
}

// ---------------------------------------------------------------------------
// อีกทิศหนึ่ง: ลบใบนำเข้า โดยไม่ให้ใบนำออกหายตามไปด้วย
//
// กติกาที่ตกลงกันคือสองฝั่งแยกขาดจากกัน — ลบฝั่งไหนก็หายแค่ฝั่งนั้น
// ฝั่งนำออกทำไว้ข้างบนแล้ว ตรงนี้คือด้านกลับ
//
// ของที่เป็นของใบนำออกและอยู่ในแถวเดียวกับใบนำเข้า:
//
//	ทะเบียนใบอนุญาต : เลขใบนำออก · วันออก/หมดอายุ · STOCK · REMAIN · ประวัติการตัดสต็อก
//	ทะเบียนเครื่อง   : เลขใบนำออกของเครื่องตัวนั้น · วันที่ออกใบนำออก · ส่งออกไปประเทศ
//
// ลบใบนำเข้าแล้วลบทิ้งทั้งแถว ของพวกนี้หายหมด รวมถึงยอดคงเหลือกับประวัติการตัด
// ซึ่งเป็นตัวเลขที่ใช้คุมของจริงในคลัง
// ---------------------------------------------------------------------------

// clearLedgerImportColumns: ค่าที่ต้องล้างเมื่อเอาเฉพาะฝั่งใบนำเข้าออกจากแถวทะเบียน
//
// ล้างทิ้ง: เลขใบนำเข้า · TOTAL (โควต้าของใบนำเข้า) · NO. (คอลัมน์กลุ่มของใบนำเข้า)
// เก็บไว้: เลขใบนำออก · ประเทศ · วันที่ · STOCK · REMAIN · รุ่น IT controller
//
// ต้องล้างเลขใบนำเข้าด้วย ไม่ใช่เก็บไว้เป็นที่มา เพราะหน้าภาพรวมสร้างแถวใบนำเข้า
// จากทะเบียนได้เอง (collectBaseLicenses) เก็บเลขไว้เมื่อไหร่ ใบนำเข้าที่เพิ่งลบ
// จะโผล่กลับมาในตารางทันที = ลบไม่หายจริง
//
// แถวที่เหลือไว้เป็นแถว "ใบนำออกที่ไม่มีใบนำเข้าแล้ว" ซึ่ง groupLicenseRenewals
// จัดให้เป็นกลุ่มของตัวเอง จึงยังเห็นและใช้งานได้ตามปกติในหน้าทะเบียนใบนำออก
func clearLedgerImportColumns() map[string]interface{} {
	return map[string]interface{}{
		"import_license_no": "",
		"total":             0,
		"group_no":          "",

		// เหตุผลเดียวกับฝั่งนำออก: กันการซิงก์ไฟล์รอบหน้าลบแถวนี้ทิ้ง
		"manual_entry": true,
	}
}

// clearItemImportColumns: ล้างฝั่งใบนำเข้าออกจากแถวทะเบียนเครื่อง
//
// ล้างทิ้ง: เลขใบนำเข้า · วันออก/หมดอายุของใบนำเข้า · Invoice · Declaration
// เก็บไว้: หมายเลขเครื่อง · P/N · รุ่น · เลขใบนำออก · วันที่ออกใบนำออก · ส่งออกไปประเทศ
//
// เครื่องตัวนั้นยังเป็นของใบนำออกอยู่ ทั้งในรายการเครื่องของใบนำออกและในด่านสแกน
// ของ WH ที่ค้นจากหมายเลขเครื่องแล้วอ่านช่องส่งออกไปประเทศ
func clearItemImportColumns() map[string]interface{} {
	return map[string]interface{}{
		"license_no":     "",
		"issue_date":     nil,
		"expire_date":    nil,
		"invoice_no":     "",
		"declaration_no": "",
	}
}

// splitByExportSide: แยก id ออกเป็นสองกอง — แถวที่ยังมีฝั่งใบนำออกอยู่ กับแถวที่ไม่มี
//
// แถวที่ยังมีใบนำออก = เก็บไว้ ล้างเฉพาะฝั่งนำเข้า
// แถวที่ไม่มี        = เป็นข้อมูลของใบนำเข้าล้วน ๆ ลบทิ้งได้ตามปกติ
func splitByExportSide(exportNos map[uint]string, ids []uint) (keep, drop []uint) {
	for _, id := range ids {
		if strings.TrimSpace(exportNos[id]) != "" {
			keep = append(keep, id)
			continue
		}
		drop = append(drop, id)
	}
	return keep, drop
}

// deleteImportLedgerRows: ลบแถวทะเบียนฝั่งใบนำเข้าตาม id ที่ส่งมา
//
// คืนจำนวนแถวที่ลบจริง และเลขใบนำออกที่ถูกเก็บไว้แทนการลบทั้งแถว
func deleteImportLedgerRows(tx *gorm.DB, ids []uint) (int64, []string, error) {
	if len(ids) == 0 {
		return 0, nil, nil
	}

	var rows []models.LicenseRenewal
	if err := tx.Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return 0, nil, err
	}

	exportNos := make(map[uint]string, len(rows))
	ordered := make([]uint, 0, len(rows))
	for i := range rows {
		exportNos[rows[i].ID] = rows[i].ExportLicenseNo
		ordered = append(ordered, rows[i].ID)
	}
	keep, drop := splitByExportSide(exportNos, ordered)

	kept := make([]string, 0, len(keep))
	seen := map[string]bool{}
	for _, part := range chunkSlice(keep, dbInListChunk) {
		if err := tx.Model(&models.LicenseRenewal{}).
			Where("id IN ?", part).
			Updates(clearLedgerImportColumns()).Error; err != nil {
			return 0, nil, err
		}
	}
	for _, id := range keep {
		no := strings.ToUpper(strings.TrimSpace(exportNos[id]))
		if no != "" && !seen[no] {
			seen[no] = true
			kept = append(kept, no)
		}
	}

	var deleted int64
	for _, part := range chunkSlice(drop, dbInListChunk) {
		res := tx.Where("id IN ?", part).Delete(&models.LicenseRenewal{})
		if res.Error != nil {
			return deleted, kept, res.Error
		}
		deleted += res.RowsAffected
	}
	return deleted, kept, nil
}

// deleteImportLedgerRowsDB: เรียกใช้นอกธุรกรรม
func deleteImportLedgerRowsDB(ids []uint) (int64, []string, error) {
	return deleteImportLedgerRows(config.DB, ids)
}

// deleteImportLicenseItems: ลบเครื่องของใบนำเข้า โดยเก็บแถวที่ยังมีใบนำออกไว้
func deleteImportLicenseItems(ids []uint, exportNos map[uint]string) (int64, int64, error) {
	keep, drop := splitByExportSide(exportNos, ids)

	var cleared int64
	for _, part := range chunkSlice(keep, dbInListChunk) {
		res := config.DB.Model(&models.LicenseItem{}).
			Where("id IN ?", part).Updates(clearItemImportColumns())
		if res.Error != nil {
			return 0, 0, res.Error
		}
		cleared += res.RowsAffected
	}

	deleted, err := deleteByIDs(&models.LicenseItem{}, drop)
	if err != nil {
		return cleared, 0, err
	}
	return cleared, deleted, nil
}
