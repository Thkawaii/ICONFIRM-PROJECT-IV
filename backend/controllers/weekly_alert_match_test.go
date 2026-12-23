package controllers

import (
	"testing"
	"time"

	"iconfirm/mailer"
	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// อีเมลแจ้งเตือนต้องบอกเลขเดียวกับหน้าเว็บเสมอ
//
// เทสต์ชุดนี้ล็อกสี่จุดที่เคยทำให้สองฝั่งไม่ตรงกัน:
//
//  1. ใบนำเข้าที่เครื่องถูกติ๊กเสร็จสิ้นครบแล้ว แต่หน้าเว็บยังขึ้นว่าหมดอายุ
//     (ชีตต่ออายุยังไม่ได้กรอก REMAIN) — เคยหายไปจากจดหมาย เพราะจดหมายอ่านเฉพาะ
//     เครื่องที่ยังไม่ติ๊กเสร็จสิ้น
//  2. ช่วง "ใกล้หมดอายุ" — จดหมายเคยใช้ 15 วันจาก .env ส่วนหน้าเว็บใช้
//     นำเข้า 30 วัน · นำออก 14 วัน
//  3. ใบนำออกที่ REMAIN = 0 และเลยวันหมดอายุ — การ์ดบนหน้าเว็บนับว่า "หมดอายุแล้ว"
//     แต่จดหมายเคยถือว่าเสร็จสิ้นแล้วจึงเงียบ (ต่างกันถึง 33 ใบ เทียบกับ 1 ใบ)
//  4. ใบที่คนกดอนุมัติปิดเอง และใบเก่าที่ถูกต่ออายุไปแล้ว ต้องไม่โผล่ในจดหมาย
//     เหมือนที่ไม่โผล่บนตาราง
// ---------------------------------------------------------------------------

func weeklyAlertTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := newTestDB(t)
	if err := db.AutoMigrate(
		&models.LicenseRenewal{},
		&models.LicenseRenewalHistory{},
		&models.LicenseManualClose{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func seedWeeklyAlertFixture(t *testing.T, db *gorm.DB) {
	t.Helper()

	now := time.Now()
	day := func(n int) *time.Time {
		d := now.AddDate(0, 0, n)
		return &d
	}

	// --- ชีตต่ออายุ: 1 แถว = ใบนำออก 1 ใบ ---
	ledger := []models.LicenseRenewal{
		// หมดอายุแล้วและยังไม่เคยตัดของออกเลย → หน้าเว็บ: หมดอายุแล้ว
		{ImportLicenseNo: "IMP-A", Country: "INDONESIA", ExportLicenseNo: "EXP-A1",
			IssueDate: day(-70), ExpireDate: day(-40), Stock: 10, Remain: 10, HasRemain: true, SortOrder: 1},

		// สายเดียวกันสองแถว — B1 ถูกต่ออายุเป็น B2 แล้ว ใบที่ใช้อยู่คือ B2
		{ImportLicenseNo: "IMP-B", Country: "MALAYSIA", ExportLicenseNo: "EXP-B1",
			IssueDate: day(-80), ExpireDate: day(-50), Stock: 8, Remain: 8, HasRemain: true, SortOrder: 2},
		{ImportLicenseNo: "IMP-B", Country: "MALAYSIA", ExportLicenseNo: "EXP-B2",
			IssueDate: day(-20), ExpireDate: day(10), Stock: 8, Remain: 6, HasRemain: true, SortOrder: 3},

		// REMAIN = 0 และเลยวันหมดอายุ → การ์ดบนหน้าเว็บยังนับว่า "หมดอายุแล้ว"
		{ImportLicenseNo: "IMP-C", Country: "INDONESIA", ExportLicenseNo: "EXP-C1",
			IssueDate: day(-45), ExpireDate: day(-15), Stock: 5, Remain: 0, HasRemain: true, SortOrder: 4},

		// หมดอายุแล้วแต่มีคนกดอนุมัติปิดใบ → หน้าเว็บขึ้น "นำออกแล้ว"
		{ImportLicenseNo: "IMP-D", Country: "MALAYSIA", ExportLicenseNo: "EXP-D1",
			IssueDate: day(-40), ExpireDate: day(-10), Stock: 6, Remain: 3, HasRemain: true, SortOrder: 5},

		// เหลือ 15 วัน → นอกช่วง "ใกล้หมดอายุ" ของใบนำออก (14 วัน) หน้าเว็บขึ้นว่าปกติ
		{ImportLicenseNo: "IMP-E", Country: "INDONESIA", ExportLicenseNo: "EXP-E1",
			IssueDate: day(-25), ExpireDate: day(15), Stock: 4, Remain: 4, HasRemain: true, SortOrder: 6},

		// ใบนำเข้าที่มีทะเบียนแต่ยังไม่ได้กรอก REMAIN (ยังไม่ออกใบนำออก)
		{ImportLicenseNo: "IMP-G", Country: "INDONESIA",
			IssueDate: day(-200), Stock: 0, Remain: 0, HasRemain: false, SortOrder: 7},
	}
	if err := db.Create(&ledger).Error; err != nil {
		t.Fatalf("seed ledger: %v", err)
	}

	if err := db.Create(&models.LicenseManualClose{
		LicenseType: models.LicenseTypeExport,
		LicenseNo:   "EXP-D1",
		ClosedBy:    "ผู้ทดสอบ",
		ClosedAt:    now,
	}).Error; err != nil {
		t.Fatalf("seed manual close: %v", err)
	}

	// --- ทะเบียนเครื่อง ---
	item := func(no, machine string, expire *time.Time, done bool) models.LicenseItem {
		it := models.LicenseItem{
			LicenseNo:  no,
			MachineNo:  machine,
			InvoiceNo:  "INV-" + no,
			IssueDate:  day(-200),
			ExpireDate: expire,
			Completed:  done,
		}
		if done {
			it.CompletedBy = "ผู้ทดสอบ"
			it.CompletedAt = &now
		}
		return it
	}

	items := []models.LicenseItem{
		// เครื่องถูกติ๊กเสร็จสิ้นครบทุกเครื่อง แต่ทะเบียนยังไม่ได้กรอก REMAIN
		// หน้าเว็บจึงยังขึ้นว่า "หมดอายุแล้ว" (ดู buildLicenseOverview)
		item("IMP-G", "SN-G-1", day(-18), true),
		item("IMP-G", "SN-G-2", day(-18), true),

		// เหลือ 20 วัน → อยู่ในช่วงใกล้หมดอายุของใบนำเข้า (30 วัน)
		item("IMP-H", "SN-H-1", day(20), false),
		item("IMP-H", "SN-H-2", day(20), false),

		// ปิดงานครบและไม่มีทะเบียนมาค้าน → หน้าเว็บขึ้น "เสร็จสิ้น"
		item("IMP-K", "SN-K-1", day(-30), true),
	}
	if err := db.Create(&items).Error; err != nil {
		t.Fatalf("seed items: %v", err)
	}
}

func licenseNoSet(t *testing.T, report mailer.WeeklyReport) (map[string]bool, map[string]bool) {
	t.Helper()
	imports := map[string]bool{}
	for _, r := range report.Import {
		imports[r.LicenseNo] = true
	}
	exports := map[string]bool{}
	for _, r := range report.Export {
		exports[r.ExportLicenseNo] = true
	}
	return imports, exports
}

// TestWeeklyReportImportMatchesOverviewPage: ตารางใบนำเข้าในจดหมาย ต้องเป็นชุดเดียวกับ
// แถวบนแท็บ "ใบอนุญาตนำเข้า" ที่ขึ้นว่าใกล้หมดอายุหรือหมดอายุแล้ว ไม่ขาดไม่เกิน
func TestWeeklyReportImportMatchesOverviewPage(t *testing.T) {
	db := weeklyAlertTestDB(t)
	seedWeeklyAlertFixture(t, db)

	report := BuildWeeklyReport(mailer.WeeklyConfig{Location: time.Local}, time.Now())
	gotImport, _ := licenseNoSet(t, report)

	// ความจริงฝั่งหน้าเว็บ — การ์ดสรุปบนหน้านั้นนับจากแถวพวกนี้ตรง ๆ
	wantImport := map[string]bool{}
	wantTracked, wantExpired, wantExpiring := 0, 0, 0
	for _, r := range buildLicenseOverview() {
		if r.LicenseType != models.LicenseTypeImport {
			continue
		}
		wantTracked++
		switch r.Status {
		case models.LicenseStatusExpired:
			wantImport[r.CurrentLicenseNo] = true
			wantExpired++
		case models.LicenseStatusExpiring:
			wantImport[r.CurrentLicenseNo] = true
			wantExpiring++
		}
	}

	if len(wantImport) == 0 {
		t.Fatal("ข้อมูลตั้งต้นไม่มีใบนำเข้าที่ต้องแจ้งเลย — เทสต์นี้จะไม่ได้ตรวจอะไร")
	}

	for no := range wantImport {
		if !gotImport[no] {
			t.Errorf("หน้าเว็บขึ้นว่าต้องดำเนินการ แต่จดหมายไม่แจ้งใบ %s", no)
		}
	}
	for no := range gotImport {
		if !wantImport[no] {
			t.Errorf("จดหมายแจ้งใบ %s ทั้งที่หน้าเว็บไม่ได้นับไว้", no)
		}
	}

	if report.ImportCounts.Expired != wantExpired || report.ImportCounts.Expiring != wantExpiring {
		t.Errorf("ยอดใบนำเข้าไม่ตรงการ์ดบนหน้าเว็บ: หมดอายุ %d/%d · ใกล้หมดอายุ %d/%d",
			report.ImportCounts.Expired, wantExpired, report.ImportCounts.Expiring, wantExpiring)
	}
	if report.ImportTracked != wantTracked {
		t.Errorf("จำนวนใบนำเข้าที่ตรวจ = %d, การ์ดบนหน้าเว็บ = %d", report.ImportTracked, wantTracked)
	}

	// ใบที่เครื่องปิดครบแล้วแต่หน้าเว็บยังขึ้นว่าหมดอายุ ต้องยังถูกแจ้ง (ข้อ 1)
	if !gotImport["IMP-G"] {
		t.Error("IMP-G: เครื่องติ๊กเสร็จสิ้นครบแล้ว แต่หน้าเว็บยังขึ้นว่าหมดอายุ จดหมายต้องแจ้งด้วย")
	}
	// ใบที่เหลือ 20 วัน อยู่ในช่วง 30 วันของหน้าเว็บ (ข้อ 2)
	if !gotImport["IMP-H"] {
		t.Error("IMP-H: เหลือ 20 วัน หน้าเว็บขึ้นว่าใกล้หมดอายุ จดหมายต้องแจ้งด้วย")
	}
	// ใบที่หน้าเว็บขึ้นว่าเสร็จสิ้น ต้องไม่ถูกแจ้ง
	if gotImport["IMP-K"] {
		t.Error("IMP-K: หน้าเว็บขึ้นว่าเสร็จสิ้นแล้ว จดหมายไม่ควรแจ้ง")
	}
}

// TestWeeklyReportExportMatchesExportTab: ตารางใบนำออกในจดหมาย ต้องเป็นชุดเดียวกับ
// การ์ดและตารางบนแท็บ "ใบอนุญาตนำออก" ซึ่งอ่านจากชีตต่ออายุโดยตรง
func TestWeeklyReportExportMatchesExportTab(t *testing.T) {
	db := weeklyAlertTestDB(t)
	seedWeeklyAlertFixture(t, db)

	report := BuildWeeklyReport(mailer.WeeklyConfig{Location: time.Local}, time.Now())
	_, gotExport := licenseNoSet(t, report)

	want := map[string]bool{
		"EXP-A1": true, // หมดอายุแล้ว ยังมีของค้างเต็มใบ
		"EXP-B2": true, // ใบที่ใช้อยู่ของสาย IMP-B เหลือ 10 วัน
		"EXP-C1": true, // หมดอายุแล้วและ REMAIN = 0 — การ์ดยังนับว่าหมดอายุ (ข้อ 3)
	}
	notWant := map[string]string{
		"EXP-B1": "เป็นใบเก่าที่ถูกต่ออายุไปแล้ว ไม่ขึ้นบนตาราง",
		"EXP-D1": "มีคนกดอนุมัติปิดใบ หน้าเว็บขึ้นว่านำออกแล้ว",
		"EXP-E1": "เหลือ 15 วัน อยู่นอกช่วงใกล้หมดอายุ 14 วันของหน้าเว็บ",
	}

	for no := range want {
		if !gotExport[no] {
			t.Errorf("จดหมายต้องแจ้งใบนำออก %s ตามที่หน้าเว็บแสดง", no)
		}
	}
	for no, why := range notWant {
		if gotExport[no] {
			t.Errorf("จดหมายไม่ควรแจ้งใบนำออก %s (%s)", no, why)
		}
	}

	if report.ExportCounts.Expired != 2 || report.ExportCounts.Expiring != 1 {
		t.Errorf("ยอดใบนำออกไม่ตรงการ์ด: หมดอายุ %d (ควร 2) · ใกล้หมดอายุ %d (ควร 1)",
			report.ExportCounts.Expired, report.ExportCounts.Expiring)
	}

	// ตารางบนหน้าเว็บมี 1 แถวต่อ 1 สาย (ใบนำเข้า + ประเทศ) รวมใบที่ยังไม่ออกเลขด้วย
	if report.ExportTracked != 6 {
		t.Errorf("จำนวนสายที่ตรวจ = %d, ตารางบนหน้าเว็บมี 6 แถว", report.ExportTracked)
	}
}

// TestWeeklyReportCountsLicensesOnce: 1 ใบ = 1 รายการ แม้จะทั้งหมดอายุและเลยกำหนดยื่น
// หัวจดหมายกับเนื้อจดหมายจึงบอกเลขเดียวกันเสมอ
func TestWeeklyReportCountsLicensesOnce(t *testing.T) {
	db := weeklyAlertTestDB(t)
	seedWeeklyAlertFixture(t, db)

	report := BuildWeeklyReport(mailer.WeeklyConfig{Location: time.Local}, time.Now())

	if got, want := report.TotalActions(), len(report.Import)+len(report.Export); got != want {
		t.Fatalf("ยอดรวมในหัวจดหมาย = %d แต่จดหมายมี %d แถว", got, want)
	}
	if report.ExportCounts.LeadOverdue == 0 {
		t.Fatal("ข้อมูลตั้งต้นควรมีใบที่เลยกำหนดยื่น กสทช. เพื่อตรวจว่าไม่ถูกนับซ้ำ")
	}
}

// TestWeeklyReportUsesPageExpiryWindows: ช่วงใกล้หมดอายุต้องเป็นเลขของหน้าเว็บ
// ไม่ใช่เลขจาก .env (ซึ่งเคยทำให้ใบที่เหลือ 16–30 วันแดงบนจอแต่เงียบในจดหมาย)
func TestWeeklyReportUsesPageExpiryWindows(t *testing.T) {
	db := weeklyAlertTestDB(t)
	seedWeeklyAlertFixture(t, db)

	report := BuildWeeklyReport(mailer.WeeklyConfig{
		Location:         time.Local,
		ImportWithinDays: 15,
		ExportWithinDays: 15,
	}, time.Now())

	if report.ImportWithinDays != ImportLicenseExpiringWithinDays {
		t.Errorf("ช่วงใกล้หมดอายุของใบนำเข้า = %d, หน้าเว็บใช้ %d",
			report.ImportWithinDays, ImportLicenseExpiringWithinDays)
	}
	if report.ExportWithinDays != ExportLicenseExpiringWithinDays {
		t.Errorf("ช่วงใกล้หมดอายุของใบนำออก = %d, หน้าเว็บใช้ %d",
			report.ExportWithinDays, ExportLicenseExpiringWithinDays)
	}
}
