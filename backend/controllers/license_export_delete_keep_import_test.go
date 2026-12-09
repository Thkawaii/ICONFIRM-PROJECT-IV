package controllers

import (
	"testing"

	"iconfirm/models"

	"gorm.io/gorm"
)

// ตั้งฐานข้อมูลทดสอบที่มีทั้งทะเบียนใบอนุญาตและทะเบียนเครื่อง
func newLedgerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newTestDB(t)
	if err := db.AutoMigrate(&models.LicenseRenewal{}); err != nil {
		t.Fatalf("migrate ledger: %v", err)
	}
	return db
}

// ลบใบนำออกใบเดียวของใบนำเข้าที่ไม่มีเครื่องในทะเบียน — ห้ามลบทั้งแถว
// ไม่งั้นใบนำเข้าหายจากระบบ แล้วออกใบนำออกใบใหม่ใต้ใบเดิมไม่ได้อีก
func TestDeleteExportLedgerKeepsLastImport(t *testing.T) {
	db := newLedgerTestDB(t)

	row := models.LicenseRenewal{
		ImportLicenseNo: "IMP-001",
		ExportLicenseNo: "EXP-001",
		Country:         "Indonesia",
		Total:           60,
		Stock:           60,
		Remain:          57,
		HasRemain:       true,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create: %v", err)
	}

	deleted, kept, err := deleteExportLedgerRowsDB([]uint{row.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 0 {
		t.Errorf("deleted = %d ต้องไม่ลบทั้งแถว", deleted)
	}
	if len(kept) != 1 || kept[0] != "IMP-001" {
		t.Errorf("kept = %v ต้องรายงานว่าเก็บ IMP-001 ไว้", kept)
	}

	var after models.LicenseRenewal
	if err := db.First(&after, row.ID).Error; err != nil {
		t.Fatalf("แถวหายไปทั้งที่ต้องเก็บไว้: %v", err)
	}
	if after.ImportLicenseNo != "IMP-001" {
		t.Errorf("เลขใบนำเข้าหาย: %q", after.ImportLicenseNo)
	}
	if after.Total != 60 {
		t.Errorf("โควต้าใบนำเข้าหาย: %d", after.Total)
	}
	if after.ExportLicenseNo != "" {
		t.Errorf("เลขใบนำออกต้องถูกล้าง แต่ยังเป็น %q", after.ExportLicenseNo)
	}
	if after.Stock != 0 || after.Remain != 0 || after.HasRemain {
		t.Errorf("ยอดของใบนำออกต้องถูกล้าง: stock=%d remain=%d has=%v",
			after.Stock, after.Remain, after.HasRemain)
	}
	// ต้องรอดจากการอัปไฟล์รอบถัดไปด้วย ไม่งั้นใบนำเข้าหายทีหลังอยู่ดี
	if !after.ManualEntry {
		t.Error("แถวที่เก็บไว้ต้องติดธง ManualEntry ไม่งั้นการซิงก์ไฟล์จะลบทิ้ง")
	}
}

// ใบนำเข้ายังมีเครื่องอยู่ในทะเบียนเครื่อง — ลบแถวได้ตามปกติ
func TestDeleteExportLedgerDeletesWhenImportHasItems(t *testing.T) {
	db := newLedgerTestDB(t)

	if err := db.Create(&models.LicenseItem{
		LicenseNo: "IMP-002",
		MachineNo: "SN-001",
	}).Error; err != nil {
		t.Fatalf("create item: %v", err)
	}
	row := models.LicenseRenewal{ImportLicenseNo: "IMP-002", ExportLicenseNo: "EXP-002"}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create: %v", err)
	}

	deleted, kept, err := deleteExportLedgerRowsDB([]uint{row.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d ต้องลบแถวได้ตามปกติ", deleted)
	}
	if len(kept) != 0 {
		t.Errorf("kept = %v ไม่ต้องเก็บอะไรไว้ เพราะใบนำเข้ายังมีเครื่องอยู่", kept)
	}
}

// ใบนำเข้าใบเดียวมีใบนำออกสองใบ ลบใบเดียว — อีกใบยังอยู่ ลบได้ตามปกติ
func TestDeleteExportLedgerDeletesWhenSiblingRemains(t *testing.T) {
	db := newLedgerTestDB(t)

	a := models.LicenseRenewal{ImportLicenseNo: "IMP-003", ExportLicenseNo: "EXP-A", Country: "Indonesia"}
	b := models.LicenseRenewal{ImportLicenseNo: "IMP-003", ExportLicenseNo: "EXP-B", Country: "Malaysia"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := db.Create(&b).Error; err != nil {
		t.Fatalf("create b: %v", err)
	}

	deleted, kept, err := deleteExportLedgerRowsDB([]uint{a.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 || len(kept) != 0 {
		t.Errorf("deleted=%d kept=%v ต้องลบได้ตามปกติ", deleted, kept)
	}
}

// ลบสองใบสุดท้ายพร้อมกัน — ต้องเหลือไว้หนึ่งแถวให้ใบนำเข้า ไม่ใช่หายทั้งคู่
func TestDeleteExportLedgerKeepsOneWhenRemovingAll(t *testing.T) {
	db := newLedgerTestDB(t)

	a := models.LicenseRenewal{ImportLicenseNo: "IMP-004", ExportLicenseNo: "EXP-A"}
	b := models.LicenseRenewal{ImportLicenseNo: "IMP-004", ExportLicenseNo: "EXP-B"}
	if err := db.Create(&a).Error; err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := db.Create(&b).Error; err != nil {
		t.Fatalf("create b: %v", err)
	}

	deleted, kept, err := deleteExportLedgerRowsDB([]uint{a.ID, b.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d ต้องลบไปหนึ่งแถว เหลืออีกแถวไว้ให้ใบนำเข้า", deleted)
	}
	if len(kept) != 1 || kept[0] != "IMP-004" {
		t.Errorf("kept = %v ต้องเก็บ IMP-004 ไว้", kept)
	}

	var left []models.LicenseRenewal
	db.Where("import_license_no = ?", "IMP-004").Find(&left)
	if len(left) != 1 {
		t.Fatalf("เหลือ %d แถว ต้องเหลือ 1 แถว", len(left))
	}
	if left[0].ExportLicenseNo != "" {
		t.Errorf("แถวที่เหลือต้องไม่มีเลขใบนำออกแล้ว: %q", left[0].ExportLicenseNo)
	}
}

// ลบใบนำออก ต้องไม่ล้าง "ส่งออกไปประเทศ" ของเครื่องในทะเบียน
//
// ช่องนั้นเป็นปลายทางของเครื่องใต้ใบนำเข้า ไม่ใช่ของใบนำออกที่ถูกลบ
// ล้างทิ้งแล้วสายประเทศของใบนำเข้าจะหายจากกล่องตรวจสอบและใช้งานใบอนุญาตนำออก
// และด่านสแกนของ WH จะไม่มีประเทศให้เทียบกับแผน PCP
func TestClearExportColumnsKeepsCountry(t *testing.T) {
	cols := clearExportColumns()
	if _, ok := cols["export_country"]; ok {
		t.Error("ห้ามล้าง export_country ตอนลบใบนำออก")
	}
	if v, ok := cols["export_license_no"]; !ok || v != "" {
		t.Errorf("ต้องล้างเลขใบนำออก: %v", cols["export_license_no"])
	}
	if v, ok := cols["export_issue_date"]; !ok || v != nil {
		t.Errorf("ต้องล้างวันที่ออกใบนำออก: %v", cols["export_issue_date"])
	}
}

// แถวทะเบียนที่เหลือไว้ต้องยังมีประเทศ เพื่อให้เลือกประเทศเดิมออกใบใหม่ได้
func TestKeptLedgerRowKeepsCountryAndQuota(t *testing.T) {
	db := newLedgerTestDB(t)

	row := models.LicenseRenewal{
		ImportLicenseNo:   "IMP-005",
		ExportLicenseNo:   "EXP-005",
		Country:           "Indonesia",
		ITControllerModel: "JRN-260K",
		GroupNo:           "117",
		Total:             60,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, _, err := deleteExportLedgerRowsDB([]uint{row.ID}); err != nil {
		t.Fatalf("delete: %v", err)
	}

	var after models.LicenseRenewal
	if err := db.First(&after, row.ID).Error; err != nil {
		t.Fatalf("แถวหาย: %v", err)
	}
	if after.Country != "Indonesia" {
		t.Errorf("ประเทศหาย: %q", after.Country)
	}
	if after.ITControllerModel != "JRN-260K" {
		t.Errorf("รุ่น IT controller หาย: %q", after.ITControllerModel)
	}
	if after.GroupNo != "117" {
		t.Errorf("NO. หาย: %q", after.GroupNo)
	}
	if after.Total != 60 {
		t.Errorf("โควต้าหาย: %d", after.Total)
	}
}

// ลบใบนำเข้า: แถวทะเบียนที่ยังมีเลขใบนำออกต้องไม่หาย ล้างแค่ฝั่งนำเข้า
func TestDeleteImportLedgerKeepsExport(t *testing.T) {
	db := newLedgerTestDB(t)

	withExport := models.LicenseRenewal{
		ImportLicenseNo: "IMP-100", ExportLicenseNo: "EXP-100",
		Country: "Indonesia", GroupNo: "117", Total: 60,
		Stock: 60, Remain: 57, HasRemain: true,
	}
	noExport := models.LicenseRenewal{ImportLicenseNo: "IMP-100", Total: 60}
	if err := db.Create(&withExport).Error; err != nil {
		t.Fatalf("create a: %v", err)
	}
	if err := db.Create(&noExport).Error; err != nil {
		t.Fatalf("create b: %v", err)
	}

	deleted, kept, err := deleteImportLedgerRowsDB([]uint{withExport.ID, noExport.ID})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d ต้องลบเฉพาะแถวที่ไม่มีใบนำออก", deleted)
	}
	if len(kept) != 1 || kept[0] != "EXP-100" {
		t.Errorf("kept = %v ต้องเก็บ EXP-100 ไว้", kept)
	}

	var after models.LicenseRenewal
	if err := db.First(&after, withExport.ID).Error; err != nil {
		t.Fatalf("แถวใบนำออกหายไป: %v", err)
	}
	if after.ExportLicenseNo != "EXP-100" || after.Country != "Indonesia" {
		t.Errorf("ข้อมูลใบนำออกหาย: %q / %q", after.ExportLicenseNo, after.Country)
	}
	if after.Stock != 60 || after.Remain != 57 || !after.HasRemain {
		t.Errorf("ยอดใบนำออกหาย: stock=%d remain=%d has=%v",
			after.Stock, after.Remain, after.HasRemain)
	}
	if after.ImportLicenseNo != "" || after.Total != 0 || after.GroupNo != "" {
		t.Errorf("ฝั่งใบนำเข้าต้องถูกล้าง: %q / %d / %q",
			after.ImportLicenseNo, after.Total, after.GroupNo)
	}
	if !after.ManualEntry {
		t.Error("ต้องติดธง ManualEntry กันการซิงก์ไฟล์ลบทิ้ง")
	}
}

// ใบนำออกที่ไม่มีใบนำเข้าแล้ว ต้องยังขึ้นเป็นกลุ่มของตัวเองในหน้าทะเบียนใบนำออก
func TestGroupKeepsOrphanExport(t *testing.T) {
	rows := []models.LicenseRenewal{
		{ID: 1, ImportLicenseNo: "IMP-200", ExportLicenseNo: "EXP-A", Country: "Indonesia"},
		{ID: 2, ExportLicenseNo: "EXP-B", Country: "Malaysia"},
		{ID: 3, ExportLicenseNo: "EXP-C", Country: "Malaysia"},
		{ID: 4, Note: "หมายเหตุในไฟล์ ไม่ใช่ใบอนุญาต"},
	}
	groups := groupLicenseRenewals(rows)

	if len(groups) != 3 {
		t.Fatalf("ได้ %d กลุ่ม ต้องได้ 3 (ใบนำเข้า 1 + ใบนำออกกำพร้า 2) · แถวหมายเหตุไม่นับ", len(groups))
	}
	orphans := 0
	for _, g := range groups {
		if g.ImportLicenseNo == "" {
			orphans++
		}
	}
	if orphans != 2 {
		t.Errorf("ใบนำออกกำพร้า = %d ต้องแยกเป็นกลุ่มรายใบ 2 กลุ่ม", orphans)
	}
}
