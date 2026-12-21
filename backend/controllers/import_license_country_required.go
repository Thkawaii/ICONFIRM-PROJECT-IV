package controllers

import (
	"strings"
	"unicode"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// ช่อง "ส่งออกไปประเทศ" ต้องมีค่า ไม่งั้นอัปโหลดบัญชีใบอนุญาตนำเข้าไม่ผ่าน
//
// ประเทศปลายทางรู้ตั้งแต่ตอนสั่งของ ไม่ใช่ของที่ค่อยมาเติมทีหลัง
// และปลายทางของทั้งระบบรออ่านช่องนี้อยู่:
//
//	WH สแกนจ่ายกล่อง   เทียบประเทศของเครื่องกับช่องลูกค้าในแผน Daily Plan
//	ทะเบียนต่ออายุ      แตกสายใบอนุญาตรายประเทศจากช่องนี้
//	หน้าใบอนุญาตนำเข้า  ตัวกรองประเทศ / การสืบย้อนกลับ
//
// แถวที่ช่องนี้ว่างจึงไม่ได้ "ขาดข้อมูลนิดหน่อย" แต่เป็นแถวที่หน้างานใช้ไม่ได้
// ของเดิมอัปเข้าไปได้เงียบ ๆ แล้วไปโผล่เป็น "ไม่ระบุประเทศ" ในตาราง
// กว่าจะรู้ตัวก็ตอนสแกนจ่ายของไม่ผ่าน ซึ่งแก้ตรงนั้นไม่ทันแล้ว
//
// สามอาการที่ทำให้แถวใช้งานไม่ได้ และตีกลับทั้งหมด
//
//	ว่าง                  ไม่มีค่าให้เทียบ ด่านสแกนปล่อยผ่านเงียบ ๆ
//	หลายประเทศในแถวเดียว   "Indonesia, Malaysia" เทียบแล้วผ่านทั้งสองฝั่ง = ไม่ได้เช็ค
//	สะกดผิด               "Indonisia" เทียบไม่ตรง หน้างานโดนบล็อกทั้งที่ของถูก
//
// สองอย่างหลังร้ายกว่าช่องว่าง เพราะมันดู "กรอกแล้ว" คนตรวจไฟล์จึงไม่เอะใจ
// แต่ปลายทางคือด่านเช็คที่ปิดอยู่เงียบ ๆ กับหน้างานที่ยิงของถูกแล้วไม่ผ่าน
//
// กันทั้งไฟล์ ไม่ใช่ข้ามเป็นแถว ๆ
// ไฟล์บัญชีคือภาพรวมของล็อต ปล่อยให้เข้าบางแถวแล้วทิ้งบางแถว
// คนอัปจะเข้าใจว่าขึ้นครบแล้ว ส่วนแถวที่หายไปไม่มีใครตามต่อ
// ตีกลับทั้งไฟล์ไปเลย แก้ใน Excel ให้ครบแล้วอัปใหม่รอบเดียวจบ
// ---------------------------------------------------------------------------

// exportCountryPlaceholders = ค่าที่กรอกไว้แทน "ยังไม่รู้" — นับเป็นยังไม่ได้ระบุ
var exportCountryPlaceholders = map[string]bool{
	"NA": true, "TBD": true, "TBA": true, "NONE": true, "NIL": true,
	"UNKNOWN": true, "XXX": true,
}

// exportCountryUnspecified: ค่าในช่องนี้ถือว่า "ยังไม่ได้ระบุ" ไหม
//
// ว่าง · ขีด · จุด · "N/A" · "TBD" = ยังไม่ได้ระบุ
//
// ชื่อที่เขียนเป็นภาษาไทยถือว่าระบุแล้ว ถึงฝั่งสแกนจะเทียบกับแผนไม่ได้ก็ตาม
// คนกรอกมาจริง จะตีกลับว่าไม่ได้กรอกไม่ได้ (เรื่องสะกดให้ตรงแผนเป็นคนละเรื่องกัน)
func exportCountryUnspecified(v string) bool {
	s := strings.TrimSpace(unwrapExcelText(v))
	if s == "" {
		return true
	}

	// เหลือแต่เครื่องหมาย เช่น "-" "—" "." "n/a" ที่ตัดตัวอักษรออกแล้วไม่เหลืออะไร
	hasWord := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasWord = true
			break
		}
	}
	if !hasWord {
		return true
	}

	return exportCountryPlaceholders[normalizeCountryName(s)]
}

