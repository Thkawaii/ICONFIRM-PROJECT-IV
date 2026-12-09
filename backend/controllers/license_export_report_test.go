package controllers

import (
	"testing"
	"time"

	"iconfirm/models"
)

func repDay(y, m, d int) *time.Time {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return &t
}

// ---------------------------------------------------------------------------
// รายงานใบอนุญาตคงเหลือ
//
// ต้องเหลือบรรทัดละสายประเทศ และเป็นใบล่าสุดของสายนั้น
// ถ้าเอาทุกแถวในชีตมาใส่ ยอดคงเหลือจะถูกนับซ้ำทุกรอบที่เคยต่ออายุ
// ---------------------------------------------------------------------------

func TestExportReportKeepsOnlyLatestPerBranch(t *testing.T) {
	all := []models.LicenseRenewal{
		{ImportLicenseNo: "IMP-001", ExportLicenseNo: "ID-001", Country: "INDONESIA",
			Stock: 30, Remain: 30, HasRemain: true, IssueDate: repDay(2026, 1, 1)},
		{ImportLicenseNo: "IMP-001", ExportLicenseNo: "ID-009", Country: "INDONESIA",
			Stock: 30, Remain: 20, HasRemain: true, IssueDate: repDay(2026, 5, 1)},
		{ImportLicenseNo: "IMP-001", ExportLicenseNo: "MY-001", Country: "MALAYSIA",
			Stock: 20, Remain: 12, HasRemain: true, IssueDate: repDay(2026, 2, 1)},
	}

	rows := buildExportLicenseReport(all)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 2 (INDONESIA กับ MALAYSIA สายละบรรทัด)", len(rows))
	}

	byCountry := map[string]exportLicenseReportRow{}
	for _, r := range rows {
		byCountry[r.Country] = r
	}

	id := byCountry["INDONESIA"]
	if id.ExportLicenseNo != "ID-009" {
		t.Errorf("สาย INDONESIA ได้ใบ %s ต้องการ ID-009 (ใบล่าสุด)", id.ExportLicenseNo)
	}
	if id.Total != 30 || id.Used != 10 || id.Remain != 20 {
		t.Errorf("สาย INDONESIA จำนวน/ใช้ไป/คงเหลือ = %d/%d/%d ต้องการ 30/10/20", id.Total, id.Used, id.Remain)
	}

	my := byCountry["MALAYSIA"]
	if my.ExportLicenseNo != "MY-001" || my.Remain != 12 {
		t.Errorf("สาย MALAYSIA ได้ %s คงเหลือ %d ต้องการ MY-001 คงเหลือ 12", my.ExportLicenseNo, my.Remain)
	}
}

// ใบที่ไม่ได้กรอกคงเหลือ ต้องไม่ทำให้ "ใช้ไป" กลายเป็นค่าติดลบ
func TestExportReportUsedNeverNegative(t *testing.T) {
	all := []models.LicenseRenewal{
		{ImportLicenseNo: "IMP-002", ExportLicenseNo: "ID-002", Country: "INDONESIA",
			Stock: 10, HasRemain: false, IssueDate: repDay(2026, 1, 1)},
	}

	rows := buildExportLicenseReport(all)
	if len(rows) != 1 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 1", len(rows))
	}
	if rows[0].Used != 0 || rows[0].Remain != 0 {
		t.Errorf("ใช้ไป/คงเหลือ = %d/%d ต้องการ 0/0", rows[0].Used, rows[0].Remain)
	}
}

// ---------------------------------------------------------------------------
// รายงาน IT Controller
//
// 1 บรรทัด = 1 เครื่อง ไม่ใช่ 1 ใบอนุญาต
// เครื่องที่ใช้ไปแล้วต้องพ่วงเลข Invoice ของครั้งที่ตัดไป
// ---------------------------------------------------------------------------

func TestITControllerReportOneRowPerUnit(t *testing.T) {
	stock := []itStockRow{{
		ID: 7, ITControllerNo: "ITC-0001", ImportLicenseNo: "IMP-001",
		ExportLicenseNo: "ID-001", Country: "INDONESIA",
		Total: 10, Used: 3, Remain: 7, Status: itStockOK,
	}}
	hist := []models.ITControllerDeduction{
		{ID: 2, RenewalID: 7, InvoiceNo: "INV-002", InvoiceDate: repDay(2026, 11, 10), Qty: 1},
		{ID: 1, RenewalID: 7, InvoiceNo: "INV-001", InvoiceDate: repDay(2026, 11, 5), Qty: 2},
		{ID: 9, RenewalID: 99, InvoiceNo: "INV-อื่น", InvoiceDate: repDay(2026, 11, 1), Qty: 5},
	}

	rows := buildITControllerReport(stock, hist, nil)
	if len(rows) != 10 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 10 (ใช้ไป 3 + คงเหลือ 7)", len(rows))
	}

	used, unused := 0, 0
	for _, r := range rows {
		switch r.Status {
		case itUsedLabel:
			used++
			if r.InvoiceNo == "" {
				t.Error("บรรทัดที่ใช้แล้วต้องมีเลข Invoice")
			}
		case itUnusedLabel:
			unused++
			if r.InvoiceNo != "" {
				t.Error("บรรทัดที่ยังไม่ได้ใช้ต้องไม่มีเลข Invoice")
			}
		}
		if r.ITControllerNo != "ITC-0001" {
			t.Errorf("เลข IT Controller = %s ต้องการ ITC-0001", r.ITControllerNo)
		}
	}
	if used != 3 || unused != 7 {
		t.Errorf("ใช้แล้ว/ยังไม่ได้ใช้ = %d/%d ต้องการ 3/7", used, unused)
	}

	// ประวัติเรียงตามวันที่ Invoice จากเก่าไปใหม่
	if rows[0].InvoiceNo != "INV-001" || rows[1].InvoiceNo != "INV-001" || rows[2].InvoiceNo != "INV-002" {
		t.Errorf("ลำดับ Invoice = %s %s %s ต้องการ INV-001 INV-001 INV-002",
			rows[0].InvoiceNo, rows[1].InvoiceNo, rows[2].InvoiceNo)
	}
	if rows[0].InvoiceDate != "2026-11-05" {
		t.Errorf("วันที่ Invoice = %s ต้องการ 2026-11-05", rows[0].InvoiceDate)
	}
}

