package controllers

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// Stock IT Controller — ยอดคงเหลือ และการตัดสต็อกตาม Invoice
//
// ยอดคงเหลือไม่ได้เก็บแยกตาราง แต่อ่านจาก license_renewals ของใบนำออกแต่ละใบ
// (STOCK = จำนวนเริ่มต้น, REMAIN = คงเหลือ) ซึ่งเป็นตัวเลขชุดเดียวกับที่หน้า
// ใบอนุญาตนำออกใช้ ถ้าแยกเก็บอีกที่ วันหนึ่งสองที่จะไม่ตรงกันแล้วไม่มีใครรู้ว่าอันไหนถูก
//
// การตัดสต็อกทำสองอย่างในธุรกรรมเดียว: ลด REMAIN ของใบนั้น และบันทึกประวัติไว้
// ถ้าอย่างใดอย่างหนึ่งพลาด ต้องไม่เกิดอะไรขึ้นเลย ไม่งั้นยอดกับประวัติจะเพี้ยนคนละทาง
//
// ไม่ได้แตะเงื่อนไขหน้างานของ WH / MFG — นี่เป็นช่องทางบันทึกฝั่ง LOG เท่านั้น
// ---------------------------------------------------------------------------

// itStockRow = 1 บรรทัดในตารางคงเหลือ
type itStockRow struct {
	ID              uint   `json:"id"`
	ITControllerNo  string `json:"itControllerNo"`
	ImportLicenseNo string `json:"importLicenseNo"`
	ExportLicenseNo string `json:"exportLicenseNo"`
	Country         string `json:"country"`

	Total  int `json:"total"`  // จำนวนเริ่มต้น
	Used   int `json:"used"`   // ใช้ไปแล้ว
	Remain int `json:"remain"` // คงเหลือ

	// Status = ปกติ / ใกล้หมด / หมดแล้ว — ดูจากสัดส่วนที่เหลือ ไม่ใช่วันหมดอายุ
	Status string `json:"status"`

	ExpireDate *time.Time `json:"expireDate,omitempty"`

	// UpdatedAt = แถวนี้ถูกบันทึกหรือแก้ครั้งล่าสุดเมื่อไหร่
	//
	// ตัดหรือคืนสต็อกไปแก้ remain ของแถวนี้ เวลาจึงขยับทุกครั้งที่มีความเคลื่อนไหว
	// หน้าเว็บใช้ค่านี้ดันรายการที่เพิ่งตัดขึ้นหน้าแรก
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`

	// ChainIDs = id ของทุกใบในสายเดียวกัน รวมใบเก่าที่ถูกต่ออายุไปแล้ว
	//
	// ตารางนี้แสดงใบล่าสุดของแต่ละสายใบเดียว แต่ประวัติการตัดสต็อกผูกอยู่กับ
	// "ใบที่ถูกตัด" ซึ่งอาจเป็นใบแรกของสายที่ต่อมาแล้วหลายรอบ
	// หน้าเว็บต้องใช้ชุด id นี้กรองประวัติ ไม่งั้นของที่ตัดก่อนต่ออายุจะหายไปทั้งก้อน
	ChainIDs []uint `json:"chainIds,omitempty"`
}

const (
	itStockOK       = "OK"  // ปกติ
	itStockLow      = "LOW" // ใกล้หมด
	itStockOut      = "OUT" // หมดแล้ว
	itStockLowRatio = 0.2   // เหลือไม่เกิน 20% ของยอดตั้งต้น = ใกล้หมด
	itStockLowFloor = 2     // หรือเหลือไม่เกิน 2 เครื่อง สำหรับใบที่ยอดตั้งต้นน้อย
)

// itStockStatus: ใบนี้ยังพอใช้ไหม
//
// ใช้ทั้งสัดส่วนและจำนวนขั้นต่ำ เพราะใบที่ตั้งต้น 5 เครื่อง เหลือ 1 เครื่อง
// คิดเป็น 20% พอดี แต่ของจริงคือใกล้หมดมากแล้ว
func itStockStatus(total, remain int) string {
	if remain <= 0 {
		return itStockOut
	}
	if total > 0 && float64(remain) <= float64(total)*itStockLowRatio {
		return itStockLow
	}
	if remain <= itStockLowFloor {
		return itStockLow
	}
	return itStockOK
}

// itStockRows: แปลงแถวต่ออายุเป็นบรรทัดในตารางคงเหลือ
//
// เอาเฉพาะใบที่ "มีของให้ตัด" คือกรอกช่อง REMAIN ไว้
// ใบที่ไม่ได้กรอก แปลว่าไฟล์ไม่ได้บอกยอด จะเอามานับรวมไม่ได้
func itStockRows(list []models.LicenseRenewal) []itStockRow {
	out := make([]itStockRow, 0, len(list))
	for i := range list {
		r := list[i]
		if !r.HasRemain {
			continue
		}
		used := r.Stock - r.Remain
		if used < 0 {
			used = 0
		}
		row := itStockRow{
			ID:              r.ID,
			ITControllerNo:  strings.TrimSpace(r.ITControllerModel),
			ImportLicenseNo: r.ImportLicenseNo,
			ExportLicenseNo: r.ExportLicenseNo,
			Country:         r.Country,
			Total:           r.Stock,
			Used:            used,
			Remain:          r.Remain,
			Status:          itStockStatus(r.Stock, r.Remain),
			ExpireDate:      r.ExpireDate,
		}
		// เอาค่าที่ใหม่กว่าระหว่างวันแก้ล่าสุดกับวันอัปโหลด
		// แถวเก่าที่บันทึกไว้ก่อนมีคอลัมน์ updated_at จะมีแต่วันอัปโหลด
		for _, t := range []time.Time{r.UpdatedAt, r.UploadDate} {
			if t.IsZero() {
				continue
			}
			if row.UpdatedAt == nil || t.After(*row.UpdatedAt) {
				v := t
				row.UpdatedAt = &v
			}
		}
		out = append(out, row)
	}
	// เพิ่งตัดหรือเพิ่งคืนสต็อก ขึ้นก่อนเสมอ ใหม่ไปเก่า
	//
	// เทียบเป็นนาที ไม่ใช่เป็นมิลลิวินาที เพราะแถวที่มาจากไฟล์อัปเดียวกัน
	// ต่างกันเสี้ยววินาทีตามลำดับที่เขียนลงฐานข้อมูล ถ้าเทียบละเอียดกว่านี้
	// ลำดับสำรอง (เลข IT Controller / เลขใบนำออก) จะไม่มีโอกาสได้ทำงานเลย
	sort.SliceStable(out, func(i, j int) bool {
		ti, tj := touchMinute(out[i].UpdatedAt), touchMinute(out[j].UpdatedAt)
		if ti != tj {
			return ti > tj
		}
		if out[i].ITControllerNo != out[j].ITControllerNo {
			return out[i].ITControllerNo < out[j].ITControllerNo
		}
		return out[i].ExportLicenseNo < out[j].ExportLicenseNo
	})
	return out
}

// GetITControllerStock: GET /it-controller/stock
//
// คืนทั้งรายการคงเหลือและยอดสรุปสามตัวบนหัวหน้า ยิงรอบเดียวจบ
// ถ้าให้หน้าเว็บบวกเองจากรายการที่กรองแล้ว ยอดสรุปจะเปลี่ยนตามตัวกรอง
// ซึ่งไม่ใช่สิ่งที่คนอ่านยอดรวมต้องการ
func GetITControllerStock(c *gin.Context) {
	var list []models.LicenseRenewal
	if err := config.DB.Find(&list).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}
	// ใบที่ต่ออายุแล้วเหลือแถวเดียว เหมือนที่ไฟล์ส่งออกทำ
	//
	// ใบเดิมยังถือ remain ค้างไว้ในชีต นับทั้งสองแถวแล้วสายที่ต่ออายุไปแล้ว
	// จะมียอดเป็นสองเท่า ทั้งในตารางและในยอดสรุปสามตัวบนหัวหน้า
	rows := itStockRows(currentRenewalsOnly(list))

	// ติด id ของทั้งสายไปกับแต่ละบรรทัด ประวัติการตัดของใบเก่าในสายจะได้ตามมาด้วย
	chains := renewalChainIDs(list)
	for i := range rows {
		rows[i].ChainIDs = chains[rows[i].ID]
	}

	total, used, remain := 0, 0, 0
	for i := range rows {
		total += rows[i].Total
		used += rows[i].Used
		remain += rows[i].Remain
	}

	c.JSON(200, gin.H{
		"rows": rows,
		"summary": gin.H{
			"total":  total,
			"used":   used,
			"remain": remain,
		},
	})
}

// GetITControllerDeductions: GET /it-controller/deductions
//
// ประวัติการตัดสต็อก เรียงใหม่สุดขึ้นก่อน เพราะคนเปิดมาดูว่า "เมื่อกี้ใครตัดอะไรไป"
func GetITControllerDeductions(c *gin.Context) {
	var rows []models.ITControllerDeduction
	q := config.DB.Order("created_at DESC").Order("id DESC")
	if err := q.Find(&rows).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}
	c.JSON(200, gin.H{"rows": rows})
}

// itDeductInput = ฟอร์มบันทึกการตัดสต็อก
type itDeductInput struct {
	RenewalID   uint   `json:"renewalId"`
	InvoiceNo   string `json:"invoiceNo"`
	InvoiceDate string `json:"invoiceDate"`
	Remark      string `json:"remark"`

	// Units = หมายเลขเครื่องที่ระบบหาเจอจากเลขที่ Invoice
	//
	// มีมาเมื่อไหร่ จำนวนที่ตัดจะเท่ากับจำนวนเครื่องในนี้เสมอ ไม่ใช้ Qty
	// เพราะรายการเครื่องคือหลักฐานว่าตัวไหนออกไปแล้วบ้าง
	Units []string `json:"units"`

	// Qty = จำนวนที่คนกรอกเอง ใช้เฉพาะตอนไม่มีรายการเครื่องส่งมา
	//
	// เกิดได้สองกรณี: Invoice นั้นยังไม่มีบันทึกการจ่ายในระบบ
	// หรือคนแก้ตัวเลขที่ระบบคำนวณให้ ซึ่งแปลว่าเลขที่ส่งมาไม่ตรงกับรายการเครื่องแล้ว
	// กรณีนั้นบันทึกแค่จำนวน ไม่ผูกหมายเลขเครื่อง จะได้ไม่อ้างว่าเครื่องตัวไหนออกไป
	Qty int `json:"qty"`
}

// CreateITControllerDeduction: POST /it-controller/deductions
//
// ตัดยอดและบันทึกประวัติในธุรกรรมเดียว
//
// อ่านยอดคงเหลือใหม่ "ภายในธุรกรรม" ไม่ใช้ค่าที่หน้าเว็บส่งมา เพราะระหว่างที่คนกรอกฟอร์ม
// อาจมีคนอื่นตัดไปก่อนแล้ว ถ้าเชื่อค่าบนจอ ยอดจะติดลบโดยไม่มีใครรู้
func CreateITControllerDeduction(c *gin.Context) {
	var in itDeductInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลที่ส่งมาไม่ถูกต้อง"})
		return
	}

	invoiceNo := clampRunes(strings.TrimSpace(in.InvoiceNo), 60)
	if invoiceNo == "" {
		c.JSON(400, gin.H{"message": "กรุณากรอกเลขที่ Invoice"})
		return
	}
	if in.RenewalID == 0 {
		c.JSON(400, gin.H{"message": "กรุณาเลือกใบอนุญาตนำออกที่จะตัด"})
		return
	}

	// เลขซ้ำในรายการที่ส่งมาต้องนับเป็นเครื่องเดียว ไม่งั้นยอดตัดจะเกินของจริง
	units := make([]string, 0, len(in.Units))
	seen := map[string]bool{}
	for _, u := range in.Units {
		u = strings.TrimSpace(u)
		key := NormalizeCodeValue(u)
		if u == "" || seen[key] {
			continue
		}
		seen[key] = true
		units = append(units, u)
	}
	qty := len(units)
	if qty == 0 {
		qty = in.Qty
	}
	if qty <= 0 {
		c.JSON(400, gin.H{"message": "กรุณาระบุจำนวนที่ตัดให้มากกว่า 0"})
		return
	}
	invoiceDate := parseLicenseDate(strings.TrimSpace(in.InvoiceDate))
	if invoiceDate == nil {
		c.JSON(400, gin.H{"message": "กรุณากรอกวันที่ Invoice ให้ถูกต้อง"})
		return
	}

	userID, userName := lookupUserName(c)
	var saved models.ITControllerDeduction

	err := config.DB.Transaction(func(tx *gorm.DB) error {
		var row models.LicenseRenewal
		if err := tx.First(&row, in.RenewalID).Error; err != nil {
			return &renewalInputError{"ไม่พบใบอนุญาตนำออกที่จะตัดสต็อก"}
		}
		if !row.HasRemain {
			return &renewalInputError{"ใบนี้ไม่ได้ระบุยอดคงเหลือไว้ จึงตัดสต็อกไม่ได้"}
		}
		if qty > row.Remain {
			return &renewalInputError{fmt.Sprintf("เลือกมา %d เครื่อง แต่เหลืออยู่ %d เครื่อง", qty, row.Remain)}
		}

		// เครื่องหนึ่งตัวออกไปได้ครั้งเดียว ถ้าซ้ำแปลว่ามีคนตัดไปแล้วระหว่างที่กรอกฟอร์ม
		// ตรวจในธุรกรรม ไม่ใช่ตอนโหลดหน้า เพราะสองคนอาจกดพร้อมกัน
		var hist []models.ITControllerDeduction
		if err := tx.Find(&hist).Error; err != nil {
			return err
		}
		taken := map[string]string{}
		for i := range hist {
			for _, no := range decodeUnits(hist[i].UnitsJSON) {
				taken[NormalizeCodeValue(no)] = hist[i].InvoiceNo
			}
		}
		for _, u := range units {
			if inv, dup := taken[NormalizeCodeValue(u)]; dup {
				return &renewalInputError{"เครื่อง " + u + " ถูกตัดไปแล้วกับ Invoice " + inv}
			}
		}

		before := row.Remain
		after := before - qty
		if err := tx.Model(&models.LicenseRenewal{}).
			Where("id = ?", row.ID).
			Update("remain", after).Error; err != nil {
			return err
		}

		saved = models.ITControllerDeduction{
			RenewalID:       row.ID,
			ITControllerNo:  strings.TrimSpace(row.ITControllerModel),
			ImportLicenseNo: row.ImportLicenseNo,
			ExportLicenseNo: row.ExportLicenseNo,
			Country:         row.Country,
			InvoiceNo:       invoiceNo,
			InvoiceDate:     invoiceDate,
			Qty:             qty,
			BalanceBefore:   before,
			BalanceAfter:    after,
			UnitsJSON:       encodeUnits(units),
			Remark:          clampRunes(strings.TrimSpace(in.Remark), 500),
			UserID:          userID,
			UserName:        userName,
		}
		return tx.Create(&saved).Error
	})
	if err != nil {
		if _, ok := err.(*renewalInputError); ok {
			c.JSON(400, gin.H{"message": err.Error()})
			return
		}
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("IT_CONTROLLER_DEDUCTION", saved.ID, "deduct",
		fmt.Sprintf("%s -%d", saved.ExportLicenseNo, saved.Qty), userID, userName)

	c.JSON(200, gin.H{"row": saved, "message": "บันทึกการตัดสต็อกแล้ว"})
}

// DeleteITControllerDeduction: DELETE /it-controller/deductions/:id
//
// ยกเลิกรายการตัด = คืนยอดกลับเข้าใบเดิม แล้วลบประวัติแถวนั้น
// ทำในธุรกรรมเดียวกันด้วยเหตุผลเดียวกับตอนตัด
func DeleteITControllerDeduction(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}
	userID, userName := lookupUserName(c)

	var removed models.ITControllerDeduction
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&removed, id).Error; err != nil {
			return &renewalInputError{"ไม่พบรายการตัดสต็อกนี้"}
		}
		// คืนยอดเฉพาะเมื่อใบต้นทางยังอยู่ ถ้าใบถูกลบไปแล้วก็ลบแค่ประวัติ
		//
		// คืนให้ทั้งสาย ไม่ใช่แค่ใบที่ถูกตัด เพราะถ้าใบนั้นถูกต่ออายุไปแล้ว
		// ยอดที่ทุกหน้าอ่านคือยอดของใบล่าสุด คืนแถวเดียวจะไม่มีใครเห็นว่าของกลับมา
		var row models.LicenseRenewal
		if err := tx.First(&row, removed.RenewalID).Error; err == nil && row.HasRemain {
			chain, err := branchRenewalsFrom(tx, row)
			if err != nil {
				return err
			}
			if err := applyBranchRemainDelta(tx, chain, -removed.Qty); err != nil {
				return err
			}
		}
		if err := tx.Delete(&models.ITControllerDeduction{}, id).Error; err != nil {
			return err
		}
		// รายการที่เหลือต้องเดินยอดใหม่ ไม่งั้นแถวที่อยู่ถัดลงไปยังหักยอดของ
		// รายการที่เพิ่งถูกลบอยู่ ทั้งที่ของกลับเข้าใบไปแล้ว
		return resyncDeductionBalancesByRenewalID(tx, removed.RenewalID)
	})
	if err != nil {
		if _, ok := err.(*renewalInputError); ok {
			c.JSON(404, gin.H{"message": err.Error()})
			return
		}
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("IT_CONTROLLER_DEDUCTION", uint(id), "undo",
		fmt.Sprintf("%s +%d", removed.ExportLicenseNo, removed.Qty), userID, userName)

	c.JSON(200, gin.H{"message": "ยกเลิกรายการตัดสต็อกแล้ว"})
}

// ---------------------------------------------------------------------------
// รายงาน IT Controller (Excel)
//
// 1 บรรทัด = IT Controller 1 เครื่อง ไม่ใช่ 1 ใบอนุญาต
//
// เครื่องที่ถูกใช้ไปแล้วกางออกมาจากประวัติการตัด ใบละกี่เครื่องก็กี่บรรทัด
// พร้อมเลข Invoice และวันที่ของครั้งนั้น จึงตามย้อนหลังได้ว่าเครื่องไหนออกไปกับ Invoice ใบไหน
// ส่วนที่ยังไม่ได้ใช้ กางจากยอดคงเหลือ บรรทัดละเครื่อง ช่อง Invoice เว้นว่าง
//
// นับจำนวนบรรทัดที่สถานะ "ยังไม่ได้ใช้" ก็คือของที่เหลือทั้งคลัง
// ซึ่งเป็นสิ่งที่คนเปิดไฟล์นี้ต้องการรู้
// ---------------------------------------------------------------------------

// itReportRow = 1 เครื่อง
type itReportRow struct {
	ITControllerNo  string
	ImportLicenseNo string
	Country         string
	ExportLicenseNo string
	InvoiceNo       string
	InvoiceDate     string
	Status          string
}

const (
	itUsedLabel   = "ใช้แล้ว"
	itUnusedLabel = "ยังไม่ได้ใช้"
)

// buildITControllerReport: กางทุกเครื่องออกมาเป็นบรรทัด
//
// เรียงให้ของชุดเดียวกันอยู่ติดกัน และภายในชุดเอา "ใช้แล้ว" ขึ้นก่อน
// คนจะได้เห็นประวัติไล่ลงมาแล้วจบด้วยของที่ยังเหลือ
func buildITControllerReport(
	stock []itStockRow,
	hist []models.ITControllerDeduction,
	items []models.LicenseItem,
) []itReportRow {

	byRenewal := map[uint][]models.ITControllerDeduction{}
	for _, h := range hist {
		byRenewal[h.RenewalID] = append(byRenewal[h.RenewalID], h)
	}

	// เครื่องที่ถูกตัดไปแล้ว ไม่ว่าจะตัดกับใบไหน
	//
	// ใช้กันไม่ให้เครื่องตัวเดียวโผล่สองแถว คือแถว "ใช้แล้ว" ของใบที่ตัดไป
	// กับแถว "ยังไม่ได้ใช้" ของสายที่มันสังกัดอยู่
	issued := map[string]bool{}
	for _, h := range hist {
		for _, no := range decodeUnits(h.UnitsJSON) {
			if key := NormalizeCodeValue(no); key != "" {
				issued[key] = true
			}
		}
	}

	free := freeMachinesByBranch(items, stock, issued)

	var out []itReportRow
	for _, s := range stock {
		list := byRenewal[s.ID]
		// ตัดครั้งเก่าขึ้นก่อน ประวัติจะได้อ่านไล่ตามเวลาจริง
		sort.SliceStable(list, func(i, j int) bool {
			ti, tj := list[i].InvoiceDate, list[j].InvoiceDate
			if ti != nil && tj != nil && !ti.Equal(*tj) {
				return ti.Before(*tj)
			}
			return list[i].ID < list[j].ID
		})

		for _, h := range list {
			date := ""
			if h.InvoiceDate != nil {
				date = h.InvoiceDate.Format("2006-01-02")
			}

			// ตั้งแต่เก็บหมายเลขเครื่องแล้ว บรรทัดนี้บอกได้ว่าเครื่องตัวไหนออกไปจริง
			// แถวเก่าที่บันทึกก่อนหน้านั้นไม่มีเลข ใช้ชื่อรุ่นของใบแทนเหมือนเดิม
			nos := decodeUnits(h.UnitsJSON)
			for n := 0; n < h.Qty; n++ {
				no := s.ITControllerNo
				if n < len(nos) {
					no = nos[n]
				}
				out = append(out, itReportRow{
					ITControllerNo:  no,
					ImportLicenseNo: s.ImportLicenseNo,
					Country:         s.Country,
					ExportLicenseNo: s.ExportLicenseNo,
					InvoiceNo:       h.InvoiceNo,
					InvoiceDate:     date,
					Status:          itUsedLabel,
				})
			}
		}

		// แถวที่ยังไม่ได้ใช้ — เติมหมายเลขเครื่องจริงจากทะเบียน
		//
		// ของเดิมใส่ s.ITControllerNo ซึ่งอ่านจากคอลัมน์รุ่นในชีตต่ออายุ
		// ใบที่ไม่ได้กรอกคอลัมน์นั้น (ซึ่งคือเกือบทุกใบ) จึงได้ช่องว่าง
		// ไฟล์ที่ส่งออกมาเลยมีแถวที่ไม่รู้ว่าเป็นเครื่องตัวไหน
		key := reportBranchKey(s.ImportLicenseNo, s.Country)
		for n := 0; n < s.Remain; n++ {
			no := s.ITControllerNo
			if len(free[key]) > 0 {
				no = free[key][0]
				free[key] = free[key][1:]
			}
			out = append(out, itReportRow{
				ITControllerNo:  no,
				ImportLicenseNo: s.ImportLicenseNo,
				Country:         s.Country,
				ExportLicenseNo: s.ExportLicenseNo,
				Status:          itUnusedLabel,
			})
		}
	}
	return out
}

// freeMachinesByBranch: เครื่องที่ยังไม่ถูกตัด แยกตามสาย (ใบนำเข้า + ประเทศ)
//
// เครื่องรู้ประเทศปลายทางของตัวเองจากทะเบียน จึงจับคู่กับสายด้วยประเทศ
// ใบนำเข้าที่มีสายเดียวไม่ต้องดูประเทศเลย เครื่องทุกตัวของใบนั้นอยู่สายนั้น
// (ทะเบียนเก่าบางไฟล์ไม่ได้กรอกประเทศรายเครื่อง ถ้ายืนยันว่าต้องตรงจะไม่เหลือเครื่องเลย)
func freeMachinesByBranch(
	items []models.LicenseItem,
	stock []itStockRow,
	issued map[string]bool,
) map[string][]string {

	// ใบนำเข้าใบนี้มีกี่สาย และสายเดียวนั้นคือสายไหน
	branchesOf := map[string][]string{}
	for _, s := range stock {
		lic := NormalizeCodeValue(s.ImportLicenseNo)
		key := reportBranchKey(s.ImportLicenseNo, s.Country)
		seen := false
		for _, k := range branchesOf[lic] {
			if k == key {
				seen = true
				break
			}
		}
		if !seen {
			branchesOf[lic] = append(branchesOf[lic], key)
		}
	}

	out := map[string][]string{}
	for i := range items {
		no := strings.TrimSpace(items[i].MachineNo)
		if no == "" || issued[NormalizeCodeValue(no)] {
			continue
		}
		lic := NormalizeCodeValue(items[i].LicenseNo)
		keys := branchesOf[lic]
		if len(keys) == 0 {
			continue
		}

		key := reportBranchKey(items[i].LicenseNo, items[i].ExportCountry)
		hit := false
		for _, k := range keys {
			if k == key {
				hit = true
				break
			}
		}
		if !hit {
			// ไม่รู้ว่าเครื่องตัวนี้อยู่สายไหน — ลงให้สายเดียวได้ก็ต่อเมื่อใบนี้มีสายเดียว
			if len(keys) != 1 {
				continue
			}
			key = keys[0]
		}
		out[key] = append(out[key], no)
	}
	return out
}

// reportBranchKey: คีย์ของหนึ่งสายในรายงาน = ใบนำเข้า + ประเทศ
func reportBranchKey(importNo, country string) string {
	return NormalizeCodeValue(importNo) + "\x00" + ledgerCountryKey(country)
}

// currentRenewalsOnly: เก็บเฉพาะใบล่าสุดของแต่ละสาย
//
// ใบที่ต่ออายุแล้วจะมีสองแถวในชีต คือใบเดิมกับใบใหม่ ถ้านับทั้งสองแถว
// สายที่ต่ออายุไปแล้วจะมีจำนวนเครื่องเป็นสองเท่าในไฟล์ที่ส่งออก
// (ใบเดิมยังถือ remain ค้างไว้ หน้าเว็บไม่แสดงเพราะมันหยิบใบล่าสุดมาแสดงอยู่แล้ว)
func currentRenewalsOnly(list []models.LicenseRenewal) []models.LicenseRenewal {
	byLicense := map[string][]models.LicenseRenewal{}
	var order []string
	for i := range list {
		key := NormalizeCodeValue(list[i].ImportLicenseNo)
		if _, seen := byLicense[key]; !seen {
			order = append(order, key)
		}
		byLicense[key] = append(byLicense[key], list[i])
	}

	out := make([]models.LicenseRenewal, 0, len(list))
	for _, key := range order {
		rows := byLicense[key]
		for _, b := range ledgerBranchList(rows) {
			branch := ledgerPick(rows, b.Index)
			if len(branch) == 0 {
				continue
			}

			// latestRenewalOf เลือกจากวันที่ออกใบ ใบที่ไม่ได้กรอกวันที่เลยสักแถว
			// จะได้ nil กลับมา ปล่อยผ่านไปสายนั้นจะหายจากไฟล์ทั้งสาย
			// จึงถอยไปใช้แถวท้ายสุดของสาย ดีกว่าทำข้อมูลหาย
			last := latestRenewalOf(branch)
			if last == nil {
				last = &branch[len(branch)-1]
			}
			out = append(out, *last)
		}
	}
	return out
}

// ExportITControllerStock: GET /it-controller/export
//
// แยกชีตตามประเทศ — เปิดไฟล์มาแต่ละชีตจะเห็นแค่ของประเทศนั้นประเทศเดียว
// ไม่ต้องกรองคอลัมน์ประเทศเองทุกครั้งที่เปิดดู แต่ละชีตเรียงลำดับ (คอลัมน์แรก)
// ใหม่เริ่มจาก 1 เพราะถือเป็นตารางของตัวเอง ไม่ใช่ตารางเดียวกันที่ถูกตัดแบ่ง
func ExportITControllerStock(c *gin.Context) {
	var list []models.LicenseRenewal
	config.DB.Find(&list)

	// ใบที่ต่ออายุแล้วเหลือแถวเดียว — ไม่งั้นสายนั้นจะนับเครื่องซ้ำสองรอบในไฟล์
	stock := itStockRows(currentRenewalsOnly(list))

	var hist []models.ITControllerDeduction
	config.DB.Find(&hist)

	// ทะเบียนเครื่อง — ใช้เติมหมายเลขเครื่องให้แถวที่ยังไม่ได้ใช้
	var items []models.LicenseItem
	config.DB.Select("license_no", "machine_no", "export_country").
		Where("machine_no <> ''").Find(&items)

	rows := buildITControllerReport(stock, hist, items)
	if len(rows) == 0 {
		c.JSON(404, gin.H{"message": "ยังไม่มีข้อมูลในระบบ"})
		return
	}

	xl := excelize.NewFile()
	defer xl.Close()

	cols := []xlColumn{
		{Head: "ลำดับ", Width: 7, Num: true},
		{Head: "IT Controller", Width: 20},
		{Head: "Import License", Width: 22},
		{Head: "ประเทศ", Width: 18},
		{Head: "Export License", Width: 22},
		{Head: "Invoice No.", Width: 18},
		{Head: "Invoice Date", Width: 14, Num: true},
		{Head: "สถานะ", Width: 15, Num: true},
	}

	// จัดกลุ่มตามประเทศ โดยคงลำดับแถวเดิมไว้ภายในกลุ่มเดียวกัน
	byCountry := map[string][]itReportRow{}
	var countries []string
	for _, r := range rows {
		key := strings.TrimSpace(r.Country)
		if _, ok := byCountry[key]; !ok {
			countries = append(countries, key)
		}
		byCountry[key] = append(byCountry[key], r)
	}
	// เรียงชื่อประเทศตามตัวอักษร ยกเว้นที่ไม่ระบุประเทศให้ไปอยู่ชีตท้ายสุด
	// (ถ้าปล่อยให้สตริงว่างเรียงแบบปกติ จะไปโผล่ชีตแรกสุดเพราะ "" มาก่อนทุกตัวอักษร)
	sort.Slice(countries, func(i, j int) bool {
		if countries[i] == "" || countries[j] == "" {
			return countries[j] == "" && countries[i] != ""
		}
		return countries[i] < countries[j]
	})

	usedSheetNames := map[string]bool{}
	for i, key := range countries {
		label := key
		if label == "" {
			label = "ไม่ระบุประเทศ"
		}
		sheetName := safeSheetName(label, usedSheetNames)

		if i == 0 {
			// ไฟล์ใหม่มีชีตแรกชื่อ "Sheet1" ติดมาด้วยเสมอ ใช้ชีตนั้นแทนการสร้างซ้ำ
			xl.SetSheetName(xl.GetSheetName(0), sheetName)
		} else if _, err := xl.NewSheet(sheetName); err != nil {
			continue
		}

		sheetRows := byCountry[key]
		data := make([][]any, 0, len(sheetRows))
		for ri, r := range sheetRows {
			data = append(data, []any{
				ri + 1, r.ITControllerNo, r.ImportLicenseNo, r.Country,
				r.ExportLicenseNo, r.InvoiceNo, r.InvoiceDate, r.Status,
			})
		}
		writeStyledSheet(xl, sheetName, cols, data)
	}

	// เปิดไฟล์มาให้โฟกัสชีตแรก (เรียงตามตัวอักษร) เสมอ ไม่ใช่ชีตที่สร้างทีหลังสุด
	if idx, err := xl.GetSheetIndex(xl.GetSheetName(0)); err == nil {
		xl.SetActiveSheet(idx)
	}

	sendWorkbook(c, xl, "it-controller-"+time.Now().Format("20060102-1504")+".xlsx")
}

// safeSheetName: ชื่อชีตของ Excel ห้ามมีอักขระ \ / ? * [ ] : ห้ามยาวเกิน 31 ตัวอักษร
// และห้ามซ้ำกันเองในไฟล์เดียว (ไม่สนตัวพิมพ์เล็ก-ใหญ่) — ฝ่าฝืนแล้วไฟล์เปิดไม่ขึ้น
// หรือ Excel เปลี่ยนชื่อให้เองแบบไม่บอก ชื่อซ้ำจึงต่อท้ายด้วย " (2)", " (3)" ไปเรื่อย ๆ
func safeSheetName(name string, used map[string]bool) string {
	replacer := strings.NewReplacer("\\", " ", "/", " ", "?", " ", "*", " ", "[", " ", "]", " ", ":", " ")
	base := strings.Join(strings.Fields(replacer.Replace(name)), " ")
	if base == "" {
		base = "Sheet"
	}
	base = truncateRunes(base, 31)

	candidate := base
	n := 2
	for used[strings.ToLower(candidate)] {
		suffix := fmt.Sprintf(" (%d)", n)
		n++
		candidate = truncateRunes(base, 31-len([]rune(suffix))) + suffix
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// itStockStatusLabel: สถานะเป็นภาษาไทย สำหรับไฟล์ที่คนเปิดอ่านเอง
func itStockStatusLabel(status string) string {
	switch status {
	case itStockOut:
		return "หมดแล้ว"
	case itStockLow:
		return "ใกล้หมด"
	default:
		return "ปกติ"
	}
}
