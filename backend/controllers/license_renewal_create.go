package controllers

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// เพิ่มใบอนุญาตนำออก และต่ออายุ จากในระบบ
//
// ของเดิมตารางนี้มาจากไฟล์ Excel อย่างเดียว ปลายทางสำหรับเพิ่มแถวเคยถูกถอดออก
// เพราะแถวที่กรอกเองรอดจากการล้างตอนอัปไฟล์ แล้วไฟล์ใส่แถวของตัวเองกลับมาอีกใบ
// กลายเป็นสองแถวเลขใบเดียวกัน
//
// รอบนี้เพิ่มกลับเข้ามาได้เพราะคีย์ที่ใช้จับคู่ตอนอัปไฟล์คือ "เลขใบนำออก"
// (ดู registerRowKey) แถวที่กรอกเองจึงถูกไฟล์จับคู่แล้วเขียนทับในที่เดิม
// ไม่เกิดแถวซ้ำ ตราบใดที่เลขใบนำออกตรงกัน — จึงบังคับให้เลขใบนำออกห้ามซ้ำ
// ตั้งแต่ตอนกรอก และบังคับให้กรอกเสมอ
//
// เลขที่ใบอนุญาตนำเข้า: เลือกจากใบที่มีอยู่แล้วในระบบ หรือพิมพ์เลขใหม่เองก็ได้
// (ยังไม่เคยอัปไฟล์/กรอกใบนำเข้านั้นไว้ก่อนก็เพิ่มใบนำออกได้ ไม่บังคับให้มีใบนำเข้า
// รออยู่ก่อน) — ประเทศปลายทางก็เลือกได้อิสระเช่นกัน ไม่ผูกกับประเทศของใบนำเข้าที่เลือก
// และจำนวนกรอกเองได้ตามจริง ระบบไม่เอาไปเทียบกับโควต้าใบนำเข้าอีกต่อไป
// ---------------------------------------------------------------------------

// exportLicenseCountryOptions: ประเทศที่ฟอร์มขึ้นให้เลือกเป็นตัวเลือกสำเร็จ
//
// เป็นแค่ "ตัวช่วยกรอก" ไม่ใช่รายการที่อนุญาต — งานจริงใช้สองประเทศนี้เกือบทั้งหมด
// จึงขึ้นให้กดเลือกได้เลย ไม่ต้องพิมพ์ซ้ำทุกครั้ง
var exportLicenseCountryOptions = []string{"INDONESIA", "MALAYSIA"}

// ---------------------------------------------------------------------------
// ประเทศปลายทาง: พิมพ์เองได้ ไม่จำกัดแค่รายการที่ขึ้นให้เลือก
//
// ของเดิมปฏิเสธทุกค่าที่ไม่ใช่ INDONESIA หรือ MALAYSIA ซึ่งแปลว่าวันที่มีใบอนุญาต
// ไปประเทศที่สาม จะเพิ่มใบนำออกเข้าระบบไม่ได้เลย ต้องรอแก้โค้ดก่อน
// (ไฟล์ Excel ที่อัปเข้ามาไม่เคยถูกจำกัดแบบนั้น ด่านนี้จึงกันแค่คนที่กรอกมือ
// ทั้งที่สองทางเขียนลงตารางเดียวกัน)
//
// รอบนี้เปลี่ยนเป็นตรวจ "รูปร่าง" ของค่าแทนการเทียบกับรายชื่อ:
// ต้องมีตัวอักษรอยู่จริงอย่างน้อยหนึ่งตัว กันค่าที่ไม่มีความหมาย (ตัวเลขล้วน "-" "123")
// ความยาวถูก clamp ไว้ที่ 120 ตัวอักษรก่อนเข้าฟังก์ชันนี้แล้ว
//
// ปลอดภัยต่อหน้างาน เพราะช่องนี้เขียนลงตาราง license_renewals ซึ่งฝั่ง WH / MFG
// ไม่ได้อ่านเลย — ด่านเทียบประเทศตอนสแกน (checkCountryAgainstLicense) เทียบ
// "ประเทศในแผน" กับ "ประเทศในบัญชีแสดงหมายเลขเครื่อง" (license_items.export_country)
// และยังคัดเฉพาะแผนที่เป็น Indonesia / Malaysia เท่านั้นเหมือนเดิม
// ---------------------------------------------------------------------------