// ---------------------------------------------------------------------------
// อาการที่ 2 — กรอกมาแล้วแต่ระบบใช้ค่านั้นเทียบไม่ได้
// ---------------------------------------------------------------------------

// exportCountryTypoLimit = ต่างจากชื่อจริงได้กี่ตัวอักษร ถึงยังเดาว่าเป็นการสะกดผิด
//
// 2 ตัว ครอบคลุมที่พิมพ์ผิดจริงในไฟล์ (Indonisia · Indonesa · Malasia · Malaysai)
// และยังไม่ไปชนชื่อประเทศอื่น — ที่ใกล้ที่สุดคือ Micronesia กับ Malawi ห่าง 3 ตัว
// ขยับเป็น 3 เมื่อไหร่ สองชื่อนั้นจะโดนตีกลับทั้งที่สะกดถูก
const exportCountryTypoLimit = 2

// exportCountryWordMin = คำที่สั้นกว่านี้ไม่เอามาเทียบระยะ
//
// คำสั้นอยู่ใกล้ทุกอย่างไปหมด เช่น "PT" หรือ "CO" ในชื่อบริษัท
// ชื่อย่อที่ใช้จริงอย่าง "Indo" หรือ "Malay" ผ่านกติกา sameCountryName ไปก่อนแล้ว
const exportCountryWordMin = 5

// exportCountryNames: แยกช่องนี้เป็นรายชื่อประเทศ
//
// ใช้ตัวแยกชุดเดียวกับทะเบียนต่ออายุ (ledgerCountryNames) ไม่ตั้งกติกาใหม่ซ้อน
// ไม่งั้นวันหนึ่งไฟล์เดียวกันจะถูกนับเป็น 1 ประเทศที่ด่านอัปโหลด
// แต่เป็น 2 ประเทศตอนแตกสายทะเบียน
func exportCountryNames(v string) []string {
	return ledgerCountryNames(strings.TrimSpace(unwrapExcelText(v)))
}

