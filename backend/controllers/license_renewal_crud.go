package controllers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// แก้ไข / ลบแถวทะเบียนใบอนุญาต (ชีตต่ออายุ) จากในตารางโดยตรง
//
// ตารางนี้ซิงก์กับไฟล์ Excel — การอัปโหลดไฟล์ชื่อเดิมจะเขียนทับแถวนั้นตามไฟล์
// การแก้ในระบบจึงเป็นการแก้ชั่วคราว มีผลจนกว่าจะอัปไฟล์รอบถัดไป
//
// ไม่มีการ "เพิ่มใบอนุญาต" จากในระบบแล้ว เพราะแถวที่ไฟล์ไม่รู้จักจะรอดจากการล้าง
// แล้วชนกับแถวของไฟล์เองในรอบถัดไป กลายเป็นสองแถวเลขใบเดียวกัน
// ---------------------------------------------------------------------------

type licenseRenewalInput struct {
	GroupNo           *string `json:"groupNo"`
	ITControllerModel *string `json:"itControllerModel"`
	ImportLicenseNo   *string `json:"importLicenseNo"`
	ExportLicenseNo   *string `json:"exportLicenseNo"`
	Country           *string `json:"country"`
	Note              *string `json:"note"`

	Total  *string `json:"total"`
	Stock  *string `json:"stock"`
	Remain *string `json:"remain"`

	IssueDate    *string `json:"issueDate"`
	ExpireDate   *string `json:"expireDate"`
	EmailDate    *string `json:"emailDate"`
	PaymentDate  *string `json:"paymentDate"`
	ReceivedDate *string `json:"receivedDate"`
}

// applyRenewalInput: เขียนค่าที่ส่งมาลงแถว — ฟิลด์ที่ไม่ได้ส่งมาจะไม่ถูกแตะ
func applyRenewalInput(row *models.LicenseRenewal, in licenseRenewalInput) error {
	text := func(dst *string, src *string, max int) {
		if src != nil {
			*dst = clampRunes(strings.TrimSpace(*src), max)
		}
	}
	text(&row.GroupNo, in.GroupNo, 50)
	text(&row.Country, in.Country, 120)
	text(&row.Note, in.Note, 4000)

	if in.ITControllerModel != nil {
		row.ITControllerModel = clampRunes(strings.ToUpper(strings.TrimSpace(*in.ITControllerModel)), 60)
	}
	if in.ImportLicenseNo != nil {
		row.ImportLicenseNo = clampRunes(strings.ToUpper(strings.TrimSpace(*in.ImportLicenseNo)), renewalLicenseNoMaxLen)
	}
	if in.ExportLicenseNo != nil {
		row.ExportLicenseNo = clampRunes(strings.ToUpper(strings.TrimSpace(*in.ExportLicenseNo)), renewalLicenseNoMaxLen)
	}

	if in.Total != nil {
		row.Total = renewalInt(*in.Total)
	}
	if in.Stock != nil {
		row.Stock = renewalInt(*in.Stock)
	}
	// REMAIN ต้องแยกว่า "กรอก 0" กับ "ไม่ได้กรอก" เพราะ 0 แปลว่านำออกหมดแล้ว
	if in.Remain != nil {
		row.Remain, row.HasRemain = renewalIntValue(*in.Remain)
	}

	dates := []struct {
		dst **time.Time
		src *string
		lbl string
	}{
		{&row.IssueDate, in.IssueDate, "วันที่ออกใบอนุญาต"},
		{&row.ExpireDate, in.ExpireDate, "วันหมดอายุ"},
		{&row.EmailDate, in.EmailDate, "วันที่ส่งอีเมล"},
		{&row.PaymentDate, in.PaymentDate, "วันที่จ่ายเงิน"},
		{&row.ReceivedDate, in.ReceivedDate, "วันที่รับเอกสาร"},
	}
	for _, d := range dates {
		if d.src == nil {
			continue
		}
		v := strings.TrimSpace(*d.src)
		if v == "" {
			*d.dst = nil
			continue
		}
		parsed := parseLicenseDate(v)
		if parsed == nil {
			return &renewalInputError{"รูปแบบ" + d.lbl + "ไม่ถูกต้อง: " + v}
		}
		*d.dst = parsed
	}
	return nil
}

type renewalInputError struct{ msg string }

func (e *renewalInputError) Error() string { return e.msg }

