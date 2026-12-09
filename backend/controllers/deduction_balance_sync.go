package controllers

import (
	"sort"

	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// ยอดคงเหลือในประวัติการตัดสต็อก — คิดใหม่ทั้งสายเมื่อตัวเลขต้นทางขยับ
//
// คอลัมน์ "คงเหลือ" ในแท็บประวัติการตัดสต็อกคือ BalanceAfter ที่บันทึกไว้ตอนตัด
// ซึ่งคิดจากจำนวนบนใบ (STOCK) ของวันนั้น ตัวเลขชุดนี้จึงค้างอยู่กับค่าเก่าเมื่อ:
//
//	· แก้จำนวนบนใบ        60 → 65  ประวัติยังเล่าว่าเหลือ 57 / 55 ทั้งที่จริงเป็น 62 / 60
//	· แก้จำนวนที่ใช้       รายการกลางตาราง 3 → 5 แถวที่อยู่ถัดลงไปยังคิดจาก 3
//	· ยกเลิกรายการตัด     แถวที่อยู่ถัดลงไปยังหักยอดของรายการที่ถูกลบไปแล้ว
//
// ผลคือยอดบรรทัดสุดท้ายของประวัติไม่ตรงกับยอดคงเหลือที่ทุกหน้าอ่าน คนที่ไล่ดูประวัติ
// จะบวกลบตามไม่ได้ และไม่รู้ว่าตัวเลขไหนคือตัวเลขจริง
//
// ตรงนี้จึงเดินยอดใหม่ทั้งสาย: ตั้งต้นที่จำนวนบนใบ แล้วไล่หักตามลำดับที่ตัดจริง
//
//	คงเหลือก่อนตัด = ยอดที่เดินมาถึงแถวนั้น · คงเหลือหลังตัด = ยอดนั้น − จำนวนที่ใช้
//
// เดินจาก STOCK ไม่ใช่จาก REMAIN เพราะ REMAIN เป็นผลลัพธ์ของการหักทั้งหมด
// ถ้าตั้งต้นจากมัน ยอดจะอ้างตัวเองเป็นวงกลม ส่วน STOCK คือจำนวนที่ใบอนุญาตระบุไว้
// เป็นต้นทางจริงของทั้งสาย และเป็นช่องที่คนแก้
//
// คิดทั้งสาย (ใบนำเข้า + ประเทศ) ไม่ใช่แค่ใบเดียว เพราะการต่ออายุยกยอดกันมาเป็นทอด ๆ
// ของที่ตัดก่อนต่ออายุผูกอยู่กับใบเก่า แต่อยู่ในประวัติชุดเดียวกับใบที่ใช้อยู่
// ---------------------------------------------------------------------------

// branchRenewalsAll: ทุกใบในสายเดียวกับใบที่ให้มา เรียงจากใบแรกไปใบล่าสุด
//
// ต่างจาก branchRenewalsFrom ที่ตัดใบเก่ากว่าใบต้นทางออก — ตรงนี้ต้องได้ทั้งสาย
// เพราะประวัติการตัดผูกกับใบเก่าได้ และลำดับของใบคือลำดับที่ใช้ไล่ยอด
func branchRenewalsAll(tx *gorm.DB, src models.LicenseRenewal) ([]models.LicenseRenewal, error) {
	var list []models.LicenseRenewal
	if err := tx.Model(&models.LicenseRenewal{}).
		Select("id", "import_license_no", "country", "stock", "remain", "has_remain", "issue_date", "sort_order").
		Find(&list).Error; err != nil {
		return nil, err
	}

	key := renewalBranchKey(src)
	out := make([]models.LicenseRenewal, 0, 4)
	for i := range list {
		if renewalBranchKey(list[i]) == key {
			out = append(out, list[i])
		}
	}
	if len(out) == 0 {
		out = append(out, src)
	}
	// เรียงจากเก่าไปใหม่ ด้วยกติกาเดียวกับที่ใช้หาว่าใบไหนคือใบล่าสุด
	sort.SliceStable(out, func(i, j int) bool { return renewalIsNewer(out[j], out[i]) })
	return out, nil
}

// resyncBranchDeductionBalances: เดินยอดคงเหลือในประวัติการตัดสต็อกของสายนี้ใหม่
//
// ไม่แตะจำนวนที่ใช้ (Qty) และไม่แตะยอดคงเหลือของใบอนุญาต (license_renewals.remain)
// หน้าที่ของมันคือทำให้ตัวเลขที่ "เล่าเรื่อง" ในประวัติตรงกับจำนวนบนใบปัจจุบัน
//
// ข้ามเมื่อสายนี้ไม่ได้ระบุจำนวนบนใบไว้ (STOCK 0) เพราะไม่มีต้นทางให้ตั้งต้นเดิน
// เขียนกลับเฉพาะแถวที่ตัวเลขเปลี่ยนจริง
func resyncBranchDeductionBalances(tx *gorm.DB, src models.LicenseRenewal) error {
	chain, err := branchRenewalsAll(tx, src)
	if err != nil {
		return err
	}

	// จำนวนบนใบของสาย = ของใบล่าสุดที่ระบุไว้ (การต่ออายุยกค่านี้ต่อกันมา)
	stock := 0
	at := make(map[uint]int, len(chain))
	ids := make([]uint, 0, len(chain))
	for i := range chain {
		at[chain[i].ID] = i
		ids = append(ids, chain[i].ID)
		if chain[i].Stock > 0 {
			stock = chain[i].Stock
		}
	}
	// ใบที่เพิ่งถูกแก้อาจยังไม่ถูกเขียนลงฐานข้อมูลตอนที่อ่านมา ใช้ค่าที่ส่งมาแทน
	if _, ok := at[src.ID]; ok && src.Stock > 0 {
		stock = src.Stock
	}
	if stock <= 0 {
		return nil
	}

	var cuts []models.ITControllerDeduction
	if err := tx.Where("renewal_id IN ?", ids).Find(&cuts).Error; err != nil {
		return err
	}
	if len(cuts) == 0 {
		return nil
	}

	// ลำดับเดียวกับที่หน้าเว็บแสดง: ไล่ตามใบในสาย แล้วตามเวลาที่บันทึกภายในใบเดียวกัน
	sort.SliceStable(cuts, func(i, j int) bool {
		pi, pj := at[cuts[i].RenewalID], at[cuts[j].RenewalID]
		if pi != pj {
			return pi < pj
		}
		ti, tj := cuts[i].CreatedAt, cuts[j].CreatedAt
		if !ti.Equal(tj) {
			return ti.Before(tj)
		}
		return cuts[i].ID < cuts[j].ID
	})

	running := stock
	for i := range cuts {
		before := running
		after := before - cuts[i].Qty
		if after < 0 {
			after = 0
		}
		running = after
		if cuts[i].BalanceBefore == before && cuts[i].BalanceAfter == after {
			continue
		}
		if err := tx.Model(&models.ITControllerDeduction{}).
			Where("id = ?", cuts[i].ID).
			Updates(map[string]any{"balance_before": before, "balance_after": after}).Error; err != nil {
			return err
		}
	}
	return nil
}

// resyncDeductionBalancesByRenewalID: เรียกจากจุดที่มีแต่ id ของใบที่ถูกตัด
//
// ใบอาจถูกลบไปแล้ว (ยกเลิกรายการตัดของใบที่หายไป) กรณีนั้นไม่มีสายให้เดินยอด
func resyncDeductionBalancesByRenewalID(tx *gorm.DB, renewalID uint) error {
	var row models.LicenseRenewal
	if err := tx.First(&row, renewalID).Error; err != nil {
		return nil
	}
	return resyncBranchDeductionBalances(tx, row)
}
