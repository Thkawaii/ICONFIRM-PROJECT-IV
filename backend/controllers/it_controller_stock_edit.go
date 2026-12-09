package controllers

import (
	"fmt"
	"strconv"
	"strings"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// แก้ไขประวัติการตัดสต็อก IT Controller
//
// ของเดิมบันทึกไปแล้วแก้ไม่ได้เลย ทำได้อย่างเดียวคือกดยกเลิกรายการ (คืนยอด แล้วลบ
// ประวัติทิ้ง) แล้วบันทึกใหม่ทั้งใบ ซึ่งแปลว่าพิมพ์เลขที่ Invoice ผิดตัวเดียว
// ก็ต้องลบของจริงออกจากประวัติ แล้วไล่พิมพ์หมายเลขเครื่องทั้งชุดใหม่
// ประวัติที่เหลืออยู่ก็จะไม่ตรงกับความจริงว่าตัดไปตอนไหน (CreatedAt เปลี่ยนตามการลบ)
//
// ตรงนี้จึงให้แก้ได้ 4 ช่องที่คนพิมพ์ผิดได้จริง:
//
//	เลขที่ Invoice · วันที่ Invoice · จำนวนที่ใช้ · หมายเลขเครื่อง
//
// สิ่งที่ "ไม่" ให้แก้: ใบที่ถูกตัด (RenewalID) และยอดก่อน/หลังตัดที่บันทึกไว้ตอนนั้น
// ย้ายรายการไปใบอื่นต้องยกเลิกแล้วบันทึกใหม่ เพราะเป็นการคืนยอดใบหนึ่งไปตัดอีกใบ
// ซึ่งคนละเรื่องกับการแก้คำที่พิมพ์ผิด
//
// ---------------------------------------------------------------------------
// ยอดคงเหลือเมื่อจำนวนเปลี่ยน
//
// ยอดจริงอยู่ที่ license_renewals.remain การแก้จำนวนจาก 3 เป็น 5 ต้องหักเพิ่ม 2
// ไม่ใช่เขียน remain ทับด้วยตัวเลขที่คำนวณจากยอดที่บันทึกไว้ตอนนั้น (BalanceBefore)
// เพราะหลังจากนั้นอาจมีคนตัดรายการอื่นไปแล้วหลายครั้ง ถ้าเขียนทับ ยอดจะถอยเวลา
// กลับไปก่อนรายการเหล่านั้น
//
// จึงอ่าน remain สด ๆ ในธุรกรรม แล้วขยับด้วย "ส่วนต่าง" เท่านั้น
// และอัปเดต BalanceBefore / BalanceAfter ของแถวนี้ให้สอดคล้องกับยอดจริงหลังแก้
//
// และขยับทั้งสาย ไม่ใช่แถวเดียว — ใบที่ถูกตัดอาจถูกต่ออายุไปแล้วหลายรอบ
// การต่ออายุยกยอดคงเหลือไปตั้งต้นใบใหม่ ยอดที่ใช้งานจริงจึงอยู่ที่ใบล่าสุด
// ถ้าขยับแค่ใบที่ถูกตัด การแก้จะไม่มีผลกับยอดที่ทุกหน้าอ่าน
// (ดู renewal_branch_remain.go)
// ---------------------------------------------------------------------------

// itDeductEditInput = ฟอร์มแก้ไขประวัติการตัดสต็อก
//
// ทุกช่องเป็น pointer เพื่อแยก "ไม่ได้ส่งมา" ออกจาก "ส่งค่าว่างมา"
// ส่งมาเฉพาะช่องที่แก้ ช่องที่ไม่ส่งจะคงค่าเดิมไว้
type itDeductEditInput struct {
	InvoiceNo   *string   `json:"invoiceNo"`
	InvoiceDate *string   `json:"invoiceDate"`
	Qty         *int      `json:"qty"`
	Units       *[]string `json:"units"`
	Remark      *string   `json:"remark"`
}

// UpdateITControllerDeduction: PATCH /it-controller/deductions/:id
func UpdateITControllerDeduction(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}

	var in itDeductEditInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลที่ส่งมาไม่ถูกต้อง"})
		return
	}

	userID, userName := lookupUserName(c)
	var saved models.ITControllerDeduction

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		var row models.ITControllerDeduction
		if err := tx.First(&row, id).Error; err != nil {
			return &renewalInputError{"ไม่พบรายการตัดสต็อกนี้"}
		}

		// ---- เลขที่ Invoice ----
		if in.InvoiceNo != nil {
			v := clampRunes(strings.TrimSpace(*in.InvoiceNo), 60)
			if v == "" {
				return &renewalInputError{"กรุณากรอกเลขที่ Invoice"}
			}
			row.InvoiceNo = v
		}

		// ---- วันที่ Invoice ----
		if in.InvoiceDate != nil {
			d := parseLicenseDate(strings.TrimSpace(*in.InvoiceDate))
			if d == nil {
				return &renewalInputError{"กรุณากรอกวันที่ Invoice ให้ถูกต้อง"}
			}
			row.InvoiceDate = d
		}

		if in.Remark != nil {
			row.Remark = clampRunes(strings.TrimSpace(*in.Remark), 500)
		}

		// ---- หมายเลขเครื่อง ----
		//
		// เลขซ้ำในรายการที่ส่งมานับเป็นเครื่องเดียว เหมือนตอนบันทึกครั้งแรก
		// ไม่งั้นจำนวนที่ตัดจะเกินของจริง
		units := decodeUnits(row.UnitsJSON)
		unitsChanged := false
		if in.Units != nil {
			cleaned := make([]string, 0, len(*in.Units))
			seen := map[string]bool{}
			for _, u := range *in.Units {
				u = strings.TrimSpace(u)
				key := NormalizeCodeValue(u)
				if u == "" || seen[key] {
					continue
				}
				seen[key] = true
				cleaned = append(cleaned, u)
			}
			units = cleaned
			unitsChanged = true
		}

		// ---- จำนวนที่ใช้ ----
		//
		// คิดแบบเดียวกับตอนบันทึกครั้งแรก: ระบุหมายเลขเครื่องไว้ จำนวนเท่ากับจำนวนเครื่อง
		// เสมอ (รายการเครื่องคือหลักฐานว่าตัวไหนออกไป) ไม่ได้ระบุเลยถึงใช้ตัวเลขที่กรอก
		newQty := row.Qty
		switch {
		case len(units) > 0:
			newQty = len(units)
		case in.Qty != nil:
			newQty = *in.Qty
		case unitsChanged:
			// ลบหมายเลขเครื่องออกหมดโดยไม่ได้ส่งจำนวนมาด้วย — คงจำนวนเดิมไว้
			newQty = row.Qty
		}
		if newQty <= 0 {
			return &renewalInputError{"กรุณาระบุจำนวนที่ตัดให้มากกว่า 0"}
		}

		// ---- เครื่องตัวเดียวออกไปได้ครั้งเดียว ----
		//
		// ตรวจชนกับ "รายการอื่น" เท่านั้น เลขเดิมของแถวนี้เองไม่ใช่การชน
		if unitsChanged && len(units) > 0 {
			var hist []models.ITControllerDeduction
			if err := tx.Find(&hist).Error; err != nil {
				return err
			}
			taken := map[string]string{}
			for i := range hist {
				if hist[i].ID == row.ID {
					continue
				}
				for _, no := range decodeUnits(hist[i].UnitsJSON) {
					taken[NormalizeCodeValue(no)] = hist[i].InvoiceNo
				}
			}
			for _, u := range units {
				if inv, dup := taken[NormalizeCodeValue(u)]; dup {
					return &renewalInputError{"เครื่อง " + u + " ถูกตัดไปแล้วกับ Invoice " + inv}
				}
			}
		}
		if unitsChanged {
			row.UnitsJSON = encodeUnits(units)
		}

		// ---- ขยับยอดคงเหลือด้วยส่วนต่าง ----
		delta := newQty - row.Qty
		if delta != 0 {
			var lic models.LicenseRenewal
			if err := tx.First(&lic, row.RenewalID).Error; err == nil && lic.HasRemain {
				// ขยับทั้งสาย: ใบที่ถูกตัด และทุกใบที่ต่อจากใบนั้น
				//
				// ใบที่ตัดไปอาจถูกต่ออายุไปแล้วหลายรอบ ยอดที่ทุกหน้าอ่านคือยอดของ
				// ใบล่าสุด ขยับแถวเดียวจะเท่ากับแก้แล้วไม่มีผลกับยอดที่ใช้งานจริง
				chain, err := branchRenewalsFrom(tx, lic)
				if err != nil {
					return err
				}
				if room, ok := branchRemainRoom(chain); ok && delta > room {
					return &renewalInputError{fmt.Sprintf(
						"แก้เป็น %d เครื่อง แต่ใบนี้เหลือให้ตัดอีกแค่ %d เครื่อง",
						newQty, room+row.Qty)}
				}
				if err := applyBranchRemainDelta(tx, chain, delta); err != nil {
					return err
				}

				// คืนยอดเกินกว่ายอดตั้งต้นไม่ได้ ใบที่ STOCK 60 จะมี remain 61 ไม่ได้
				after := lic.Remain - delta
				if after < 0 {
					after = 0
				}
				if lic.Stock > 0 && after > lic.Stock {
					after = lic.Stock
				}
				// ยอดก่อน/หลังตัดของแถวนี้ต้องเล่าเรื่องเดียวกับยอดจริงหลังแก้
				row.BalanceBefore = after + newQty
				row.BalanceAfter = after
			} else {
				// ใบต้นทางถูกลบไปแล้ว หรือไม่ได้ระบุยอดคงเหลือไว้ — ไม่มียอดให้ขยับ
				// แก้เฉพาะตัวเลขในประวัติ และเลื่อน BalanceAfter ตามส่วนต่าง
				row.BalanceAfter -= delta
			}
		}
		row.Qty = newQty

		if err := tx.Save(&row).Error; err != nil {
			return err
		}

		// แก้จำนวนที่ใช้แล้ว แถวที่อยู่ถัดลงไปในประวัติต้องเดินยอดใหม่ด้วย
		// ไม่ใช่แค่แถวนี้ — ยอดคงเหลือในประวัติไล่ต่อกันลงมาเป็นทอด ๆ
		// แก้รายการกลางตารางจาก 3 เป็น 5 แล้วแตะแถวเดียว ยอดข้างล่างจะเพี้ยนทั้งแถบ
		return resyncDeductionBalancesByRenewalID(tx, row.RenewalID)
	})
	if err != nil {
		if _, ok := err.(*renewalInputError); ok {
			c.JSON(400, gin.H{"message": err.Error()})
			return
		}
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	if err := config.DB.First(&saved, id).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("IT_CONTROLLER_DEDUCTION", saved.ID, "edit",
		fmt.Sprintf("%s %s -%d", saved.ExportLicenseNo, saved.InvoiceNo, saved.Qty), userID, userName)

	c.JSON(200, gin.H{"row": saved, "message": "แก้ไขรายการตัดสต็อกแล้ว"})
}
