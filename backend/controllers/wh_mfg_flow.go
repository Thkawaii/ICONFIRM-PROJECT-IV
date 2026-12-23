package controllers

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// ขั้นตอนการทำงาน 2 แบบในไฟล์นี้
//
// ── IT Controller / Engine (ของเดิม) ───────────────────────────────────────
// WH  : 1. อัปโหลดไฟล์ Planning WH (MC#, IT#, S/N#)
//       2. เลือก MC# → สแกน IT# และ S/N# → เทียบกับแผนของเครื่องนั้น
// MFG : 1. สแกน MC# จาก QR บน Kanban
//       2. ระบบแสดง IT# & S/N# ที่ WH จ่ายมา → MFG ตรวจว่าถูกต้องไหม
//       3. ถ่ายรูป & บันทึก
//
// ── CW / CV / SM / MP / PH (ขั้นตอนใหม่ — ยึด master_data) ──────────────────
// WH  : 1. เลือก MC# → สแกน Part# → ระบบเช็คว่าตรงตาม master_data ไหม
// MFG : 1. สแกน MC# จาก QR บน Kanban — เอา MC# และ Product Spec บน Kanban
//          ไปเทียบ master_data ว่ามี Product Spec นี้จริงไหม และ P/N ตรงกันไหม
//       2. ระบบแสดง Part# ที่ WH จ่าย → MFG ตรวจว่าถูกต้องไหม
//       3. สแกน S/N#
//       4. ถ่ายรูป & บันทึก
//
// ไฟล์ Planning MFG (ชีต Spec sheet_pcp) ไม่ใช่ตัวหลักของกลุ่มพาร์ทนี้แล้ว —
// ถ้าอัปโหลดไว้ ระบบจะเอา Product Spec ในไฟล์มาสอบทานกับ Kanban เพิ่มอีกชั้น
// ถ้าไม่มีไฟล์นี้ก็ข้ามการสอบทานนั้นไป
//
// ไม่ตรงขั้นไหนก็ตาม → ระบบแจ้ง "ข้อมูลไม่ถูกต้อง" พร้อมสาเหตุ และให้ติดต่อ WH
// ---------------------------------------------------------------------------

const (
	FlowVersionV2 = "V2"

	FlowSourceAllocation = "allocation"
	FlowSourceCWCVITS    = "cw_cv_its"

	FlowStatusPending  = "PENDING"
	FlowStatusIssued   = "ISSUED"
	FlowStatusMismatch = "MISMATCH"
	FlowStatusNoPlan   = "NO_PLAN"

	// ข้อความมาตรฐานที่แสดงให้ WH เห็นตอนสแกน
	FlowMsgSaved   = "บันทึกข้อมูลสำเร็จ"
	FlowMsgInvalid = "ข้อมูลไม่ถูกต้อง"

	// อ่าน QR มาไม่ครบ — คนละเรื่องกับข้อมูลไม่ตรง แค่ยิงซ้ำก็จบ
	FlowMsgScanIncomplete = "อ่านบาร์โค้ด Kanban มาได้ไม่ครบ กรุณายิงซ้ำอีกครั้ง"
)

// flowComponents: ลำดับรายการที่ WH ต้องจ่ายต่อ 1 เครื่อง
//
//	WHNeedsSerial  = WH สแกน S/N ด้วย (IT#)
//	MFGNeedsSerial = MFG สแกน S/N ตอนยืนยัน (พาร์ทที่มี S/N บนตัวของ)
var flowComponents = []struct {
	Code           string
	Source         string
	WHNeedsSerial  bool
	MFGNeedsSerial bool
	// AllocPartKeys / AllocSerialKeys = คอลัมน์ในชีต Engine_IT allocation
	AllocPartKeys   []string
	AllocSerialKeys []string
	// SpecPartKeys = คอลัมน์ในชีต CW_CV_ITS
	SpecPartKeys []string
}{
	{
		Code:            ComponentITC,
		Source:          FlowSourceAllocation,
		WHNeedsSerial:   true,
		MFGNeedsSerial:  false,
		AllocPartKeys:   []string{"IT Part no."},
		AllocSerialKeys: []string{"IT Serial no."},
	},
	{
		Code:            ComponentEN,
		Source:          FlowSourceAllocation,
		WHNeedsSerial:   true,
		MFGNeedsSerial:  false,
		AllocPartKeys:   []string{"Engine Part no."},
		AllocSerialKeys: []string{"Engine Serial no."},
		SpecPartKeys:    []string{"Engine Part No"},
	},
	{
		Code:           ComponentCW,
		Source:         FlowSourceCWCVITS,
		MFGNeedsSerial: true,
		SpecPartKeys:   []string{"CW Part No"},
	},
	{
		Code:           ComponentCV,
		Source:         FlowSourceCWCVITS,
		MFGNeedsSerial: true,
		SpecPartKeys:   []string{"CV Part No"},
	},
	{
		Code:           ComponentSM,
		Source:         FlowSourceCWCVITS,
		MFGNeedsSerial: true,
		SpecPartKeys:   []string{"SM Part No"},
	},
	{
		Code:           ComponentMP,
		Source:         FlowSourceCWCVITS,
		MFGNeedsSerial: true,
		SpecPartKeys:   []string{"Motor Propel Part No"},
	},
	{
		Code:           ComponentPH,
		Source:         FlowSourceCWCVITS,
		MFGNeedsSerial: true,
		SpecPartKeys:   []string{"Pump Hydrolics Part No"},
	},
}

func flowComponentIndex(code string) int {
	code = strings.ToUpper(strings.TrimSpace(code))
	for i, s := range flowComponents {
		if s.Code == code {
			return i
		}
	}
	return -1
}

// ---------------------------------------------------------------------------
// อ่านข้อมูลที่ WH อัปโหลดไว้
// ---------------------------------------------------------------------------

// flowPlanningPCPIndex: แผนรายเครื่องจากไฟล์ Planning PCP
//
// ไฟล์ Planning WH (Engine_IT allocation) เลิกอัปโหลดแล้ว แหล่งของรายชื่อเครื่อง
// จึงย้ายมาที่ชีต Specification sheet + Daily plan ในไฟล์แผนผลิตรายเดือนแทน
//
// แปลงชื่อคอลัมน์ให้เหมือนของเดิมตรงนี้เลย เพื่อให้ทุกอย่างที่อ่าน allocRow อยู่แล้ว
// (buildFlowMachine, ประวัติการจ่าย, ฯลฯ) ใช้ต่อได้โดยไม่ต้องแก้
//
//	Machine      → Machine S/N
//	LOT NO.      → Lot no.
//	Country Name → Customer name
//	Main line    → Main line (ชื่อเดียวกัน)
//
// ไม่มี P/N + S/N ของ IT Controller ในนี้ — ของสองตัวนั้นย้ายไปเทียบกับทะเบียน
// ใบอนุญาตนำเข้าแทน จึงไม่ได้ใส่ไว้
func flowPlanningPCPIndex() map[string]map[string]string {
	out := map[string]map[string]string{}
	plan := dailyPlanIndex()

	for _, row := range loadUploadRows(models.DatasetSpecSheet) {
		mc := pickField(row, "Machine", extraColumnPrefix+"Machine")
		key := NormalizeCodeValue(mc)
		if key == "" {
			continue
		}
		// เครื่องเดียวกันเจอหลายแถว (แถวซ้ำที่ค้างจากไฟล์รอบก่อน) ให้แถวล่าสุดทับของเก่า
		// loadUploadRows เรียงตาม id จากน้อยไปมาก แถวท้ายคือแถวที่อัปเข้ามาหลังสุด
		// ของเดิมข้ามแถวหลัง = ค้างอยู่กับแถวเก่าสุด เห็นประเทศ/วันจ่ายของรอบก่อน

		// วันจ่ายและประเทศ: ชีต Daily plan ชนะเสมอ
		//
		// ชีตที่ชื่อว่า Daily plan คือแหล่งความจริงของแผนจ่าย คนแก้แผนจะไปแก้ที่นั่น
		// ส่วน Specification sheet เป็นสเปกเครื่องซึ่งไม่ค่อยขยับ ถ้าให้ของนิ่งชนะ
		// WH จะเห็นวันเดิมทั้งที่แผนเลื่อนไปแล้ว
		//
		// Specification sheet เป็นตัวสำรองเฉพาะเครื่องที่ไม่มีในแผน
		// อ่านประเทศด้วยกติกาเดียวกับฝั่ง QA / สืบประวัติ (planValue) คือแกะ ="..."
		// ที่ Excel ห่อมา และถือว่า "-" คือไม่ได้กรอก ไม่งั้นหน้า WH กับหน้า QA
		// จะตอบประเทศของเครื่องคันเดียวกันคนละค่า
		country := planCountryText(pickField(row, "Country Name", extraColumnPrefix+"Country Name"))
		mainLine := pickField(row, "Main line", extraColumnPrefix+"Main line")
		standBy := pickField(row, "Stand by shipping", extraColumnPrefix+"Stand by shipping")
		planConflict := ""

		if p, ok := plan[key]; ok {
			pCountry := planCountryText(pickField(p, "Country Name", extraColumnPrefix+"Country Name"))
			pMain := pickField(p, "Main line", extraColumnPrefix+"Main line")
			pStandBy := pickField(p, "Stand by shipping", extraColumnPrefix+"Stand by shipping")

			// สองชีตบอกไม่ตรงกัน = คนแก้แผนไม่ครบ ต้องให้เห็น ไม่ใช่เลือกข้างเงียบ ๆ
			if pMain != "" && mainLine != "" && !sameDateText(pMain, mainLine) {
				planConflict = "วันจ่ายในชีต Daily plan (" + pMain +
					") ไม่ตรงกับชีต Specification sheet (" + mainLine + ")"
			} else if pCountry != "" && country != "" && !sameCountryName(pCountry, country) {
				planConflict = "ประเทศในชีต Daily plan (" + pCountry +
					") ไม่ตรงกับชีต Specification sheet (" + country + ")"
			}

			if pCountry != "" {
				country = pCountry
			}
			if pMain != "" {
				mainLine = pMain
			}
			if pStandBy != "" {
				standBy = pStandBy
			}
		}

		out[key] = map[string]string{
			"Machine S/N":       mc,
			"Lot no.":           pickField(row, "LOT NO.", extraColumnPrefix+"LOT NO."),
			"Customer name":     country,
			"Main line":         mainLine,
			"Stand by shipping": standBy,
			"Product Spec":      pickField(row, "Product Spec", extraColumnPrefix+"Product Spec"),
			"IT device":         pickField(row, "IT device", extraColumnPrefix+"IT device"),
			"Plan conflict":     planConflict,
		}
	}

	// เครื่องที่อยู่ในแผนจ่ายแต่ไม่มีในชีตสเปก — เดิมหายไปเงียบ ๆ
	// ต้องโชว์ไว้ ไม่งั้นของที่ต้องจ่ายวันนี้จะไม่ขึ้นในรายการโดยไม่มีใครรู้
	for key, p := range plan {
		if _, ok := out[key]; ok {
			continue
		}
		out[key] = map[string]string{
			"Machine S/N":       pickField(p, "Machine", extraColumnPrefix+"Machine"),
			"Lot no.":           pickField(p, "LOT NO.", extraColumnPrefix+"LOT NO."),
			"Customer name":     planCountryText(pickField(p, "Country Name", extraColumnPrefix+"Country Name")),
			"Main line":         pickField(p, "Main line", extraColumnPrefix+"Main line"),
			"Stand by shipping": pickField(p, "Stand by shipping", extraColumnPrefix+"Stand by shipping"),
			"Plan conflict":     "เครื่องนี้อยู่ในชีต Daily plan แต่ไม่มีในชีต Specification sheet",
		}
	}
	return out
}

// planCountryText: ค่าประเทศจากชีตแผน ที่ล้างให้อ่านได้แล้ว
//
// แกะ ="..." ที่ Excel ห่อข้อความมา และถือว่า "-" คือไม่ได้กรอก
// กติกาเดียวกับ planValue ที่หน้า QA และการสืบประวัติใช้กับช่องเดียวกันนี้
func planCountryText(v string) string {
	v = strings.TrimSpace(unwrapExcelText(v))
	if v == "-" {
		return ""
	}
	return v
}

