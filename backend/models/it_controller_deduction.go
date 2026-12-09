package models

import "time"

// ---------------------------------------------------------------------------
// ประวัติการตัดสต็อก IT Controller
//
// 1 แถว = การใช้ IT Controller ไป 1 ครั้ง ตาม Invoice 1 ใบ
//
// ยอดคงเหลือจริงเก็บอยู่ที่ license_renewals.remain ของใบนำออกใบนั้น
// ตารางนี้เป็นสมุดบันทึกว่าใครตัดเมื่อไหร่ ตัดไปเท่าไหร่ ด้วย Invoice ใบไหน
// ไม่ได้เป็นแหล่งความจริงของยอดคงเหลือ
//
// เก็บ BalanceAfter ไว้ด้วย แม้จะคำนวณย้อนได้ เพราะถ้าใบนั้นถูกแก้หรือถูกลบทีหลัง
// ประวัติยังต้องบอกได้ว่า "ตอนนั้น" เหลือเท่าไหร่ ไม่ใช่เหลือเท่าไหร่ตอนนี้
// ---------------------------------------------------------------------------

type ITControllerDeduction struct {
	ID uint `gorm:"primaryKey"`

	// RenewalID = ใบนำออกที่ถูกตัดยอด (license_renewals.id)
	RenewalID uint `gorm:"index;not null"`

	// สำเนาค่าที่ใช้ตอนตัด เผื่อใบต้นทางถูกแก้หรือถูกลบทีหลัง
	ITControllerNo  string `gorm:"column:it_controller_no;size:60;index"`
	ImportLicenseNo string `gorm:"size:60;index"`
	ExportLicenseNo string `gorm:"size:60;index"`
	Country         string `gorm:"size:120;index"`

	InvoiceNo   string     `gorm:"size:60;index"`
	InvoiceDate *time.Time `gorm:"index"`

	// Qty = จำนวนที่ใช้ครั้งนี้ · BalanceBefore / BalanceAfter = ยอดก่อนและหลังตัด
	//
	// Qty มาจากจำนวนเครื่องที่เลือกใน UnitsJSON เสมอ ไม่ได้ให้คนกรอกเอง
	Qty           int `gorm:"not null"`
	BalanceBefore int
	BalanceAfter  int

	// UnitsJSON = หมายเลขเครื่องที่ถูกตัดไปครั้งนี้ เก็บเป็น JSON array
	//
	// ของเดิมเก็บแค่จำนวน พอถามว่า "เครื่องตัวนี้ออกไปกับ Invoice ใบไหน" ตอบไม่ได้
	// ต้องไปไล่เทียบเอาเองจากเอกสารข้างนอกระบบ
	//
	// เก็บเป็น JSON ในคอลัมน์เดียวแทนการแตกเป็นตารางลูก เพราะอ่านทีก็อ่านทั้งก้อน
	// ไม่เคยต้อง query หาเครื่องตัวเดียวข้ามแถว และแถวเดียวยังเท่ากับ Invoice หนึ่งใบ
	// ประวัติจึงยังอ่านเป็นบรรทัดต่อหนึ่งครั้งที่ตัด ไม่แตกเป็นสิบบรรทัด
	//
	// แถวเก่าที่บันทึกก่อนมีคอลัมน์นี้จะว่าง ตอนอ่านต้องเผื่อกรณีนั้นไว้ด้วย
	UnitsJSON string `gorm:"type:text"`

	Remark string `gorm:"size:500"`

	// ผู้บันทึก เก็บชื่อไว้ด้วย เผื่อผู้ใช้ถูกลบแล้วประวัติยังอ่านออก
	UserID   uint   `gorm:"index"`
	UserName string `gorm:"size:120"`

	CreatedAt time.Time `gorm:"index"`
}

func (ITControllerDeduction) TableName() string {
	return "it_controller_deductions"
}
