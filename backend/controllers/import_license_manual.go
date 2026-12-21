package controllers

import (
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"iconfirm/config"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// เพิ่มบัญชีใบอนุญาตนำเข้าจากในระบบ โดยไม่ต้องทำไฟล์ Excel
//
// ของเดิมข้อมูลเข้าได้ทางเดียวคืออัปไฟล์ ซึ่งไม่คุ้มกับล็อตเล็ก ๆ
// เครื่องเดียวสองเครื่องก็ต้องเปิด Excel ทำไฟล์ให้หัวคอลัมน์ตรงกับที่ระบบอ่านออก
//
// ไฟล์บัญชีมี 14 คอลัมน์ แต่ 11 คอลัมน์ซ้ำกันทุกแถวในล็อตเดียวกัน
// ต่างกันจริงแค่หมายเลขเครื่องกับหมายเลขการผลิต ฟอร์มจึงแยกเป็นสองส่วน:
// ส่วนหัวกรอกครั้งเดียว แล้วต่อด้วยรายการเครื่อง เครื่องละหนึ่งแถว
// ล็อต 8 เครื่องจึงกรอก 10 ช่อง + 16 ช่อง แทนที่จะเป็น 112 ช่อง
//
// แถวที่เกิดจากฟอร์มนี้ไม่มีชื่อไฟล์ จึงไม่ถูกลบทิ้งตอนอัปไฟล์ Excel ทีหลัง
// (importLicenseSyncDeletes ลบเฉพาะแถวที่ชื่อไฟล์ตรงกับไฟล์ที่กำลังอัป)
// และถ้าไฟล์ที่อัปทีหลังมีหมายเลขเครื่องเดียวกัน ระบบจะอัปเดตทับแถวเดิมให้
// ไม่เกิดข้อมูลซ้ำ ไฟล์จึงยังเป็นแหล่งข้อมูลหลักได้เหมือนเดิม
// ---------------------------------------------------------------------------

// importLicenseManualUnit = เครื่องหนึ่งเครื่องในล็อต
type importLicenseManualUnit struct {
	MachineNo    string `json:"machineNo"`
	ProductionNo string `json:"productionNo"`
}

// importLicenseManualInput = ฟอร์มเพิ่มบัญชีใบอนุญาตนำเข้า
//
// ช่องส่วนหัวใช้ร่วมกันทุกเครื่องในล็อต ตรงกับคอลัมน์ที่ซ้ำกันทุกแถวในไฟล์
type importLicenseManualInput struct {
	PartNo        string `json:"partNo"`
	Brand         string `json:"brand"`
	Model         string `json:"model"`
	LicenseNo     string `json:"licenseNo"`
	IssueDate     string `json:"issueDate"`
	InvoiceNo     string `json:"invoiceNo"`
	DeclarationNo string `json:"declarationNo"`

	// ใบอนุญาตนำออกที่จะใช้ส่งเครื่องล็อตนี้ออก — คอลัมน์ท้ายของไฟล์บัญชี
	// ยังไม่รู้ตอนนำเข้าก็เว้นไว้ได้ ไว้อัปไฟล์หรือแก้ทีหลัง
	// ประเทศปลายทางของเครื่องในล็อตนี้ — ฟอร์มรับแค่ช่องนี้
	// เลขใบนำออกกับวันที่ออกใบมาจากการอัปไฟล์หรือฟอร์มเพิ่มใบอนุญาตนำออก
	ExportCountry string `json:"exportCountry"`

	Units []importLicenseManualUnit `json:"units"`
}

// CreateImportLicenseItems: POST /import-license/manual
func CreateImportLicenseItems(c *gin.Context) {
	var in importLicenseManualInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลไม่ถูกต้อง: " + err.Error()})
		return
	}

	licenseNo := strings.TrimSpace(in.LicenseNo)
	if licenseNo == "" {
		c.JSON(400, gin.H{"message": "กรุณากรอกเลขที่ใบอนุญาตนำเข้า"})
		return
	}

	// วันที่ออกใบเป็นตัวตั้งของวันหมดอายุ (+6 เดือน) ขาดไม่ได้
	// ปล่อยว่างแล้วใบนี้จะไม่มีวันหมดอายุ ไม่ขึ้นเตือนใกล้หมดอายุเลยสักครั้ง
	issueDate := parseLicenseDate(strings.TrimSpace(in.IssueDate))
	if issueDate == nil {
		c.JSON(400, gin.H{"message": "กรุณาเลือกวันที่ออกใบอนุญาตให้ถูกต้อง"})
		return
	}

	// ประเทศปลายทางขาดไม่ได้ ด้วยเหตุผลเดียวกับตอนอัปไฟล์
	// (WH สแกนจ่ายของเทียบช่องนี้กับแผน · ทะเบียนต่ออายุแตกสายรายประเทศจากช่องนี้)
	// ฟอร์มหน้าเว็บบังคับช่องนี้อยู่แล้ว ตรงนี้กันไว้ให้ครบทุกทางที่ข้อมูลเข้าระบบได้
	if exportCountryUnspecified(in.ExportCountry) {
		c.JSON(400, gin.H{"message": "กรุณาเลือกประเทศปลายทาง (ส่งออกไปประเทศ)"})
		return
	}
	if exportCountryInvalid(in.ExportCountry) {
		c.JSON(400, gin.H{"message": importInvalidCountryMessage})
		return
	}

	// ---- หมายเลขเครื่อง ----
	//
	// ตัดช่องว่างและอักขระแปลกปลอมด้วยตัวเดียวกับที่ใช้ตอนอ่านไฟล์
	// ไม่งั้นเลขที่พิมพ์มือกับเลขที่มาจากไฟล์จะกลายเป็นคนละเลขทั้งที่เป็นเครื่องเดียวกัน
	type unit struct {
		machineNo    string
		productionNo string
	}
	var (
		units    []unit
		seen     = map[string]bool{}
		dupInput []string
	)
	for _, u := range in.Units {
		machineNo := normalizeDigitCell(u.MachineNo)
		if machineNo == "" {
			continue
		}
		if seen[machineNo] {
			dupInput = append(dupInput, machineNo)
			continue
		}
		seen[machineNo] = true
		units = append(units, unit{machineNo: machineNo, productionNo: normalizeDigitCell(u.ProductionNo)})
	}
	if len(units) == 0 {
		c.JSON(400, gin.H{"message": "กรุณากรอกหมายเลขเครื่องอย่างน้อย 1 เครื่อง"})
		return
	}
	if len(dupInput) > 0 {
		c.JSON(400, gin.H{"message": "หมายเลขเครื่องซ้ำกันเองในรายการที่กรอก: " + strings.Join(dupInput, ", ")})
		return
	}

	// ชนกับของที่มีอยู่แล้วหรือเปล่า — เช็กก่อนเขียน แล้วบอกว่าตัวไหนชน
	//
	// machine_no เป็น unique index ปล่อยให้ชนที่ฐานข้อมูลก็ได้ error กลับมาตัวเดียว
	// ไม่บอกว่าเป็นเครื่องไหนและอีกกี่ตัวที่ชน คนต้องมานั่งไล่ลบทีละตัวเอง
	keys := make([]string, 0, len(units))
	for _, u := range units {
		keys = append(keys, u.machineNo)
	}
	var clashes []models.LicenseItem
	config.DB.Select("machine_no", "license_no").Where("machine_no IN ?", keys).Find(&clashes)
	if len(clashes) > 0 {
		// ส่งหมายเลขเครื่องกับเลขใบแยกช่องกัน ไม่ได้ต่อเป็นประโยคสำเร็จรูป
		// หน้าเว็บกางเป็นตารางสองคอลัมน์ ถ้าส่งมาเป็นประโยค มันต้องมาแยกเองด้วยการ
		// ตัดคำจากข้อความ ซึ่งจะพังทันทีที่เปลี่ยนถ้อยคำตรงนี้
		rows := make([]gin.H, 0, len(clashes))
		list := make([]string, 0, len(clashes))
		for i := range clashes {
			machineNo := clashes[i].MachineNo
			licenseNo := strings.TrimSpace(clashes[i].LicenseNo)
			rows = append(rows, gin.H{"machineNo": machineNo, "licenseNo": licenseNo})

			msg := machineNo
			if licenseNo != "" {
				msg += " (อยู่ในใบ " + licenseNo + ")"
			}
			list = append(list, msg)
		}
		c.JSON(409, gin.H{
			// message ยังเป็นประโยคเต็มไว้ให้ที่อื่นอ่าน (log, เครื่องมือยิง API ตรง ๆ)
			// ส่วนหน้าเว็บใช้ clashes จัดหน้าเอง
			"message": "หมายเลขเครื่องนี้มีอยู่ในระบบแล้ว: " + strings.Join(list, ", "),
			"clashes": rows,
		})
		return
	}

	userID, userName := lookupUserName(c)
	now := time.Now()

	// ต่อท้ายแถวที่มีอยู่ ไม่ไปแทรกกลางลำดับของไฟล์ที่อัปไว้ก่อนหน้า
	sortBase := uploadSortBase(func() *gorm.DB { return config.DB.Model(&models.LicenseItem{}) }, "")

	rows := make([]models.LicenseItem, 0, len(units))
	for i, u := range units {
		row := models.LicenseItem{
			PartNo:        strings.TrimSpace(in.PartNo),
			Brand:         strings.TrimSpace(in.Brand),
			Model:         strings.TrimSpace(in.Model),
			LicenseNo:     licenseNo,
			IssueDate:     issueDate,
			InvoiceNo:     strings.TrimSpace(in.InvoiceNo),
			DeclarationNo: strings.TrimSpace(in.DeclarationNo),

			// หนึ่งแถวคือหนึ่งเครื่องเสมอ เหมือนที่ไฟล์บัญชีกรอกมา
			Qty: 1,

			MachineNo:    u.machineNo,
			ProductionNo: u.productionNo,

			ExportCountry: strings.TrimSpace(in.ExportCountry),

			ConfirmStatus: models.LicenseItemPending,

			// ไม่มีชื่อไฟล์ เพราะไม่ได้มาจากไฟล์
			// ใส่ชื่อสมมติไม่ได้ ไปชนกับชื่อไฟล์จริงเมื่อไหร่ แถวพวกนี้จะโดนลบทิ้ง
			// ตอนอัปไฟล์ชื่อเดียวกันรอบถัดไป
			FileName:   "",
			UploadDate: now,
			SortOrder:  sortBase + int64(i),
			UserID:     userID,
		}
		row.FillExpireDate()
		rows = append(rows, row)
	}

	if err := config.DB.Create(&rows).Error; err != nil {
		c.JSON(400, gin.H{"message": "บันทึกไม่สำเร็จ: " + err.Error()})
		return
	}

	InvalidateMachineIndex()
	for i := range rows {
		CreateAuditLog("IMPORT_LICENSE", rows[i].ID, "create", rows[i].MachineNo, userID, userName)
	}

	// ฟอร์มนี้ไม่รับข้อมูลใบอนุญาตนำออกแล้ว รับแค่ประเทศปลายทางของเครื่อง
	//
	// ตอนนำเข้ามักยังไม่รู้ว่าจะส่งออกด้วยใบไหน ให้กรอกไปก็ต้องเดาหรือเว้นว่าง
	// ส่วนประเทศรู้ตั้งแต่ตอนสั่งของ และต้องมีให้ WH สแกนเทียบกับแผน PCP
	//
	// ใบนำออกเข้าระบบได้สองทาง: อัปไฟล์บัญชีที่มีสามคอลัมน์ท้ายกรอกไว้แล้ว
	// (ระบบลงทะเบียนให้เองตอนอัป) หรือกรอกฟอร์มเพิ่มใบอนุญาตนำออกเอง

	c.JSON(200, gin.H{
		"message":   "เพิ่มบัญชีใบอนุญาตนำเข้า " + strconv.Itoa(len(rows)) + " เครื่องแล้ว",
		"created":   len(rows),
		"licenseNo": licenseNo,
	})
}
