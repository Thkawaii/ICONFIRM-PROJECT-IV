package controllers

import (
	"encoding/json"
	"sort"
	"strings"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// รายชื่อเครื่อง IT Controller ใต้ใบอนุญาตนำเข้าใบหนึ่ง
//
// เครื่องมาจากทะเบียนที่อัปโหลดพร้อมบัญชีใบอนุญาตนำเข้า (license_items)
// คอลัมน์ "หมายเลขเครื่อง" คือเลขเครื่องจริงรายตัว ไม่ใช่รุ่นหรือจำนวน
//
// ของเดิมตอนตัดสต็อกให้กรอกจำนวนเอา ระบบจึงไม่รู้ว่าเครื่องตัวไหนออกไปแล้วบ้าง
// พอถามว่า "เครื่องเลขนี้ไปกับ Invoice ใบไหน" ต้องไปเปิดเอกสารข้างนอกระบบหาเอง
// ---------------------------------------------------------------------------

// itUnit = เครื่องหนึ่งตัวในทะเบียน
type itUnit struct {
	MachineNo string `json:"machineNo"`
	Country   string `json:"country"`

	// RenewalID = ใบนำออกที่จะถูกตัดยอดถ้าเลือกเครื่องตัวนี้
	// 0 แปลว่าหาสายประเทศที่ตรงไม่เจอ เลือกไม่ได้
	RenewalID       uint   `json:"renewalId"`
	ExportLicenseNo string `json:"exportLicenseNo"`

	// Used = ถูกตัดไปแล้ว พร้อมบอกว่าไปกับ Invoice ใบไหน
	Used        bool   `json:"used"`
	InvoiceNo   string `json:"invoiceNo,omitempty"`
	InvoiceDate string `json:"invoiceDate,omitempty"`

	// Reason = เหตุผลที่เลือกไม่ได้ (ถ้าเลือกได้จะว่าง)
	Reason string `json:"reason,omitempty"`
}

// deductedUnits: หมายเลขเครื่องที่ถูกตัดไปแล้ว -> Invoice ที่ตัดไป
func deductedUnits() map[string]models.ITControllerDeduction {
	var hist []models.ITControllerDeduction
	config.DB.Find(&hist)

	out := map[string]models.ITControllerDeduction{}
	for i := range hist {
		for _, no := range decodeUnits(hist[i].UnitsJSON) {
			key := NormalizeCodeValue(no)
			if key != "" {
				out[key] = hist[i]
			}
		}
	}
	return out
}

func decodeUnits(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func encodeUnits(list []string) string {
	b, err := json.Marshal(list)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// buildITUnits: รวมทะเบียนเครื่อง + สายประเทศ + ประวัติการตัด เป็นรายการเดียว
//
// แยกออกจาก handler เพื่อให้ทดสอบได้โดยไม่ต้องมีฐานข้อมูล
func buildITUnits(
	items []models.LicenseItem,
	branches []models.LicenseRenewal,
	used map[string]models.ITControllerDeduction,
) []itUnit {

	// สายประเทศปัจจุบันของใบนำเข้าใบนี้: ประเทศ -> ใบนำออกที่ใช้อยู่
	//
	// ledgerBranchList ไม่ใส่ชื่อประเทศมาให้เมื่อใบนั้นมีสายเดียว เพราะไม่ต้องแยกสาย
	// ตรงนี้ต้องใช้ชื่อประเทศเป็นกุญแจ จึงอ่านจากแถวนั้นเองเมื่อรายชื่อว่าง
	byCountry := map[string]models.LicenseRenewal{}
	var picked []models.LicenseRenewal
	for _, b := range ledgerBranchList(branches) {
		last := latestRenewalOf(ledgerPick(branches, b.Index))
		if last == nil {
			continue
		}
		picked = append(picked, *last)

		names := b.Countries
		if len(names) == 0 {
			names = ledgerCountryNames(last.Country)
		}
		for _, name := range names {
			byCountry[NormalizeCodeValue(name)] = *last
		}
	}

	// ใบนำเข้าที่มีสายเดียว ไม่ต้องดูประเทศของเครื่องเลย ตัดจากสายนั้นสายเดียว
	//
	// นับจากจำนวนสาย ไม่ใช่จำนวนประเทศ เพราะสายเดียวครอบได้หลายประเทศ
	// (แถวที่เขียนว่า "INDONESIA , MALAYSIA" คือโควต้าก้อนเดียวที่ใช้ได้ทั้งสองที่)
	var only *models.LicenseRenewal
	if len(picked) == 1 {
		only = &picked[0]
	}

	out := make([]itUnit, 0, len(items))
	for i := range items {
		no := strings.TrimSpace(items[i].MachineNo)
		if no == "" {
			continue
		}

		u := itUnit{MachineNo: no, Country: strings.TrimSpace(items[i].ExportCountry)}

		branch, ok := byCountry[NormalizeCodeValue(u.Country)]
		if !ok && only != nil {
			branch, ok = *only, true
			if u.Country == "" {
				u.Country = branch.Country
			}
		}
		if ok {
			u.RenewalID = branch.ID
			u.ExportLicenseNo = branch.ExportLicenseNo
		} else {
			u.Reason = "ยังไม่มีใบอนุญาตนำออกของประเทศนี้"
		}

		if h, hit := used[NormalizeCodeValue(no)]; hit {
			u.Used = true
			u.InvoiceNo = h.InvoiceNo
			if h.InvoiceDate != nil {
				u.InvoiceDate = h.InvoiceDate.Format("2006-01-02")
			}
			u.Reason = "ตัดไปแล้วกับ " + h.InvoiceNo
		}
		out = append(out, u)
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].MachineNo < out[j].MachineNo })
	return out
}

// GetITControllerUnits: GET /it-controller/units?importLicenseNo=...
func GetITControllerUnits(c *gin.Context) {
	importNo := strings.TrimSpace(c.Query("importLicenseNo"))
	if importNo == "" {
		c.JSON(400, gin.H{"message": "กรุณาระบุเลขใบอนุญาตนำเข้า"})
		return
	}

	items := findLicenseItems(importNo, "machine_no asc")
	branches := findRenewalsByImport(importNo)
	units := buildITUnits(items, branches, deductedUnits())

	free := 0
	for _, u := range units {
		if !u.Used && u.RenewalID != 0 {
			free++
		}
	}

	c.JSON(200, gin.H{
		"rows":      units,
		"available": free,
		"total":     len(units),
	})
}
