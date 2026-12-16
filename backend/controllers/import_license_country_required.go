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

// importMissingCountryRow = แถวในไฟล์ที่ไม่ได้ระบุประเทศปลายทาง
//
// ส่งเลขแถวกับหมายเลขเครื่องแยกช่องกัน ไม่ต่อเป็นประโยคสำเร็จรูป
// ข้อความที่ขึ้นหน้าจอไม่ได้ไล่เลขแถว แต่คำตอบยังมีรายการนี้ไว้ให้ตามเรื่องทีหลัง
type importMissingCountryRow struct {
	Row       int    `json:"row"`
	MachineNo string `json:"machineNo"`
}

// importMissingCountryMessage = ข้อความที่ขึ้นเตือนเมื่อไฟล์ถูกตีกลับ
//
// ประโยคเดียวพอ ไม่ไล่เลขแถวในข้อความ
// ป๊อปอัปที่ยาวเป็นย่อหน้าคนอ่านข้ามอยู่ดี และคนอัปรู้อยู่แล้วว่าไฟล์ของตัวเองคือไฟล์ไหน
// ส่วนรายละเอียดว่าแถวไหนขาด ยังส่งไปใน missingCountry ของคำตอบ (ไว้ให้ดูตอนตามเรื่อง)
const importMissingCountryMessage = "ข้อมูลใบอนุญาตนำเข้านี้ยังไม่ได้ระบุ \"ส่งออกไปประเทศ\""

// respondImportCountryRequired: ตีไฟล์กลับ แล้วลงบรรทัดในล็อกการอัปโหลด
//
// ลงล็อกด้วย action คนละตัวกับการอัปที่สำเร็จ (upload_rejected ไม่ใช่ upload_excel)
// เพราะหน้า Log หยิบ "ไฟล์ล่าสุด" จาก action ของการอัปที่สำเร็จ
// ถ้าใช้ชื่อเดียวกัน ไฟล์ที่ถูกตีกลับจะไปขึ้นเป็นไฟล์ล่าสุดทั้งที่ไม่มีข้อมูลเข้าสักแถว
func respondImportCountryRequired(c *gin.Context, fileName string, missing []importMissingCountryRow,
	total int, userID uint, userName string) {

	// total = แถวที่อ่านได้ · error = แถวที่ขาดประเทศ · ไม่มีอะไรเข้า-ออกระบบเลย
	CreateAuditLog("IMPORT_LICENSE", 0, "upload_rejected",
		licenseUploadLogLine(fileName, total, 0, 0, 0, len(missing)), userID, userName)

	rows := make([]gin.H, 0, len(missing))
	for _, m := range missing {
		rows = append(rows, gin.H{"row": m.Row, "machineNo": m.MachineNo})
	}

	c.JSON(400, gin.H{
		"message":        importMissingCountryMessage,
		"missingCountry": rows,
		"file":           fileName,
	})
}
