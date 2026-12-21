package controllers

import (
	"strings"
	"testing"

	"iconfirm/config"
	"iconfirm/models"
)

// หัวตารางบัญชีใบอนุญาตนำเข้าแบบที่ไฟล์จริงใช้
const importCountryCSVHeader = "ลำดับ,PART NO.,ตราอักษร,แบบรุ่น,เลขใบอนุญาตนำเข้า,วันที่ออกใบอนุญาต," +
	"เลขอินวอยซ์นำเข้า,เลขใบขนสินค้าขาเข้า,จำนวนเครื่อง,หมายเลขเครื่อง,หมายเลขการผลิต,ส่งออกไปประเทศ"

// importCountryCSVRow: หนึ่งแถวในไฟล์ — ต่างกันแค่หมายเลขเครื่องกับประเทศปลายทาง
func importCountryCSVRow(no, machineNo, country string) string {
	return strings.Join([]string{
		no, "YN22E00849FA", "KOBELCO", "SK75",
		"E05036901604", "01/11/2025", "TQ60610", "A1234567890", "1",
		machineNo, "11112222333344" + no, country,
	}, ",")
}

func TestExportCountryUnspecified(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", true},
		{"   ", true},
		{"-", true},
		{"—", true},
		{".", true},
		{"N/A", true},
		{"n/a", true},
		{"TBD", true},
		{"UNKNOWN", true},
		{`=""`, true},

		{"Indonesia", false},
		{" Malaysia ", false},
		{`="Indonesia"`, false},
		{"INDONESIA (PT. XXX)", false},
		{"EU", false},
		{"Ariya", false},
		// เขียนเป็นภาษาไทยถือว่ากรอกแล้ว (เทียบกับแผนไม่ได้ เป็นคนละเรื่องกัน)
		{"อินโดนีเซีย", false},
	}
	for _, tc := range cases {
		if got := exportCountryUnspecified(tc.in); got != tc.want {
			t.Errorf("exportCountryUnspecified(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// หัวใจของเรื่อง: ช่องส่งออกไปประเทศว่างแม้แถวเดียว = ทั้งไฟล์ไม่เข้าระบบ
func TestUploadImportLicenseRejectsBlankCountry(t *testing.T) {
	newTestDB(t)

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", "Indonesia"),
		importCountryCSVRow("2", "878250022803", ""),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 400)
	out := decodeJSON(t, rec)
	msg, _ := out["message"].(string)
	if msg != importMissingCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการ %q", msg, importMissingCountryMessage)
	}
	// ข้อความบนหน้าจอเป็นประโยคเดียว ส่วนแถวที่ขาดส่งแยกมาในคำตอบ
	rows, ok := out["missingCountry"].([]interface{})
	if !ok || len(rows) != 1 {
		t.Fatalf("missingCountry = %v, ต้องการ 1 แถว", out["missingCountry"])
	}

	// แถวที่กรอกประเทศไว้ครบก็ต้องไม่เข้า — ตีกลับทั้งไฟล์ ไม่ใช่เข้าบางแถว
	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("มีข้อมูลเข้าระบบ %d แถว ทั้งที่ไฟล์ถูกตีกลับ", n)
	}
}

// ไฟล์ที่ถูกตีกลับต้องไม่ลบของเดิมตามกติกา sync delete
func TestUploadImportLicenseRejectKeepsExistingRows(t *testing.T) {
	newTestDB(t)

	old := models.LicenseItem{
		MachineNo:     "878250022900",
		LicenseNo:     "E05036901604",
		ExportCountry: "Indonesia",
		ConfirmStatus: models.LicenseItemPending,
		FileName:      "import.csv",
	}
	if err := config.DB.Create(&old).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", ""),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)
	mustStatus(t, rec, 400)

	var n int64
	config.DB.Model(&models.LicenseItem{}).Where("machine_no = ?", old.MachineNo).Count(&n)
	if n != 1 {
		t.Fatalf("ของเดิมถูกลบทั้งที่ไฟล์ไม่ผ่าน (เหลือ %d แถว)", n)
	}
}