// sameDateText: ข้อความวันที่สองค่านี้หมายถึงวันเดียวกันหรือไม่
//
// ไฟล์เขียนวันได้หลายแบบ (25-Sep-26 · 2026-09-25) เทียบเป็นวันจริง ไม่ใช่เทียบตัวอักษร
// ถ้าอ่านไม่ออกสักค่า ให้ถือว่าตรงกัน — ดีกว่าขึ้นเตือนผิดจนคนเลิกสนใจคำเตือน
func sameDateText(a, b string) bool {
	da, db := parseLicenseDate(a), parseLicenseDate(b)
	if da == nil || db == nil {
		return true
	}
	return da.Truncate(24 * time.Hour).Equal(db.Truncate(24 * time.Hour))
}

// flowAllocIndex: แผนรายเครื่อง key = เลขเครื่องแบบ normalize
//
// รวมสองแหล่ง: Planning PCP (แหล่งหลักตอนนี้) และ Planning WH ที่อัปไว้แต่เดิม
//
// ---------------------------------------------------------------------------
// รวมทีละช่อง ไม่ใช่ทับทั้งแถว
//
// ของเดิมเขียนว่า out[key] = row คือให้ไฟล์ Planning WH ทับแถวของ Planning PCP
// ทั้งแถว เหตุผลตอนนั้นคือไฟล์เก่ามี P/N + S/N รายเครื่องครบกว่า เครื่องที่ค้าง
// อยู่ในสายการผลิตจะได้เดินงานต่อจนจบ
//
// ผลข้างเคียงคือช่องอื่นของแถวนั้นถูกลากไปด้วย โดยเฉพาะ "Customer name"
// ซึ่งเป็นประเทศปลายทางที่ด่านสแกนเอาไปเทียบกับช่อง "ส่งออกไปประเทศ" ของทะเบียน
// ใบอนุญาตนำเข้า เครื่องที่ยังค้างอยู่ในไฟล์เก่าจึงถูกเทียบด้วยประเทศที่แช่ไว้
// ตั้งแต่วันนั้น ไม่ใช่ประเทศในชีต Daily plan ที่คนแก้แผนอัปทับไว้ล่าสุด
// หน้างานยิงไม่ผ่านทั้งที่แผนปัจจุบันกับใบอนุญาตตรงกันอยู่แล้ว
//
// ตรงนี้จึงรวมทีละช่อง: ช่องไหนที่ Planning PCP มีค่า ใช้ของ PCP (วันจ่าย ประเทศ
// Product Spec) ช่องที่ PCP ไม่มี ค่อยหยิบจากไฟล์เก่ามาเติม เครื่องที่อยู่แต่ใน
// ไฟล์เก่าอย่างเดียวยังได้ทั้งแถวเหมือนเดิม จึงไม่มีใครตกหล่นจากรายการ
// ---------------------------------------------------------------------------
func flowAllocIndex() map[string]map[string]string {
	out := flowPlanningPCPIndex()
	for _, row := range loadUploadRows(models.DatasetEngineITAlloc) {
		mc := pickField(row, "Machine S/N", extraColumnPrefix+"Machine S/N")
		key := NormalizeCodeValue(mc)
		if key == "" {
			continue
		}
		cur, ok := out[key]
		if !ok {
			// เครื่องนี้ไม่มีในแผน PCP — ใช้แถวของไฟล์เก่าทั้งแถวเหมือนเดิม
			out[key] = row
			continue
		}
		merged := make(map[string]string, len(cur)+len(row))
		for k, v := range row {
			merged[k] = v
		}
		// แผน PCP ชนะทุกช่องที่มีค่า ช่องที่เว้นว่างไว้ค่อยปล่อยให้ค่าเก่ายืนแทน
		for k, v := range cur {
			if strings.TrimSpace(v) != "" {
				merged[k] = v
			}
		}
		out[key] = merged
	}
	return out
}

// flowSpecIndex: ตาราง CW_CV_ITS key = Product Spec แบบ normalize
func flowSpecIndex() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, row := range loadUploadRows(models.DatasetCWCVITS) {
		spec := pickField(row, "Product Spec", extraColumnPrefix+"Product Spec")
		key := NormalizeCodeValue(spec)
		if key == "" {
			continue
		}
		if _, ok := out[key]; !ok {
			out[key] = row
		}
	}
	return out
}

func flowAllocFor(alloc map[string]map[string]string, machineNo string) map[string]string {
	for _, v := range dedupeCodes(machineNo, ResolveMachineNo(machineNo), CurrentCodeOf(machineNo)) {
		if row, ok := alloc[NormalizeCodeValue(v)]; ok {
			return row
		}
	}
	return nil
}

// ชื่อไฟล์ที่อาจระบุ Product Spec ของเครื่องไว้ (ใช้บอกผู้ใช้ว่าต้องไปแก้ไฟล์ไหน)
const (
	PlanSourceWH        = "Planning WH"
	PlanSourceMFG       = "Planning MFG"
	PlanSourceDailyPlan = "Daily Plan"
)

// flowPlanSpecCodeOf: Product Spec ของเครื่องตามไฟล์ที่อัปโหลดไว้ + บอกว่ามาจากไฟล์ไหน
//
// ขั้นตอนใหม่ไม่ได้ยึดไฟล์พวกนี้เป็นตัวหลักแล้ว — CW / CV / SM / MP / PH อ่าน Product Spec
// จาก Kanban แล้วเทียบกับ master_data ตรง ๆ ค่าที่ได้จากที่นี่ใช้ "สอบทานเพิ่มอีกชั้น"
// เท่านั้น ถ้าไม่มีไฟล์ไหนระบุไว้เลยจะคืน "" ทั้งคู่ = ไม่ต้องเทียบขั้นนี้
func flowPlanSpecCodeOf(allocRow map[string]string, machineNo string) (string, string) {
	if v := pickField(allocRow, "Product Spec", extraColumnPrefix+"Product Spec"); v != "" {
		return v, PlanSourceWH
	}
	if v := lookupSpecSheetCode(machineNo); v != "" {
		return v, PlanSourceMFG
	}
	if plan := planForMachine(machineNo); plan != nil {
		if v := planValue(plan, "Spec Code", "Product Spec 1", "Product Spec", "Product Spec 2"); v != "" {
			return v, PlanSourceDailyPlan
		}
	}
	return "", ""
}

// flowSpecCodeOf: Product Spec ของเครื่อง (fallback = ค่าจาก Kanban ถ้ามี)
func flowSpecCodeOf(allocRow map[string]string, machineNo, fallback string) string {
	if v, _ := flowPlanSpecCodeOf(allocRow, machineNo); v != "" {
		return v
	}
	return strings.TrimSpace(fallback)
}

// lookupSpecSheetRow: แถวของเครื่องนี้ในชีต Planning MFG ที่อัปโหลดไว้
func lookupSpecSheetRow(machineNo string) map[string]string {
	idx := flowSpecSheetIndex()
	if len(idx) == 0 {
		return nil
	}
	for _, v := range dedupeCodes(machineNo, ResolveMachineNo(machineNo), CurrentCodeOf(machineNo)) {
		if row, ok := idx[NormalizeCodeValue(v)]; ok {
			return row
		}
	}
	return nil
}

// lookupSpecSheetCode: Product Spec ของเครื่อง จากชีต Planning MFG
func lookupSpecSheetCode(machineNo string) string {
	return pickField(lookupSpecSheetRow(machineNo),
		"Product Spec", extraColumnPrefix+"Product Spec")
}

// lookupITDevice: ชนิด IT ของเครื่อง เช่น IT(Satellite, iridium) / IT(Mobile4G, normal speed)
func lookupITDevice(machineNo string) string {
	return pickField(lookupSpecSheetRow(machineNo),
		"IT device", extraColumnPrefix+"IT device", "IT Device")
}

// ---------------------------------------------------------------------------
// รายการที่ WH ต้องจ่าย / MFG ต้องยืนยัน
// ---------------------------------------------------------------------------

type FlowItem struct {
	Component string `json:"component"`
	Label     string `json:"label"`
	Source    string `json:"source"`

	WHNeedsSerial  bool `json:"whNeedsSerial"`
	MFGNeedsSerial bool `json:"mfgNeedsSerial"`

	ExpectedPartNo   string `json:"expectedPartNo"`
	ExpectedSerialNo string `json:"expectedSerialNo"`

	// ExpectedWeightTons = น้ำหนักถ่วงในแถว master_data ของ Product Spec นี้
	// มีเฉพาะ Counter Weight — ใช้เทียบกับน้ำหนักที่ติดมากับ P/N บน Kanban
	ExpectedWeightTons string `json:"expectedWeightTons,omitempty"`

	Issued         bool   `json:"issued"`
	IssuedPartNo   string `json:"issuedPartNo"`
	IssuedSerialNo string `json:"issuedSerialNo"`
	IssuedBy       string `json:"issuedBy"`
	IssuedAt       string `json:"issuedAt"`
	IssueID        uint   `json:"issueId"`

	MFGConfirmed bool   `json:"mfgConfirmed"`
	MFGSerialNo  string `json:"mfgSerialNo"`
	MFGPhotoURL  string `json:"mfgPhotoUrl"`
	MFGAt        string `json:"mfgAt"`
	MFGID        uint   `json:"mfgId"`

	Status  string `json:"status"`
	Message string `json:"message"`
}

type FlowMachine struct {
	MachineNo string `json:"machineNo"`
	LotNo     string `json:"lotNo"`
	Customer  string `json:"customer"`
	MainLine  string `json:"mainLine"`

	// PlanDate = วันที่จ่ายตามแผน Daily plan (ข้อความดิบจากไฟล์)
	PlanDate string `json:"planDate"`

	// PlanConflict = สองชีตในไฟล์ Planning PCP บอกไม่ตรงกัน
	// ว่าง = ไม่มีปัญหา · ไม่บล็อกการจ่ายของ แค่เตือนว่าคนแก้แผนไม่ครบ
	PlanConflict string `json:"planConflict"`
	SpecCode     string `json:"specCode"`
	// ITDevice = ชนิด IT ของเครื่อง (จาก Planning MFG) เช่น IT(Satellite, iridium)
	ITDevice string `json:"itDevice"`

	HasSpecRow bool `json:"hasSpecRow"`

	// PartSpecCode = Product Spec ที่ใช้หา P/N ของ CW / CV / SM / MP / PH จริง ๆ
	// ปกติเท่ากับ SpecCode แต่ถ้า MFG สแกน Kanban มา จะเป็นค่าจาก QR บน Kanban
	PartSpecCode   string `json:"partSpecCode"`
	HasPartSpecRow bool   `json:"hasPartSpecRow"`

	Total    int `json:"total"`
	Issued   int `json:"issued"`
	Assembly int `json:"assembled"`

	Items []FlowItem `json:"items"`
}

// flowIssuedIndex: ของที่ WH จ่ายแล้ว (PartCheck ที่ผูกกับเครื่อง) key = component ของเครื่องนั้น
func flowIssuedIndex(machineNo string) map[string]models.PartCheck {
	out := map[string]models.PartCheck{}
	keys := dedupeCodes(machineNo, ResolveMachineNo(machineNo), CurrentCodeOf(machineNo))
	if len(keys) == 0 {
		return out
	}
	var rows []models.PartCheck
	config.DB.Where("machine_no IN ?", keys).
		Where("match_status = ?", models.MatchStatusMatch).
		Order("checked_datetime asc").Find(&rows)
	for _, r := range rows {
		out[strings.ToUpper(strings.TrimSpace(r.PartType))] = r
	}
	return out
}

