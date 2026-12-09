package controllers

import (
	"strings"
	"unicode"
)

// ---------------------------------------------------------------------------
// ประเทศปลายทางของเครื่อง "ตามแผนล่าสุด"
//
// ปัญหาที่แก้: เครื่องเปลี่ยนประเทศระหว่างทางได้ (spec change)
//
//	รอบแรก   แผน PCP ของ MC# นี้ลงไว้ว่า Indonesia → อัปไฟล์แผน
//	รอบหลัง  แผนเปลี่ยนเป็น Malaysia             → อัปไฟล์แผนอีกครั้งเพื่ออัปเดต
//
// ทะเบียนใบอนุญาตนำเข้า (บัญชีแสดงหมายเลขเครื่อง) ไม่ได้ขยับตาม เพราะเป็นภาพ
// ณ วันที่ยื่นเอกสารนำเข้า คอลัมน์ "ส่งออกไปประเทศ" ของเครื่องตัวนั้นจึงยังเป็น
// Indonesia อยู่ตลอด กล่อง "ตรวจสอบและใช้งานใบอนุญาตนำออก" อ่านค่าจากที่นั่น
// ค้นด้วย S/N หรือ Machine No. จึงยังตอบ Indonesia ทั้งที่ของไปมาเลเซียไปแล้ว
//
// แผนผลิตรายเดือน (Planning PCP) คือทะเบียนที่ตามรอบอยู่จริง คนแก้แผนไปแก้ที่นั่น
// และอัปไฟล์ทับรอบเก่าทุกครั้ง ประเทศตามแผนจึงใหม่กว่าเสมอ
//
// ---------------------------------------------------------------------------
// ขอบเขตของการเปลี่ยนแปลงนี้
//
// ใช้เฉพาะ "การแสดงผล" สามที่:
//
//	buildSerialTrace      กล่องตรวจสอบและใช้งานใบอนุญาตนำออก (ช่องประเทศ)
//	licenseChainIndex     คอลัมน์ Import# / Export# ในตาราง QA
//	GetMFGAssemblies      ช่องลูกค้าในกล่องรายละเอียดการประกอบ และคอลัมน์ Country#
//	                      ในตาราง QA / ไฟล์ Excel MFG / PDF Check Sheet MFG
//
// ไม่แตะกติกาหน้างาน WH / MFG — การเทียบประเทศตอนสแกน (checkCountryAgainstLicense)
// ยังอ่านประเทศจากทะเบียนใบอนุญาตเหมือนเดิมทุกอย่าง เพราะงานตรงนั้นคือการจับว่า
// "แผนกับใบอนุญาตไม่ตรงกัน" ถ้าเอาค่าจากแผนไปเทียบกับแผนเอง ก็จะตรงกันเสมอ
// แล้วด่านนั้นหมดความหมาย
// ---------------------------------------------------------------------------

// planCountryKeyList: ชื่อคอลัมน์ประเทศ/ลูกค้าที่พบในตารางแผน
//
// "Customer name" มาก่อน เพราะเป็นชื่อที่ flowPlanningPCPIndex แปลงไว้ให้แล้ว
// (ชีต Daily plan เขียนหัวคอลัมน์ว่า Country Name ส่วนไฟล์ Planning WH เดิมเขียนว่า
// Customer name — ตัวสร้างดัชนีรวมให้เป็นชื่อเดียวตั้งแต่ตอนอ่าน)
// ที่เหลือเผื่อแถวที่ไม่ได้ผ่านตัวแปลง และเผื่อ prefix [+] ของคอลัมน์เสริม
var planCountryKeyList = []string{
	"Customer name", extraColumnPrefix + "Customer name",
	"Customer Name", extraColumnPrefix + "Customer Name",
	"Country Name", extraColumnPrefix + "Country Name",
	"Destination", extraColumnPrefix + "Destination",
	"Country", extraColumnPrefix + "Country",
}

