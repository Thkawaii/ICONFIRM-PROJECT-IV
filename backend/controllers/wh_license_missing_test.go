package controllers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// ด่าน "LOG ยังไม่ได้อัปใบอนุญาตนำเข้าของกล่องนี้"
//
// เครื่องที่ส่ง Indonesia / Malaysia ต้องมีใบนำเข้ารองรับกล่อง IT Controller
// ที่ WH กำลังจ่ายเสมอ ถ้า S/N ที่ยิงไม่มีในบัญชีแสดงหมายเลขเครื่อง แปลว่า LOG
// ยังไม่ได้อัปไฟล์ — ต้องขึ้น error พร้อมเลขที่ยิงมา ไม่ใช่บันทึกผ่านไป
//
// ประเทศอื่นยังผ่านเหมือนเดิม เพราะทะเบียนยังลงไม่ครบ ถ้าบังคับด้วยจะบล็อก
// หน้างานทั้งหมดทั้งที่ของถูกต้อง
// ---------------------------------------------------------------------------

// seedITAlloc: แผน Planning WH หนึ่งเครื่อง พร้อมประเทศปลายทาง
func seedITAlloc(t *testing.T, db *gorm.DB, machineNo, country string) {
	t.Helper()
	b, err := json.Marshal(map[string]string{
		"Machine S/N":   machineNo,
		"Customer name": country,
		"Lot no.":       "LOT-TEST",
	})
	if err != nil {
		t.Fatalf("marshal alloc: %v", err)
	}
	row := models.UploadDataRow{
		Dataset:   models.DatasetEngineITAlloc,
		MachineNo: machineNo,
		DataJSON:  string(b),
		FileName:  "test-alloc",
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed alloc: %v", err)
	}
}

// seedLicenseItemForMissingCheck: หนึ่งแถวในบัญชีแสดงหมายเลขเครื่อง (= LOG อัปใบนำเข้าแล้ว)
func seedLicenseItemForMissingCheck(t *testing.T, db *gorm.DB, partNo, machineNo, country string) {
	t.Helper()
	now := time.Now()
	row := models.LicenseItem{
		PartNo:        partNo,
		MachineNo:     machineNo,
		ExportCountry: country,
		LicenseNo:     "IMP-TEST-001",
		InvoiceNo:     "INV-TEST-001",
		UploadDate:    now,
	}
	if err := db.Create(&row).Error; err != nil {
		t.Fatalf("seed license item: %v", err)
	}
}

// LOG ยังไม่ได้อัปใบนำเข้า → ด่านต้องไม่ผ่าน และต้องบอกเลขที่ยิงมา
func TestLicenseCheckRejectsUnregisteredSerial(t *testing.T) {
	newTestDB(t)

	for _, country := range []string{"Indonesia", "Malaysia", "INDONESIA (PT. XXX)"} {
		t.Run(country, func(t *testing.T) {
			chk := checkCountryAgainstLicense("834278000601", country)
			if chk.Problem == "" {
				t.Fatalf("%s: S/N ที่ไม่มีในทะเบียนต้องไม่ผ่าน", country)
			}
			if !chk.NotFound {
				t.Errorf("%s: NotFound ต้องเป็น true", country)
			}
			if chk.Field != FieldITControllerMissing {
				t.Errorf("%s: Field = %q ต้องการ %q", country, chk.Field, FieldITControllerMissing)
			}
			if !strings.Contains(chk.Problem, "834278000601") {
				t.Errorf("%s: ข้อความต้องมีเลขที่ยิงมา — ได้ %q", country, chk.Problem)
			}
		})
	}
}

// ประเทศอื่นยังผ่านเหมือนเดิม แม้ไม่มีใบนำเข้าในระบบ
func TestLicenseCheckSkipsOtherCountries(t *testing.T) {
	newTestDB(t)

	for _, country := range []string{"Singapore", "India", "Japan", "", "-"} {
		chk := checkCountryAgainstLicense("834278000601", country)
		if chk.Problem != "" {
			t.Errorf("%q: ต้องไม่ตรวจกับทะเบียน — ได้ %q", country, chk.Problem)
		}
	}
}

// LOG อัปใบนำเข้าแล้วและประเทศตรง → ผ่าน
func TestLicenseCheckPassesWhenRegistered(t *testing.T) {
	db := newTestDB(t)
	seedLicenseItemForMissingCheck(t, db, "YN22E00849FA", "834278000601", "Indonesia")

	chk := checkCountryAgainstLicense("834278000601", "Indonesia")
	if chk.Problem != "" {
		t.Fatalf("มีใบนำเข้าและประเทศตรง ต้องผ่าน — ได้ %q", chk.Problem)
	}
	if chk.Item == nil {
		t.Fatal("ต้องคืนแถวในทะเบียนมาด้วย เพื่อผูกเลขใบนำเข้ากับการจ่ายของ")
	}
}