// ใบที่ยังไม่เคยตัดเลย ต้องขึ้นเป็น "ยังไม่ได้ใช้" ครบทุกเครื่อง
func TestITControllerReportUntouchedLicense(t *testing.T) {
	stock := []itStockRow{{
		ID: 1, ITControllerNo: "ITC-0005", ExportLicenseNo: "ID-005",
		Total: 4, Used: 0, Remain: 4, Status: itStockOK,
	}}

	rows := buildITControllerReport(stock, nil, nil)
	if len(rows) != 4 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 4", len(rows))
	}
	for _, r := range rows {
		if r.Status != itUnusedLabel {
			t.Errorf("สถานะ = %s ต้องการ %s", r.Status, itUnusedLabel)
		}
	}
}

// ของที่หมดแล้ว ต้องไม่มีบรรทัด "ยังไม่ได้ใช้" เหลืออยู่
func TestITControllerReportUsedUpLicense(t *testing.T) {
	stock := []itStockRow{{
		ID: 3, ITControllerNo: "ITC-0004", ExportLicenseNo: "ID-004",
		Total: 2, Used: 2, Remain: 0, Status: itStockOut,
	}}
	hist := []models.ITControllerDeduction{
		{ID: 1, RenewalID: 3, InvoiceNo: "INV-010", InvoiceDate: repDay(2026, 10, 1), Qty: 2},
	}

	rows := buildITControllerReport(stock, hist, nil)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 2", len(rows))
	}
	for _, r := range rows {
		if r.Status != itUsedLabel {
			t.Errorf("สถานะ = %s ต้องการ %s", r.Status, itUsedLabel)
		}
	}
}

// ---------------------------------------------------------------------------
// ใบนำเข้าใบเดียว ออกสองประเทศ
//
// เคสจริงที่พบ: ไฟล์ที่ส่งออกมามีแถวที่ช่อง IT Controller ว่าง
// เพราะแถว "ยังไม่ได้ใช้" ไปอ่านคอลัมน์รุ่นในชีตต่ออายุ ซึ่งแทบไม่มีใครกรอก
// ทั้งที่ทะเบียนเครื่องรู้อยู่แล้วว่าใบนี้มีเครื่องอะไรบ้าง และตัวไหนอยู่ประเทศไหน
// ---------------------------------------------------------------------------

func TestITControllerReportFillsMachineNoPerCountry(t *testing.T) {
	stock := []itStockRow{
		{ID: 1, ImportLicenseNo: "E0503", ExportLicenseNo: "ID-1", Country: "INDONESIA",
			Total: 2, Used: 0, Remain: 2, Status: itStockOK},
		{ID: 2, ImportLicenseNo: "E0503", ExportLicenseNo: "MY-1", Country: "MALAYSIA",
			Total: 2, Used: 0, Remain: 2, Status: itStockOK},
	}
	items := []models.LicenseItem{
		{LicenseNo: "E0503", MachineNo: "YN12", ExportCountry: "INDONESIA"},
		{LicenseNo: "E0503", MachineNo: "YN13", ExportCountry: "INDONESIA"},
		{LicenseNo: "E0503", MachineNo: "IO12", ExportCountry: "MALAYSIA"},
		{LicenseNo: "E0503", MachineNo: "IO56", ExportCountry: "MALAYSIA"},
	}

	rows := buildITControllerReport(stock, nil, items)
	if len(rows) != 4 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 4", len(rows))
	}

	got := map[string]string{}
	for _, r := range rows {
		if r.ITControllerNo == "" {
			t.Fatalf("ยังมีแถวที่ไม่มีหมายเลขเครื่อง: %+v", r)
		}
		got[r.ITControllerNo] = r.Country
	}
	for no, want := range map[string]string{
		"YN12": "INDONESIA", "YN13": "INDONESIA",
		"IO12": "MALAYSIA", "IO56": "MALAYSIA",
	} {
		if got[no] != want {
			t.Errorf("เครื่อง %s อยู่ประเทศ %q ต้องการ %q", no, got[no], want)
		}
	}
}