// exportLicenseCountryError: เหตุผลที่ประเทศนี้ใช้ไม่ได้ — คืนค่าว่างแปลว่าผ่าน
func exportLicenseCountryError(country string) string {
	if strings.TrimSpace(country) == "" {
		return "กรุณาเลือกหรือกรอกประเทศปลายทาง"
	}
	for _, r := range country {
		if unicode.IsLetter(r) {
			return ""
		}
	}
	return "ประเทศปลายทางต้องเป็นชื่อประเทศ"
}

// importLicenseOption = ใบนำเข้า 1 ใบ พร้อมประเทศที่ใบนั้นส่งออกได้
type importLicenseOption struct {
	ImportLicenseNo string   `json:"importLicenseNo"`
	Countries       []string `json:"countries"`

	// Total = โควต้าของใบนำเข้า (คอลัมน์ TOTAL ในชีตต่ออายุ)
	//
	// ฟอร์มใช้เทียบว่าจำนวนที่กรอกจะนำออกนั้นเกินจำนวนตอนนำเข้าหรือเปล่า
	Total int `json:"total"`

	// Items = จำนวนเครื่องที่ลงทะเบียนไว้ใต้ใบนำเข้านี้ในบัญชีเครื่อง
	//
	// ใบที่ยังไม่เคยออกใบนำออกเลยจะไม่มีแถวในชีตต่ออายุ Total จึงเป็น 0
	// ซึ่งเป็นใบที่คนเข้ามาเพิ่มใบนำออกใบแรกบ่อยที่สุด ถ้าไม่มีตัวเลขสำรอง
	// ฟอร์มจะไม่มีอะไรไว้เทียบเลย กรอกเกินไปเท่าไหร่ก็ผ่าน
	Items int `json:"items"`

	// Used = ออกใบนำออกไปแล้วกี่เครื่อง นับจากใบล่าสุดของแต่ละสายประเทศ
	//
	// ใบนำเข้าใบเดียวแบ่งโควต้าออกได้หลายประเทศ เช่น TOTAL 60 แบ่งเป็น
	// INDONESIA 40 + MALAYSIA 20 การเพิ่มใบนำออกใบที่สองจึงเหลือให้ออกแค่ 20
	// ไม่ใช่ 60 ฟอร์มต้องรู้ยอดนี้ ไม่งั้นจะปล่อยให้ออกเกินโควต้ารวม
	Used int `json:"used"`
}

