package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// การค้นใบอนุญาตด้วยเลขใบ
//
// ระบบเก็บเลขใบไว้หลายที่และเขียนไม่เหมือนกัน ไฟล์ที่อัปโหลดมาจากคนละแหล่ง
// บางใบมีขีด บางใบไม่มี บางใบเป็นตัวพิมพ์เล็ก และบางใบมีช่องว่างติดมาท้ายเซลล์
//
// ส่วนที่สร้างหน้าจอ (collectBaseLicenses) เทียบกันด้วย
// NormalizeCodeValue คือตัดตัวคั่นทิ้งแล้วเทียบ ทำให้ E0503-699 กับ e0503699
// เป็นใบเดียวกัน แต่บางจุดกลับค้นด้วย Where("license_no = ?") ซึ่งเทียบตรงตัว
//
// ผลคือหน้าจอบอกว่าใบนี้มี 10 เครื่อง แต่กดดูรายละเอียดแล้วไม่มีเครื่องสักตัว
// เพราะคนละวิธีเทียบ ตัวช่วยในไฟล์นี้ทำให้ทุกจุดเทียบแบบเดียวกัน
//
// ค้นสามชั้น ไล่จากถูกที่สุดไปแพงที่สุด และหยุดทันทีที่เจอ
//  1. ตรงตัว            ใช้ดัชนีได้ เป็นกรณีส่วนใหญ่
//  2. UPPER/TRIM        ครอบตัวพิมพ์และช่องว่าง ยังให้ฐานข้อมูลทำงานให้
//  3. กวาดทั้งตาราง      เหลือไว้สำหรับตัวคั่นต่างกัน (E0503-699 กับ E0503699)
//                       ซึ่งเขียนเป็น SQL ไม่ได้ และเกิดน้อย
// ---------------------------------------------------------------------------

// findLicenseItems: เครื่องทั้งหมดใต้ใบนำเข้าใบหนึ่ง
func findLicenseItems(importNo string, order string) []models.LicenseItem {
	importNo = strings.TrimSpace(importNo)
	if importNo == "" {
		return nil
	}

	q := func(tx *gorm.DB) *gorm.DB {
		if order != "" {
			return tx.Order(order)
		}
		return tx
	}

	var items []models.LicenseItem
	q(config.DB.Where("license_no = ?", importNo)).Find(&items)
	if len(items) > 0 {
		return items
	}

	q(config.DB.Where("UPPER(TRIM(license_no)) = ?", strings.ToUpper(importNo))).Find(&items)
	if len(items) > 0 {
		return items
	}

	var all []models.LicenseItem
	q(config.DB.Where("license_no <> ''")).Find(&all)
	out := make([]models.LicenseItem, 0, 8)
	for i := range all {
		if SameCode(all[i].LicenseNo, importNo) {
			out = append(out, all[i])
		}
	}
	return out
}

// findRenewalsByImport: ใบนำออกทุกใบใต้ใบนำเข้าใบหนึ่ง (ทุกประเทศ ทุกรอบที่ต่อ)
func findRenewalsByImport(importNo string) []models.LicenseRenewal {
	importNo = strings.TrimSpace(importNo)
	if importNo == "" {
		return nil
	}

	var rows []models.LicenseRenewal
	config.DB.Where("import_license_no = ?", importNo).Find(&rows)
	if len(rows) > 0 {
		return rows
	}

	config.DB.Where("UPPER(TRIM(import_license_no)) = ?", strings.ToUpper(importNo)).Find(&rows)
	if len(rows) > 0 {
		return rows
	}

	var all []models.LicenseRenewal
	config.DB.Where("import_license_no <> ''").Find(&all)
	out := make([]models.LicenseRenewal, 0, 8)
	for i := range all {
		if SameCode(all[i].ImportLicenseNo, importNo) {
			out = append(out, all[i])
		}
	}
	return out
}

// findRenewalByExport: ใบนำออกใบหนึ่ง ใช้ย้อนหาว่ามันสังกัดใบนำเข้าใบไหน
func findRenewalByExport(exportNo string) (models.LicenseRenewal, bool) {
	exportNo = strings.TrimSpace(exportNo)
	if exportNo == "" {
		return models.LicenseRenewal{}, false
	}

	var row models.LicenseRenewal
	if err := config.DB.Where("export_license_no = ?", exportNo).First(&row).Error; err == nil {
		return row, true
	}
	if err := config.DB.Where("UPPER(TRIM(export_license_no)) = ?", strings.ToUpper(exportNo)).
		First(&row).Error; err == nil {
		return row, true
	}

	var all []models.LicenseRenewal
	config.DB.Where("export_license_no <> ''").Find(&all)
	for i := range all {
		if SameCode(all[i].ExportLicenseNo, exportNo) {
			return all[i], true
		}
	}
	return models.LicenseRenewal{}, false
}

// licenseItemByProduction: หาเครื่องจากหมายเลขการผลิต
//
// ใช้กติกาเดียวกับการหาด้วย S/N — ลองจับตรงตัวก่อนเพราะเร็วกว่า
// ไม่เจอค่อยไล่เทียบแบบ normalize เผื่อคนพิมพ์เว้นวรรคหรือขีดคั่นมา
//
// เทียบเฉพาะแบบตรงทั้งเลข ไม่ใช่แบบขึ้นต้นด้วย เพราะเลขการผลิตของเครื่อง
// ในล็อตเดียวกันมักขึ้นต้นเหมือนกันยาว ๆ จับแบบขึ้นต้นจะได้เครื่องผิดตัว
func licenseItemByProduction(no string) *models.LicenseItem {
	want := NormalizeCodeValue(no)
	if want == "" {
		return nil
	}

	var row models.LicenseItem
	if err := config.DB.Where("production_no = ?", strings.TrimSpace(no)).First(&row).Error; err == nil {
		return &row
	}

	var rows []models.LicenseItem
	if err := config.DB.Where("production_no <> ''").Find(&rows).Error; err != nil {
		return nil
	}
	for i := range rows {
		if NormalizeCodeValue(rows[i].ProductionNo) == want {
			return &rows[i]
		}
	}
	return nil
}
