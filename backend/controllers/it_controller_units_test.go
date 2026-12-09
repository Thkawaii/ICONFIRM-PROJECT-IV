package controllers

import (
	"testing"
	"time"

	"iconfirm/models"
)

func day(y, m, d int) *time.Time {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return &t
}

func item(no, country string) models.LicenseItem {
	return models.LicenseItem{LicenseNo: "IMP-001", MachineNo: no, ExportCountry: country}
}

// ใบนำเข้าที่แบ่งโควต้าสองประเทศ เครื่องแต่ละตัวต้องไปตัดจากสายประเทศของตัวเอง
// ถ้าจับผิดสาย ยอดคงเหลือของอีกประเทศจะลดทั้งที่ของไม่ได้ออกไป
func TestUnitsFollowOwnCountryBranch(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 11, ImportLicenseNo: "IMP-001", Country: "INDONESIA", ExportLicenseNo: "ID-001",
			Stock: 6, Remain: 6, HasRemain: true, IssueDate: day(2026, 1, 1)},
		{ID: 22, ImportLicenseNo: "IMP-001", Country: "MALAYSIA", ExportLicenseNo: "MY-001",
			Stock: 4, Remain: 4, HasRemain: true, IssueDate: day(2026, 2, 1)},
	}
	items := []models.LicenseItem{
		item("ITC-0001", "INDONESIA"),
		item("ITC-0002", "MALAYSIA"),
	}

	got := buildITUnits(items, branches, map[string]models.ITControllerDeduction{})
	if len(got) != 2 {
		t.Fatalf("ได้ %d เครื่อง ต้องการ 2", len(got))
	}
	byNo := map[string]itUnit{}
	for _, u := range got {
		byNo[u.MachineNo] = u
	}
	if byNo["ITC-0001"].RenewalID != 11 || byNo["ITC-0001"].ExportLicenseNo != "ID-001" {
		t.Errorf("ITC-0001 ไปสาย %d/%s ต้องการ 11/ID-001",
			byNo["ITC-0001"].RenewalID, byNo["ITC-0001"].ExportLicenseNo)
	}
	if byNo["ITC-0002"].RenewalID != 22 || byNo["ITC-0002"].ExportLicenseNo != "MY-001" {
		t.Errorf("ITC-0002 ไปสาย %d/%s ต้องการ 22/MY-001",
			byNo["ITC-0002"].RenewalID, byNo["ITC-0002"].ExportLicenseNo)
	}
}

// ใบที่ต่ออายุแล้ว ต้องตัดจากใบนำออกฉบับล่าสุด ไม่ใช่ฉบับแรก
func TestUnitsUseLatestRenewal(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 1, ImportLicenseNo: "IMP-001", Country: "INDONESIA", ExportLicenseNo: "ID-OLD",
			Stock: 6, Remain: 0, HasRemain: true, IssueDate: day(2026, 1, 1)},
		{ID: 2, ImportLicenseNo: "IMP-001", Country: "INDONESIA", ExportLicenseNo: "ID-NEW",
			Stock: 6, Remain: 6, HasRemain: true, IssueDate: day(2026, 6, 1)},
	}

	got := buildITUnits([]models.LicenseItem{item("ITC-0001", "INDONESIA")}, branches, nil)
	if len(got) != 1 || got[0].ExportLicenseNo != "ID-NEW" {
		t.Fatalf("ได้ใบ %q ต้องการ ID-NEW", got[0].ExportLicenseNo)
	}
}

// ใบที่มีสายเดียว เครื่องที่ไม่ได้กรอกประเทศก็ต้องเลือกได้
// ไฟล์จริงหลายไฟล์เว้นคอลัมน์ประเทศไว้ ถ้าบังคับว่าต้องมีจะเลือกอะไรไม่ได้เลย
func TestUnitsFallBackToOnlyBranch(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 7, ImportLicenseNo: "IMP-002", Country: "VIETNAM", ExportLicenseNo: "VN-001",
			Stock: 5, Remain: 5, HasRemain: true, IssueDate: day(2026, 3, 1)},
	}

	got := buildITUnits([]models.LicenseItem{item("ITC-0009", "")}, branches, nil)
	if len(got) != 1 {
		t.Fatalf("ได้ %d เครื่อง ต้องการ 1", len(got))
	}
	if got[0].RenewalID != 7 {
		t.Errorf("สาย %d ต้องการ 7", got[0].RenewalID)
	}
	if got[0].Country != "VIETNAM" {
		t.Errorf("ประเทศ %q ต้องการ VIETNAM (เติมจากสายเดียวที่มี)", got[0].Country)
	}
	if got[0].Reason != "" {
		t.Errorf("ไม่ควรมีเหตุผลห้ามเลือก แต่ได้ %q", got[0].Reason)
	}
}

