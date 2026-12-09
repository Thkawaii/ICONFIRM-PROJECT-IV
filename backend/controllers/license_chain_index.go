package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// ใบนำออก "รอบล่าสุด" ของ IT Controller รายตัว — แบบอ่านทีเดียวได้ทั้งตาราง
//
// ปัญหาที่แก้: ตาราง QA คอลัมน์ Export# เคยโชว์ใบรอบแรก ไม่ใช่ใบที่ใช้อยู่
//
// เดิม GetMFGAssemblies อ่านเลขใบนำออกจากคอลัมน์ "เลขใบอนุญาตนำออก" ในบัญชีแสดง
// หมายเลขเครื่อง (models.LicenseItem.ExportLicenseNo) ซึ่งเป็นภาพ ณ วันที่ยื่นเอกสาร
// ไม่ได้ขยับตามการต่ออายุ
//
// ใบนำออกอายุสั้น (ประมาณ 6 เดือน) แต่ใบนำเข้าอยู่เป็นปี ใบนำเข้าใบเดียวจึงมีใบนำออก
// ต่อกันหลายรอบ (A001-1 → A001-2 → A001-3) ทะเบียนที่ตามรอบอยู่จริงคือชีตต่ออายุ
// QA ที่เปิดตารางมาดูจึงเห็นเลขใบที่หมดอายุไปแล้ว และถ้าเอาไปใส่เอกสารส่งออกก็ผิดใบ
//
// ตรรกะการเลือกใบเหมือนกล่อง "ตรวจสอบและใช้งานใบอนุญาตนำออก" (buildSerialTrace)
// ทุกขั้น เพื่อให้สองหน้าตอบเลขเดียวกันเสมอ:
//
//	S/N ของกล่อง IT
//	  └─ บัญชีแสดงหมายเลขเครื่อง → เลขใบนำเข้า + ประเทศปลายทาง
//	       └─ ชีตต่ออายุ จับด้วยเลขใบนำเข้า
//	            └─ เลือก "สายประเทศ" ให้ตรงกับปลายทางของเครื่อง
//	                 └─ ใบที่ออกล่าสุดภายในสายนั้น = ใบที่ใช้อยู่ตอนนี้
//
// ---------------------------------------------------------------------------
// ทำไมต้องเป็น index ไม่ใช่เรียก findRenewalsByImport ต่อแถว
//
// ตาราง QA ไล่รายการประกอบทั้งหมดในคำขอเดียว (หลักร้อยถึงหลักพันแถว)
// ของเดิมเรียก licenseItemBySerial ต่อแถว ซึ่งเมื่อหาแบบตรงตัวไม่เจอ
// จะกวาดตาราง license_items ทั้งตาราง — คำขอเดียวจึงกวาดซ้ำได้เป็นร้อยรอบ
//
// โหลดทั้งสองตารางครั้งเดียวแล้วทำดัชนีในหน่วยความจำ จึงเร็วกว่าของเดิมด้วย
// ไม่ใช่แค่ถูกกว่าของที่เพิ่มเข้าไป
// ---------------------------------------------------------------------------

// licenseChainIndex = ทะเบียนใบนำเข้า + ชีตต่ออายุ + แผนผลิต โหลดครั้งเดียว
type licenseChainIndex struct {
	// itemBySerial: S/N ของกล่อง IT (normalize) → แถวในบัญชีแสดงหมายเลขเครื่อง
	itemBySerial map[string]*models.LicenseItem

	// renewalsByImport: เลขใบนำเข้า (normalize) → ทุกแถวต่ออายุของใบนั้น
	renewalsByImport map[string][]models.LicenseRenewal

	plan *planCountryLookup
}

// licenseChainResult = คำตอบของ S/N หนึ่งตัว
type licenseChainResult struct {
	ImportLicenseNo string
	ExportLicenseNo string

	// Country = ประเทศที่ใช้เลือกสาย (แผนล่าสุดชนะทะเบียน)
	Country string

	// SpecChange = ป้าย "Specification Change (X → Y)" เมื่อแผนไม่ตรงกับทะเบียน
	SpecChange string

	// Found = เจอ S/N นี้ในบัญชีแสดงหมายเลขเครื่องหรือไม่
	Found bool
}