// มีใบนำเข้า แต่ใบระบุคนละประเทศกับแผน → ยังไม่ผ่านเหมือนเดิม
// (ด่านเดิมต้องไม่หายไปตอนเพิ่มด่านใหม่)
func TestLicenseCheckStillRejectsWrongCountry(t *testing.T) {
	db := newTestDB(t)
	seedLicenseItemForMissingCheck(t, db, "YN22E00849FA", "834278000601", "Malaysia")

	chk := checkCountryAgainstLicense("834278000601", "Indonesia")
	if chk.Problem == "" {
		t.Fatal("ใบระบุ Malaysia แต่แผนระบุ Indonesia ต้องไม่ผ่าน")
	}
	if chk.NotFound {
		t.Error("เจอแถวแล้ว NotFound ต้องเป็น false — คนละสาเหตุกับ 'ไม่มีข้อมูลในระบบ'")
	}
	if chk.Field != "ประเทศ" {
		t.Errorf("Field = %q ต้องการ \"ประเทศ\"", chk.Field)
	}
}

// ---------------------------------------------------------------------------
// ทดสอบทั้งเส้นทาง: WH เลือก MC# แล้วยิง P/N + S/N ของ IT Controller
// ---------------------------------------------------------------------------

// Indonesia + LOG ยังไม่ได้อัปใบ → ไม่บันทึก และขึ้นข้อความพร้อมเลข
func TestIssueITControllerBlockedWhenLicenseMissing(t *testing.T) {
	db := newTestDB(t)
	u := makeUser(t, db, "wh@kobelco.com", "wh07", "WH", "WH")

	seedITAlloc(t, db, "SK2101001", "Indonesia")

	body := `{"machineNo":"SK2101001","component":"ITC",` +
		`"partNo":"YN22E00849FA","serialNo":"834278000601"}`

	c, rec := newContext("POST", body, u.ID, u.Username)
	IssueFlowPart(c)
	mustStatus(t, rec, 200)

	resp := decodeJSON(t, rec)
	if resp["matched"] != false {
		t.Fatalf("matched = %v ต้องเป็น false", resp["matched"])
	}
	if resp["licenseMissing"] != true {
		t.Errorf("licenseMissing = %v ต้องเป็น true", resp["licenseMissing"])
	}

	msg, _ := resp["message"].(string)
	if !strings.Contains(msg, "ไม่มีข้อมูล IT Controller") || !strings.Contains(msg, "834278000601") {
		t.Errorf("message = %q ต้องบอกว่าไม่มีข้อมูล IT Controller พร้อมเลขที่ยิง", msg)
	}

	// ต้องไม่บันทึกการจ่ายของ
	var n int64
	db.Model(&models.PartCheck{}).Where("part_type = ?", ComponentITC).Count(&n)
	if n != 0 {
		t.Errorf("บันทึกการจ่ายของไปแล้ว %d แถว ต้องเป็น 0", n)
	}
}

// Indonesia + LOG อัปใบแล้ว → บันทึกได้ และผูกเลขใบนำเข้าไว้ด้วย
func TestIssueITControllerPassesWhenLicenseUploaded(t *testing.T) {
	db := newTestDB(t)
	u := makeUser(t, db, "wh2@kobelco.com", "wh07", "WH", "WH")

	seedITAlloc(t, db, "SK2101002", "Indonesia")
	seedLicenseItemForMissingCheck(t, db, "YN22E00849FA", "834278000601", "Indonesia")

	body := `{"machineNo":"SK2101002","component":"ITC",` +
		`"partNo":"YN22E00849FA","serialNo":"834278000601"}`

	c, rec := newContext("POST", body, u.ID, u.Username)
	IssueFlowPart(c)
	mustStatus(t, rec, 201)

	var row models.PartCheck
	if err := db.Where("part_type = ?", ComponentITC).First(&row).Error; err != nil {
		t.Fatalf("ต้องบันทึกการจ่ายของ: %v", err)
	}
	if row.LicenseNo != "IMP-TEST-001" {
		t.Errorf("LicenseNo = %q ต้องผูกกับใบนำเข้าที่เจอ", row.LicenseNo)
	}
}

// ประเทศอื่นยิงได้เหมือนเดิม แม้ไม่มีใบนำเข้าในระบบ
func TestIssueITControllerOtherCountryStillPasses(t *testing.T) {
	db := newTestDB(t)
	u := makeUser(t, db, "wh3@kobelco.com", "wh07", "WH", "WH")

	seedITAlloc(t, db, "SK2101003", "Singapore")

	body := `{"machineNo":"SK2101003","component":"ITC",` +
		`"partNo":"YN22E00849FA","serialNo":"834278000601"}`

	c, rec := newContext("POST", body, u.ID, u.Username)
	IssueFlowPart(c)
	mustStatus(t, rec, 201)
}