// UpdateLicenseRenewal: PATCH /license-renewal/:id
func UpdateLicenseRenewal(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}

	var row models.LicenseRenewal
	if err := config.DB.First(&row, id).Error; err != nil {
		c.JSON(404, gin.H{"message": "ไม่พบแถวนี้"})
		return
	}

	var in licenseRenewalInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลที่ส่งมาไม่ถูกต้อง"})
		return
	}

	// ค่าก่อนแก้ ใช้คิดว่าจำนวนบนใบขยับไปเท่าไหร่ และนำออกไปแล้วเท่าไหร่
	wasStock, wasRemain, wasHasRemain := row.Stock, row.Remain, row.HasRemain

	// ตัวเลขต้นทางของยอดคงเหลือขยับหรือไม่ (จำนวนบนใบ หรือการตั้งยอดคงเหลือครั้งแรก)
	// ใช้ตัดสินว่าต้องเดินยอดในประวัติการตัดสต็อกใหม่
	balancesNeedResync := false

	if err := applyRenewalInput(&row, in); err != nil {
		c.JSON(400, gin.H{"message": err.Error()})
		return
	}

	// ---- แก้จำนวนบนใบ (STOCK) ----
	//
	// ของเดิมช่องนี้แก้ไม่ได้เลย กรอกจำนวนผิดตั้งแต่วันเพิ่มใบก็ต้องลบใบแล้วเพิ่มใหม่
	// ซึ่งลบประวัติการตัดสต็อกของใบนั้นทิ้งไปด้วย ทั้งที่ของออกไปจริงแล้ว
	//
	// "นำออกไปแล้ว" คือส่วนต่างระหว่างจำนวนบนใบกับยอดคงเหลือ (STOCK - REMAIN)
	// ของที่ออกไปแล้วมี Invoice กำกับทุกครั้ง ตัวเลขนั้นจึงต้องไม่ขยับตามการแก้จำนวน
	// ยอดคงเหลือต้องเดินตามส่วนต่างแทน (60 → 70 นำออกแล้ว 3 → คงเหลือ 67)
	// ปล่อยค่าเดิมค้างไว้เท่ากับของเพิ่มมา 10 เครื่องแล้วหายไปเงียบ ๆ
	//
	// แก้ให้น้อยกว่าที่นำออกไปแล้วไม่ได้ ต้องไปยกเลิกรายการตัดสต็อกก่อน
	// ไม่งั้นยอดคงเหลือจะติดลบทั้งที่ไม่มีใครตัดอะไรเพิ่ม
	//
	// ไม่แตะเมื่อฟอร์มส่ง remain มาเองด้วย (การซิงก์ไฟล์ Excel) ไฟล์บอกมาทั้งคู่แล้ว
	if in.Stock != nil && in.Remain == nil && row.Stock != wasStock {
		if row.Stock < 0 {
			c.JSON(400, gin.H{"message": "จำนวนบนใบอนุญาตต้องไม่น้อยกว่า 0"})
			return
		}
		if wasHasRemain {
			used := wasStock - wasRemain
			if used < 0 {
				used = 0
			}
			if row.Stock < used {
				c.JSON(400, gin.H{"message": fmt.Sprintf(
					"แก้จำนวนเป็น %d เครื่องไม่ได้ ใบนี้นำออกไปแล้ว %d เครื่อง — ยกเลิกรายการตัดสต็อกก่อน",
					row.Stock, used)})
				return
			}
			row.Remain = row.Stock - used
			balancesNeedResync = true
		}
	}

	// ---- ตั้งยอดคงเหลือให้ใบเก่าที่ยังไม่เคยระบุไว้ ----
	//
	// ข้อมูลเก่าที่นำเข้ามาก่อนมีช่องนี้ คงเหลือเป็นค่าว่าง (แสดงเป็น —) ใบพวกนั้น
	// ตัดสต็อกไม่ได้เลย เพราะด่านตัดสต็อกปฏิเสธไว้ว่า "ใบนี้ไม่ได้ระบุยอดคงเหลือไว้"
	// จึงเปิดให้กรอกยอดตั้งต้นได้ครั้งเดียว หลังจากนั้นยอดจะเดินตามการตัดเองเหมือนใบอื่น
	//
	// กันไม่ให้เกินจำนวนบนใบ ไม่งั้นจะมีของที่ไม่เคยนำเข้าโผล่เข้าคลัง
	// และกันค่าติดลบ ซึ่งไม่มีความหมายในบริบทของยอดคงเหลือ
	if in.Remain != nil && !wasHasRemain && row.HasRemain {
		if row.Remain < 0 {
			c.JSON(400, gin.H{"message": "ยอดคงเหลือต้องไม่น้อยกว่า 0"})
			return
		}
		if row.Stock > 0 && row.Remain > row.Stock {
			c.JSON(400, gin.H{"message": fmt.Sprintf(
				"ยอดคงเหลือ %d เครื่องมากกว่าจำนวนบนใบ %d เครื่อง",
				row.Remain, row.Stock)})
			return
		}
		balancesNeedResync = true
	}

	// ไม่ติดธง ManualEntry อีกแล้ว
	//
	// ของเดิมติดธงไว้เพื่อกันแถวที่แก้ไม่ให้หายตอนอัปไฟล์ทับ แต่ผลข้างเคียงคือ
	// แถวนั้นรอดจากการล้าง แล้วไฟล์ก็ใส่แถวของตัวเองกลับมาอีกใบ กลายเป็นสองแถวเลขใบเดียวกัน
	// ซ้ำร้ายแถวที่ติดธงถูกดันไปท้ายสุด ระบบจึงถือว่ามันคือใบปัจจุบันของโซ่
	// ทั้งที่เป็นค่าเก่ากว่าไฟล์ ยอดคงเหลือและสถานะเลยเพี้ยนและทับถมทุกครั้งที่แก้
	//
	// การแก้ในระบบจะถูกเขียนทับเมื่ออัปไฟล์ชื่อเดิมที่มีแถวนี้อยู่ (ไฟล์ชนะ)

	if err := config.DB.Save(&row).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	// ---- ประวัติการตัดสต็อกต้องเดินยอดตามจำนวนใหม่ ----
	//
	// คอลัมน์ "คงเหลือ" ในแท็บประวัติคือยอดหลังตัดที่คิดจากจำนวนบนใบของวันนั้น
	// แก้จำนวน 60 → 65 แล้วไม่แตะประวัติ ยอดคงเหลือของใบจะเป็น 62 แต่ประวัติ
	// ยังเล่าว่าเหลือ 57 บรรทัดสุดท้ายจึงไม่ตรงกับยอดที่ทุกหน้าอ่าน
	// (ดู deduction_balance_sync.go)
	if balancesNeedResync {
		if err := resyncBranchDeductionBalances(config.DB, row); err != nil {
			c.JSON(500, gin.H{"message": err.Error()})
			return
		}
	}

	userID, name := lookupUserName(c)
	CreateAuditLog("LICENSE_RENEWAL", row.ID, "update", row.ImportLicenseNo, userID, name)

	rows := []models.LicenseRenewal{row}
	enrichLicenseRenewals(rows)
	c.JSON(200, gin.H{"row": rows[0], "message": "บันทึกแล้ว"})
}