// ---------------------------------------------------------------------------
// planCountryLookup: ตัวหาประเทศตามแผน ที่โหลดตารางแผน "ครั้งเดียว" ต่อการใช้งาน
//
// ---------------------------------------------------------------------------
// ทำไมต้องใช้ flowAllocIndex ไม่ใช่ไปอ่านตารางแผนเอง
//
// หน้า WH อ่านประเทศของเครื่องจาก flowAllocIndex() ช่อง "Customer name"
// ถ้าตรงนี้ไปไล่อ่าน dailyPlanIndex / flowSpecSheetIndex เองอีกชุด สองฝั่งจะมีกติกา
// ของตัวเองคนละชุด วันหนึ่งแก้ข้างหนึ่งแล้วลืมอีกข้าง หน้า WH กับหน้า MFG/QA
// จะตอบประเทศไม่ตรงกันโดยไม่มีใครรู้ว่าอันไหนถูก
//
// เรียกฟังก์ชันเดียวกับที่ WH ใช้ จึงไม่มีทางที่สองหน้าจะหลุดจากกัน
// flowAllocIndex ซ้อนลำดับไว้ให้แล้ว: ชีต Daily plan ชนะ → ชีต Specification sheet
// → ไฟล์ Planning WH เดิม (ถ้ายังมีข้อมูลเก่าค้างอยู่)
//
// ---------------------------------------------------------------------------
// ทำไมต้องเป็น struct
//
// ตาราง QA ไล่เครื่องเป็นร้อยแถวในคำขอเดียว ถ้าให้แต่ละแถวไปสร้างดัชนีใหม่
// (ซึ่งอ่านทั้งตาราง upload_data_rows ทุกครั้ง) คำขอเดียวจะกวาดตารางเป็นร้อยรอบ
// ---------------------------------------------------------------------------

type planCountryLookup struct {
	alloc map[string]map[string]string
	cache map[string]string
}

func newPlanCountryLookup() *planCountryLookup {
	return &planCountryLookup{
		alloc: flowAllocIndex(),
		cache: map[string]string{},
	}
}

// of: ประเทศปลายทางของ MC# ตามแผนล่าสุดที่อัปโหลดไว้
//
// คืนค่าว่างเมื่อไม่มีเครื่องคันนี้ในแผนเลย ซึ่งไม่ใช่ความผิดพลาด แค่ไม่มีข้อมูลให้ใช้
// ผู้เรียกต้องถอยไปใช้ประเทศที่บันทึกไว้เดิมตามปกติ
func (p *planCountryLookup) of(machineNo string) string {
	machineNo = strings.TrimSpace(machineNo)
	if machineNo == "" {
		return ""
	}
	if v, ok := p.cache[machineNo]; ok {
		return v
	}

	// flowAllocFor ลองเลขเครื่องทุกรูปแบบให้แล้ว (รวมรหัสที่ถูกเปลี่ยนภายหลัง)
	out := planValue(flowAllocFor(p.alloc, machineNo), planCountryKeyList...)

	// ไฟล์แผนรูปแบบเดิม (Planning / Daily Plan) — ไว้ให้ข้อมูลเก่าที่ยังค้างอยู่
	// machineIndex มี cache ของตัวเองอยู่แล้ว เรียกซ้ำไม่กวาดตารางใหม่
	if out == "" {
		out = plannedCountryOf(planForMachine(machineNo))
	}

	p.cache[machineNo] = out
	return out
}

// planCountryOfMachine: ใช้ครั้งเดียวจบ สำหรับผู้เรียกที่ดูเครื่องตัวเดียว
func planCountryOfMachine(machineNo string) string {
	return newPlanCountryLookup().of(machineNo)
}

// serialPlanCountry: ประเทศตามแผนของ "เครื่องที่กล่อง IT Controller ตัวนี้ถูกจ่ายให้"
//
// กล่อง IT Controller เองไม่มีแผน แผนเป็นของเครื่อง (MC#) ที่เอากล่องไปประกอบ
// จึงต้องรู้ก่อนว่ากล่องนี้ไปอยู่กับเครื่องคันไหน (มาจากบันทึกการจ่ายของ WH)
// ยังไม่ได้จ่าย = ยังไม่มีเครื่องให้ดูแผน คืนค่าว่าง
func serialPlanCountry(issuedMachineNo string) string {
	return planCountryOfMachine(issuedMachineNo)
}

// ---------------------------------------------------------------------------
// ข้อความแจ้งว่าเครื่องถูก spec change
//
//	Specification Change (Indonesia → Malaysia)
//
// ชื่อประเทศในไฟล์สะกดไม่เหมือนกัน (INDONESIA · indonesia · Indonesia )
// จึงจัดตัวพิมพ์ให้เป็นแบบเดียวกันก่อนแสดง ใช้กติกาเดียวกับ countryLabel ฝั่งหน้าเว็บ
// ไม่งั้นข้อความเดียวกันจะหน้าตาต่างกันไปตามว่าใครกรอกไฟล์
// ---------------------------------------------------------------------------