// ไฟล์ที่ไม่มีคอลัมน์ประเทศเลย ก็ไม่ผ่านเหมือนกัน
func TestUploadImportLicenseRejectsMissingCountryColumn(t *testing.T) {
	newTestDB(t)

	header := "ลำดับ,PART NO.,ตราอักษร,แบบรุ่น,เลขใบอนุญาตนำเข้า,วันที่ออกใบอนุญาต," +
		"เลขอินวอยซ์นำเข้า,เลขใบขนสินค้าขาเข้า,จำนวนเครื่อง,หมายเลขเครื่อง,หมายเลขการผลิต"
	row := "1,YN22E00849FA,KOBELCO,SK75,E05036901604,01/11/2025,TQ60610,A1234567890,1,878250022802,111122223333444"

	c, rec := csvUploadContext(t, "import.csv", header+"\n"+row, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 400)
	msg, _ := decodeJSON(t, rec)["message"].(string)
	if msg != importMissingCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการ %q", msg, importMissingCountryMessage)
	}

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("มีข้อมูลเข้าระบบ %d แถว", n)
	}
}

// กรอกประเทศครบทุกแถว = อัปได้ตามปกติ (กันกติกาใหม่ไปบล็อกไฟล์ที่ถูกต้อง)
func TestUploadImportLicenseAcceptsFilledCountry(t *testing.T) {
	newTestDB(t)

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", "Indonesia"),
		importCountryCSVRow("2", "878250022803", "Malaysia"),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 201)

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 2 {
		t.Fatalf("เข้าระบบ %d แถว ต้องการ 2", n)
	}
}

// ฟอร์มเพิ่มบัญชีเองก็ต้องมีประเทศปลายทาง — ทางเข้าข้อมูลทุกทางใช้กติกาเดียวกัน
func TestCreateImportLicenseItemsRequiresCountry(t *testing.T) {
	newTestDB(t)

	body := `{"partNo":"YN22E00849FA","brand":"KOBELCO","model":"SK75",` +
		`"licenseNo":"E05036901604","issueDate":"01/11/2025","invoiceNo":"TQ60610",` +
		`"declarationNo":"A1234567890","exportCountry":"  ",` +
		`"units":[{"machineNo":"878250022802","productionNo":"111122223333444"}]}`

	c, rec := newContext("POST", body, 1, "tester")
	CreateImportLicenseItems(c)

	mustStatus(t, rec, 400)

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("บันทึก %d แถวทั้งที่ไม่ได้ระบุประเทศ", n)
	}
}

// ---------------------------------------------------------------------------
// อาการที่ 2 — กรอกมาแล้วแต่ระบบใช้ค่านั้นเทียบกับแผนไม่ได้
// ---------------------------------------------------------------------------