func newLicenseChainIndex() *licenseChainIndex {
	return newLicenseChainIndexWith(newPlanCountryLookup())
}

// newLicenseChainIndexWith: ใช้ตัวหาประเทศตามแผนที่สร้างไว้แล้วร่วมกัน
//
// ผู้เรียกที่ต้องใช้ทั้งสองอย่างในคำขอเดียว (เช่น GetMFGAssemblies ที่ต้องเติม
// ทั้งเลขใบนำออกและประเทศ) จะได้ไม่กวาดตารางแผนสองรอบ
func newLicenseChainIndexWith(plan *planCountryLookup) *licenseChainIndex {
	if plan == nil {
		plan = newPlanCountryLookup()
	}
	x := &licenseChainIndex{
		itemBySerial:     map[string]*models.LicenseItem{},
		renewalsByImport: map[string][]models.LicenseRenewal{},
		plan:             plan,
	}
	if config.DB == nil {
		return x
	}

	var items []models.LicenseItem
	config.DB.Find(&items)
	for i := range items {
		key := NormalizeCodeValue(items[i].MachineNo)
		if key == "" {
			continue
		}
		// S/N ซ้ำกันไม่ควรมี ถ้ามีให้แถวแรกชนะ เหมือนที่ licenseItemBySerial ทำ
		if _, seen := x.itemBySerial[key]; !seen {
			x.itemBySerial[key] = &items[i]
		}
	}

	var renewals []models.LicenseRenewal
	config.DB.Where("import_license_no <> ''").Find(&renewals)
	for i := range renewals {
		key := NormalizeCodeValue(renewals[i].ImportLicenseNo)
		if key == "" {
			continue
		}
		x.renewalsByImport[key] = append(x.renewalsByImport[key], renewals[i])
	}
	return x
}

// resolve: ใบนำเข้า + ใบนำออกรอบล่าสุด ของกล่อง IT ตัวนี้
//
//	serialNo           S/N ของกล่อง IT Controller ที่สแกนไว้
//	assembledMachineNo MC# ของเครื่องที่เอากล่องนี้ไปประกอบ — ใช้หาแผนล่าสุด
//	                   ส่งค่าว่างได้ แล้วจะใช้ประเทศจากทะเบียนตามเดิม
func (x *licenseChainIndex) resolve(serialNo, assembledMachineNo string) licenseChainResult {
	var out licenseChainResult

	key := NormalizeCodeValue(serialNo)
	if key == "" {
		return out
	}
	item := x.itemBySerial[key]
	if item == nil {
		return out
	}

	out.Found = true
	out.ImportLicenseNo = strings.TrimSpace(item.LicenseNo)
	out.Country = strings.TrimSpace(item.ExportCountry)

	// แผนผลิตล่าสุดของเครื่องชนะประเทศในทะเบียน — ทะเบียนไม่ขยับตามการเปลี่ยนแผน
	if planCountry := x.plan.of(assembledMachineNo); planCountry != "" {
		if label := specChangeLabel(out.Country, planCountry); label != "" {
			out.SpecChange = label
		}
		out.Country = planCountry
	}

	// ใบนำออกรอบล่าสุดของสายประเทศนี้
	if rows := x.renewalsByImport[NormalizeCodeValue(out.ImportLicenseNo)]; len(rows) > 0 {
		branchRows, _, _ := serialBranchRows(rows, out.Country, item.ExportLicenseNo)
		if last := latestRenewalOf(branchRows); last != nil {
			out.ExportLicenseNo = strings.TrimSpace(last.ExportLicenseNo)
		}
	}

	// ชีตต่ออายุไม่มีใบนี้ หรือทุกแถวไม่ได้กรอกวันออกใบ (latestRenewalOf เลือกไม่ได้)
	// ถอยไปใช้เลขที่บัญชีกรอกไว้ ดีกว่าโชว์ช่องว่าง
	if out.ExportLicenseNo == "" {
		out.ExportLicenseNo = strings.TrimSpace(item.ExportLicenseNo)
	}
	return out
}