// เครื่องที่ตัดไปแล้วต้องขึ้นแถวเดียว คือแถวที่มี Invoice
// ไม่ใช่ขึ้นซ้ำอีกแถวในกองที่ยังไม่ได้ใช้
func TestITControllerReportDoesNotRepeatIssuedMachine(t *testing.T) {
	stock := []itStockRow{{
		ID: 1, ImportLicenseNo: "E0503", ExportLicenseNo: "MY-1", Country: "MALAYSIA",
		Total: 2, Used: 1, Remain: 1, Status: itStockOK,
	}}
	hist := []models.ITControllerDeduction{
		{ID: 1, RenewalID: 1, InvoiceNo: "INV-777", InvoiceDate: repDay(2026, 11, 26),
			Qty: 1, UnitsJSON: `["IO12"]`},
	}
	items := []models.LicenseItem{
		{LicenseNo: "E0503", MachineNo: "IO12", ExportCountry: "MALAYSIA"},
		{LicenseNo: "E0503", MachineNo: "IO56", ExportCountry: "MALAYSIA"},
	}

	rows := buildITControllerReport(stock, hist, items)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d บรรทัด ต้องการ 2", len(rows))
	}

	seen := map[string]int{}
	for _, r := range rows {
		seen[r.ITControllerNo]++
	}
	if seen["IO12"] != 1 || seen["IO56"] != 1 {
		t.Fatalf("เครื่องซ้ำหรือหาย: %v", seen)
	}
	for _, r := range rows {
		if r.ITControllerNo == "IO12" && r.InvoiceNo != "INV-777" {
			t.Errorf("IO12 ต้องพ่วง INV-777 แต่ได้ %q", r.InvoiceNo)
		}
		if r.ITControllerNo == "IO56" && r.Status != itUnusedLabel {
			t.Errorf("IO56 ยังไม่ถูกตัด ต้องเป็น %s", itUnusedLabel)
		}
	}
}

// ทะเบียนเก่าที่ไม่ได้กรอกประเทศรายเครื่อง — ใบที่มีสายเดียวต้องยังเติมเลขให้ได้
func TestITControllerReportFallsBackWhenCountryBlank(t *testing.T) {
	stock := []itStockRow{{
		ID: 1, ImportLicenseNo: "E0503", ExportLicenseNo: "ID-1", Country: "INDONESIA",
		Total: 2, Used: 0, Remain: 2, Status: itStockOK,
	}}
	items := []models.LicenseItem{
		{LicenseNo: "E0503", MachineNo: "YN12"},
		{LicenseNo: "E0503", MachineNo: "YN13"},
	}

	rows := buildITControllerReport(stock, nil, items)
	for _, r := range rows {
		if r.ITControllerNo == "" {
			t.Fatalf("ใบที่มีสายเดียวต้องเติมเลขเครื่องได้ แม้ทะเบียนไม่ได้กรอกประเทศ")
		}
	}
}

// ใบที่ต่ออายุแล้วต้องเหลือแถวเดียวต่อสาย ไม่ใช่นับเครื่องซ้ำสองรอบ
func TestCurrentRenewalsOnlyKeepsLatestPerBranch(t *testing.T) {
	list := []models.LicenseRenewal{
		{ID: 1, ImportLicenseNo: "E0503", Country: "MALAYSIA", ExportLicenseNo: "MY-OLD",
			IssueDate: repDay(2026, 5, 1), Stock: 2, Remain: 2, HasRemain: true},
		{ID: 2, ImportLicenseNo: "E0503", Country: "MALAYSIA", ExportLicenseNo: "MY-NEW",
			IssueDate: repDay(2026, 11, 26), Stock: 2, Remain: 0, HasRemain: true},
		{ID: 3, ImportLicenseNo: "E0503", Country: "INDONESIA", ExportLicenseNo: "ID-1",
			IssueDate: repDay(2026, 11, 1), Stock: 2, Remain: 2, HasRemain: true},
	}

	got := currentRenewalsOnly(list)
	if len(got) != 2 {
		t.Fatalf("ได้ %d สาย ต้องการ 2 (มาเลย์ใบล่าสุด + อินโดฯ)", len(got))
	}
	for _, r := range got {
		if r.ExportLicenseNo == "MY-OLD" {
			t.Fatalf("ยังมีใบก่อนต่ออายุหลงมาด้วย")
		}
	}
}

// สายที่ไม่ได้กรอกวันที่ออกใบเลย ต้องไม่หายไปจากไฟล์
func TestCurrentRenewalsOnlyKeepsBranchWithoutIssueDate(t *testing.T) {
	list := []models.LicenseRenewal{
		{ID: 1, ImportLicenseNo: "E0503", Country: "INDONESIA", ExportLicenseNo: "ID-1",
			Stock: 2, Remain: 2, HasRemain: true},
	}

	if got := currentRenewalsOnly(list); len(got) != 1 {
		t.Fatalf("ได้ %d สาย ต้องการ 1", len(got))
	}
}