// DeleteLicenseRenewal: DELETE /license-renewal/:id
func DeleteLicenseRenewal(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}

	var row models.LicenseRenewal
	if err := config.DB.First(&row, id).Error; err != nil {
		c.JSON(404, gin.H{"message": "ไม่พบแถวนี้"})
		return
	}
	// ลบเฉพาะฝั่งใบนำออก — ใบนำเข้าต้องไม่หายไปด้วย
	//
	// แถวนี้ถือข้อมูลสองฝั่งไว้ด้วยกัน ถ้าเป็นร่องรอยสุดท้ายของใบนำเข้านั้น
	// (ไม่มีแถวอื่นในทะเบียน และไม่มีเครื่องในบัญชีแสดงหมายเลขเครื่อง)
	// จะเก็บแถวไว้แล้วล้างเฉพาะฝั่งใบนำออก ไม่งั้นออกใบนำออกใบใหม่ใต้ใบนำเข้าเดิมไม่ได้อีก
	// ดู license_export_delete_keep_import.go
	deleted, kept, err := deleteExportLedgerRowsDB([]uint{uint(id)})
	if err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	userID, name := lookupUserName(c)
	detail := row.ImportLicenseNo
	msg := "ลบแถวแล้ว"
	if len(kept) > 0 {
		msg = "ลบใบอนุญาตนำออกแล้ว · เก็บใบอนุญาตนำเข้า " + strings.Join(kept, ", ") + " ไว้"
		detail += " (เก็บใบนำเข้าไว้ ล้างเฉพาะฝั่งใบนำออก)"
	}
	CreateAuditLog("LICENSE_RENEWAL", uint(id), "delete", detail, userID, name)

	c.JSON(200, gin.H{
		"message":       msg,
		"deleted":       deleted,
		"keptImportNos": kept,
	})
}