// countryLetters: นับตัวอักษร ไม่นับวรรค ขีด วงเล็บ
func countryLetters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func hasLowerRune(s string) bool {
	for _, r := range s {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}

// countryTitleWord: indonesia → Indonesia · laos(x) → Laos(X)
//
// ขึ้นต้นคำใหม่หลังทุกอักขระที่ไม่ใช่ตัวอักษรหรือตัวเลข จึงครอบ "-" "," "/" "("
func countryTitleWord(w string) string {
	var b strings.Builder
	head := true
	for _, r := range strings.ToLower(w) {
		if head && unicode.IsLetter(r) {
			b.WriteRune(unicode.ToUpper(r))
			head = false
			continue
		}
		b.WriteRune(r)
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			head = true
		}
	}
	return b.String()
}

// titleCaseCountry: จัดตัวพิมพ์ชื่อประเทศให้เป็นแบบเดียวกัน
//
//	INDONESIA     → Indonesia
//	SOUTH AFRICA  → South Africa
//	laos(x)       → Laos(X)
//
// แต่ "รหัส" ต้องไม่ถูกแปลง เพราะ ANZ-AU ที่กลายเป็น Anz-Au อ่านไม่ออกว่าคืออะไร
// และคนหน้างานหาในไฟล์ไม่เจอ แยกสองอย่างนี้ด้วยสองกติกา:
//
//  1. คำเดียว ตัวพิมพ์ใหญ่หมด และไม่เกิน 6 ตัวอักษร = รหัส → คงไว้ทั้งก้อน
//     (ANZ-AU · USA · UAE · UK) ส่วน INDONESIA ยาวกว่านั้น จึงถูกจัดตัวพิมพ์
//  2. ค่าที่ผสมตัวพิมพ์มาแล้ว (มีตัวเล็กอยู่บ้าง) = คนเขียนตั้งใจเขียนแบบนั้น
//     คำที่เป็นตัวใหญ่หมดและสั้น (ไม่เกิน 4 ตัวอักษร) จึงคงไว้ — "lao PDR" → "Lao PDR"
//     ไม่ใช้กติกานี้กับค่าที่ตัวใหญ่หมดทั้งก้อน ไม่งั้น "NEW ZEALAND" จะได้ "NEW Zealand"
func titleCaseCountry(s string) string {
	s = strings.TrimSpace(s)
	words := strings.Fields(s)
	if len(words) == 0 {
		return ""
	}

	mixed := hasLowerRune(s)
	if !mixed && len(words) == 1 && countryLetters(s) <= 6 {
		return s
	}

	out := make([]string, 0, len(words))
	for _, w := range words {
		if mixed && !hasLowerRune(w) && countryLetters(w) <= 4 {
			out = append(out, w)
			continue
		}
		out = append(out, countryTitleWord(w))
	}
	return strings.Join(out, " ")
}

// countryCompareKey: ทำชื่อประเทศให้เทียบกันได้ ทนความต่างที่ไม่ได้แปลว่าคนละประเทศ
//
// ไฟล์แผนเขียนตัวห้อยท้ายกำกับไว้บ่อย ("Laos(X)" · "Indonesia (X)") ส่วนทะเบียน
// ใบอนุญาตเขียนชื่อเปล่า ถ้าเทียบตรงตัวจะกลายเป็น "เปลี่ยนประเทศ" ทั้งที่ประเทศเดียวกัน
// แล้วป้าย Specification Change จะขึ้นรกไปทั้งตารางจนไม่มีใครเชื่อป้ายนี้อีก
//
// ตัดวงเล็บพร้อมข้างใน และตัดอักขระที่ไม่ใช่ตัวอักษร/ตัวเลขออกก่อนเทียบ
// ("ANZ-AU" กับ "ANZ AU" จึงเป็นค่าเดียวกัน)
func countryCompareKey(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range strings.ToUpper(s) {
		switch r {
		case '(', '[':
			depth++
			continue
		case ')', ']':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth > 0 {
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// specChangeLabel: ป้ายบอกว่าประเทศปลายทางถูกเปลี่ยนจากอะไรเป็นอะไร
//
// คืนค่าว่างเมื่อข้างใดข้างหนึ่งไม่มีค่า หรือทั้งสองข้างหมายถึงประเทศเดียวกัน
// เพราะ "เปลี่ยนจาก X เป็น X" ไม่ใช่การเปลี่ยน
func specChangeLabel(from, to string) string {
	ka, kb := countryCompareKey(from), countryCompareKey(to)
	if ka == "" || kb == "" || ka == kb {
		return ""
	}
	return "Specification Change (" + titleCaseCountry(from) + " → " + titleCaseCountry(to) + ")"
}