// GetImportLicenseOptions: GET /license-renewal/import-options
//
// ฟอร์มเพิ่มใบอนุญาตนำออกต้องรู้สองอย่าง: มีใบนำเข้าอะไรให้เลือกบ้าง
// และใบนั้นส่งออกไปประเทศไหนได้บ้าง ยิงรวดเดียวจบ ไม่ต้องให้หน้าเว็บยิงซ้ำตอนเลือกใบ
func GetImportLicenseOptions(c *gin.Context) {
	// ประเทศมาจากบัญชีใบอนุญาตนำเข้าเป็นหลัก
	var items []models.LicenseItem
	config.DB.Select("license_no", "export_country").
		Where("license_no <> ''").Find(&items)

	countries := map[string]map[string]string{} // ใบนำเข้า -> ประเทศ(ตัวพิมพ์ใหญ่) -> ชื่อที่จะแสดง
	order := map[string]int{}
	var names []string

	add := func(licenseNo, country string) {
		lic := strings.ToUpper(strings.TrimSpace(licenseNo))
		if lic == "" {
			return
		}
		if _, ok := countries[lic]; !ok {
			countries[lic] = map[string]string{}
			order[lic] = len(names)
			names = append(names, lic)
		}
		for _, name := range ledgerCountryNames(country) {
			if _, seen := countries[lic][name]; !seen {
				countries[lic][name] = name
			}
		}
	}

	// นับเครื่องที่ลงทะเบียนไว้ใต้ใบนำเข้าแต่ละใบ ใช้เป็นตัวเลขสำรองของโควต้า
	// สำหรับใบที่ยังไม่เคยออกใบนำออก จึงยังไม่มีแถวในชีตต่ออายุให้อ่าน TOTAL
	counts := map[string]int{}
	for i := range items {
		add(items[i].LicenseNo, items[i].ExportCountry)
		if lic := strings.ToUpper(strings.TrimSpace(items[i].LicenseNo)); lic != "" {
			counts[lic]++
		}
	}

	// ชีตต่ออายุเป็นแหล่งเสริม — ใบที่เคยออกใบนำออกไปแล้วแต่บัญชีเครื่องยังไม่มี
	// ก็ต้องเลือกได้ ไม่งั้นต่ออายุใบเก่าไม่ได้เลย
	var rows []models.LicenseRenewal
	config.DB.Select("id", "import_license_no", "export_license_no", "country", "total", "stock", "issue_date").
		Where("import_license_no <> ''").Find(&rows)
	totals := map[string]int{}
	byLicense := map[string][]models.LicenseRenewal{}
	for i := range rows {
		add(rows[i].ImportLicenseNo, rows[i].Country)
		lic := strings.ToUpper(strings.TrimSpace(rows[i].ImportLicenseNo))
		if rows[i].Total > totals[lic] {
			totals[lic] = rows[i].Total
		}
		byLicense[lic] = append(byLicense[lic], rows[i])
	}

	// ออกใบนำออกไปแล้วกี่เครื่อง — รวมจาก "ใบล่าสุดของแต่ละสายประเทศ"
	//
	// ไม่ใช่รวมทุกแถว เพราะแถวเก่าในสายเดียวกันคือใบที่ถูกต่ออายุแทนไปแล้ว
	// รวมเข้าไปด้วยจะกลายเป็นนับโควต้าก้อนเดิมซ้ำทุกครั้งที่ต่ออายุ
	// ใบที่ต่อมา 5 รอบจะดูเหมือนออกไป 5 เท่าของที่ออกจริง
	used := map[string]int{}
	for lic, list := range byLicense {
		for _, idx := range ledgerBranchIndexes(list) {
			branch := make([]models.LicenseRenewal, 0, len(idx))
			for _, i := range idx {
				branch = append(branch, list[i])
			}
			if latest := latestRenewalOf(branch); latest != nil {
				used[lic] += latest.Stock
			}
		}
	}

	out := make([]importLicenseOption, 0, len(names))
	for _, lic := range names {
		list := make([]string, 0, len(countries[lic]))
		for _, name := range countries[lic] {
			list = append(list, name)
		}
		sort.Strings(list)
		out = append(out, importLicenseOption{
			ImportLicenseNo: lic,
			Countries:       list,
			Total:           totals[lic],
			Items:           counts[lic],
			Used:            used[lic],
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ImportLicenseNo < out[j].ImportLicenseNo
	})

	// groups = สายประเทศของแต่ละใบนำเข้า พร้อมจำนวนเครื่องรายประเทศ
	//
	// ช่อง "ค้นจากใบอนุญาตนำเข้า" ใช้ชุดนี้ จะได้เห็นใบที่เพิ่งอัปไฟล์หรือเพิ่งกรอกฟอร์ม
	// ทันที ไม่ต้องรอให้มีคนไปเพิ่มใบนำออกในชีตต่ออายุก่อน
	//
	// countryOptions = ประเทศที่ขึ้นให้เลือกเป็นตัวเลือกสำเร็จในฟอร์มเพิ่มใบนำออก
	//
	// ส่งมาจากฝั่งนี้ ไม่ให้หน้าเว็บเขียนรายชื่อซ้ำไว้เอง — เพิ่มประเทศที่ใช้บ่อย
	// จะได้แก้ที่เดียว ไม่ใช่สองที่แล้วลืมที่หนึ่ง
	// (เป็นแค่ตัวช่วยกรอก ไม่ใช่รายการที่อนุญาต — เลือก "อื่นๆ" แล้วพิมพ์เองได้ทุกประเทศ)
	c.JSON(200, gin.H{
		"items":          out,
		"groups":         importBranchGroups(),
		"countryOptions": exportLicenseCountryOptions,
	})
}

// licenseExportInput = ฟอร์มเพิ่มใบอนุญาตนำออก
type licenseExportInput struct {
	ImportLicenseNo string `json:"importLicenseNo"`
	ExportLicenseNo string `json:"exportLicenseNo"`
	Country         string `json:"country"`
	Qty             *int   `json:"qty"`
	IssueDate       string `json:"issueDate"`
	ExpireDate      string `json:"expireDate"`
}

// exportLicenseNoTaken: เลขใบนำออกนี้มีอยู่แล้วหรือยัง
//
// เทียบแบบตัดอักขระคั่นออก (NormalizeCodeValue) ให้ตรงกับคีย์ที่ใช้ตอนอัปไฟล์
// ไม่งั้น "ID-001" กับ "ID001" จะกลายเป็นคนละใบตอนกรอก แต่เป็นใบเดียวกันตอนอัป
func exportLicenseNoTaken(exportNo string, exceptID uint) (string, bool) {
	want := NormalizeCodeValue(exportNo)
	if want == "" {
		return "", false
	}
	var rows []models.LicenseRenewal
	config.DB.Select("id", "export_license_no").
		Where("export_license_no <> ''").Find(&rows)
	for i := range rows {
		if rows[i].ID == exceptID {
			continue
		}
		if NormalizeCodeValue(rows[i].ExportLicenseNo) == want {
			return rows[i].ExportLicenseNo, true
		}
	}
	return "", false
}

// importLicenseTotal: โควต้าของใบนำเข้า เก็บไว้แสดงผลเฉย ๆ (ไม่ได้เอาไปเช็คกับจำนวนที่กรอกแล้ว)
func importLicenseTotal(importNo string) int {
	want := NormalizeCodeValue(importNo)
	if want == "" {
		return 0
	}
	var rows []models.LicenseRenewal
	config.DB.Select("import_license_no", "total").
		Where("import_license_no <> ''").Find(&rows)
	best := 0
	for i := range rows {
		if NormalizeCodeValue(rows[i].ImportLicenseNo) == want && rows[i].Total > best {
			best = rows[i].Total
		}
	}
	return best
}

// CreateLicenseExport: POST /license-renewal
//
// เพิ่มใบอนุญาตนำออก 1 ใบ ให้กับใบนำเข้าที่เลือก
func CreateLicenseExport(c *gin.Context) {
	var in licenseExportInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลที่ส่งมาไม่ถูกต้อง"})
		return
	}

	importNo := clampRunes(strings.ToUpper(strings.TrimSpace(in.ImportLicenseNo)), renewalLicenseNoMaxLen)
	exportNo := clampRunes(strings.ToUpper(strings.TrimSpace(in.ExportLicenseNo)), renewalLicenseNoMaxLen)
	country := clampRunes(strings.TrimSpace(in.Country), 120)

	if importNo == "" {
		c.JSON(400, gin.H{"message": "กรุณาเลือกเลขที่ใบอนุญาตนำเข้า"})
		return
	}
	if exportNo == "" {
		c.JSON(400, gin.H{"message": "กรุณากรอกเลขที่ใบอนุญาตนำออก"})
		return
	}
	if dup, taken := exportLicenseNoTaken(exportNo, 0); taken {
		c.JSON(409, gin.H{"message": "เลขที่ใบอนุญาตนำออก " + dup + " มีอยู่ในระบบแล้ว"})
		return
	}

	// ประเทศเลือกได้อิสระ ไม่ต้องผูกกับใบนำเข้าที่เลือก และไม่จำกัดแค่สองตัวเลือกที่ขึ้นให้
	// (ใบนำเข้าใบนั้นจะเคยอยู่ในระบบมาก่อนหรือไม่ก็ไม่เกี่ยว)
	if msg := exportLicenseCountryError(country); msg != "" {
		c.JSON(400, gin.H{"message": msg})
		return
	}

	// จำนวนกรอกเองตามจริง ระบบไม่เอาไปเทียบกับโควต้าของใบนำเข้าอีกต่อไป
	// เช็คแค่ว่าต้องมากกว่า 0 กันกรอกเลขที่ไม่มีความหมาย
	qty := 0
	if in.Qty != nil {
		qty = *in.Qty
	}
	if qty <= 0 {
		c.JSON(400, gin.H{"message": "กรุณากรอกจำนวนให้มากกว่า 0"})
		return
	}

	issue, expire, err := parseIssueExpire(in.IssueDate, in.ExpireDate)
	if err != nil {
		c.JSON(400, gin.H{"message": err.Error()})
		return
	}

	userID, name := lookupUserName(c)
	row := models.LicenseRenewal{
		ImportLicenseNo: importNo,
		ExportLicenseNo: exportNo,
		Country:         strings.ToUpper(country),
		Total:           importLicenseTotal(importNo),
		Stock:           qty,
		Remain:          qty,
		HasRemain:       true,
		IssueDate:       issue,
		ExpireDate:      expire,
		ManualEntry:     true,
		FileName:        "",
		UploadDate:      time.Now(),
		UserID:          userID,
		SortOrder:       nextRenewalSortOrder(),
	}
	if err := config.DB.Create(&row).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("LICENSE_RENEWAL", row.ID, "create", row.ExportLicenseNo, userID, name)

	rows := []models.LicenseRenewal{row}
	enrichLicenseRenewals(rows)
	c.JSON(200, gin.H{"row": rows[0], "message": "เพิ่มใบอนุญาตนำออกแล้ว"})
}

