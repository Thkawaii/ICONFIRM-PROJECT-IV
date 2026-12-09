package controllers

import (
	"strings"

	"iconfirm/config"
	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// สายประเทศของใบอนุญาตนำเข้า สำหรับช่อง "ค้นจากใบอนุญาตนำเข้า"
//
// ของเดิมช่องนี้อ่านจากชีตต่ออายุ (license_renewals) อย่างเดียว ใบนำเข้าจึงโผล่ใน
// ตัวเลือกก็ต่อเมื่อมีคนไปเพิ่มใบนำออกในหน้าใบอนุญาตนำออกแล้วเท่านั้น
//
// แต่ใบนำเข้าเข้าระบบได้สองทาง และทั้งสองทางเขียนลงบัญชีเครื่อง (license_items)
// ไม่ใช่ชีตต่ออายุ: อัปไฟล์ Excel บัญชีแสดงหมายเลขเครื่อง กับกรอกฟอร์มเพิ่มบัญชี
// ใบที่เข้ามาสองทางนี้จึงหายไปจากตัวเลือก ทั้งที่ในไฟล์มีเลขใบนำออกกับประเทศ
// ครบอยู่แล้วในแถวของเครื่องแต่ละตัว
//
// ที่นี่จึงรวมสองแหล่งเข้าด้วยกัน: ชีตต่ออายุเป็นหลัก (มีวันที่ ยอดคงเหลือ
// ประวัติการต่อ) แล้วเติมสายที่ชีตยังไม่มีจากบัญชีเครื่อง
//
// เติมด้วยการสร้างแถวเสมือนแล้วส่งเข้าท่อเดิม (enrich → group) ไม่ได้เขียน
// ตรรกะสถานะขึ้นใหม่ สายที่มาจากบัญชีเครื่องจึงคิดวันหมดอายุและสถานะ
// ด้วยกติกาเดียวกับสายที่มาจากชีตเป๊ะ ๆ
//
// แถวเสมือนอยู่ในหน่วยความจำรอบนี้เท่านั้น ไม่ได้เขียนลงฐานข้อมูล
// ---------------------------------------------------------------------------

// importBranchGroups: ใบอนุญาตนำเข้าทุกใบ พร้อมสายประเทศของแต่ละใบ
func importBranchGroups() []LicenseGroup {
	var items []models.LicenseItem
	config.DB.Select("license_no", "export_country", "export_license_no", "export_issue_date").
		Where("license_no <> ''").Find(&items)

	rows, machines := mergeItemBranches(loadLicenseRenewals(), items)

	// คิดสถานะกับวันคงเหลือใหม่ทั้งชุด — แถวเสมือนเพิ่งต่อท้ายเข้ามาหลัง
	// loadLicenseRenewals คิดไปรอบหนึ่งแล้ว ถ้าไม่คิดซ้ำ สายที่มาจากบัญชีเครื่อง
	// จะไม่มีสถานะและไม่มีวันคงเหลือ ขึ้นหน้าเว็บเป็นป้ายว่างกับขีด
	enrichLicenseRenewals(rows)

	groups := groupLicenseRenewals(rows)

	// ติดจำนวนเครื่องรายสายกลับเข้าไป — ตัวเลขที่คนถามถึงคือ
	// "ใบนี้ออกไปประเทศไหน ประเทศละกี่เครื่อง"
	for gi := range groups {
		for bi := range groups[gi].Branches {
			key := branchKeyOf(groups[gi].ImportLicenseNo, groups[gi].Branches[bi].Country)
			groups[gi].Branches[bi].Machines = machines[key]
		}
	}
	return groups
}

// mergeItemBranches: เติมสายที่ชีตต่ออายุยังไม่มี จากบัญชีเครื่อง
//
// คืนแถวทั้งหมด (ของจริง + เสมือน) กับจำนวนเครื่องรายสาย
// ไม่แตะฐานข้อมูล เพื่อให้ทดสอบตรรกะการรวมสองแหล่งได้ตรง ๆ
func mergeItemBranches(rows []models.LicenseRenewal, items []models.LicenseItem) ([]models.LicenseRenewal, map[string]int) {
	// สายไหนที่ชีตต่ออายุมีอยู่แล้ว — คีย์เป็น ใบนำเข้า + ประเทศ
	covered := map[string]bool{}
	maxID := uint(0)
	maxSort := int64(0)
	for i := range rows {
		covered[branchKeyOf(rows[i].ImportLicenseNo, rows[i].Country)] = true
		if rows[i].ID > maxID {
			maxID = rows[i].ID
		}
		if rows[i].SortOrder > maxSort {
			maxSort = rows[i].SortOrder
		}
	}

	// นับเครื่องรายสาย และจำใบนำออกของสายนั้นจากบัญชีเครื่อง
	machines := map[string]int{}
	fromItems := map[string]models.LicenseRenewal{}
	order := []string{}
	for i := range items {
		lic := strings.TrimSpace(items[i].LicenseNo)
		if lic == "" {
			continue
		}
		key := branchKeyOf(lic, items[i].ExportCountry)
		if _, seen := machines[key]; !seen {
			order = append(order, key)
		}
		machines[key]++

		if covered[key] {
			continue
		}

		// แถวเสมือนของสายนี้ — มีแค่ใบนำเข้ากับประเทศ ไม่ใส่เลขใบนำออก
		//
		// คอลัมน์ใบนำออกในไฟล์บัญชีบอกว่าเครื่องตัวนี้ "จะ" ออกไปกับใบไหน
		// ไม่ได้แปลว่าใบนั้นถูกออกแล้ว ใบนำออกเกิดขึ้นตอนคนกรอกฟอร์มเพิ่มใบนำออก
		// เท่านั้น เอาเลขจากไฟล์มาตั้งเป็นใบที่ออกแล้วจะกลายเป็นว่าใบนำเข้าที่เพิ่ง
		// อัปไฟล์เข้ามา มีใบนำออกครบตั้งแต่ยังไม่มีใครออกให้
		//
		// สายนี้จึงขึ้นในตัวเลือกพร้อมจำนวนเครื่อง แต่ยังไม่มีใบให้เลือกใช้
		// จนกว่าจะมีคนไปเพิ่มใบนำออกของประเทศนั้น
		if _, have := fromItems[key]; have {
			continue
		}
		fromItems[key] = models.LicenseRenewal{
			ImportLicenseNo: lic,
			Country:         strings.TrimSpace(items[i].ExportCountry),
		}
	}

	// ต่อแถวเสมือนท้ายแถวจริง ให้ ID กับลำดับไม่ชนของจริง
	// (enrichLicenseRenewals ใช้ ID เป็นคีย์นับรอบการต่ออายุ ชนกันแล้วนับผิด)
	nextID := maxID
	nextSort := maxSort
	for _, key := range order {
		row, ok := fromItems[key]
		if !ok {
			continue
		}

		// ไม่ตั้งสต็อก เพราะสต็อกคือยอดของใบนำออก ซึ่งสายนี้ยังไม่มี
		// จำนวนเครื่องไปอยู่ที่ Machines ของสาย ไม่ใช่ที่นี่
		nextID++
		nextSort++
		row.ID = nextID
		row.SortOrder = nextSort
		rows = append(rows, row)
	}

	return rows, machines
}

// branchKeyOf: คีย์ของหนึ่งสาย = ใบนำเข้า + ประเทศ
//
// ใช้ตัวแปลงประเทศตัวเดียวกับที่ชีตใช้จับสาย ไม่งั้น "Indonesia" จากไฟล์
// กับ "INDONESIA" จากชีตจะกลายเป็นคนละสาย แล้วใบเดียวจะขึ้นสองอัน
func branchKeyOf(importNo, country string) string {
	return NormalizeCodeValue(importNo) + "\x00" + ledgerCountryKey(country)
}
