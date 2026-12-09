package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// หมายเลขการผลิต (Manufacture Serial) ของแต่ละหมายเลขเครื่อง
//
// บัญชีแสดงหมายเลขเครื่องที่แนบมากับใบอนุญาตนำเข้ามีสองเลขคู่กันอยู่แล้ว
//
//	หมายเลขเครื่อง   878270007602
//	หมายเลขการผลิต   300234031529710
//
// หน้า QA เห็นแต่หมายเลขเครื่อง (S/N) ที่ WH สแกนกับที่ MFG ประกอบ
// ส่วนหมายเลขการผลิตอยู่ในทะเบียนใบนำเข้า คนละตารางกัน
//
// endpoint นี้ส่งคู่ของสองเลขนั้นไปให้หน้า QA จับคู่เอง แทนที่จะไปแก้
// endpoint ของ WH กับ MFG ซึ่งหน้างานอื่นใช้ร่วมกันอยู่
//
// คีย์ที่ส่งไปผ่าน NormalizeCodeValue มาแล้ว (ตัดอักขระคั่น ทำเป็นตัวพิมพ์ใหญ่)
// เพราะเลขที่สแกนมากับเลขในไฟล์พิมพ์ขีดหรือเว้นวรรคไม่เหมือนกันเสมอไป
// ฝั่งหน้าเว็บต้องแปลงเลขของตัวเองด้วยกติกาเดียวกันก่อนค้น
// ---------------------------------------------------------------------------

// GetQAManufactureSerials: GET /qa/manufacture-serial
func GetQAManufactureSerials(c *gin.Context) {
	var items []models.LicenseItem
	config.DB.
		Select("machine_no", "production_no").
		Where("production_no <> ''").
		Order("id asc").
		Find(&items)

	out := make(map[string]string, len(items))
	for i := range items {
		key := NormalizeCodeValue(items[i].MachineNo)
		serial := strings.TrimSpace(items[i].ProductionNo)
		if key == "" || serial == "" {
			continue
		}
		// เครื่องเดียวกันถูกนำเข้าซ้ำได้ (ต่ออายุ/แก้ไฟล์) เอาแถวแรกที่มีค่าพอ
		if _, ok := out[key]; !ok {
			out[key] = serial
		}
	}

	c.JSON(200, gin.H{
		"byMachineNo": out,
		"count":       len(out),
	})
}