// flowAssemblyIndex: รายการที่ MFG ยืนยันแล้วของเครื่องนี้ (ขั้นตอนใหม่เท่านั้น)
func flowAssemblyIndex(machineNo string) map[string]models.MFGAssembly {
	out := map[string]models.MFGAssembly{}
	keys := dedupeCodes(machineNo, ResolveMachineNo(machineNo), CurrentCodeOf(machineNo))
	if len(keys) == 0 {
		return out
	}
	var rows []models.MFGAssembly
	config.DB.Where("machine_no IN ?", keys).
		Where("flow_version = ?", FlowVersionV2).
		Order("id asc").Find(&rows)
	for _, r := range rows {
		out[strings.ToUpper(strings.TrimSpace(r.Component))] = r
	}
	return out
}

// buildFlowMachine: ประกอบข้อมูลของเครื่อง 1 เครื่อง (แผน + ของที่จ่าย + ที่ประกอบแล้ว)
func buildFlowMachine(machineNo string, alloc map[string]map[string]string,
	specs map[string]map[string]string, specCodeHint string) FlowMachine {
	return buildFlowMachineWith(machineNo, alloc, specs, specCodeHint, "")
}

// buildFlowMachineWith: เหมือน buildFlowMachine แต่ระบุ Spec code จาก Kanban ได้
//
//	kanbanSpecCode != "" → ใช้ค่านี้หา P/N ของ CW / CV / SM / MP / PH (ชีต CW_CV_ITS)
//	แทน Product Spec ที่ resolve จาก MC# — IT Controller / Engine ไม่เปลี่ยน
//	เพราะ P/N + S/N ของสองตัวนั้นระบุรายเครื่องอยู่ในไฟล์ Planning WH อยู่แล้ว
func buildFlowMachineWith(machineNo string, alloc map[string]map[string]string,
	specs map[string]map[string]string, specCodeHint, kanbanSpecCode string) FlowMachine {

	machineNo = strings.ToUpper(strings.TrimSpace(machineNo))
	allocRow := flowAllocFor(alloc, machineNo)
	specCode := flowSpecCodeOf(allocRow, machineNo, specCodeHint)

	specRow := specs[NormalizeCodeValue(specCode)]

	// Spec code ที่ใช้กับ CW / CV / SM / MP / PH
	partSpecCode := specCode
	partSpecRow := specRow
	if strings.TrimSpace(kanbanSpecCode) != "" {
		partSpecCode = strings.TrimSpace(kanbanSpecCode)
		partSpecRow = specs[NormalizeCodeValue(partSpecCode)]
	}

	out := FlowMachine{
		MachineNo:      machineNo,
		LotNo:          pickField(allocRow, "Lot no."),
		Customer:       pickField(allocRow, "Customer name"),
		PlanDate:       pickField(allocRow, "Main line"),
		PlanConflict:   pickField(allocRow, "Plan conflict"),
		MainLine:       pickField(allocRow, "Main line"),
		SpecCode:       specCode,
		ITDevice:       lookupITDevice(machineNo),
		HasSpecRow:     specRow != nil,
		PartSpecCode:   partSpecCode,
		HasPartSpecRow: partSpecRow != nil,
	}

	issued := flowIssuedIndex(machineNo)
	assembled := flowAssemblyIndex(machineNo)

	for _, spec := range flowComponents {
		item := FlowItem{
			Component:      spec.Code,
			Label:          ComponentLabel(spec.Code),
			Source:         spec.Source,
			WHNeedsSerial:  spec.WHNeedsSerial,
			MFGNeedsSerial: spec.MFGNeedsSerial,
		}

		// IT Controller ไม่รับ P/N + S/N ที่กำหนดไว้ล่วงหน้าจากไฟล์แผนอีกแล้ว
		//
		// กติกาปัจจุบันคือ WH หยิบกล่องไหนก็ได้ที่ขออนุญาตส่งไปประเทศเดียวกับเครื่อง
		// คันนั้น ความถูกต้องไปตรวจตอนสแกนกับทะเบียนใบนำเข้า (ดูบล็อก itcOpen ข้างล่าง)
		//
		// ไฟล์ Planning WH เก่าที่ยังค้างอยู่ในระบบมีคอลัมน์ IT Part no. / IT Serial no.
		// ถ้าปล่อยให้อ่านเข้ามา กล่องจะถูกล็อกกลับไปเป็นตัวที่ไฟล์เก่าระบุ แล้ว WH
		// จะยิงกล่องอื่นไม่ผ่าน โดยขึ้นแค่ "ข้อมูลไม่ถูกต้อง" ไม่บอกว่าเพราะอะไร
		if spec.Source == FlowSourceAllocation && spec.Code != ComponentITC {
			item.ExpectedPartNo = pickField(allocRow, spec.AllocPartKeys...)
			item.ExpectedSerialNo = pickField(allocRow, spec.AllocSerialKeys...)
		}
		// CW / CV / SM / MP / PH ใช้แถวตาม Spec code ของ Kanban (ถ้ามี)
		// Engine ยังใช้แถวตาม Product Spec ของแผนเหมือนเดิม
		itemSpecRow, itemSpecCode := specRow, specCode
		if spec.Source == FlowSourceCWCVITS {
			itemSpecRow, itemSpecCode = partSpecRow, partSpecCode
		}
		if keys := masterDataPartKeysOf(spec.Code); item.ExpectedPartNo == "" && len(keys) > 0 {
			item.ExpectedPartNo = pickField(itemSpecRow, keys...)
		}
		// Counter Weight เทียบน้ำหนักถ่วงด้วย ไม่ใช่แค่รหัส P/N
		if spec.Code == ComponentCW {
			item.ExpectedWeightTons = masterDataWeightTonsOf(itemSpecRow)
		}

		if chk, ok := issued[spec.Code]; ok {
			item.Issued = true
			item.IssueID = chk.ID
			item.IssuedPartNo = chk.PN
			item.IssuedSerialNo = chk.SN
			item.IssuedBy = chk.CheckedBy
			if !chk.CheckedDatetime.IsZero() {
				item.IssuedAt = chk.CheckedDatetime.Format(time.RFC3339)
			}
		}

		if asm, ok := assembled[spec.Code]; ok {
			item.MFGConfirmed = strings.EqualFold(asm.Status, models.MFGStatusMatched)
			item.MFGSerialNo = asm.SerialNo
			item.MFGPhotoURL = asm.PhotoURL
			item.MFGID = asm.ID
			if asm.CheckDate != nil {
				item.MFGAt = asm.CheckDate.Format(time.RFC3339)
			}
		}

		// IT Controller ไม่มี P/N + S/N กำหนดไว้ล่วงหน้าแล้ว
		//
		// ไฟล์ Planning WH ที่เคยระบุว่าเครื่องคันไหนใช้กล่องไหนเลิกใช้แล้ว
		// WH หยิบกล่องไหนก็ได้ที่ขออนุญาตส่งไปประเทศเดียวกับเครื่องคันนั้น
		// ความถูกต้องไปตรวจตอนสแกนแทน โดยเทียบกับทะเบียนใบนำเข้า
		// (ดู checkCountryAgainstLicense) จึงต้องไม่ถูกตีเป็น "ยังไม่มีแผน"
		itcOpen := spec.Code == ComponentITC && item.ExpectedPartNo == "" && item.ExpectedSerialNo == ""

		switch {
		case itcOpen:
			if item.Issued {
				item.Status = FlowStatusIssued
				item.Message = "WH จ่ายแล้ว"
			} else {
				item.Status = FlowStatusPending
				item.Message = "สแกน P/N และ S/N ของกล่อง — ระบบจะเทียบกับทะเบียนใบนำเข้าให้"
			}
		case item.ExpectedPartNo == "" && item.ExpectedSerialNo == "":
			item.Status = FlowStatusNoPlan
			if spec.Source == FlowSourceAllocation {
				item.Message = "ยังไม่มีแผนจ่าย " + item.Label + " ของเครื่องนี้ในไฟล์ Planning PCP"
			} else if strings.TrimSpace(itemSpecCode) == "" {
				item.Message = "ยังไม่รู้ Product Spec ของเครื่องนี้ — " + item.Label +
					" ต้องอ่าน Product Spec จาก Kanban แล้วเทียบกับ master_data"
			} else {
				item.Message = "ยังไม่มี P/N ของ " + item.Label + " ใน master_data สำหรับ Product Spec " + orDash(itemSpecCode)
			}
		case item.Issued:
			item.Status = FlowStatusIssued
			item.Message = "WH จ่ายแล้ว"
		default:
			item.Status = FlowStatusPending
			item.Message = "รอ WH จ่ายของ"
		}

		if item.Status != FlowStatusNoPlan {
			out.Total++
		}
		if item.Issued {
			out.Issued++
		}
		if item.MFGConfirmed {
			out.Assembly++
		}

		out.Items = append(out.Items, item)
	}

	return out
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "(ไม่ระบุ)"
	}
	return v
}

// ---------------------------------------------------------------------------
// API — ฝั่ง WH
// ---------------------------------------------------------------------------

// flowPlanDate: วันที่จ่ายของแถวนี้ ตัดเวลาทิ้งให้เหลือแค่วัน
//
// ไฟล์เขียนวันที่ได้หลายแบบ (25-Sep-26 · 2026-09-25 · 25/09/2026)
// ใช้ parseLicenseDate ตัวเดียวกับที่ระบบใช้อ่านวันที่จากไฟล์อยู่แล้ว
func flowPlanDate(allocRow map[string]string) *time.Time {
	raw := strings.TrimSpace(pickField(allocRow, "Main line"))
	if raw == "" {
		return nil
	}
	return parseLicenseDate(raw)
}

// FlowPlanAheadDays = WH เห็นเครื่องในแผนล่วงหน้ากี่วัน นับจากวันนี้
// FlowPlanBehindDays = WH ยังเห็น/จ่ายย้อนหลังได้กี่วัน นับจากวันนี้
//
// ตัวเลขมาจากรอบการเบิกของหน้างาน — WH เบิกล่วงหน้าได้ 1 เดือน
// ส่วนของที่เลยกำหนดจ่ายมาแล้วยังตามเก็บได้อีกครึ่งเดือน
//
// ข้อความบนหน้าเว็บอ่านสองค่านี้จาก API (planAheadDays / planBehindDays)
// แก้ที่นี่ที่เดียว หน้าจอเปลี่ยนตามเอง ไม่ต้องไปตามแก้ข้อความอีกจุด
const FlowPlanAheadDays = 30
const FlowPlanBehindDays = 15