// ใบหลายสาย แต่เครื่องไม่ได้กรอกประเทศ เดาแทนไม่ได้ ต้องบอกว่าเลือกไม่ได้
func TestUnitsBlockedWhenCountryUnknown(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 11, ImportLicenseNo: "IMP-001", Country: "INDONESIA", ExportLicenseNo: "ID-001",
			Stock: 6, Remain: 6, HasRemain: true, IssueDate: day(2026, 1, 1)},
		{ID: 22, ImportLicenseNo: "IMP-001", Country: "MALAYSIA", ExportLicenseNo: "MY-001",
			Stock: 4, Remain: 4, HasRemain: true, IssueDate: day(2026, 2, 1)},
	}

	got := buildITUnits([]models.LicenseItem{item("ITC-0003", "")}, branches, nil)
	if got[0].RenewalID != 0 {
		t.Errorf("ไม่ควรจับสายให้ แต่ได้สาย %d", got[0].RenewalID)
	}
	if got[0].Reason == "" {
		t.Error("ต้องบอกเหตุผลว่าทำไมเลือกไม่ได้")
	}
}

// เครื่องที่ตัดไปแล้วต้องขึ้นว่าใช้แล้ว พร้อมบอก Invoice ที่ตัดไป
func TestUnitsMarkUsed(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 7, ImportLicenseNo: "IMP-002", Country: "VIETNAM", ExportLicenseNo: "VN-001",
			Stock: 5, Remain: 4, HasRemain: true, IssueDate: day(2026, 3, 1)},
	}
	used := map[string]models.ITControllerDeduction{
		NormalizeCodeValue("ITC-0009"): {InvoiceNo: "INV-77", InvoiceDate: day(2026, 11, 5)},
	}

	got := buildITUnits([]models.LicenseItem{item("ITC-0009", ""), item("ITC-0010", "")}, branches, used)
	byNo := map[string]itUnit{}
	for _, u := range got {
		byNo[u.MachineNo] = u
	}
	if !byNo["ITC-0009"].Used || byNo["ITC-0009"].InvoiceNo != "INV-77" {
		t.Errorf("ITC-0009 ควรใช้แล้วกับ INV-77 แต่ได้ used=%v inv=%q",
			byNo["ITC-0009"].Used, byNo["ITC-0009"].InvoiceNo)
	}
	if byNo["ITC-0009"].InvoiceDate != "2026-11-05" {
		t.Errorf("วันที่ %q ต้องการ 2026-11-05", byNo["ITC-0009"].InvoiceDate)
	}
	if byNo["ITC-0010"].Used {
		t.Error("ITC-0010 ยังไม่ได้ใช้")
	}
}

// เลขเครื่องในประวัติเขียนคนละแบบกับในทะเบียน ต้องยังรู้ว่าเป็นเครื่องเดียวกัน
func TestUnitsMatchIgnoresSeparators(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 7, ImportLicenseNo: "IMP-002", Country: "VIETNAM", ExportLicenseNo: "VN-001",
			Stock: 5, Remain: 4, HasRemain: true, IssueDate: day(2026, 3, 1)},
	}
	used := map[string]models.ITControllerDeduction{
		NormalizeCodeValue("itc 0009"): {InvoiceNo: "INV-77"},
	}

	got := buildITUnits([]models.LicenseItem{item("ITC-0009", "")}, branches, used)
	if !got[0].Used {
		t.Error("เลขเขียนคนละแบบ แต่เป็นเครื่องเดียวกัน ต้องขึ้นว่าใช้แล้ว")
	}
}

// เครื่องที่ไม่มีหมายเลขต้องไม่โผล่ในรายการให้เลือก
func TestUnitsSkipBlankMachineNo(t *testing.T) {
	branches := []models.LicenseRenewal{
		{ID: 7, ImportLicenseNo: "IMP-002", Country: "VIETNAM", ExportLicenseNo: "VN-001",
			Stock: 5, Remain: 5, HasRemain: true, IssueDate: day(2026, 3, 1)},
	}

	got := buildITUnits([]models.LicenseItem{item("", ""), item("  ", ""), item("ITC-1", "")}, branches, nil)
	if len(got) != 1 || got[0].MachineNo != "ITC-1" {
		t.Fatalf("ได้ %d เครื่อง ต้องการเฉพาะ ITC-1", len(got))
	}
}

func TestUnitsJSONRoundTrip(t *testing.T) {
	in := []string{"ITC-0001", "ITC-0002"}
	got := decodeUnits(encodeUnits(in))
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Errorf("ได้ %v ต้องการ %v", got, in)
	}
	// แถวเก่าที่ยังไม่มีคอลัมน์นี้ ต้องไม่พัง
	if decodeUnits("") != nil || decodeUnits("ไม่ใช่ json") != nil {
		t.Error("ค่าว่างหรือค่าเสียต้องคืน nil ไม่ใช่พัง")
	}
}
