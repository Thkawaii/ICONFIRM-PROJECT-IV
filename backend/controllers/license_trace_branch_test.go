package controllers

import (
	"strings"
	"testing"
	"time"

	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// เครื่องหนึ่งเครื่องไปประเทศเดียว ใบนำออกที่แสดงจึงต้องเป็นของสายประเทศนั้น
//
// เคสจริงที่ทำให้ต้องมีเทสต์ชุดนี้:
// S/N 878270001302 ปลายทาง MALAYSIA แต่หน้าเว็บขึ้นใบนำออกของ INDONESIA
// เพราะสาย INDONESIA ต่ออายุทีหลัง แล้วโค้ดเดิมหยิบ "แถวที่ออกใบล่าสุด"
// จากทุกแถวของใบนำเข้ารวมกัน โดยไม่ได้ดูว่าแถวนั้นเป็นของประเทศไหน
// ---------------------------------------------------------------------------

func branchDay(y, m, d int) *time.Time {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return &t
}

// branchFixture: ใบ E05036903112 แบ่งโควต้า INDONESIA 50 + MALAYSIA 10
// ออกใบวันเดียวกัน แล้ว INDONESIA ต่ออายุไปอีกสองรอบ ส่วน MALAYSIA ยังไม่เคยต่อ
//
// ช่อง COUNTRY ของแถว MALAYSIA มีเว้นวรรคท้ายติดมา เหมือนในไฟล์จริง
func branchFixture() []models.LicenseRenewal {
	return []models.LicenseRenewal{
		{ImportLicenseNo: "E05036903112", ExportLicenseNo: "E05046900717", Country: "INDONESIA", IssueDate: branchDay(2026, 8, 5), ExpireDate: branchDay(2026, 9, 4)},
		{ImportLicenseNo: "E05036903112", ExportLicenseNo: "E05046900718", Country: "MALAYSIA ", IssueDate: branchDay(2026, 8, 5), ExpireDate: branchDay(2026, 9, 4)},
		{ImportLicenseNo: "E05036903112", ExportLicenseNo: "E05046900901", Country: "INDONESIA", IssueDate: branchDay(2026, 9, 2), ExpireDate: branchDay(2026, 10, 2)},
		{ImportLicenseNo: "E05036903112", ExportLicenseNo: "E05046901095", Country: "INDONESIA", IssueDate: branchDay(2026, 10, 28), ExpireDate: branchDay(2026, 11, 26)},
	}
}

// เครื่องปลายทาง MALAYSIA ต้องได้ใบของ MALAYSIA ไม่ใช่ใบล่าสุดของ INDONESIA
func TestSerialBranchPicksMachineCountry(t *testing.T) {
	rows := branchFixture()
	item := &models.LicenseItem{
		MachineNo:       "878270001302",
		LicenseNo:       "E05036903112",
		ExportCountry:   "Malaysia",
		ExportLicenseNo: "E05046900718",
	}

	picked, branch, matched := serialBranchRows(rows, item.ExportCountry, item.ExportLicenseNo)
	if !matched {
		t.Fatal("จับสายไม่ได้ ทั้งที่ปลายทางของเครื่องตรงกับสาย MALAYSIA")
	}
	if branch != "MALAYSIA" {
		t.Errorf("สายที่เลือก = %q, ต้องการ MALAYSIA", branch)
	}

	last := latestRenewalOf(picked)
	if last == nil {
		t.Fatal("ไม่พบใบล่าสุดในสาย MALAYSIA")
	}
	if last.ExportLicenseNo != "E05046900718" {
		t.Errorf("ใบนำออก = %s, ต้องการ E05046900718 (ของสาย MALAYSIA)", last.ExportLicenseNo)
	}
	if !last.ExpireDate.Equal(*branchDay(2026, 9, 4)) {
		t.Errorf("วันหมดอายุ = %v, ต้องการ 2026-09-04 ของสาย MALAYSIA", last.ExpireDate)
	}
	// สาย MALAYSIA ยังไม่เคยต่อ — ของเดิมนับรวมทุกสายได้ 3 ครั้ง
	if got := len(picked) - 1; got != 0 {
		t.Errorf("ต่ออายุมาแล้ว = %d ครั้ง, ต้องการ 0", got)
	}
	// ข้อมูลถูกต้องทุกอย่าง จึงต้องไม่มีคำเตือน — ของเดิมเตือนเพราะเทียบข้ามสาย
	if msg := serialExportConflict(item, rows, picked, last); msg != "" {
		t.Errorf("ไม่ควรมีคำเตือน แต่ได้: %s", msg)
	}
}

// อีกสายของใบเดียวกันต้องได้ใบของตัวเอง และนับรอบของตัวเอง
func TestSerialBranchOtherCountry(t *testing.T) {
	rows := branchFixture()
	item := &models.LicenseItem{
		MachineNo:       "878270000101",
		LicenseNo:       "E05036903112",
		ExportCountry:   "Indonesia",
		ExportLicenseNo: "E05046900717",
	}

	picked, branch, matched := serialBranchRows(rows, item.ExportCountry, item.ExportLicenseNo)
	if !matched || branch != "INDONESIA" {
		t.Fatalf("สายที่เลือก = %q matched = %v, ต้องการ INDONESIA", branch, matched)
	}
	last := latestRenewalOf(picked)
	if last.ExportLicenseNo != "E05046901095" {
		t.Errorf("ใบนำออก = %s, ต้องการ E05046901095", last.ExportLicenseNo)
	}
	if got := len(picked) - 1; got != 2 {
		t.Errorf("ต่ออายุมาแล้ว = %d ครั้ง, ต้องการ 2", got)
	}
	// บัญชีค้างอยู่ที่รอบแรกของสายเดียวกัน = ยังไม่ได้อัปบัญชีหลังต่ออายุ
	if msg := serialExportConflict(item, rows, picked, last); msg == "" {
		t.Error("ควรเตือนว่าบัญชีค้างอยู่ที่รอบเก่าของสายเดียวกัน")
	}
}

// แถวต้นทางร่วม (ยังไม่แตกสาย) ต้องเข้าได้ทุกสาย ไม่ใช่หายไปจากสายใดสายหนึ่ง
func TestSerialBranchSharedOriginRow(t *testing.T) {
	rows := []models.LicenseRenewal{
		{ExportLicenseNo: "E0500", Country: "INDONESIA , MALAYSIA", IssueDate: branchDay(2026, 1, 10)},
		{ExportLicenseNo: "E0510", Country: "INDONESIA", IssueDate: branchDay(2026, 2, 10)},
		{ExportLicenseNo: "E0511", Country: "MALAYSIA", IssueDate: branchDay(2026, 2, 10)},
		{ExportLicenseNo: "E0520", Country: "INDONESIA", IssueDate: branchDay(2026, 3, 10)},
	}

	picked, branch, matched := serialBranchRows(rows, "MALAYSIA", "")
	if !matched || branch != "MALAYSIA" {
		t.Fatalf("สายที่เลือก = %q matched = %v", branch, matched)
	}
	if len(picked) != 2 {
		t.Fatalf("สาย MALAYSIA ควรมี 2 แถว (ต้นทางร่วม + ของตัวเอง) ได้ %d", len(picked))
	}
	if last := latestRenewalOf(picked); last.ExportLicenseNo != "E0511" {
		t.Errorf("ใบนำออก = %s, ต้องการ E0511", last.ExportLicenseNo)
	}
}

// ใบที่ไม่ได้แตกสาย ต้องทำงานเหมือนเดิมทุกอย่าง
func TestSerialBranchSingleCountryUnchanged(t *testing.T) {
	rows := []models.LicenseRenewal{
		{ExportLicenseNo: "E0600", Country: "SINGAPORE", IssueDate: branchDay(2026, 1, 10)},
		{ExportLicenseNo: "E0601", Country: "SINGAPORE", IssueDate: branchDay(2026, 2, 10)},
	}

	picked, branch, matched := serialBranchRows(rows, "Singapore", "")
	if !matched {
		t.Fatal("ใบสายเดียวต้องถือว่าจับสายได้เสมอ")
	}
	if branch != "" {
		t.Errorf("สายที่เลือก = %q, ใบที่ไม่ได้แตกสายไม่ควรติดชื่อสาย", branch)
	}
	if len(picked) != len(rows) {
		t.Errorf("ได้ %d แถว ต้องการ %d", len(picked), len(rows))
	}
}

// ทะเบียนไม่ได้กรอกประเทศ → ใช้เลขใบนำออกที่บัญชีกรอกไว้จับสายแทน
func TestSerialBranchFallbackByExportNo(t *testing.T) {
	rows := branchFixture()

	picked, branch, matched := serialBranchRows(rows, "", "E05046900718")
	if !matched || branch != "MALAYSIA" {
		t.Fatalf("สายที่เลือก = %q matched = %v, ต้องการ MALAYSIA จากเลขใบในบัญชี", branch, matched)
	}
	if len(picked) != 1 {
		t.Errorf("ได้ %d แถว ต้องการ 1", len(picked))
	}
}

// จับสายไม่ได้ ต้องคืนทุกแถวตามเดิม และรายงานว่าจับไม่ได้
// เดาสายให้เงียบ ๆ อันตรายกว่า เพราะคนจะเชื่อเลขที่เห็นบนจอ
func TestSerialBranchUnmatchedIsReported(t *testing.T) {
	rows := branchFixture()

	picked, branch, matched := serialBranchRows(rows, "Vietnam", "")
	if matched {
		t.Fatal("ประเทศที่ไม่มีในชีต ต้องรายงานว่าจับสายไม่ได้")
	}
	if branch != "" {
		t.Errorf("สายที่เลือก = %q, ต้องว่างเมื่อจับไม่ได้", branch)
	}
	if len(picked) != len(rows) {
		t.Errorf("ได้ %d แถว ต้องคืนทุกแถวตามเดิม (%d)", len(picked), len(rows))
	}
	if got := branchCountryList(rows); len(got) != 2 {
		t.Errorf("รายชื่อสาย = %v, ต้องการ 2 สาย", got)
	}
}

// เลขในบัญชีเป็นใบของอีกประเทศ = ปัญหาคนละแบบกับบัญชีค้างรอบเก่า
// ต้องเตือนคนละข้อความ เพราะคนที่ต้องไปแก้คนละคนและแก้คนละอย่าง
func TestSerialExportConflictCrossBranch(t *testing.T) {
	rows := branchFixture()
	item := &models.LicenseItem{
		LicenseNo:       "E05036903112",
		ExportCountry:   "Malaysia",
		ExportLicenseNo: "E05046901095", // เลขของสาย INDONESIA
	}

	picked, _, _ := serialBranchRows(rows, item.ExportCountry, item.ExportLicenseNo)
	last := latestRenewalOf(picked)
	msg := serialExportConflict(item, rows, picked, last)
	if msg == "" {
		t.Fatal("ควรเตือนว่าเลขในบัญชีเป็นใบของสายอื่น")
	}
	for _, want := range []string{"INDONESIA", "Malaysia", "E05046900718"} {
		if !strings.Contains(msg, want) {
			t.Errorf("คำเตือนควรมี %q ด้วย ได้: %s", want, msg)
		}
	}
}

// เลขในบัญชีตรงกับใบล่าสุดของสาย = ไม่มีอะไรผิด ต้องไม่เตือน
func TestSerialExportConflictSilentWhenAligned(t *testing.T) {
	rows := branchFixture()
	item := &models.LicenseItem{
		LicenseNo:       "E05036903112",
		ExportCountry:   "Indonesia",
		ExportLicenseNo: "E05046901095",
	}

	picked, _, _ := serialBranchRows(rows, item.ExportCountry, item.ExportLicenseNo)
	last := latestRenewalOf(picked)
	if msg := serialExportConflict(item, rows, picked, last); msg != "" {
		t.Errorf("ไม่ควรเตือน แต่ได้: %s", msg)
	}
}

// ---------------------------------------------------------------------------
// ledgerBranchIndexes ถูกแยกเป็นสองชั้นเพื่อให้คืนชื่อประเทศมาด้วย
// หน้า Overview และชีตต่ออายุเรียกใช้อยู่ ผลลัพธ์จึงต้องไม่เปลี่ยนแม้แต่นิดเดียว
// ---------------------------------------------------------------------------

// ชื่อสายที่ติดมากับ ledgerBranchList ต้องตรงกับตำแหน่งแถวที่ ledgerBranchIndexes คืน
func TestLedgerBranchListMatchesIndexes(t *testing.T) {
	rows := branchFixture()

	branches := ledgerBranchList(rows)
	idxOnly := ledgerBranchIndexes(rows)
	if len(branches) != len(idxOnly) {
		t.Fatalf("จำนวนสายไม่ตรงกัน %d vs %d", len(branches), len(idxOnly))
	}
	for i := range branches {
		if len(branches[i].Index) != len(idxOnly[i]) {
			t.Fatalf("สายที่ %d จำนวนแถวไม่ตรงกัน", i)
		}
		for j := range branches[i].Index {
			if branches[i].Index[j] != idxOnly[i][j] {
				t.Errorf("สายที่ %d แถวที่ %d ไม่ตรงกัน", i, j)
			}
		}
	}
}

// ใบที่ไม่แตกสาย ยังต้องคืนสายเดียวที่มีทุกแถว และไม่ติดชื่อประเทศ
func TestLedgerBranchListSingleChain(t *testing.T) {
	rows := []models.LicenseRenewal{
		{ExportLicenseNo: "E0600", Country: "SINGAPORE"},
		{ExportLicenseNo: "E0601", Country: "SINGAPORE"},
		{ExportLicenseNo: "E0602", Country: ""},
	}

	branches := ledgerBranchList(rows)
	if len(branches) != 1 {
		t.Fatalf("ได้ %d สาย ต้องการ 1", len(branches))
	}
	if len(branches[0].Countries) != 0 {
		t.Errorf("สายเดียวไม่ควรติดชื่อประเทศ ได้ %v", branches[0].Countries)
	}
	if len(branches[0].Index) != len(rows) {
		t.Errorf("ได้ %d แถว ต้องการ %d", len(branches[0].Index), len(rows))
	}
}

// ---------------------------------------------------------------------------
// นับเครื่องของใบนำออกใบเดียว ไม่ใช่ของทั้งใบนำเข้า
//
// ใบนำเข้าใบเดียวแบ่งออกสองประเทศ ถามถึงใบของประเทศไหนต้องได้เครื่องของประเทศนั้น
// ของเดิมตอบจำนวนรวมทุกสาย ใบอินโดฯ 2 เครื่องจึงขึ้นว่า 4 เครื่อง
// ซึ่งเป็นยอดของทั้งใบนำเข้า ไม่ใช่สิทธิ์ของใบนำออกใบนั้น
// ---------------------------------------------------------------------------

func TestLicenseItemsOfBranchSplitsByExportNo(t *testing.T) {
	items := []models.LicenseItem{
		{MachineNo: "001", ExportLicenseNo: "WQWEQW", ExportCountry: "INDONESIA"},
		{MachineNo: "002", ExportLicenseNo: "WQWEQW", ExportCountry: "INDONESIA"},
		{MachineNo: "003", ExportLicenseNo: "22233232", ExportCountry: "MALAYSIA"},
		{MachineNo: "004", ExportLicenseNo: "22233232", ExportCountry: "MALAYSIA"},
	}

	got := licenseItemsOfBranch(items, "WQWEQW", "INDONESIA")
	if len(got) != 2 {
		t.Fatalf("อินโดนีเซีย = %d เครื่อง ต้องการ 2", len(got))
	}
	if got[0].MachineNo != "001" || got[1].MachineNo != "002" {
		t.Fatalf("ได้เครื่องผิดสาย: %s, %s", got[0].MachineNo, got[1].MachineNo)
	}
}

// บัญชีเก่าที่ยังไม่ได้เติมเลขใบนำออกลงรายเครื่อง ต้องถอยไปแยกด้วยประเทศ
func TestLicenseItemsOfBranchFallsBackToCountry(t *testing.T) {
	items := []models.LicenseItem{
		{MachineNo: "001", ExportCountry: "INDONESIA"},
		{MachineNo: "002", ExportCountry: "MALAYSIA"},
		{MachineNo: "003", ExportCountry: "MALAYSIA"},
	}

	got := licenseItemsOfBranch(items, "22233232", "MALAYSIA")
	if len(got) != 2 {
		t.Fatalf("มาเลเซีย = %d เครื่อง ต้องการ 2", len(got))
	}
}

// แยกไม่ออกเลยต้องคืนทั้งหมด ไม่ใช่ 0
//
// ตอบ 0 จะอ่านเหมือนใบนี้ไม่มีของให้ส่งออกแล้ว ทั้งที่แค่ข้อมูลไม่พอให้แยกสาย
// กรณีนี้คนเรียกจะไปใช้ยอดในชีตต่ออายุของสายนั้นแทน
func TestLicenseItemsOfBranchKeepsAllWhenUnknown(t *testing.T) {
	items := []models.LicenseItem{
		{MachineNo: "001"},
		{MachineNo: "002"},
	}

	if got := licenseItemsOfBranch(items, "WQWEQW", "INDONESIA"); len(got) != 2 {
		t.Fatalf("= %d เครื่อง ต้องการ 2 (คืนทั้งหมดเมื่อแยกสายไม่ได้)", len(got))
	}
}