// exportCountryWords: ตัดค่าในช่องเป็นคำ ๆ แบบที่เอาไปเทียบชื่อประเทศได้
//
// ตัดด้วยอะไรก็ได้ที่ไม่ใช่ตัวอักษรหรือตัวเลข แล้วค่อยล้างแต่ละคำด้วยกติกาเดียว
// กับตอนเทียบประเทศ คำที่เขียนด้วยอักษรไทยจะเหลือค่าว่างและถูกข้ามไป
func exportCountryWords(v string) []string {
	fields := strings.FieldsFunc(v, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if w := normalizeCountryName(f); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// countryEditDistance: ต่างกันกี่ตัวอักษร (เพิ่ม/ลบ/เปลี่ยน)
//
// ใช้สองแถวแทนตารางเต็ม เพราะเทียบทีละไฟล์เป็นพันแถว
func countryEditDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			best := prev[j] + 1
			if cur[j-1]+1 < best {
				best = cur[j-1] + 1
			}
			if prev[j-1]+cost < best {
				best = prev[j-1] + cost
			}
			cur[j] = best
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// exportCountryMisspelled: ค่านี้ดูเหมือนตั้งใจพิมพ์ประเทศที่ระบบเทียบ แต่สะกดไม่ตรง
//
// เทียบเฉพาะประเทศใน licenseCheckedCountries ชุดเดียวกับด่านสแกน
// เพิ่มประเทศในชุดนั้นเมื่อไหร่ ด่านอัปโหลดจะตามไปเอง ไม่ต้องแก้สองที่
//
// ปลายทางอื่น (Vietnam · Japan ฯลฯ) ไม่แตะ เพราะระบบไม่มีทะเบียนรายชื่อประเทศ
// ไว้เทียบว่าสะกดถูกไหม ตีกลับไปก็เท่ากับเดาแทนคนกรอก
func exportCountryMisspelled(v string) bool {
	// เขียนแบบที่ด่านสแกนอ่านออกอยู่แล้ว ถือว่าใช้ได้
	// ครอบทั้งตัวพิมพ์ ช่องว่าง ชื่อย่อ และชื่อที่มีคำประกอบ (PT KOBELCO INDONESIA)
	for _, c := range licenseCheckedCountries {
		if sameCountryName(v, c) {
			return false
		}
	}

	for _, w := range exportCountryWords(v) {
		if len([]rune(w)) < exportCountryWordMin {
			continue
		}
		for _, c := range licenseCheckedCountries {
			if countryEditDistance(w, normalizeCountryName(c)) <= exportCountryTypoLimit {
				return true
			}
		}
	}
	return false
}

// exportCountryInvalid: กรอกมาแล้ว แต่ค่านี้ด่านสแกนใช้งานไม่ได้
//
// เรียกหลัง exportCountryUnspecified เท่านั้น — ช่องว่างมีข้อความเตือนของตัวเอง
func exportCountryInvalid(v string) bool {
	// หลายประเทศในแถวเดียว — หนึ่งแถวคือหนึ่งเครื่อง และเครื่องหนึ่งตัวไปปลายทางเดียว
	// ปล่อยผ่านแล้วด่านสแกนจะผ่านให้ทุกประเทศที่เขียนไว้ เท่ากับไม่ได้เช็ค
	if len(exportCountryNames(v)) > 1 {
		return true
	}
	return exportCountryMisspelled(v)
}

// importCountryRow = แถวในไฟล์ที่ช่องส่งออกไปประเทศมีปัญหา
//
// ส่งเลขแถวกับหมายเลขเครื่องแยกช่องกัน ไม่ต่อเป็นประโยคสำเร็จรูป
// ข้อความที่ขึ้นหน้าจอไม่ได้ไล่เลขแถว แต่คำตอบยังมีรายการนี้ไว้ให้ตามเรื่องทีหลัง
type importCountryRow struct {
	Row       int    `json:"row"`
	MachineNo string `json:"machineNo"`
}

// importMissingCountryMessage = ข้อความที่ขึ้นเตือนเมื่อไฟล์ถูกตีกลับ
//
// ประโยคเดียวพอ ไม่ไล่เลขแถวในข้อความ
// ป๊อปอัปที่ยาวเป็นย่อหน้าคนอ่านข้ามอยู่ดี และคนอัปรู้อยู่แล้วว่าไฟล์ของตัวเองคือไฟล์ไหน
// ส่วนรายละเอียดว่าแถวไหนขาด ยังส่งไปใน missingCountry ของคำตอบ (ไว้ให้ดูตอนตามเรื่อง)
const importMissingCountryMessage = "ข้อมูลใบอนุญาตนำเข้านี้ยังไม่ได้ระบุ \"ส่งออกไปประเทศ\""

// importInvalidCountryMessage = ข้อความเมื่อกรอกมาแล้วแต่ระบบใช้งานค่านั้นไม่ได้
// (หลายประเทศในแถวเดียว หรือสะกดชื่อประเทศผิด)
const importInvalidCountryMessage = "ใบอนุญาตนำเข้า ข้อมูลส่งออกไปประเทศ ไม่ถูกต้อง"

// importCountryRowsJSON: แปลงรายการแถวเป็นรูปที่หน้าเว็บ/ผู้เรียก API อ่านได้
func importCountryRowsJSON(rows []importCountryRow) []gin.H {
	out := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		out = append(out, gin.H{"row": r.Row, "machineNo": r.MachineNo})
	}
	return out
}

// respondImportCountryRejected: ตีไฟล์กลับ แล้วลงบรรทัดในล็อกการอัปโหลด
//
// field = ชื่อช่องในคำตอบที่ใส่รายการแถว (missingCountry หรือ invalidCountry)
// แยกชื่อช่องกันเพื่อให้ผู้เรียกรู้ว่าตกกติกาข้อไหน โดยไม่ต้องไปอ่านจากข้อความ
//
// ลงล็อกด้วย action คนละตัวกับการอัปที่สำเร็จ (upload_rejected ไม่ใช่ upload_excel)
// เพราะหน้า Log หยิบ "ไฟล์ล่าสุด" จาก action ของการอัปที่สำเร็จ
// ถ้าใช้ชื่อเดียวกัน ไฟล์ที่ถูกตีกลับจะไปขึ้นเป็นไฟล์ล่าสุดทั้งที่ไม่มีข้อมูลเข้าสักแถว
func respondImportCountryRejected(c *gin.Context, fileName, message, field string,
	rows []importCountryRow, total int, userID uint, userName string) {

	// total = แถวที่อ่านได้ · error = แถวที่ผิดกติกา · ไม่มีอะไรเข้า-ออกระบบเลย
	CreateAuditLog("IMPORT_LICENSE", 0, "upload_rejected",
		licenseUploadLogLine(fileName, total, 0, 0, 0, len(rows)), userID, userName)

	c.JSON(400, gin.H{
		"message": message,
		field:     importCountryRowsJSON(rows),
		"file":    fileName,
	})
}
