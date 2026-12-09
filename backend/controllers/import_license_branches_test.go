package controllers

import (
	"testing"
	"time"

	"iconfirm/models"
)

// issuedOn: วันที่ออกใบ — ชื่อนี้เพราะ day() มีอยู่แล้วในไฟล์เทสต์อื่นของแพ็กเกจนี้
func issuedOn(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

// ใบที่เพิ่งอัปไฟล์หรือเพิ่งกรอกฟอร์ม ต้องโผล่ในตัวเลือกพร้อมจำนวนเครื่องรายประเทศ
func TestMergeItemBranchesAddsLicenseMissingFromLedger(t *testing.T) {
	items := []models.LicenseItem{
		{LicenseNo: "E0503", ExportCountry: "INDONESIA", ExportLicenseNo: "WQ1", ExportIssueDate: issuedOn(2025, 11, 1)},
		{LicenseNo: "E0503", ExportCountry: "INDONESIA", ExportLicenseNo: "WQ1", ExportIssueDate: issuedOn(2025, 11, 1)},
		{LicenseNo: "E0503", ExportCountry: "MALAYSIA", ExportLicenseNo: "WQ2", ExportIssueDate: issuedOn(2025, 11, 1)},
	}

	rows, machines := mergeItemBranches(nil, items)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d สาย ต้องการ 2 (อินโดฯ + มาเลย์)", len(rows))
	}
	if n := machines[branchKeyOf("E0503", "INDONESIA")]; n != 2 {
		t.Fatalf("อินโดนีเซีย = %d เครื่อง ต้องการ 2", n)
	}
	if n := machines[branchKeyOf("E0503", "MALAYSIA")]; n != 1 {
		t.Fatalf("มาเลเซีย = %d เครื่อง ต้องการ 1", n)
	}
}

// หัวใจของเรื่อง: ห้ามหยิบเลขใบนำออกจากไฟล์บัญชีมาตั้งเป็นใบที่ออกแล้ว
//
// คอลัมน์นั้นบอกว่าเครื่องจะออกไปกับใบไหน ไม่ได้แปลว่าใบถูกออกแล้ว
// ใบนำออกเกิดจากฟอร์มเพิ่มใบอนุญาตนำออกทางเดียว
func TestMergeItemBranchesNeverInventsExportLicense(t *testing.T) {
	items := []models.LicenseItem{
		{LicenseNo: "E0503", ExportCountry: "INDONESIA", ExportLicenseNo: "WQ1", ExportIssueDate: issuedOn(2025, 11, 1)},
	}

	rows, _ := mergeItemBranches(nil, items)
	if len(rows) != 1 {
		t.Fatalf("ได้ %d สาย ต้องการ 1", len(rows))
	}
	if rows[0].ExportLicenseNo != "" {
		t.Fatalf("ยกเลขใบนำออกจากไฟล์มาเป็นใบที่ออกแล้ว: %q", rows[0].ExportLicenseNo)
	}
	if rows[0].Stock != 0 || rows[0].Remain != 0 {
		t.Fatalf("ตั้งสต็อกให้สายที่ยังไม่มีใบนำออก: stock=%d remain=%d", rows[0].Stock, rows[0].Remain)
	}
	if rows[0].IssueDate != nil || rows[0].ExpireDate != nil {
		t.Fatalf("ตั้งวันที่ให้ใบที่ยังไม่มีอยู่จริง")
	}
}

// สายที่ชีตมีอยู่แล้วต้องไม่ถูกสร้างซ้ำ และต้องไม่ถูกทับ
func TestMergeItemBranchesKeepsLedgerAsSourceOfTruth(t *testing.T) {
	ledger := []models.LicenseRenewal{
		{ID: 7, SortOrder: 3, ImportLicenseNo: "E0503", Country: "INDONESIA",
			ExportLicenseNo: "WQ1", Stock: 50, Remain: 20, HasRemain: true},
	}
	items := []models.LicenseItem{
		{LicenseNo: "E0503", ExportCountry: "Indonesia", ExportLicenseNo: "WQ1"},
		{LicenseNo: "E0503", ExportCountry: "MALAYSIA"},
	}

	rows, machines := mergeItemBranches(ledger, items)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d แถว ต้องการ 2 (ของชีต 1 + เติมมาเลย์ 1)", len(rows))
	}
	if rows[0].Remain != 20 || rows[0].ExportLicenseNo != "WQ1" {
		t.Fatalf("แถวของชีตถูกทับ: %+v", rows[0])
	}
	// ตัวพิมพ์ต่างกันต้องถือเป็นสายเดียวกัน ไม่งั้นใบเดียวจะขึ้นสองอัน
	if n := machines[branchKeyOf("E0503", "indonesia")]; n != 1 {
		t.Fatalf("จับสายอินโดนีเซียไม่ตรงกันเพราะตัวพิมพ์: ได้ %d", n)
	}
	if rows[1].ID == rows[0].ID {
		t.Fatalf("แถวเสมือนใช้ ID ชนกับของจริง: %d", rows[1].ID)
	}
}

// หลายเครื่องในสายเดียวกันต้องยุบเป็นสายเดียว ไม่ใช่สายละเครื่อง
func TestMergeItemBranchesCollapsesOneBranchPerCountry(t *testing.T) {
	items := make([]models.LicenseItem, 0, 25)
	for i := 0; i < 25; i++ {
		items = append(items, models.LicenseItem{LicenseNo: "E0503", ExportCountry: "INDONESIA"})
	}

	rows, machines := mergeItemBranches(nil, items)
	if len(rows) != 1 {
		t.Fatalf("ได้ %d สาย ต้องการ 1", len(rows))
	}
	if n := machines[branchKeyOf("E0503", "INDONESIA")]; n != 25 {
		t.Fatalf("= %d เครื่อง ต้องการ 25", n)
	}
}