// startOfDay: ตัดเวลาทิ้ง เหลือแต่วันที่ตามโซนเวลาของเครื่อง
//
// ใช้ time.Date ไม่ใช่ Truncate(24h) เพราะ Truncate ตัดจากเวลา UTC
// ที่ไทย (UTC+7) จะเพี้ยนไป 7 ชั่วโมง ของที่จ่ายก่อนบ่ายโมงจะถูกนับเป็นวันก่อนหน้า
func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// GetFlowMachines: GET /wh-flow/machines — รายชื่อ MC# ให้ WH เลือก
//
// ค่าปริยายคือ "เครื่องที่ต้องจ่ายตั้งแต่ย้อนหลังตาม FlowPlanBehindDays
// ไปจนถึงล่วงหน้าตาม FlowPlanAheadDays" ตามวันที่ Main line ในแผน Daily plan (Planning_PCP)
//
// WH เบิกของล่วงหน้า ไม่ได้จ่ายเฉพาะของที่ครบกำหนดวันนี้ ถ้าล็อกไว้วันเดียว
// เครื่องที่ต้องจ่ายพรุ่งนี้จะเลือกไม่ได้เลย ต้องรอข้ามวัน ซึ่งไม่ตรงกับงานจริง
//
// แต่ก็ไม่โชว์ทั้งเดือน เพราะแผนหนึ่งเดือนมีเครื่องเป็นร้อย คนหน้างานต้องไล่หาเอง
// ว่าอันไหนของช่วงนี้ ซึ่งเป็นจุดที่หยิบผิดเครื่องได้ง่าย
//
//	date=YYYY-MM-DD  ดูของวันนั้นวันเดียว (เช่นตามเก็บของเมื่อวาน)
//	date=all         ดูทั้งหมด ไม่กรองวัน
func GetFlowMachines(c *gin.Context) {
	alloc := flowAllocIndex()
	specs := flowSpecIndex()

	kw := strings.ToUpper(strings.TrimSpace(c.Query("keyword")))

	// กรองตามวันจ่าย — ค่าว่างคือช่วง "ย้อนหลัง 15 วัน ถึงอีก 30 วันข้างหน้า"
	//
	// นับรวมวันนี้ด้วย ช่วงจึงกว้าง 46 วันปฏิทิน (ย้อนหลัง 15 + วันนี้ + อีก 30)
	// ระบุ date มาเจาะจง = เอาวันนั้นวันเดียวเหมือนเดิม
	dateQ := strings.ToLower(strings.TrimSpace(c.Query("date")))
	var fromDay, toDay *time.Time
	if dateQ != "all" {
		if dateQ == "" {
			today := startOfDay(time.Now())
			f := today.AddDate(0, 0, -FlowPlanBehindDays)
			t := today.AddDate(0, 0, FlowPlanAheadDays)
			fromDay, toDay = &f, &t
		} else if d := parseLicenseDate(dateQ); d != nil {
			t := startOfDay(*d)
			fromDay, toDay = &t, &t
		}
	}

	machines := make([]string, 0, len(alloc))
	for _, row := range alloc {
		if mc := pickField(row, "Machine S/N"); mc != "" {
			machines = append(machines, strings.ToUpper(mc))
		}
	}
	sort.Strings(machines)

	out := make([]FlowMachine, 0, len(machines))
	skippedByDate := 0
	for _, mc := range machines {
		if fromDay != nil {
			d := flowPlanDate(flowAllocFor(alloc, mc))
			// เครื่องที่ไม่มีวันจ่ายในแผน ยังโชว์ไว้เสมอ — ไม่ใช่ความผิดของคนหน้างาน
			// ที่ไฟล์กรอกไม่ครบ ถ้าซ่อนไป ของจะค้างโดยไม่มีใครเห็น
			if d != nil {
				day := startOfDay(*d)
				if day.Before(*fromDay) || day.After(*toDay) {
					skippedByDate++
					continue
				}
			}
		}
		m := buildFlowMachine(mc, alloc, specs, "")
		if kw != "" &&
			!strings.Contains(strings.ToUpper(m.MachineNo), kw) &&
			!strings.Contains(strings.ToUpper(m.LotNo), kw) &&
			!strings.Contains(strings.ToUpper(m.Customer), kw) &&
			!strings.Contains(strings.ToUpper(m.SpecCode), kw) {
			continue
		}
		// รายการเครื่องไม่ต้องส่งรายละเอียดทุกชิ้น
		m.Items = nil
		out = append(out, m)
	}

	resp := gin.H{"rows": out, "total": len(out)}
	if fromDay != nil {
		// planDate คงชื่อเดิมไว้เพื่อไม่ให้ของเก่าที่อ่านฟิลด์นี้พัง
		resp["planDate"] = fromDay.Format("2006-01-02")
		resp["planDateTo"] = toDay.Format("2006-01-02")
		resp["planAheadDays"] = FlowPlanAheadDays
		resp["planBehindDays"] = FlowPlanBehindDays
		resp["hiddenByDate"] = skippedByDate
	}
	c.JSON(200, resp)
}

// GetFlowMachine: GET /wh-flow/machines/:machineNo — แผนของเครื่อง 1 เครื่อง
func GetFlowMachine(c *gin.Context) {
	machineNo := strings.TrimSpace(c.Param("machineNo"))
	if machineNo == "" {
		c.JSON(400, gin.H{"message": "กรุณาระบุ MC#"})
		return
	}
	alloc := flowAllocIndex()
	if flowAllocFor(alloc, machineNo) == nil {
		c.JSON(404, gin.H{
			"message": "ไม่พบเครื่อง " + strings.ToUpper(machineNo) + " ในไฟล์ Planning PCP",
		})
		return
	}
	c.JSON(200, buildFlowMachine(machineNo, alloc, flowSpecIndex(), ""))
}

// GetFlowMachineBySerial: GET /wh-flow/by-serial?sn=... — หาเครื่องจาก S/N ที่ยิง
//
// MFG ยิงบาร์โค้ดบนกล่องแล้วได้ S/N มา แต่ระบบเก็บข้อมูลเป็นรายเครื่อง
// จึงต้องย้อนจาก S/N ไปหาว่า WH จ่ายกล่องนี้ให้เครื่องไหน
//
// หาจากบันทึกการจ่ายของ (part_checks) เพราะนั่นคือที่เดียวที่ผูก S/N กับเครื่อง
// ไม่ได้หาจากทะเบียนใบอนุญาต เพราะทะเบียนบอกแค่ว่ากล่องมีจริง
// ไม่ได้บอกว่าถูกจ่ายให้เครื่องไหน
//
// เอาครั้งล่าสุดถ้ามีหลายรายการ เผื่อกล่องถูกเปลี่ยนระหว่างทาง
func GetFlowMachineBySerial(c *gin.Context) {
	sn := strings.TrimSpace(c.Query("sn"))
	if sn == "" {
		c.JSON(400, gin.H{"message": "กรุณาระบุ S/N"})
		return
	}

	variants := CodeVariants(sn)
	if len(variants) == 0 {
		variants = []string{sn}
	}

	var row models.PartCheck
	err := config.DB.
		Where("sn IN ?", variants).
		Where("match_status = ?", models.MatchStatusMatch).
		Order("checked_datetime desc").First(&row).Error
	if err != nil {
		c.JSON(404, gin.H{
			"message": "ยังไม่มีการจ่ายของสำหรับ S/N " + sn,
		})
		return
	}

	machineNo := strings.TrimSpace(row.MachineNo)
	alloc := flowAllocIndex()
	m := buildFlowMachine(machineNo, alloc, flowSpecIndex(), "")
	c.JSON(200, gin.H{
		"machine":   m,
		"serialNo":  strings.TrimSpace(row.SN),
		"partNo":    strings.TrimSpace(row.PN),
		"component": strings.ToUpper(strings.TrimSpace(row.PartType)),
	})
}

// FlowIssueRow: 1 แถวในตารางประวัติการจ่ายของ
type FlowIssueRow struct {
	ID        uint   `json:"id"`
	MachineNo string `json:"machineNo"`
	Component string `json:"component"`
	Label     string `json:"label"`
	PartNo    string `json:"partNo"`
	SerialNo  string `json:"serialNo"`
	IssuedBy  string `json:"issuedBy"`
	IssuedAt  string `json:"issuedAt"`
	LotNo     string `json:"lotNo"`
	Customer  string `json:"customer"`
	SpecCode  string `json:"specCode"`

	MFGConfirmed bool   `json:"mfgConfirmed"`
	MFGSerialNo  string `json:"mfgSerialNo"`
}

// GetFlowIssues: GET /wh-flow/issues — ของที่ WH จ่ายไปแล้วทั้งหมด (ใหม่สุดก่อน)
// ตารางนี้จะว่างตอนเริ่มต้น แล้วมีข้อมูลเมื่อ WH สแกนจ่ายของ
func GetFlowIssues(c *gin.Context) {
	known := map[string]bool{}
	for _, s := range flowComponents {
		known[s.Code] = true
	}

	var checks []models.PartCheck
	config.DB.Where("match_status = ?", models.MatchStatusMatch).
		Where("machine_no <> ?", "").
		Order("checked_datetime desc").Limit(2000).Find(&checks)

	// รายการที่ MFG ยืนยันแล้ว (ขั้นตอนใหม่) — key = MC#|component
	var assembled []models.MFGAssembly
	config.DB.Where("flow_version = ?", FlowVersionV2).Find(&assembled)
	confirmed := map[string]models.MFGAssembly{}
	for _, a := range assembled {
		key := NormalizeCodeValue(a.MachineNo) + "|" + strings.ToUpper(strings.TrimSpace(a.Component))
		confirmed[key] = a
	}

	alloc := flowAllocIndex()

	out := make([]FlowIssueRow, 0, len(checks))
	for _, r := range checks {
		comp := strings.ToUpper(strings.TrimSpace(r.PartType))
		if !known[comp] {
			continue
		}
		allocRow := flowAllocFor(alloc, r.MachineNo)
		if allocRow == nil {
			continue // ไม่ใช่รายการของขั้นตอนใหม่
		}
		row := FlowIssueRow{
			ID:        r.ID,
			MachineNo: r.MachineNo,
			Component: comp,
			Label:     ComponentLabel(comp),
			PartNo:    r.PN,
			SerialNo:  r.SN,
			IssuedBy:  r.CheckedBy,
			LotNo:     pickField(allocRow, "Lot no."),
			Customer:  pickField(allocRow, "Customer name"),
			SpecCode:  flowSpecCodeOf(allocRow, r.MachineNo, ""),
		}
		if !r.CheckedDatetime.IsZero() {
			row.IssuedAt = r.CheckedDatetime.Format(time.RFC3339)
		}
		if a, ok := confirmed[NormalizeCodeValue(r.MachineNo)+"|"+comp]; ok {
			row.MFGConfirmed = strings.EqualFold(a.Status, models.MFGStatusMatched)
			row.MFGSerialNo = a.SerialNo
		}
		out = append(out, row)
	}

	c.JSON(200, gin.H{"rows": out, "total": len(out)})
}

type FlowIssueRequest struct {
	MachineNo string `json:"machineNo" binding:"required"`
	// Component ว่างได้ — ระบบจะหาเองว่าเลขที่สแกนตรงกับรายการไหนของเครื่องนี้
	Component string `json:"component"`
	PartNo    string `json:"partNo"`
	SerialNo  string `json:"serialNo"`
}

