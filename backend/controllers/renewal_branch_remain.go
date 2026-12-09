package controllers

import (
	"strings"

	"iconfirm/models"

	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// ยอดคงเหลือของ "สาย" ใบอนุญาตนำออก
//
// ใบนำออกใบหนึ่งต่ออายุได้เรื่อย ๆ การต่ออายุคือการเพิ่มแถวใหม่ที่ยกยอดคงเหลือ
// ของใบเดิมมาตั้งต้น (ดู RenewLicenseExport) สายหนึ่งสายจึงมีหลายแถว และ
// ยอดที่ใช้งานจริงคือยอดของ "ใบล่าสุด" ในสายนั้น
//
//	ใบแรก  STOCK 60  REMAIN 57   ← ตัดไป 3 เครื่องตรงนี้ ประวัติผูกกับใบนี้
//	ต่อครั้งที่ 1  STOCK 60  REMAIN 57
//	ต่อครั้งที่ 2  STOCK 60  REMAIN 57   ← ใบที่ใช้อยู่ ยอดที่ทุกหน้าอ่าน
//
// ปัญหาของเดิม: การแก้หรือยกเลิกรายการตัดสต็อกขยับ remain ของ "ใบที่ถูกตัด"
// แถวเดียว ซึ่งหลังต่ออายุแล้วคือแถวที่ไม่มีใครอ่านอีก ยอดบนจอจึงไม่ขยับตาม
// แก้ 3 เป็น 5 แล้วใบที่ใช้อยู่ยังเหลือ 57 เท่าเดิม = ของหายไป 2 เครื่องเงียบ ๆ
//
// ตรงนี้จึงขยับยอดของ "ใบที่ถูกตัด และทุกใบที่ต่อจากใบนั้น" พร้อมกัน เพราะยอด
// ถูกยกต่อกันมาเป็นทอด ๆ การแก้ของที่เกิดก่อนย่อมกระทบยอดของทุกใบหลังจากนั้น
//
// นิยามของ "สาย" ใช้ชุดเดียวกับที่หน้าเว็บจับกลุ่ม คือ ใบนำเข้า + ประเทศ
// (ดู currentBranches ใน ExportLicensePanel.jsx) สิ่งที่คนเห็นบนจอกับสิ่งที่
// ถูกขยับจริงจึงเป็นก้อนเดียวกัน ไม่ใช่คนละนิยามแล้วยอดเพี้ยนคนละทาง
// ---------------------------------------------------------------------------

// renewalBranchKey: คีย์ของสาย — ใบนำเข้า (ตัดอักขระคั่นออก) + ประเทศ
//
// ใบนำเข้าใบเดียวแบ่งโควต้าออกหลายประเทศได้ และแต่ละประเทศเดินต่ออายุของตัวเอง
// คนละรอบ ถ้าไม่แยกประเทศ การแก้ยอดสาย INDONESIA จะไปลดยอดสาย MALAYSIA ด้วย
func renewalBranchKey(r models.LicenseRenewal) string {
	return NormalizeCodeValue(r.ImportLicenseNo) + "|" + strings.ToUpper(strings.TrimSpace(r.Country))
}

// renewalIsNewer: ใบ a ใหม่กว่าใบ b ในสายเดียวกันหรือไม่
//
// เรียงตามวันที่ออกใบก่อน ใบที่ไม่ได้กรอกวันถือว่าเก่ากว่าใบที่กรอกไว้
// (เดาไม่ได้ว่าใหม่กว่า) แล้วค่อยถอยไปใช้ลำดับแถวและ id
// กติกาเดียวกับ isNewer ของหน้าเว็บ เพื่อให้ "ใบล่าสุด" เป็นใบเดียวกันทั้งสองฝั่ง
func renewalIsNewer(a, b models.LicenseRenewal) bool {
	ta, tb := a.IssueDate, b.IssueDate
	if ta != nil && tb != nil && !ta.Equal(*tb) {
		return ta.After(*tb)
	}
	if ta != nil && tb == nil {
		return true
	}
	if ta == nil && tb != nil {
		return false
	}
	if a.SortOrder != b.SortOrder {
		return a.SortOrder > b.SortOrder
	}
	return a.ID > b.ID
}

// branchRenewalsFrom: ใบที่ถูกตัด และทุกใบที่ต่อจากใบนั้นในสายเดียวกัน
//
// อ่านเฉพาะคอลัมน์ที่ใช้คิดยอด การเขียนกลับทำทีละแถวด้วย id จึงไม่ต้องโหลดทั้งแถว
func branchRenewalsFrom(tx *gorm.DB, src models.LicenseRenewal) ([]models.LicenseRenewal, error) {
	var list []models.LicenseRenewal
	if err := tx.Model(&models.LicenseRenewal{}).
		Select("id", "import_license_no", "country", "stock", "remain", "has_remain", "issue_date", "sort_order").
		Find(&list).Error; err != nil {
		return nil, err
	}

	key := renewalBranchKey(src)
	out := make([]models.LicenseRenewal, 0, 4)
	for i := range list {
		r := list[i]
		if renewalBranchKey(r) != key {
			continue
		}
		// ใบที่เก่ากว่าใบที่ถูกตัดไม่เกี่ยว ยอดของมันถูกยกมาตั้งต้นไปแล้ว
		if r.ID != src.ID && !renewalIsNewer(r, src) {
			continue
		}
		out = append(out, r)
	}
	// ใบต้นทางต้องอยู่ในชุดเสมอ เผื่อค่าที่ส่งมายังไม่ถูกเขียนลงฐานข้อมูล
	if len(out) == 0 {
		out = append(out, src)
	}
	return out, nil
}

// branchRemainRoom: สายนี้ยังตัดเพิ่มได้อีกกี่เครื่อง
//
// เอาใบที่เหลือน้อยที่สุดในสาย เพราะการตัดเพิ่มลดยอดของทุกใบพร้อมกัน
// ใบใดใบหนึ่งติดลบก็เท่ากับตัดเกินของที่มีจริง
// คืน false เมื่อไม่มีใบไหนในสายกรอกยอดคงเหลือไว้ = ไม่มียอดให้เทียบ
func branchRemainRoom(rows []models.LicenseRenewal) (int, bool) {
	room, ok := 0, false
	for i := range rows {
		if !rows[i].HasRemain {
			continue
		}
		if !ok || rows[i].Remain < room {
			room, ok = rows[i].Remain, true
		}
	}
	return room, ok
}

// applyBranchRemainDelta: ขยับยอดคงเหลือของทุกใบในชุดด้วยส่วนต่างเดียวกัน
//
// delta > 0 = ตัดเพิ่ม (ยอดลด) · delta < 0 = คืนยอด (ยอดเพิ่ม)
// ยอดเกินยอดตั้งต้นไม่ได้ ใบที่ STOCK 60 จะมี remain 61 ไม่ได้
func applyBranchRemainDelta(tx *gorm.DB, rows []models.LicenseRenewal, delta int) error {
	if delta == 0 {
		return nil
	}
	for i := range rows {
		r := rows[i]
		if !r.HasRemain {
			continue
		}
		after := r.Remain - delta
		if after < 0 {
			after = 0
		}
		if r.Stock > 0 && after > r.Stock {
			after = r.Stock
		}
		if after == r.Remain {
			continue
		}
		if err := tx.Model(&models.LicenseRenewal{}).
			Where("id = ?", r.ID).
			Update("remain", after).Error; err != nil {
			return err
		}
	}
	return nil
}

// renewalChainIDs: id ของทุกใบในสาย แมปด้วย id ของแต่ละใบในสายนั้น
//
// หน้าเว็บใช้ไล่ประวัติการตัดสต็อกทั้งสาย ไม่ใช่แค่ของใบที่กำลังเปิดดู
// ประวัติผูกกับใบที่ถูกตัด ซึ่งหลังต่ออายุแล้วไม่ใช่ใบที่แสดงอยู่ในตารางอีก
// ถ้ากรองด้วย id ของใบที่เปิดดูอย่างเดียว ประวัติของใบแรกจะหายไปทั้งก้อน
func renewalChainIDs(list []models.LicenseRenewal) map[uint][]uint {
	byKey := map[string][]uint{}
	for i := range list {
		k := renewalBranchKey(list[i])
		byKey[k] = append(byKey[k], list[i].ID)
	}
	out := make(map[uint][]uint, len(list))
	for i := range list {
		out[list[i].ID] = byKey[renewalBranchKey(list[i])]
	}
	return out
}
