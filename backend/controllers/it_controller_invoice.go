package controllers

import (
	"sort"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// หา "จ่ายไปกี่เครื่อง" จากเลขที่ Invoice
//
// ตอนตัดสต็อก คนกรอกแค่เลขที่ Invoice กับวันที่ แล้วระบบต้องบอกเองว่า
// Invoice ใบนั้นเอา IT Controller ของใบนำเข้าใบนี้ไปใช้กี่เครื่อง
//
// ยอดนี้ไม่ได้มาจากการนับมือหรือให้คนกรอก แต่มาจากบันทึกการจ่ายของจริง
// (part_checks ของชิ้น IT Controller) ซึ่งเก็บเลขที่ Invoice ไว้ตอนจ่าย
// เลยย้อนได้ว่า Invoice ใบนี้จ่าย S/N ตัวไหนออกไปบ้าง
//
// กรองด้วยทะเบียนของใบนำเข้าที่กำลังตัดเสมอ เพราะ Invoice ใบเดียวกัน
// อาจมีของจากใบนำเข้าหลายใบปนกัน ถ้าไม่กรอง ยอดของใบอื่นจะถูกตัดจากใบนี้
// ---------------------------------------------------------------------------

// itInvoiceUnit = เครื่องหนึ่งตัวที่จ่ายออกไปกับ Invoice ใบนี้
type itInvoiceUnit struct {
	MachineNo string `json:"machineNo"`

	// IssuedTo = เลขเครื่อง (MC#) ที่กล่องตัวนี้ถูกจ่ายไปประกอบ
	IssuedTo string     `json:"issuedTo,omitempty"`
	IssuedAt *time.Time `json:"issuedAt,omitempty"`

	// Taken = ถูกตัดสต็อกไปแล้ว พร้อมบอกว่าไปกับ Invoice ใบไหน
	Taken     bool   `json:"taken"`
	TakenWith string `json:"takenWith,omitempty"`
}

// itcIssuedByInvoice: S/N ของ IT Controller ที่จ่ายออกไปกับ Invoice ใบหนึ่ง
//
// เทียบเลข Invoice แบบเดียวกับที่ระบบเทียบรหัสที่อื่น คือตัดอักขระคั่นทิ้ง
// แล้วเทียบตัวพิมพ์ใหญ่ เพราะหน้างานพิมพ์ขีดกับเว้นวรรคไม่เหมือนกันทุกครั้ง
func itcIssuedByInvoice(invoiceNo string) []models.PartCheck {
	key := NormalizeCodeValue(invoiceNo)
	if key == "" {
		return nil
	}

	var rows []models.PartCheck
	config.DB.Where("part_type = ?", ComponentITC).
		Order("checked_datetime asc").
		Find(&rows)

	out := make([]models.PartCheck, 0, 8)
	for i := range rows {
		if NormalizeCodeValue(rows[i].InvoiceNo) == key {
			out = append(out, rows[i])
		}
	}
	return out
}

// GetITControllerInvoice: GET /it-controller/invoice?importLicenseNo=&invoiceNo=
//
// คืนจำนวนและรายชื่อเครื่องที่ Invoice ใบนี้จ่ายไปจากใบนำเข้าใบที่ระบุ
// แยกให้ด้วยว่าตัวไหนยังตัดได้ ตัวไหนถูกตัดไปแล้ว เพื่อไม่ให้ตัดซ้ำ
func GetITControllerInvoice(c *gin.Context) {
	importNo := strings.TrimSpace(c.Query("importLicenseNo"))
	invoiceNo := strings.TrimSpace(c.Query("invoiceNo"))
	if importNo == "" || invoiceNo == "" {
		c.JSON(400, gin.H{"message": "ต้องระบุเลขที่ใบอนุญาตนำเข้าและเลขที่ Invoice"})
		return
	}

	// ทะเบียนของใบนำเข้าใบนี้ — ใช้กรองว่าเครื่องที่จ่ายไปเป็นของใบนี้จริง
	items := findLicenseItems(importNo, "")
	mine := map[string]bool{}
	for i := range items {
		if key := NormalizeCodeValue(items[i].MachineNo); key != "" {
			mine[key] = true
		}
	}

	taken := deductedUnits()
	units := make([]itInvoiceUnit, 0, 8)
	seen := map[string]bool{}

	for _, ck := range itcIssuedByInvoice(invoiceNo) {
		key := NormalizeCodeValue(ck.SN)
		if key == "" || seen[key] || !mine[key] {
			continue
		}
		seen[key] = true

		u := itInvoiceUnit{MachineNo: strings.TrimSpace(ck.SN), IssuedTo: strings.TrimSpace(ck.MachineNo)}
		if !ck.CheckedDatetime.IsZero() {
			t := ck.CheckedDatetime
			u.IssuedAt = &t
		}
		if d, ok := taken[key]; ok {
			u.Taken = true
			u.TakenWith = d.InvoiceNo
		}
		units = append(units, u)
	}

	sort.SliceStable(units, func(i, j int) bool { return units[i].MachineNo < units[j].MachineNo })

	available := make([]string, 0, len(units))
	for i := range units {
		if !units[i].Taken {
			available = append(available, units[i].MachineNo)
		}
	}

	c.JSON(200, gin.H{
		"invoiceNo":       invoiceNo,
		"importLicenseNo": importNo,
		"units":           units,
		"available":       available,
		// issued = จ่ายไปกับ Invoice นี้ทั้งหมด · qty = ที่ยังตัดได้ (ตัดซ้ำไม่ได้)
		"issued": len(units),
		"qty":    len(available),
	})
}
