package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// เทียบของที่ WH สแกน กับทะเบียนใบอนุญาตนำเข้า
//
// ไฟล์ "บัญชีแสดงหมายเลขเครื่องใบอนุญาตนำเข้า" มีสองช่องที่ WH สแกนได้จากกล่องจริง
//
//	PART NO.        → P/N ของ IT Controller  เช่น YN22E00849FA
//	หมายเลขเครื่อง  → S/N ของตัวนั้น         เช่น 878270000101
//
// และมีช่อง "ส่งออกไปประเทศ" บอกว่าของกล่องนี้ถูกอนุญาตให้ส่งไปประเทศไหน
//
// เดิม P/N + S/N ที่ถูกต้องมาจากไฟล์ Planning WH ซึ่งระบุไว้รายเครื่อง
// ไฟล์นั้นเลิกใช้แล้ว ทะเบียนใบนำเข้าจึงกลายเป็นแหล่งความจริงแทน
//
// สิ่งที่ตรวจมี 3 ชั้น เรียงจากหยาบไปละเอียด
//
//	1. S/N ที่สแกนมีอยู่ในทะเบียนไหม — ถ้าไม่มี แปลว่าของกล่องนี้ไม่ได้นำเข้าถูกต้อง
//	2. P/N ที่สแกน ตรงกับ PART NO. ของ S/N นั้นไหม — กันหยิบกล่องผิดรุ่น
//	3. ประเทศปลายทางของเครื่องที่กำลังจ่าย ตรงกับ "ส่งออกไปประเทศ" ของกล่องนั้นไหม
//
// ข้อ 3 สำคัญที่สุดและเป็นข้อที่คนมองไม่เห็นด้วยตา — ของที่หน้าตาเหมือนกันเป๊ะ
// แต่ขออนุญาตส่งไปคนละประเทศ ถ้าหยิบสลับกันคือส่งออกผิดใบอนุญาต
// ---------------------------------------------------------------------------

// licenseScanCheck = ผลการเทียบกับทะเบียนใบนำเข้า
type licenseScanCheck struct {
	// Problem = ข้อความบอกว่าไม่ผ่านเพราะอะไร ว่าง = ผ่าน
	Problem string

	// Field = ช่องที่ผิด (P/N · S/N# · ประเทศ) ใช้ลง audit log
	Field string

	// Scanned / Expected = คู่ค่าที่ผิดกับค่าที่ถูก เก็บไว้ตรวจย้อนหลัง
	Scanned  string
	Expected string

	// NotFound = ไม่พบในทะเบียนเลย (ต่างจาก "พบแต่ค่าไม่ตรง")
	// ใช้เลือกข้อความที่จะขึ้นหน้าจอ
	NotFound bool

	// Serial = S/N ที่ยิงมา เก็บไว้ให้หน้าเว็บบอกได้ว่า
	// "S/N ตัวนี้ใช้กับ P/N ตัวไหน" ตอนที่ P/N ไม่ตรง
	Serial string

	// Item = แถวในทะเบียนที่จับคู่ได้ (nil = ไม่เจอ)
	Item *models.LicenseItem
}