// IssueFlowPart: POST /wh-flow/issue
// WH เลือก MC# แล้วสแกนของที่จะจ่าย — ระบบเทียบกับแผนก่อนบันทึก
func IssueFlowPart(c *gin.Context) {
	var req FlowIssueRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"message": err.Error()})
		return
	}

	component := strings.ToUpper(strings.TrimSpace(req.Component))

	machineNo := strings.ToUpper(strings.TrimSpace(req.MachineNo))
	alloc := flowAllocIndex()
	if flowAllocFor(alloc, machineNo) == nil {

		LogInvalidData(c, InvalidData{
			SourceTable: "WH_FLOW_ISSUE",
			Action:      "issue_invalid",
			MachineNo:   machineNo,
			Component:   component,
			Field:       "Machine No",
			WrongValue:  machineNo,
			Reason:      "ไม่พบเครื่อง " + machineNo + " ในไฟล์ Planning WH",
		})

		c.JSON(404, gin.H{"message": "ไม่พบเครื่อง " + machineNo + " ในไฟล์ Planning WH"})
		return
	}

	machine := buildFlowMachine(machineNo, alloc, flowSpecIndex(), "")

	scannedPN := strings.TrimSpace(req.PartNo)
	scannedSN := strings.TrimSpace(req.SerialNo)

	if scannedPN == "" && scannedSN == "" {
		c.JSON(400, gin.H{"message": "ยังไม่มีค่าที่สแกน"})
		return
	}

	// ไม่ได้ระบุชนิดมา (WH เลือกแค่ MC# แล้วสแกนตามแผน)
	// → หาเองว่าเลขที่สแกนตรงกับรายการไหนในแผนของเครื่องนี้
	if component == "" {
		component = detectFlowComponent(machine, scannedPN, scannedSN)
		if component == "" {

			// เก็บของที่สแกนผิดไว้ตรวจย้อนหลัง (ไม่ได้บันทึกเป็นการจ่ายของ)
			LogInvalidData(c, InvalidData{
				SourceTable:  "WH_FLOW_ISSUE",
				Action:       "issue_invalid",
				MachineNo:    machineNo,
				Field:        "Part#",
				WrongValue:   firstNonEmpty(scannedPN, scannedSN),
				CorrectValue: flowExpectedList(machine),
				Reason:       "Part# ที่สแกนไม่ตรงกับของที่เครื่องนี้ต้องใช้",
			})

			c.JSON(200, gin.H{
				"matched": false,
				"status":  FlowStatusMismatch,
				"message": FlowMsgInvalid,
				"detail":  flowExpectedSummary(machine),
			})
			return
		}
	}

	if flowComponentIndex(component) < 0 {
		c.JSON(400, gin.H{"message": "ชนิดของที่จ่ายไม่ถูกต้อง"})
		return
	}
	label := ComponentLabel(component)

	var item FlowItem
	for _, it := range machine.Items {
		if it.Component == component {
			item = it
			break
		}
	}

	if item.Status == FlowStatusNoPlan {

		LogInvalidData(c, InvalidData{
			SourceTable: "WH_FLOW_ISSUE",
			Action:      "issue_invalid",
			MachineNo:   machineNo,
			Component:   component,
			Field:       label,
			WrongValue:  firstNonEmpty(scannedPN, scannedSN),
			Reason:      "ไม่มีแผนจ่าย " + label + " ของเครื่องนี้ — " + item.Message,
		})

		c.JSON(200, gin.H{
			"matched": false,
			"status":  FlowStatusNoPlan,
			"message": FlowMsgInvalid,
			"detail":  item.Message,
		})
		return
	}

	// IT Controller ต้องสแกนทั้ง P/N และ S/N เสมอ แม้แผนจะไม่ได้กำหนดค่าไว้
	//
	// ค่าที่ถูกต้องมาจากทะเบียนใบนำเข้า ไม่ใช่จากแผน ถ้าไม่สแกนมาทั้งคู่
	// ก็ไม่มีอะไรให้เทียบ และของจะถูกจ่ายออกไปโดยไม่มีใครตรวจว่าตรงใบอนุญาตไหม
	if component == ComponentITC {
		if scannedPN == "" || scannedSN == "" {
			LogInvalidData(c, InvalidData{
				SourceTable: "WH_FLOW_ISSUE",
				Action:      "issue_invalid",
				MachineNo:   machineNo,
				Component:   component,
				Field:       "P/N + S/N#",
				WrongValue:  firstNonEmpty(scannedPN, scannedSN),
				Reason:      label + " ต้องสแกนทั้ง P/N และ S/N เพื่อเทียบกับทะเบียนใบนำเข้า",
			})
			c.JSON(400, gin.H{"message": label + " ต้องสแกนทั้ง P/N และ S/N"})
			return
		}
	}

	// ต้องสแกนอะไรบ้าง ดูจากแผนที่ WH อัปโหลด ไม่ได้ตายตัวตามชนิดของ
	if item.ExpectedPartNo != "" && scannedPN == "" {

		LogInvalidData(c, InvalidData{
			SourceTable:  "WH_FLOW_ISSUE",
			Action:       "issue_invalid",
			MachineNo:    machineNo,
			Component:    component,
			Field:        "P/N",
			CorrectValue: item.ExpectedPartNo,
			Reason:       label + " ยังไม่ได้สแกน P/N",
		})

		c.JSON(400, gin.H{"message": label + " ต้องสแกน P/N ด้วย"})
		return
	}
	if item.ExpectedSerialNo != "" && scannedSN == "" {

		LogInvalidData(c, InvalidData{
			SourceTable:  "WH_FLOW_ISSUE",
			Action:       "issue_invalid",
			MachineNo:    machineNo,
			Component:    component,
			Field:        "S/N#",
			CorrectValue: item.ExpectedSerialNo,
			Reason:       label + " ยังไม่ได้สแกน S/N#",
		})

		c.JSON(400, gin.H{"message": label + " ต้องสแกน S/N ด้วย"})
		return
	}

	// เทียบกับแผน — เทียบเฉพาะค่าที่แผนกำหนดไว้และมีการสแกนมา
	// ที่มาของค่าที่ใช้เทียบ — บอกให้ WH รู้ว่าต้องไปแก้ที่ไหนถ้าไม่ตรง
	expectedFrom := "ไฟล์ Planning PCP"
	if item.Source == FlowSourceCWCVITS {
		expectedFrom = "master_data (Product Spec " + orDash(machine.SpecCode) + ")"
	} else if component == ComponentITC {
		// IT Controller ไม่มีค่าที่คาดไว้จากแผนแล้ว ความถูกต้องมาจากทะเบียนใบนำเข้า
		expectedFrom = "ทะเบียนใบอนุญาตนำเข้า"
	}

	// wrongField = ช่องที่สแกนผิด 1 ช่อง — เก็บคู่ "ค่าที่สแกนได้" กับ "ค่าที่ถูกต้อง"
	// ไว้ลงตาราง audit_logs
	type wrongField struct {
		field    string
		scanned  string
		expected string
		reason   string
		serial   string
	}

	var problems []string
	var wrongs []wrongField

	if item.ExpectedPartNo != "" && scannedPN != "" && !SameCode(scannedPN, item.ExpectedPartNo) {
		msg := expectedFrom + " กำหนด P/N " + item.ExpectedPartNo + " แต่สแกนได้ " + scannedPN
		problems = append(problems, msg)
		wrongs = append(wrongs, wrongField{"P/N", scannedPN, item.ExpectedPartNo, msg, ""})
	}
	if item.ExpectedSerialNo != "" && scannedSN != "" && !SameCode(scannedSN, item.ExpectedSerialNo) {
		msg := expectedFrom + " กำหนด S/N# " + item.ExpectedSerialNo + " แต่สแกนได้ " + scannedSN
		problems = append(problems, msg)
		wrongs = append(wrongs, wrongField{"S/N#", scannedSN, item.ExpectedSerialNo, msg, ""})
	}

	// เทียบกับทะเบียนใบอนุญาตนำเข้า — เฉพาะของที่สแกน S/N รายกล่อง (IT Controller)
	// และเฉพาะเครื่องที่ส่ง Indonesia / Malaysia (ดู checkCountryAgainstLicense)
	//
	//	ไม่มี S/N ในทะเบียน      → ไม่ผ่าน (LOG ยังไม่ได้อัปใบนำเข้าของกล่องนี้)
	//	ประเทศในใบไม่ตรงกับแผน   → ไม่ผ่าน
	//
	// แผน Planning PCP ไม่ได้ระบุว่าเครื่องคันไหนต้องใช้กล่องไหน จึงไม่เทียบ P/N
	// ประเทศอื่นยิงอะไรมาก็บันทึก ไม่เทียบอะไรเลย

	// licenseItem = แถวในทะเบียนที่รองรับกล่องนี้ (nil = ไม่ได้เทียบ หรือไม่เจอ)
	// ใช้ผูกเลขใบนำเข้ากับการจ่ายของตอนบันทึก
	var licenseItem *models.LicenseItem

	// licenseMissingMsg = ข้อความเฉพาะกรณี "ไม่มีใบนำเข้ารองรับกล่องนี้"
	//
	// ต้องแยกออกมาจาก problems เพราะกรณีนี้ต้องขึ้นเลข IT Controller บนหน้าจอ
	// ไม่ใช่ขึ้นคำว่า "ข้อมูลไม่ถูกต้อง" รวม ๆ เหมือนกรณีอื่น — คนหน้างานต้องเอา
	// เลขนี้ไปแจ้ง WH จึงต้องเห็นเลขตั้งแต่ป๊อปอัปแรก
	var licenseMissingMsg string

	if component == ComponentITC && scannedSN != "" {
		chk := checkCountryAgainstLicense(scannedSN, machine.Customer)
		licenseItem = chk.Item
		if chk.Problem != "" {
			problems = append(problems, chk.Problem)
			wrongs = append(wrongs, wrongField{chk.Field, chk.Scanned, chk.Expected, chk.Problem, chk.Serial})
			if chk.NotFound {
				licenseMissingMsg = chk.Problem
			}
		}
	}

	if len(problems) > 0 {

		// สแกนไม่ตรงแผน — ระบบไม่บันทึกการจ่ายของ แต่เก็บทั้งค่าที่ผิดและค่าที่ถูก
		// ลง audit_logs ช่องละ 1 แถว เพื่อตรวจย้อนหลังได้ว่าผิดที่ P/N หรือ S/N#
		for _, w := range wrongs {
			LogInvalidData(c, InvalidData{
				SourceTable:  "WH_FLOW_ISSUE",
				Action:       "issue_invalid",
				MachineNo:    machineNo,
				Component:    component,
				Field:        w.field,
				WrongValue:   w.scanned,
				CorrectValue: w.expected,
				Reason:       w.reason,
			})
		}

		// ส่งคู่ค่าที่ไม่ตรงกลับไปด้วย ให้หน้าเว็บเลือกแสดงเองว่าจะโชว์ช่องไหน
		//
		// ไม่ส่งเป็นประโยคยาว เพราะหน้าเว็บจะจัดรูปแบบเอง (ป้ายสีแดง สองบรรทัด)
		// ถ้าส่งเป็นประโยคสำเร็จรูป หน้าเว็บจะแยกค่าออกมาจัดเองไม่ได้
		wrongList := make([]gin.H, 0, len(wrongs))
		for _, w := range wrongs {
			wrongList = append(wrongList, gin.H{
				"field":    w.field,
				"scanned":  w.scanned,
				"expected": w.expected,
				"serial":   w.serial,
			})
		}

		// ข้อความหลักบนป๊อปอัป
		//
		//	ไม่มีใบนำเข้ารองรับกล่องนี้  ขึ้นเลข IT Controller ที่ยิงมาตรง ๆ
		//	                            พร้อมบรรทัดบอกว่าต้องไปแจ้ง WH
		//	กรณีอื่น                     ขึ้น "ข้อมูลไม่ถูกต้อง" เหมือนเดิม
		//	                            แล้วให้หน้าเว็บจัดป้ายสองค่าจาก wrong เอง
		msg := FlowMsgInvalid
		note := ""
		if licenseMissingMsg != "" {
			msg = licenseMissingMsg
			note = ITControllerMissingHint
		}

		c.JSON(200, gin.H{
			"matched":        false,
			"status":         FlowStatusMismatch,
			"message":        msg,
			"note":           note,
			"licenseMissing": licenseMissingMsg != "",
			"detail":         strings.Join(problems, " · "),
			"wrong":          wrongList,
		})
		return
	}

	// ของชิ้นนี้ถูกจ่ายให้เครื่องอื่นไปแล้วหรือยัง
	if owner := flowSerialOwner(component, scannedPN, scannedSN, machineNo); owner != "" {

		LogInvalidData(c, InvalidData{
			SourceTable: "WH_FLOW_ISSUE",
			Action:      "issue_invalid",
			MachineNo:   machineNo,
			Component:   component,
			Field:       label,
			WrongValue:  firstNonEmpty(scannedSN, scannedPN),
			Reason:      label + " นี้ถูกจ่ายให้เครื่อง " + owner + " ไปแล้ว",
		})

		// ส่งคู่ค่าเหมือนกรณีประเทศไม่ตรง ให้หน้าเว็บแสดงเป็นป้ายได้
		//
		//   เครื่องที่เลือก   SK2101002
		//   จ่ายให้ไปแล้ว     SK2101001
		//
		// เป็นอีกกรณีที่คนหน้างานมองด้วยตาไม่เห็น กล่องอยู่ในมือแต่ไม่รู้ว่า
		// เคยถูกจ่ายให้ใครไปแล้ว ถ้าบอกแค่ "ข้อมูลไม่ถูกต้อง" จะไปหากล่องใหม่
		// ทั้งที่ของจริงคือต้องไปดูว่าเครื่องนั้นได้ของไปแล้วหรือยัง
		c.JSON(200, gin.H{
			"matched": false,
			"status":  FlowStatusMismatch,
			"message": FlowMsgInvalid,
			"detail":  label + " นี้ถูกจ่ายให้เครื่อง " + owner + " ไปแล้ว",
			"wrong": []gin.H{{
				"field":    "ของถูกใช้แล้ว",
				"scanned":  machineNo,
				"expected": owner,
			}},
		})
		return
	}

	userID, name := lookupUserName(c)
	now := time.Now()

	check := models.PartCheck{
		PartType:        component,
		PN:              scannedPN,
		SN:              scannedSN,
		MachineNo:       machineNo,
		MatchStatus:     models.MatchStatusMatch,
		MatchMessage:    "ตรงตาม " + expectedFrom + " ของเครื่อง " + machineNo,
		CheckedBy:       name,
		CheckedDatetime: now,
		UserID:          userID,
	}

	// ผูกการจ่ายของเข้ากับแถวในทะเบียนใบนำเข้า
	//
	// ไม่ผูกไว้ก็นับยอดได้ด้วยการ join ผ่าน S/N แต่จะเปราะ เพราะถ้าภายหลัง
	// มีการแก้หมายเลขเครื่องในไฟล์ ความเชื่อมโยงจะขาดโดยไม่มีร่องรอย
	// เก็บเลขใบนำเข้าไว้ตรงนี้เลย ยอดที่นับได้จึงตรวจย้อนหลังได้ว่ามาจากแถวไหน
	if licenseItem != nil {
		check.LicenseNo = licenseItem.LicenseNo
		check.InvoiceNo = licenseItem.InvoiceNo
		id := licenseItem.ID
		check.ImportLicenseItemID = &id
	}

	// จ่ายซ้ำชิ้นเดิมของเครื่องเดิม → อัปเดตรายการเดิมแทนการสร้างใหม่
	if item.Issued && item.IssueID != 0 {
		check.ID = item.IssueID
		if err := config.DB.Model(&models.PartCheck{}).Where("id = ?", item.IssueID).
			Updates(map[string]interface{}{
				"pn":               check.PN,
				"sn":               check.SN,
				"match_status":     check.MatchStatus,
				"match_message":    check.MatchMessage,
				"checked_by":       check.CheckedBy,
				"checked_datetime": check.CheckedDatetime,
				"user_id":          check.UserID,
			}).Error; err != nil {
			c.JSON(500, gin.H{"message": err.Error()})
			return
		}
	} else if err := config.DB.Create(&check).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("WH_FLOW_ISSUE", check.ID, "issue", machineNo+"/"+component, userID, name)

	c.JSON(201, gin.H{
		"matched": true,
		"status":  FlowStatusIssued,
		"message": FlowMsgSaved,
		"machine": buildFlowMachine(machineNo, alloc, flowSpecIndex(), ""),
	})
}