// licenseRenewInput = ฟอร์มต่ออายุ
type licenseRenewInput struct {
	ExportLicenseNo string `json:"exportLicenseNo"`
	IssueDate       string `json:"issueDate"`
	ExpireDate      string `json:"expireDate"`
}

// RenewLicenseExport: POST /license-renewal/:id/renew
//
// ต่ออายุ = ออกใบนำออกใบใหม่ต่อจากใบเดิม ในสายประเทศเดิมของใบนำเข้าเดิม
// จึงเป็นการ "เพิ่มแถวใหม่" ไม่ใช่แก้แถวเดิม เพราะประวัติต้องเห็นทั้งโซ่
//
// จำนวนคงเหลือยกมาจากใบเดิมตามที่ใช้งานจริง ไม่รีเซ็ตเป็นโควต้าเต็ม
// (ยอดถูกตัดจาก Invoice ที่หน้างาน ซึ่งไม่ได้แตะในรอบนี้)
func RenewLicenseExport(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}

	var src models.LicenseRenewal
	if err := config.DB.First(&src, id).Error; err != nil {
		c.JSON(404, gin.H{"message": "ไม่พบใบอนุญาตที่จะต่ออายุ"})
		return
	}

	var in licenseRenewInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลที่ส่งมาไม่ถูกต้อง"})
		return
	}

	exportNo := clampRunes(strings.ToUpper(strings.TrimSpace(in.ExportLicenseNo)), renewalLicenseNoMaxLen)
	if exportNo == "" {
		c.JSON(400, gin.H{"message": "กรุณากรอกเลขที่ใบอนุญาตนำออกฉบับใหม่"})
		return
	}
	if SameCode(exportNo, src.ExportLicenseNo) {
		c.JSON(400, gin.H{"message": "เลขที่ใบอนุญาตนำออกฉบับใหม่ ซ้ำกับฉบับเดิม"})
		return
	}
	if dup, taken := exportLicenseNoTaken(exportNo, 0); taken {
		c.JSON(409, gin.H{"message": "เลขที่ใบอนุญาตนำออก " + dup + " มีอยู่ในระบบแล้ว"})
		return
	}

	issue, expire, err2 := parseIssueExpire(in.IssueDate, in.ExpireDate)
	if err2 != nil {
		c.JSON(400, gin.H{"message": err2.Error()})
		return
	}

	userID, name := lookupUserName(c)
	row := models.LicenseRenewal{
		GroupNo:           src.GroupNo,
		ITControllerModel: src.ITControllerModel,
		ImportLicenseNo:   src.ImportLicenseNo,
		ExportLicenseNo:   exportNo,
		Country:           src.Country,
		Total:             src.Total,
		Stock:             src.Stock,
		Remain:            src.Remain,
		HasRemain:         src.HasRemain,
		IssueDate:         issue,
		ExpireDate:        expire,
		ManualEntry:       true,
		UploadDate:        time.Now(),
		UserID:            userID,
		SortOrder:         nextRenewalSortOrder(),
	}
	if err := config.DB.Create(&row).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("LICENSE_RENEWAL", row.ID, "renew", src.ExportLicenseNo+" → "+exportNo, userID, name)

	rows := []models.LicenseRenewal{row}
	enrichLicenseRenewals(rows)
	c.JSON(200, gin.H{"row": rows[0], "message": "ต่ออายุแล้ว"})
}