// licenseItemBySerial: หาแถวในทะเบียนใบนำเข้าจาก S/N ที่สแกนได้
//
// เทียบแบบ normalize เพราะไฟล์กับสติกเกอร์เว้นวรรค/ขีดไม่เหมือนกัน
func licenseItemBySerial(serial string) *models.LicenseItem {
	want := NormalizeCodeValue(serial)
	if want == "" {
		return nil
	}

	// ลองจับตรง ๆ ก่อน เร็วกว่าและครอบคลุมเกือบทุกกรณี
	var row models.LicenseItem
	if err := config.DB.Where("machine_no = ?", strings.TrimSpace(serial)).First(&row).Error; err == nil {
		return &row
	}

	// ไม่เจอแบบตรงตัว — ลองเลขรูปแบบอื่นของตัวเดียวกัน (ตารางแปลงรหัสเก่า/ใหม่)
	// ยังใช้ดัชนีของคอลัมน์ machine_no อยู่ จึงไม่ต้องกวาดทั้งตาราง
	//
	// ขั้นนี้สำคัญขึ้นมากตั้งแต่ "หา S/N ในทะเบียนไม่เจอ" กลายเป็นเหตุให้ปฏิเสธ
	// (ดู checkCountryAgainstLicense) เพราะทุกครั้งที่ยิงของที่ LOG ยังไม่อัปใบ
	// จะเดินมาถึงทางนี้ ถ้าปล่อยให้กวาดทั้งตารางทุกครั้ง หน้างานจะรอนาน
	if variants := CodeVariants(serial); len(variants) > 0 {
		var hits []models.LicenseItem
		if err := config.DB.Where("machine_no IN ?", variants).Limit(50).Find(&hits).Error; err == nil {
			for i := range hits {
				if NormalizeCodeValue(hits[i].MachineNo) == want {
					return &hits[i]
				}
			}
		}
	}

	// ยังไม่เจอ — ไล่เทียบแบบ normalize ทั้งตาราง
	// (ช่องนี้กรอกมาคนละแบบได้ เช่นมีขีดหรือเว้นวรรคคั่น ซึ่ง SQL เทียบตรงไม่เจอ)
	var rows []models.LicenseItem
	if err := config.DB.Find(&rows).Error; err != nil {
		return nil
	}
	for i := range rows {
		if NormalizeCodeValue(rows[i].MachineNo) == want {
			return &rows[i]
		}
	}
	return nil
}