// detectFlowComponent: เดาว่าเลขที่สแกนเป็นของรายการไหนในแผนของเครื่องนี้
// เทียบ P/N ก่อน ถ้าไม่เจอค่อยเทียบ S/N ("" = ไม่ตรงกับรายการใดเลย)
func detectFlowComponent(machine FlowMachine, partNo, serialNo string) string {
	for _, it := range machine.Items {
		if it.ExpectedPartNo != "" && SameCode(it.ExpectedPartNo, partNo) {
			return it.Component
		}
	}
	if strings.TrimSpace(serialNo) != "" {
		for _, it := range machine.Items {
			if it.ExpectedSerialNo != "" && SameCode(it.ExpectedSerialNo, serialNo) {
				return it.Component
			}
		}
	}
	return ""
}

// flowExpectedList: รายการค่าที่ถูกต้องของเครื่องนี้ เขียนต่อกันบรรทัดเดียว
// ("" = ยังไม่รู้ว่าเครื่องนี้ต้องใช้ของอะไร) ใช้ทั้งในข้อความแจ้งเตือนและใน audit log
func flowExpectedList(machine FlowMachine) string {
	parts := make([]string, 0, len(machine.Items))
	for _, it := range machine.Items {
		if it.ExpectedPartNo == "" {
			continue
		}
		s := it.Label + ": " + it.ExpectedPartNo
		if it.ExpectedSerialNo != "" {
			s += " / S/N# " + it.ExpectedSerialNo
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, " · ")
}

// flowExpectedSummary: รายการที่ระบบคาดว่าจะได้รับของเครื่องนี้ (ใช้บอกตอนสแกนไม่ตรง)
//
//	IT Controller / Engine        → มาจากไฟล์ Planning WH
//	CW / CV / SM / MP / Pump HYD  → มาจาก master_data ตาม Product Spec ของเครื่อง
func flowExpectedSummary(machine FlowMachine) string {
	expected := flowExpectedList(machine)
	if expected == "" {
		if strings.TrimSpace(machine.SpecCode) == "" {
			return "เครื่องนี้ยังไม่รู้ Product Spec — กรุณาอัปโหลดไฟล์ Planning WH ที่มีคอลัมน์ Product Spec"
		}
		return "ไม่พบ P/N ของ Product Spec " + orDash(machine.SpecCode) +
			" ใน master_data — กรุณาอัปโหลด master_data ล่าสุด"
	}
	return "Part# นี้ไม่ตรงกับของที่เครื่องนี้ต้องใช้ (Product Spec " +
		orDash(machine.SpecCode) + ") — " + expected
}

// flowSerialOwner: เลขของชิ้นนี้ถูกจ่ายให้เครื่องอื่นไปแล้วหรือไม่ ("" = ยังไม่ถูกจ่าย)
func flowSerialOwner(component, pn, sn, machineNo string) string {
	// เช็คเฉพาะของที่มีหมายเลขเครื่องรายตัว
	//
	// ของเดิมถ้าไม่มี S/N จะเอา Part# มาใช้แทน แล้วถามว่า
	// "Part# นี้เคยจ่ายให้เครื่องอื่นหรือยัง"
	//
	// ใช้ไม่ได้ เพราะ CW / CV / SM / MP / PH ใช้ Part# ร่วมกันทุกเครื่อง
	// ที่เป็น Product Spec เดียวกัน — Part# มาจาก master_data ซึ่งผูกกับรุ่น
	// ไม่ได้ผูกกับตัวของ
	//
	// ผลคือจ่าย CW ให้เครื่องแรกได้ พอเครื่องที่สองรุ่นเดียวกันมาจ่าย
	// ระบบบอกว่าของชิ้นนี้ถูกจ่ายไปแล้วและปฏิเสธ ทั้งที่เป็นคนละชิ้นกัน
	// (ในข้อมูลจริงวันหนึ่งมี 11 เครื่อง จ่าย CW ไม่ได้ถึง 6 เครื่อง)
	//
	// ตอนนี้ไม่มี S/N = ไม่เช็ค เพราะไม่มีอะไรให้ระบุตัวชิ้นของได้
	needle := strings.TrimSpace(sn)
	if needle == "" {
		return ""
	}
	variants := CodeVariants(needle)
	if len(variants) == 0 {
		variants = []string{needle}
	}

	var rows []models.PartCheck
	config.DB.Where("part_type = ?", component).
		Where("match_status = ?", models.MatchStatusMatch).
		// ดูเฉพาะคอลัมน์ sn — ไม่ต้องดู pn เพราะ needle เป็น S/N เสมอแล้ว
		// ถ้ายังดู pn ด้วย จะกลับไปเจอปัญหาเดิมเมื่อของบางชิ้นบันทึก Part# ไว้ในช่อง sn
		Where("sn IN ?", variants).
		Limit(50).Find(&rows)

	for _, r := range rows {
		owner := strings.TrimSpace(r.MachineNo)
		if owner == "" || SameCode(owner, machineNo) {
			continue
		}
		return owner
	}
	return ""
}

// CancelFlowIssue: DELETE /wh-flow/issue/:id — ยกเลิกของที่จ่ายผิด (ถ้า MFG ยังไม่ยืนยัน)
func CancelFlowIssue(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(400, gin.H{"message": "id ไม่ถูกต้อง"})
		return
	}
	var row models.PartCheck
	if err := config.DB.First(&row, id).Error; err != nil {
		c.JSON(404, gin.H{"message": "ไม่พบรายการนี้"})
		return
	}

	asm := flowAssemblyIndex(row.MachineNo)
	if a, ok := asm[strings.ToUpper(row.PartType)]; ok && strings.EqualFold(a.Status, models.MFGStatusMatched) {
		c.JSON(400, gin.H{"message": "ยกเลิกไม่ได้ — MFG ยืนยันการประกอบไปแล้ว"})
		return
	}

	if err := config.DB.Delete(&models.PartCheck{}, id).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	userID, name := lookupUserName(c)
	CreateAuditLog("WH_FLOW_ISSUE", row.ID, "cancel", row.MachineNo+"/"+row.PartType, userID, name)

	c.JSON(200, gin.H{"deleted": true})
}

// ---------------------------------------------------------------------------
// API — ฝั่ง MFG
// ---------------------------------------------------------------------------

type FlowKanbanRequest struct {
	QRCode    string `json:"qrCode"`
	MachineNo string `json:"machineNo"`
}

// ---------------------------------------------------------------------------
// ข้อมูล Kanban ที่ถูกต้องของเครื่องหนึ่ง — ใช้ตอนเก็บ audit log
// ทำแบบเดียวกับฝั่ง WH ที่ใช้ flowExpectedList
// ---------------------------------------------------------------------------

// kanbanExpectedList: ข้อมูลที่ "ควรจะอยู่บน Kanban" ของเครื่องนี้ เขียนต่อกันบรรทัดเดียว
//
//	MC#: YN30100003 · Product Spec: YN15-0QD7BG131001 · ลูกค้า / ประเทศ: Singapore · CW P/N: YN60C00942P1_4.3T
//
// ("" = ยังไม่รู้ข้อมูลของเครื่องนี้เลย)
func kanbanExpectedList(machineNo string, allocRow map[string]string, specs map[string]map[string]string) string {

	parts := make([]string, 0, 4)

	if v := strings.TrimSpace(machineNo); v != "" {
		parts = append(parts, "MC#: "+v)
	}

	specCode, _ := flowPlanSpecCodeOf(allocRow, machineNo)
	if specCode != "" {
		parts = append(parts, "Product Spec: "+specCode)
	}

	if v := checkKanbanCustomerRow(machineNo, "", allocRow).Plan; v != "" {
		parts = append(parts, "ลูกค้า / ประเทศ: "+v)
	}

	if specRow := specs[NormalizeCodeValue(specCode)]; specRow != nil {
		if pn := masterDataPartNoOf(specRow, ComponentCW); pn != "" {
			cw := "CW P/N: " + pn
			if w := masterDataWeightTonsOf(specRow); w != "" {
				cw += "_" + w
			}
			parts = append(parts, cw)
		}
	}

	return strings.Join(parts, " · ")
}

// logKanbanMissingFields: ช่องบน Kanban ที่ "ขาด / ไม่ครบ"
//
// อ่าน QR ได้ แต่บางช่องว่าง — ระบบยังทำงานต่อได้ (ไปข้ามการตรวจข้อนั้น)
// จึงไม่บล็อก แต่เก็บลง audit log ไว้ทุกช่อง พร้อมค่าที่ถูกต้อง
// เพื่อตรวจย้อนหลังได้ว่า Kanban ใบไหนพิมพ์มาไม่ครบ
func logKanbanMissingFields(c *gin.Context, machineNo string, q SpecQR,
	allocRow map[string]string, specs map[string]map[string]string) {

	specCode, _ := flowPlanSpecCodeOf(allocRow, machineNo)
	specRow := specs[NormalizeCodeValue(specCode)]
	if specRow == nil && !specCodeValueEmpty(q.SpecCode) {
		specRow = specs[NormalizeCodeValue(q.SpecCode)]
	}

	miss := func(field, correct, reason string) {
		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_ISSUE",
			Action:       "kanban_incomplete",
			MachineNo:    machineNo,
			Field:        field,
			WrongValue:   "(ไม่มีค่าบน Kanban)",
			CorrectValue: correct,
			Reason:       reason,
		})
	}

	if specCodeValueEmpty(q.SpecCode) {
		miss("Product Spec", specCode, "QR บน Kanban ไม่มีช่อง Product Spec")
	}

	if customerValueEmpty(q.Customer) {
		miss("ลูกค้า / ประเทศ", checkKanbanCustomerRow(machineNo, "", allocRow).Plan,
			"QR บน Kanban ไม่มีช่องลูกค้า / ประเทศ")
	}

	// CW P/N ขาด → เทียบน้ำหนักถ่วงกับ master_data ไม่ได้เลย
	// (ถ้ามี CW P/N แต่ขาดน้ำหนักต่อท้าย จะถูกจับเป็น "ไม่ตรง" ใน partCheck อยู่แล้ว)
	if strings.TrimSpace(unwrapExcelText(q.CWPN)) == "" {
		correct := masterDataPartNoOf(specRow, ComponentCW)
		if w := masterDataWeightTonsOf(specRow); correct != "" && w != "" {
			correct += "_" + w
		}
		miss("CW P/N", correct,
			"QR บน Kanban ไม่มีช่อง CW P/N จึงเทียบ P/N และน้ำหนักถ่วงกับ master_data ไม่ได้")
	}
}