// ---- ตัวช่วยที่ใช้ร่วมกันสองปลายทาง ----

// parseIssueExpire: อ่านวันที่ออกใบกับวันหมดอายุ และกันกรอกสลับกัน
func parseIssueExpire(issueRaw, expireRaw string) (*time.Time, *time.Time, error) {
	issue := parseLicenseDate(strings.TrimSpace(issueRaw))
	if issue == nil {
		return nil, nil, &renewalInputError{"กรุณากรอกวันที่ออกใบอนุญาตให้ถูกต้อง"}
	}
	expire := parseLicenseDate(strings.TrimSpace(expireRaw))
	if expire == nil {
		return nil, nil, &renewalInputError{"กรุณากรอกวันหมดอายุให้ถูกต้อง"}
	}
	if expire.Before(*issue) {
		return nil, nil, &renewalInputError{"วันหมดอายุต้องไม่ก่อนวันที่ออกใบอนุญาต"}
	}
	return issue, expire, nil
}

// nextRenewalSortOrder: ต่อท้ายแถวที่มีอยู่ ให้แถวที่เพิ่งเพิ่มอยู่ล่างสุดของโซ่
func nextRenewalSortOrder() int64 {
	var max int64
	row := struct{ Value int64 }{}
	if err := config.DB.Model(&models.LicenseRenewal{}).
		Select("COALESCE(MAX(sort_order), 0) AS value").Scan(&row).Error; err == nil {
		max = row.Value
	}
	return max + 1
}