// normalizeCountryName: เหลือเฉพาะ A-Z 0-9 — ตัดวรรค วงเล็บ จุด ขีด และ
// อักขระล่องหนที่ติดมากับเซลล์ Excel ออกให้หมด
//
// ใช้กติกาเดียวกับ normalizeCustomerName ของฝั่ง MFG (kanban_customer.go)
// เพื่อให้ทั้งระบบตัดสินว่า "ประเทศเดียวกันไหม" ด้วยมาตรฐานเดียว
// ของเดิมตรงนี้ทำแค่ตัวพิมพ์ใหญ่กับยุบช่องว่าง ซึ่งเข้มกว่าที่อื่นทุกจุด
func normalizeCountryName(s string) string {
	s = strings.ToUpper(strings.TrimSpace(unwrapExcelText(s)))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// countryValueEmpty: ค่าที่อ่านแล้วไม่รู้ว่าประเทศอะไร = ไม่มีอะไรให้เทียบ
//
// รวมถึงชื่อที่เขียนด้วยอักษรไทยหรืออักษรอื่น ซึ่ง normalize แล้วเหลือค่าว่าง
// กรณีแบบนั้นต้องข้ามการตรวจ ไม่ใช่ตีว่าไม่ตรง — ของไม่ได้ผิด แค่เทียบไม่ได้
func countryValueEmpty(s string) bool {
	switch normalizeCountryName(s) {
	case "", "NA", "TBD", "TBA", "NONE", "NIL", "UNKNOWN", "XXX":
		return true
	}
	return false
}

// sameCountryName: ชื่อประเทศสองค่านี้หมายถึงที่เดียวกันหรือไม่
//
// ไฟล์สองฝั่งคนละคนกรอก ค่าที่หมายถึงที่เดียวกันจึงหน้าตาไม่เหมือนกัน
//
//	Indonesia · INDONESIA · "Indonesia " · ="Indonesia" (Excel ห่อข้อความ)
//	Indonesia · INDONESIA (PT. XXX) · PT KOBELCO INDONESIA
//
// ของเดิมเทียบตัวอักษรตรง ๆ ค่าพวกนี้จึงถูกตีว่าคนละประเทศ แล้วหน้างานยิงไม่ผ่าน
// ทั้งที่ของถูกและไม่มีใครเปลี่ยนสเปก
//
// ยังไม่แปลงชื่อย่อให้ (ANZ-AU กับ Australia ยังถือว่าคนละค่า) เพราะเดาแทนแล้วผิด
// อันตรายกว่าถามคน และคู่ที่คนละประเทศจริงยังไม่ผ่านเหมือนเดิม —
// INDONESIA กับ MALAYSIA ไม่มีฝั่งไหนเป็นส่วนหนึ่งของอีกฝั่ง
func sameCountryName(a, b string) bool {
	na, nb := normalizeCountryName(a), normalizeCountryName(b)
	if na == "" || nb == "" {
		return na == nb
	}
	if na == nb {
		return true
	}
	// ฝั่งหนึ่งเขียนชื่อประเทศเปล่า ๆ อีกฝั่งเขียนเป็นชื่อบริษัทที่มีชื่อประเทศอยู่ข้างใน
	// ต้องยาวพอ (4 ตัวอักษรขึ้นไป) ไม่งั้นคำสั้น ๆ จะไปโผล่ในชื่ออื่นโดยบังเอิญ
	if len(na) >= 4 && strings.Contains(nb, na) {
		return true
	}
	if len(nb) >= 4 && strings.Contains(na, nb) {
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// กติกาที่หน้างานใช้จริง
//
//	Indonesia / Malaysia   1. S/N ที่ยิงต้องมีอยู่ในทะเบียนใบนำเข้าก่อน
//	                          ไม่มี = LOG ยังไม่ได้อัปใบนำเข้าของกล่องนี้ → ไม่ผ่าน
//	                       2. "ประเทศในใบอนุญาต" ต้องตรงกับ
//	                          "ประเทศในแผน Daily plan"
//	                       ยังไม่เช็ค P/N
//
//	ประเทศอื่น              ไม่เช็คอะไรเลย ยิงอะไรมาก็บันทึก
//
// เหตุผลที่จำกัดไว้สองประเทศคือมีแต่สองประเทศนี้ที่ทะเบียนใบอนุญาตครบพอจะเทียบได้
// ประเทศอื่นยังไม่ได้ลงทะเบียนไว้ ถ้าเอาไปเทียบจะไม่ผ่านทั้งหมด
// ทั้งที่ของถูกต้อง แล้วหน้างานจะทำงานไม่ได้เลย
//
// ---------------------------------------------------------------------------
// ทำไมข้อ 1 ถึงกลับมาเป็นเหตุให้ปฏิเสธ (เดิมปล่อยผ่าน)
//
// สองประเทศนี้คือประเทศที่ LOG อัปใบอนุญาตนำเข้าเข้าระบบครบอยู่แล้ว
// กล่องที่หา S/N ในทะเบียนไม่เจอจึงไม่ใช่ "เทียบไม่ได้" แต่แปลว่ายังไม่มีใบนำเข้า
// รองรับอยู่จริง ถ้าปล่อยให้จ่ายออกไปก่อน เครื่องจะถูกประกอบและส่งออกโดยไม่มี
// ใบอนุญาตคุ้ม แล้วตามเก็บทีหลังไม่ได้เพราะของออกจากโรงงานไปแล้ว
//
// ประเทศอื่นยังปล่อยผ่านเหมือนเดิม เพราะทะเบียนยังไม่ครบ ถ้าบังคับด้วยจะบล็อก
// หน้างานทั้งหมดทั้งที่ของถูกต้อง — เป็นคนละสถานการณ์กับสองประเทศนี้
// ---------------------------------------------------------------------------

// licenseCheckedCountries: ประเทศที่เทียบกับทะเบียนใบอนุญาต
var licenseCheckedCountries = []string{"Indonesia", "Malaysia"}

// countryNeedsLicenseCheck: ประเทศนี้ต้องเทียบกับใบอนุญาตไหม
func countryNeedsLicenseCheck(planCountry string) bool {
	p := strings.TrimSpace(planCountry)
	if p == "" {
		return false
	}
	for _, c := range licenseCheckedCountries {
		if sameCountryName(p, c) {
			return true
		}
	}
	return false
}

// FieldITControllerMissing = ช่องที่ลง audit log เมื่อไม่มีใบนำเข้ารองรับกล่องนี้
//
// แยกจาก "P/N" และ "S/N#" เพราะไม่ใช่การยิงผิดช่อง แต่เป็นเรื่องเอกสารยังไม่เข้าระบบ
// คนที่ต้องไปตามเอกสารคือ WH ไม่ใช่คนยิงผิดช่อง ถ้าลงรวมกับช่องอื่นจะแยกไม่ออกตอนตรวจย้อนหลัง
const FieldITControllerMissing = "IT Controller"

// itControllerMissingMessage: ข้อความที่ขึ้นหน้าจอตอนไม่มีใบนำเข้ารองรับกล่องนี้
//
// ขึ้นเลข S/N ที่ยิงมาตรง ๆ ในประโยค เพราะคนหน้างานต้องเอาเลขนี้ไปแจ้ง WH
// ถ้าขึ้นแค่ "ไม่มีข้อมูลในระบบ" จะต้องย้อนไปอ่านสติกเกอร์บนกล่องใหม่อีกรอบ
//
// หน้าเว็บใส่หัวเรื่อง "เกิดข้อผิดพลาด" ให้เองอยู่แล้ว (scanErrorAlert)
// ตรงนี้จึงส่งเฉพาะเนื้อความ ไม่ต้องเขียนคำว่าเกิดข้อผิดพลาดซ้ำ
func itControllerMissingMessage(serial string) string {
	return "ไม่มีข้อมูล IT Controller : " + strings.TrimSpace(serial) + " ในระบบ"
}

// ITControllerMissingHint = บรรทัดบอกว่าต้องไปทำอะไรต่อ
//
// กล่องไม่ได้ผิด คนยิงจึงแก้เองไม่ได้ ถ้าไม่บอกก็จะไปหยิบกล่องใหม่มายิงซ้ำ
// ซึ่งไม่ผ่านอีก เพราะปัญหาอยู่ที่ใบอนุญาตยังไม่เข้าระบบ
const ITControllerMissingHint = "กรุณาแจ้ง WH ให้อัปโหลดใบอนุญาตนำเข้าของเลขนี้ก่อน"

// checkCountryAgainstLicense: ด่านเทียบกับทะเบียนใบนำเข้า (เฉพาะ Indonesia / Malaysia)
//
//	ไม่พบ S/N ในทะเบียน       → ไม่ผ่าน (LOG ยังไม่ได้อัปใบนำเข้าของกล่องนี้)
//	พบ แต่ประเทศไม่ตรงกับแผน  → ไม่ผ่าน
//	พบ และประเทศตรง           → ผ่าน
//
// ประเทศอื่นผ่านหมดโดยไม่แตะทะเบียนเลย
func checkCountryAgainstLicense(scannedSN, planCountry string) licenseScanCheck {
	scannedSN = strings.TrimSpace(scannedSN)
	if scannedSN == "" || !countryNeedsLicenseCheck(planCountry) {
		return licenseScanCheck{}
	}

	item := licenseItemBySerial(scannedSN)
	if item == nil {
		// ไม่มีแถวในทะเบียน = ไม่มีใบอนุญาตนำเข้ารองรับกล่องนี้
		//
		// Expected เว้นว่างไว้ เพราะไม่มี "ค่าที่ถูกต้อง" ให้เทียบ — สิ่งที่ขาดคือ
		// ทั้งแถว ไม่ใช่ค่าใดค่าหนึ่งผิด หน้าเว็บจึงไม่ต้องวางป้ายสองค่าคู่กัน
		return licenseScanCheck{
			Problem:  itControllerMissingMessage(scannedSN),
			Field:    FieldITControllerMissing,
			Scanned:  scannedSN,
			NotFound: true,
			Serial:   scannedSN,
		}
	}

	licCountry := strings.TrimSpace(unwrapExcelText(item.ExportCountry))

	// ช่อง "ส่งออกไปประเทศ" อ่านแล้วไม่รู้ว่าประเทศอะไร (ว่าง · "-" · เขียนเป็นภาษาไทย)
	// = ไม่มีค่าให้เทียบ ต้องปล่อยผ่าน
	//
	// ต่างจากกรณีหา S/N ไม่เจอ ตรงที่ตรงนี้ "มีใบอนุญาตรองรับแล้ว" แค่กรอกช่อง
	// ประเทศไม่ครบ ปฏิเสธตรงนี้เท่ากับบล็อกหน้างานเพราะไฟล์กรอกไม่ครบ
	// ไม่ใช่เพราะของไม่มีใบคุ้ม
	if countryValueEmpty(licCountry) || sameCountryName(planCountry, licCountry) {
		return licenseScanCheck{Item: item}
	}

	return licenseScanCheck{
		Problem:  "ใบอนุญาตระบุประเทศ " + licCountry + " แต่แผนระบุ " + planCountry,
		Field:    "ประเทศ",
		Scanned:  licCountry,
		Expected: planCountry,
		Item:     item,
	}
}