// ScanFlowKanban: POST /mfg-flow/kanban
// MFG สแกน QR บน Kanban → ระบบคืน MC#, Product Spec และของที่ WH จ่ายมา
func ScanFlowKanban(c *gin.Context) {
	var req FlowKanbanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"message": "ข้อมูลไม่ถูกต้อง"})
		return
	}

	raw := strings.TrimSpace(req.QRCode)
	machineNo := strings.ToUpper(strings.TrimSpace(req.MachineNo))
	specHint := ""
	itDeviceHint := ""
	customerHint := ""

	var q SpecQR
	if raw != "" {
		var ok bool
		if q, ok = ParseSpecQR(raw); ok {
			machineNo = q.MachineNo
			specHint = q.SpecCode
			itDeviceHint = q.ITDevice
			customerHint = q.Customer
		} else if machineNo == "" {
			// มี "," แต่ยังไม่ครบช่อง = เครื่องสแกนส่งมาไม่หมด
			// ห้ามตัดเศษข้อความไปใช้เป็น MC# เพราะจะกลายเป็น "ข้อมูลไม่ถูกต้อง" ทั้งที่แค่ยิงไม่ครบ
			if strings.Contains(raw, ",") {

				// เดา MC# จากช่องแรก เพื่อดึง "ข้อมูล Kanban ที่ถูกต้อง" มาเก็บคู่กันไว้
				hint := strings.ToUpper(strings.TrimSpace(strings.Split(raw, ",")[0]))
				expected := ""
				if allocHint := flowAllocFor(flowAllocIndex(), hint); allocHint != nil {
					expected = kanbanExpectedList(hint, allocHint, flowSpecIndex())
				} else {
					hint = ""
				}

				LogInvalidData(c, InvalidData{
					SourceTable:  "MFG_FLOW_ISSUE",
					Action:       "kanban_incomplete",
					MachineNo:    hint,
					Field:        "QR Kanban",
					WrongValue:   raw,
					CorrectValue: expected,
					Reason:       "QR บน Kanban อ่านมาได้ไม่ครบทุกช่อง",
				})

				c.JSON(200, gin.H{
					"found":          false,
					"message":        FlowMsgScanIncomplete,
					"detail":         "QR บน Kanban ต้องมีครบทุกช่อง (MC#, Product Spec, ลูกค้า, P/N ...) แต่อ่านมาได้ไม่ครบ",
					"scanIncomplete": true,
				})
				return
			}
			// QR ที่มีแต่เลขเครื่อง
			machineNo = strings.ToUpper(strings.Fields(raw)[0])
		}
	}

	if machineNo == "" {

		LogInvalidData(c, InvalidData{
			SourceTable: "MFG_FLOW_ISSUE",
			Action:      "kanban_invalid",
			Field:       "Machine No",
			WrongValue:  raw,
			Reason:      "อ่าน MC# จาก QR บน Kanban ไม่ได้",
		})

		c.JSON(200, gin.H{
			"found":   false,
			"message": FlowMsgInvalid,
			"detail":  "อ่าน MC# จาก QR ไม่ได้ — กรุณาสแกน QR บน Kanban อีกครั้ง",
		})
		return
	}

	specs := flowSpecIndex()
	alloc := flowAllocIndex()
	allocRow := flowAllocFor(alloc, machineNo)

	// เครื่องนี้ไม่อยู่ใน Planning WH — IT / Engine จะไม่มีแผนจ่าย แต่ CW / CV / SM / MP / PH
	// ไม่ได้พึ่งไฟล์นั้นแล้ว จึงไปต่อได้ถ้า Product Spec บน Kanban มีอยู่ใน master_data
	knownSpec := !specCodeValueEmpty(specHint) && specs[NormalizeCodeValue(specHint)] != nil
	if allocRow == nil && !knownSpec {

		LogInvalidData(c, InvalidData{
			SourceTable: "MFG_FLOW_ISSUE",
			Action:      "kanban_invalid",
			MachineNo:   machineNo,
			Field:       "Machine No",
			WrongValue:  machineNo,
			Reason: "ไม่พบเครื่องนี้ในไฟล์ Planning WH และ Product Spec \"" +
				specHint + "\" บน Kanban ก็ไม่มีใน master_data",
		})

		c.JSON(200, gin.H{
			"found":     false,
			"machineNo": machineNo,
			"message":   FlowMsgInvalid,
			"detail": "ไม่พบเครื่อง " + machineNo + " ในไฟล์ Planning WH และอ่าน Product Spec " +
				"ที่มีอยู่ใน master_data จาก Kanban ไม่ได้",
		})
		return
	}

	// ช่องบน Kanban ที่ขาด / ไม่ครบ — บันทึกไว้ใน audit log (ไม่บล็อก)
	logKanbanMissingFields(c, machineNo, q, allocRow, specs)

	// ลูกค้า / ประเทศบน Kanban ต้องตรงกับไฟล์ Planning WH ของเครื่องนี้ (ข้ามถ้าไม่มีไฟล์)
	customer := checkKanbanCustomerRow(machineNo, customerHint, allocRow)
	if customer.Blocked() {

		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_ISSUE",
			Action:       "kanban_invalid",
			MachineNo:    machineNo,
			Field:        "ลูกค้า / ประเทศ",
			WrongValue:   customer.QR,
			CorrectValue: customer.Plan,
			Reason:       customer.Detail,
		})

		c.JSON(200, gin.H{
			"found":            false,
			"machineNo":        machineNo,
			"message":          customer.Message,
			"detail":           customer.Detail,
			"customerMismatch": true,
			"customerCheck":    customer,
		})
		return
	}

	// ขั้นที่ 1 ของโฟลว์ใหม่ — เอา MC# + Product Spec บน Kanban ไปเทียบ master_data
	// ไฟล์ Planning (WH / MFG) ที่อัปโหลดไว้จะถูกใช้สอบทานเพิ่มอีกชั้นเท่านั้น
	planSpec, planSource := flowPlanSpecCodeOf(allocRow, machineNo)
	specCheck := checkKanbanSpecCodeFrom(machineNo, specHint, planSpec, planSource, specs)
	if specCheck.Blocked() {

		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_ISSUE",
			Action:       "kanban_invalid",
			MachineNo:    machineNo,
			Field:        "Product Spec",
			WrongValue:   specCheck.QR,
			CorrectValue: specCheck.Plan,
			Reason:       specCheck.Detail,
		})

		c.JSON(200, gin.H{
			"found":        false,
			"machineNo":    machineNo,
			"message":      specCheck.Message,
			"detail":       specCheck.Detail,
			"specMismatch": true,
			"specCheck":    specCheck,
		})
		return
	}

	// Product Spec อ่านได้ แต่ไม่มีแถวใน master_data — ส่วนใหญ่เกิดจากพิมพ์ผิดบน Kanban
	// ขั้นนี้ยังไม่บล็อก (ไปบล็อกตอนยืนยัน CW/CV/SM/MP/PH) แต่เก็บไว้ตรวจย้อนหลัง
	if specCheck.State == SpecCodeCheckNotInMaster {
		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_ISSUE",
			Action:       "kanban_invalid",
			MachineNo:    machineNo,
			Field:        "Product Spec",
			WrongValue:   specCheck.QR,
			CorrectValue: firstNonEmpty(specCheck.Plan, planSpec),
			Reason:       specCheck.Detail,
		})
	}

	// ...และเทียบ P/N ที่ติดมากับ Kanban กับ P/N ใน master_data ของ Product Spec นั้น
	partSpecCode := kanbanSpecCodeOverride(specCheck)
	if partSpecCode == "" {
		partSpecCode = specCheck.Used
	}
	partCheck := checkKanbanPartNos(q, partSpecCode, specs[NormalizeCodeValue(partSpecCode)])
	if partCheck.Blocked() {

		// ผิดได้หลายช่อง — เก็บทีละช่องว่าอ่านได้อะไร ที่ถูกคืออะไร
		for _, it := range partCheck.Items {
			if it.OK {
				continue
			}
			LogInvalidData(c, InvalidData{
				SourceTable:  "MFG_FLOW_ISSUE",
				Action:       "kanban_invalid",
				MachineNo:    machineNo,
				Component:    it.Component,
				Field:        it.Label + " " + it.Field + " (Kanban)",
				WrongValue:   it.QR,
				CorrectValue: it.MasterData,
				Reason:       partCheck.Detail,
			})
		}

		c.JSON(200, gin.H{
			"found":        false,
			"machineNo":    machineNo,
			"message":      partCheck.Message,
			"detail":       partCheck.Detail,
			"partMismatch": true,
			"partCheck":    partCheck,
			"specCheck":    specCheck,
		})
		return
	}

	machine := buildFlowMachineWith(machineNo, alloc, specs, specHint,
		kanbanSpecCodeOverride(specCheck))
	if machine.ITDevice == "" {
		machine.ITDevice = itDeviceHint
	}
	if machine.Customer == "" {
		machine.Customer = customerHint
	}

	pending := 0
	for _, it := range machine.Items {
		if it.Status == FlowStatusPending {
			pending++
		}
	}

	c.JSON(200, gin.H{
		"found":      true,
		"machine":    machine,
		"qrCode":     raw,
		"pending":    pending,
		"ready":      pending == 0 && machine.Issued > 0,
		"waitingWH":  pending > 0,
		"messageWH":  "ยังมีของที่ WH ยังไม่จ่าย " + strconv.Itoa(pending) + " รายการ — กรุณาติดต่อ WH",
		"machineNo":  machineNo,
		"specCode":   machine.SpecCode,
		"hasSpecRow": machine.HasSpecRow,

		"partSpecCode":   machine.PartSpecCode,
		"hasPartSpecRow": machine.HasPartSpecRow,

		"customerCheck":    customer,
		"customerMismatch": false,

		"specCheck":    specCheck,
		"specMismatch": false,
		"specWarning":  specCheck.Warned(),

		"partCheck":    partCheck,
		"partMismatch": false,
	})
}

type FlowConfirmRequest struct {
	MachineNo string `json:"machineNo" binding:"required"`
	Component string `json:"component" binding:"required"`
	QRCode    string `json:"qrCode"`
	// SerialNo = S/N# ที่ MFG สแกนจากตัวของ (เฉพาะพาร์ทที่ต้องสแกน S/N)
	SerialNo string `json:"serialNo"`
	// Confirmed = MFG กดยืนยันว่าของตรงกับที่ WH จ่ายมา
	Confirmed bool `json:"confirmed"`
}