func TestExportCountryInvalid(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		// หลายประเทศในแถวเดียว
		{"Indonesia, Malaysia", true},
		{"Indonesia/Malaysia", true},
		{"INDONESIA , MALAYSIA", true},
		{"Indonesia and Malaysia", true},
		{"INDONESIA AND MALAYSIA", true},
		{"Indonesia และ Malaysia", true},

		// สะกดผิด
		{"Indonisia", true},
		{"Indonesa", true},
		{"Indonezia", true},
		{"Malasia", true},
		{"Malaysai", true},
		{"Malayasia", true},
		{"PT KOBELCO INDONISIA", true},

		// เขียนถูก หรือเขียนแบบที่ด่านสแกนอ่านออกอยู่แล้ว
		{"Indonesia", false},
		{"Malaysia", false},
		{"MALAYSIA", false},
		{" Malaysia ", false},
		{`="Indonesia"`, false},
		{"PT KOBELCO INDONESIA", false},
		{"Indo", false},
		{"Malay", false},

		// ปลายทางอื่น — ระบบไม่มีทะเบียนชื่อประเทศ จึงไม่เดาแทนคนกรอก
		// ชื่อที่ใกล้ที่สุดอย่าง Micronesia / Malawi ห่าง 3 ตัว ต้องไม่โดนตีกลับ
		{"Vietnam", false},
		{"Japan", false},
		{"Micronesia", false},
		{"Malawi", false},
		{"India", false},
		{"อินโดนีเซีย", false},
	}
	for _, tc := range cases {
		if got := exportCountryInvalid(tc.in); got != tc.want {
			t.Errorf("exportCountryInvalid(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// หนึ่งแถวใส่สองประเทศ = ตีกลับทั้งไฟล์
//
// ใบเดียวส่งหลายประเทศได้ แต่ต้องแยกเป็นคนละแถวตามเครื่อง
// ถ้าปล่อยให้แถวเดียวถือสองประเทศ ด่านสแกนจะผ่านให้ทั้งสองฝั่ง = ไม่ได้เช็ค
func TestUploadImportLicenseRejectsMultiCountry(t *testing.T) {
	newTestDB(t)

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", "Indonesia"),
		importCountryCSVRow("2", "878250022803", "Indonesia / Malaysia"),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 400)
	out := decodeJSON(t, rec)
	if msg, _ := out["message"].(string); msg != importInvalidCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการ %q", msg, importInvalidCountryMessage)
	}
	rows, ok := out["invalidCountry"].([]interface{})
	if !ok || len(rows) != 1 {
		t.Fatalf("invalidCountry = %v, ต้องการ 1 แถว", out["invalidCountry"])
	}

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("มีข้อมูลเข้าระบบ %d แถว ทั้งที่ไฟล์ถูกตีกลับ", n)
	}
}

// สะกดชื่อประเทศผิด = ตีกลับทั้งไฟล์
//
// ของเดิมอัปผ่าน แล้วไปโผล่เป็นกล่องยิงไม่ผ่านที่หน้างาน ทั้งที่ของถูกต้อง
func TestUploadImportLicenseRejectsMisspelledCountry(t *testing.T) {
	newTestDB(t)

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", "Indonisia"),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 400)
	if msg, _ := decodeJSON(t, rec)["message"].(string); msg != importInvalidCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการ %q", msg, importInvalidCountryMessage)
	}

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("มีข้อมูลเข้าระบบ %d แถว", n)
	}
}

// ไฟล์ที่มีทั้งช่องว่างและค่าที่ผิด — ขึ้นข้อความของช่องว่างก่อน
func TestUploadImportLicenseBlankBeatsInvalid(t *testing.T) {
	newTestDB(t)

	body := strings.Join([]string{
		importCountryCSVHeader,
		importCountryCSVRow("1", "878250022802", ""),
		importCountryCSVRow("2", "878250022803", "Indonisia"),
	}, "\n")

	c, rec := csvUploadContext(t, "import.csv", body, 1, "tester")
	UploadImportLicenseItems(c)

	mustStatus(t, rec, 400)
	if msg, _ := decodeJSON(t, rec)["message"].(string); msg != importMissingCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการข้อความของช่องว่าง", msg)
	}
}

// ฟอร์มเพิ่มบัญชีเองก็ใช้กติกาเดียวกัน
func TestCreateImportLicenseItemsRejectsInvalidCountry(t *testing.T) {
	newTestDB(t)

	body := `{"partNo":"YN22E00849FA","brand":"KOBELCO","model":"SK75",` +
		`"licenseNo":"E05036901604","issueDate":"01/11/2025","invoiceNo":"TQ60610",` +
		`"declarationNo":"A1234567890","exportCountry":"Indonesia, Malaysia",` +
		`"units":[{"machineNo":"878250022802","productionNo":"111122223333444"}]}`

	c, rec := newContext("POST", body, 1, "tester")
	CreateImportLicenseItems(c)

	mustStatus(t, rec, 400)
	if msg, _ := decodeJSON(t, rec)["message"].(string); msg != importInvalidCountryMessage {
		t.Errorf("ข้อความ = %q, ต้องการ %q", msg, importInvalidCountryMessage)
	}

	var n int64
	config.DB.Model(&models.LicenseItem{}).Count(&n)
	if n != 0 {
		t.Fatalf("บันทึก %d แถวทั้งที่ประเทศไม่ถูกต้อง", n)
	}
}