// ConfirmFlowAssembly: POST /mfg-flow/confirm
// MFG ยืนยันว่าของที่ WH จ่ายมาถูกต้อง → บันทึกเป็นรายการประกอบ (รอแนบรูปต่อ)
func ConfirmFlowAssembly(c *gin.Context) {
	var req FlowConfirmRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(400, gin.H{"message": err.Error()})
		return
	}

	component := strings.ToUpper(strings.TrimSpace(req.Component))
	idx := flowComponentIndex(component)
	if idx < 0 {
		c.JSON(400, gin.H{"message": "ชนิดของไม่ถูกต้อง"})
		return
	}
	spec := flowComponents[idx]
	label := ComponentLabel(component)

	machineNo := strings.ToUpper(strings.TrimSpace(req.MachineNo))
	alloc := flowAllocIndex()
	allocRow := flowAllocFor(alloc, machineNo)
	// IT Controller / Engine ยังต้องมีแผนจ่ายใน Planning WH
	// CW / CV / SM / MP / PH ไม่ได้พึ่งไฟล์นั้นแล้ว — ใช้ Product Spec บน Kanban + master_data
	if allocRow == nil && spec.Source == FlowSourceAllocation {

		LogInvalidData(c, InvalidData{
			SourceTable: "MFG_FLOW_CONFIRM",
			Action:      "confirm_invalid",
			MachineNo:   machineNo,
			Component:   component,
			Field:       "Machine No",
			WrongValue:  machineNo,
			Reason:      "ไม่พบเครื่อง " + machineNo + " ในไฟล์ Planning WH",
		})

		c.JSON(200, gin.H{
			"matched": false,
			"status":  FlowStatusNoPlan,
			"message": FlowMsgInvalid,
			"detail":  "ไม่พบเครื่อง " + machineNo + " ในไฟล์ Planning WH",
		})
		return
	}

	// กันกรณียิง API ตรง ๆ โดยข้ามขั้นสแกน Kanban
	// CW / CV / SM / MP / PH ต้องมี QR จาก Kanban เสมอ — เอา Product Spec บน Kanban ไปเทียบ Master Data
	specs := flowSpecIndex()
	kanbanSpecCode := ""
	q, qrOK := ParseSpecQR(strings.TrimSpace(req.QRCode))
	if qrOK {
		customer := checkKanbanCustomerRow(machineNo, q.Customer, allocRow)
		if customer.Blocked() {

			LogInvalidData(c, InvalidData{
				SourceTable:  "MFG_FLOW_CONFIRM",
				Action:       "confirm_invalid",
				MachineNo:    machineNo,
				Component:    component,
				Field:        "ลูกค้า / ประเทศ",
				WrongValue:   customer.QR,
				CorrectValue: customer.Plan,
				Reason:       customer.Detail,
			})

			c.JSON(200, gin.H{
				"matched":          false,
				"status":           FlowStatusMismatch,
				"message":          customer.Message,
				"detail":           customer.Detail,
				"customerMismatch": true,
				"customerCheck":    customer,
			})
			return
		}
	}
	if spec.Source == FlowSourceCWCVITS {
		if !qrOK {

			LogInvalidData(c, InvalidData{
				SourceTable: "MFG_FLOW_CONFIRM",
				Action:      "confirm_invalid",
				MachineNo:   machineNo,
				Component:   component,
				Field:       "QR Kanban",
				WrongValue:  strings.TrimSpace(req.QRCode),
				Reason:      "ต้องสแกน MC# จาก QR บน Kanban ก่อนยืนยัน " + label,
			})

			c.JSON(200, gin.H{
				"matched":      false,
				"status":       FlowStatusMismatch,
				"message":      FlowMsgInvalid,
				"detail":       "ต้องสแกน MC# จาก QR บน Kanban ก่อนยืนยัน " + label,
				"specMismatch": true,
			})
			return
		}
		planSpec, planSource := flowPlanSpecCodeOf(allocRow, machineNo)
		specCheck := checkKanbanSpecCodeFrom(machineNo, q.SpecCode, planSpec, planSource, specs)
		if specCheck.BlockedForPart() {
			msg, detail := partBlockMessage(specCheck, label)

			LogInvalidData(c, InvalidData{
				SourceTable:  "MFG_FLOW_CONFIRM",
				Action:       "confirm_invalid",
				MachineNo:    machineNo,
				Component:    component,
				Field:        "Product Spec",
				WrongValue:   specCheck.QR,
				CorrectValue: specCheck.Plan,
				Reason:       detail,
			})

			c.JSON(200, gin.H{
				"matched":      false,
				"status":       FlowStatusMismatch,
				"message":      msg,
				"detail":       detail,
				"specMismatch": true,
				"specCheck":    specCheck,
			})
			return
		}
		kanbanSpecCode = kanbanSpecCodeOverride(specCheck)

		// P/N ที่ติดมากับ Kanban ต้องตรงกับ master_data ของ Product Spec นั้น
		partCheck := checkKanbanPartNos(q, kanbanSpecCode, specs[NormalizeCodeValue(kanbanSpecCode)])
		if partCheck.Blocked() {

			// ค่าบน Kanban ไม่ตรง master_data — เก็บทีละช่องว่าอ่านได้อะไร ที่ถูกคืออะไร
			for _, it := range partCheck.Items {
				if it.OK {
					continue
				}
				LogInvalidData(c, InvalidData{
					SourceTable:  "MFG_FLOW_CONFIRM",
					Action:       "confirm_invalid",
					MachineNo:    machineNo,
					Component:    it.Component,
					Field:        it.Label + " " + it.Field + " (Kanban)",
					WrongValue:   it.QR,
					CorrectValue: it.MasterData,
					Reason:       partCheck.Detail,
				})
			}

			c.JSON(200, gin.H{
				"matched":      false,
				"status":       FlowStatusMismatch,
				"message":      partCheck.Message,
				"detail":       partCheck.Detail,
				"partMismatch": true,
				"partCheck":    partCheck,
			})
			return
		}
	}

	machine := buildFlowMachineWith(machineNo, alloc, specs, "", kanbanSpecCode)
	if machine.Customer == "" && qrOK {
		machine.Customer = strings.TrimSpace(q.Customer)
	}
	var item FlowItem
	for _, it := range machine.Items {
		if it.Component == component {
			item = it
			break
		}
	}

	if !item.Issued {

		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_CONFIRM",
			Action:       "confirm_invalid",
			MachineNo:    machineNo,
			Component:    component,
			Field:        label,
			WrongValue:   strings.TrimSpace(req.SerialNo),
			CorrectValue: item.ExpectedPartNo,
			Reason:       "WH ยังไม่จ่าย " + label + " ของเครื่อง " + machineNo,
		})

		c.JSON(200, gin.H{
			"matched":  false,
			"status":   FlowStatusPending,
			"message":  FlowMsgInvalid,
			"detail":   "WH ยังไม่จ่าย " + label + " ของเครื่อง " + machineNo,
			"issuedBy": "",
		})
		return
	}

	// CW / CV / SM / MP / PH: P/N ที่ WH จ่าย ต้องตรงกับ P/N ของ Product Spec (จาก Kanban) ใน Master Data
	if spec.Source == FlowSourceCWCVITS && item.ExpectedPartNo != "" &&
		!SameCode(item.IssuedPartNo, item.ExpectedPartNo) {

		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_CONFIRM",
			Action:       "confirm_invalid",
			MachineNo:    machineNo,
			Component:    component,
			Field:        "P/N",
			WrongValue:   item.IssuedPartNo,
			CorrectValue: item.ExpectedPartNo,
			Reason: label + " P/N ที่ WH จ่าย ไม่ตรงกับ master_data ของ Product Spec " +
				orDash(machine.PartSpecCode),
		})

		c.JSON(200, gin.H{
			"matched":      false,
			"status":       FlowStatusMismatch,
			"message":      FlowMsgInvalid,
			"detail":       label + " P/N " + orDash(item.IssuedPartNo) + " ที่ WH จ่าย ไม่ตรงกับ master_data ของ Product Spec " + orDash(machine.PartSpecCode) + " (P/N " + item.ExpectedPartNo + ")",
			"specMismatch": true,
			"issuedBy":     item.IssuedBy,
		})
		return
	}

	if !req.Confirmed {

		LogInvalidData(c, InvalidData{
			SourceTable:  "MFG_FLOW_CONFIRM",
			Action:       "confirm_invalid",
			MachineNo:    machineNo,
			Component:    component,
			Field:        label,
			WrongValue:   strings.TrimSpace(req.SerialNo),
			CorrectValue: item.IssuedPartNo,
			Reason:       "MFG แจ้งว่าของไม่ตรงกับที่ WH จ่ายมา",
		})

		c.JSON(200, gin.H{
			"matched":  false,
			"status":   FlowStatusMismatch,
			"message":  FlowMsgInvalid,
			"detail":   label + " ไม่ตรงกับที่ WH จ่ายมา (" + orDash(item.IssuedPartNo) + ")",
			"issuedBy": item.IssuedBy,
		})
		return
	}

	serialNo := strings.TrimSpace(req.SerialNo)
	if spec.MFGNeedsSerial && serialNo == "" {
		c.JSON(400, gin.H{"message": label + " ต้องสแกน S/N# ก่อนบันทึก"})
		return
	}
	if !spec.MFGNeedsSerial && serialNo == "" {
		serialNo = item.IssuedSerialNo
	}

	// S/N ที่ MFG สแกน ต้องไม่ใช่ของเครื่องอื่น
	if spec.MFGNeedsSerial {
		if owner := flowAssemblySerialOwner(component, serialNo, machineNo); owner != "" {

			LogInvalidData(c, InvalidData{
				SourceTable:  "MFG_FLOW_CONFIRM",
				Action:       "confirm_invalid",
				MachineNo:    machineNo,
				Component:    component,
				Field:        "S/N#",
				WrongValue:   serialNo,
				CorrectValue: item.IssuedSerialNo,
				Reason:       label + " S/N# " + serialNo + " ถูกบันทึกกับเครื่อง " + owner + " ไปแล้ว",
			})

			c.JSON(200, gin.H{
				"matched":  false,
				"status":   FlowStatusMismatch,
				"message":  FlowMsgInvalid,
				"detail":   label + " S/N# " + serialNo + " ถูกบันทึกกับเครื่อง " + owner + " ไปแล้ว",
				"issuedBy": item.IssuedBy,
			})
			return
		}
	}

	userID, name := lookupUserName(c)
	now := time.Now()

	row := models.MFGAssembly{
		FlowVersion:     FlowVersionV2,
		MachineNo:       machineNo,
		Component:       component,
		ComponentLabel:  label,
		PartNo:          item.IssuedPartNo,
		SerialNo:        serialNo,
		Country:         machine.Customer,
		QRCode:          strings.TrimSpace(req.QRCode),
		Status:          models.MFGStatusMatched,
		DateAssembly:    &now,
		CheckDate:       &now,
		CreatedBy:       name,
		CreatedDatetime: now,
		UpdatedDatetime: now,
		UserID:          userID,

		WHMatched:         true,
		WHCheckedBy:       item.IssuedBy,
		WHCheckedDatetime: &now,
	}
	if component == ComponentITC {
		row.ITControllerNo = item.IssuedPartNo
	}

	// ยืนยันซ้ำของชิ้นเดิม → อัปเดตรายการเดิม
	if item.MFGID != 0 {
		row.ID = item.MFGID
		if err := config.DB.Model(&models.MFGAssembly{}).Where("id = ?", item.MFGID).
			Updates(map[string]interface{}{
				"part_no":          row.PartNo,
				"serial_no":        row.SerialNo,
				"status":           row.Status,
				"qr_code":          row.QRCode,
				"check_date":       row.CheckDate,
				"created_by":       row.CreatedBy,
				"updated_datetime": row.UpdatedDatetime,
				"flow_version":     FlowVersionV2,
			}).Error; err != nil {
			c.JSON(500, gin.H{"message": err.Error()})
			return
		}
		config.DB.First(&row, item.MFGID)
	} else if err := config.DB.Create(&row).Error; err != nil {
		c.JSON(500, gin.H{"message": err.Error()})
		return
	}

	CreateAuditLog("MFG_FLOW_CONFIRM", row.ID, "confirm", machineNo+"/"+component, userID, name)

	c.JSON(201, gin.H{
		"matched": true,
		"status":  models.MFGStatusMatched,
		"message": "ยืนยัน " + label + " ของเครื่อง " + machineNo + " แล้ว",
		"row":     row,
		"machine": buildFlowMachineWith(machineNo, alloc, specs, "", kanbanSpecCode),
	})
}

func flowAssemblySerialOwner(component, serial, machineNo string) string {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return ""
	}
	variants := CodeVariants(serial)
	if len(variants) == 0 {
		variants = []string{serial}
	}
	var rows []models.MFGAssembly
	config.DB.Where("component = ?", component).
		Where("flow_version = ?", FlowVersionV2).
		Where("serial_no IN ?", variants).
		Limit(50).Find(&rows)
	for _, r := range rows {
		owner := strings.TrimSpace(r.MachineNo)
		if owner == "" || SameCode(owner, machineNo) {
			continue
		}
		return owner
	}
	return ""
}
