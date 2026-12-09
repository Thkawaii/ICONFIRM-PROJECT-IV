package controllers

import (
	"testing"
	"time"

	"iconfirm/models"
)

// ---------------------------------------------------------------------------
// สถานะคงเหลือของ IT Controller
//
// ใช้ทั้งสัดส่วนและจำนวนขั้นต่ำ เพราะใบที่ตั้งต้นน้อย ๆ คิดเป็นเปอร์เซ็นต์แล้วหลอกตา
// ใบที่ตั้งต้น 5 เครื่อง เหลือ 1 เครื่อง คิดเป็น 20% พอดี ซึ่งเกณฑ์สัดส่วนยังไม่เตือน
// แต่ของจริงคือใกล้หมดมากแล้ว
// ---------------------------------------------------------------------------

func TestITStockStatus(t *testing.T) {
	cases := []struct {
		name   string
		total  int
		remain int
		want   string
	}{
		{"ยังเหลือเยอะ", 30, 20, itStockOK},
		{"เหลือครึ่ง", 30, 15, itStockOK},
		{"เหลือ 20% พอดี", 30, 6, itStockLow},
		{"เหลือน้อยกว่า 20%", 30, 5, itStockLow},
		{"หมดพอดี", 30, 0, itStockOut},
		{"ติดลบถือว่าหมด", 30, -2, itStockOut},
		{"ใบเล็ก เหลือ 1 จาก 5 ต้องเตือน", 5, 1, itStockLow},
		{"ใบเล็ก เหลือ 2 จาก 10 ต้องเตือน", 10, 2, itStockLow},
		{"ใบเล็ก เหลือ 3 จาก 10 ยังปกติ", 10, 3, itStockOK},
		{"ไม่รู้ยอดตั้งต้น เหลือเยอะ", 0, 9, itStockOK},
		{"ไม่รู้ยอดตั้งต้น เหลือน้อย", 0, 1, itStockLow},
	}
	for _, c := range cases {
		if got := itStockStatus(c.total, c.remain); got != c.want {
			t.Errorf("%s: total=%d remain=%d ได้ %s ต้องการ %s", c.name, c.total, c.remain, got, c.want)
		}
	}
}

// ใบที่ไม่ได้กรอกยอดคงเหลือ ต้องไม่โผล่ในตารางสต็อก
// เพราะไม่รู้ว่ามีของเท่าไหร่ ถ้าเอามานับรวมยอดสรุปจะผิด
func TestITStockRowsSkipsRowsWithoutRemain(t *testing.T) {
	list := []models.LicenseRenewal{
		{ID: 1, ITControllerModel: "ITC-0001", ExportLicenseNo: "ID-001", Stock: 30, Remain: 20, HasRemain: true},
		{ID: 2, ITControllerModel: "ITC-0002", ExportLicenseNo: "ID-002", Stock: 20, HasRemain: false},
		{ID: 3, ITControllerModel: "ITC-0003", ExportLicenseNo: "ID-003", Stock: 10, Remain: 1, HasRemain: true},
	}

	rows := itStockRows(list)
	if len(rows) != 2 {
		t.Fatalf("ได้ %d แถว ต้องการ 2 (ข้ามใบที่ไม่ได้กรอกคงเหลือ)", len(rows))
	}
	for _, r := range rows {
		if r.ID == 2 {
			t.Error("ใบที่ไม่ได้กรอกคงเหลือไม่ควรโผล่")
		}
	}
}

// ใช้ไปแล้ว = ยอดตั้งต้น ลบ คงเหลือ และห้ามติดลบ
// ไฟล์จริงมีแถวที่ REMAIN มากกว่า STOCK อยู่ ถ้าปล่อยติดลบ ยอดสรุปบนหัวหน้าจะเพี้ยน
func TestITStockRowsUsedNeverNegative(t *testing.T) {
	list := []models.LicenseRenewal{
		{ID: 1, ExportLicenseNo: "ID-001", Stock: 10, Remain: 25, HasRemain: true},
	}

	rows := itStockRows(list)
	if len(rows) != 1 {
		t.Fatalf("ได้ %d แถว ต้องการ 1", len(rows))
	}
	if rows[0].Used != 0 {
		t.Errorf("ใช้ไปแล้ว = %d ต้องการ 0 ไม่ใช่ค่าติดลบ", rows[0].Used)
	}
}

// เรียงตามเลข IT Controller ก่อน แล้วค่อยเลขใบนำออก
// ของที่เป็นชุดเดียวกันจะได้อยู่ติดกัน ไม่กระจัดกระจาย
func TestITStockRowsOrder(t *testing.T) {
	list := []models.LicenseRenewal{
		{ID: 1, ITControllerModel: "ITC-0002", ExportLicenseNo: "ID-009", Stock: 5, Remain: 5, HasRemain: true},
		{ID: 2, ITControllerModel: "ITC-0001", ExportLicenseNo: "ID-002", Stock: 5, Remain: 5, HasRemain: true},
		{ID: 3, ITControllerModel: "ITC-0001", ExportLicenseNo: "ID-001", Stock: 5, Remain: 5, HasRemain: true},
	}

	rows := itStockRows(list)
	got := []string{rows[0].ExportLicenseNo, rows[1].ExportLicenseNo, rows[2].ExportLicenseNo}
	want := []string{"ID-001", "ID-002", "ID-009"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ลำดับ = %v ต้องการ %v", got, want)
		}
	}
}

func TestITStockStatusLabel(t *testing.T) {
	cases := map[string]string{
		itStockOK:      "ปกติ",
		itStockLow:     "ใกล้หมด",
		itStockOut:     "หมดแล้ว",
		"อะไรก็ไม่รู้": "ปกติ",
	}
	for status, want := range cases {
		if got := itStockStatusLabel(status); got != want {
			t.Errorf("%s: ได้ %s ต้องการ %s", status, got, want)
		}
	}
}

// แถวที่เพิ่งถูกแตะ (ตัดสต็อก / คืนยอด) ต้องขึ้นก่อนเสมอ
//
// การตัดสต็อกไปแก้ remain ของแถวนั้น updated_at จึงขยับ
// คนที่เพิ่งกดบันทึกต้องเห็นรายการของตัวเองที่หน้าแรก ไม่ใช่ไล่หาตามเลข IT Controller
func TestITStockRowsRecentFirst(t *testing.T) {
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	list := []models.LicenseRenewal{
		{ID: 1, ITControllerModel: "ITC-0001", ExportLicenseNo: "ID-001", Stock: 5, Remain: 5, HasRemain: true, UpdatedAt: base},
		{ID: 2, ITControllerModel: "ITC-0002", ExportLicenseNo: "ID-002", Stock: 5, Remain: 4, HasRemain: true, UpdatedAt: base.Add(2 * time.Hour)},
		{ID: 3, ITControllerModel: "ITC-0003", ExportLicenseNo: "ID-003", Stock: 5, Remain: 5, HasRemain: true, UpdatedAt: base.Add(time.Hour)},
	}

	rows := itStockRows(list)
	got := []string{rows[0].ExportLicenseNo, rows[1].ExportLicenseNo, rows[2].ExportLicenseNo}
	want := []string{"ID-002", "ID-003", "ID-001"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ลำดับ = %v ต้องการ %v (ใหม่สุดขึ้นก่อน)", got, want)
		}
	}
}

// แถวที่มาจากไฟล์อัปเดียวกันต่างกันแค่เสี้ยววินาที ต้องถือว่าแตะพร้อมกัน
// แล้วถอยไปเรียงตามเลข IT Controller เหมือนเดิม ไม่ใช่เรียงตามลำดับแถวในไฟล์
func TestITStockRowsSameUploadKeepsCodeOrder(t *testing.T) {
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	list := []models.LicenseRenewal{
		{ID: 1, ITControllerModel: "ITC-0009", ExportLicenseNo: "ID-009", Stock: 5, Remain: 5, HasRemain: true, UpdatedAt: base.Add(400 * time.Millisecond)},
		{ID: 2, ITControllerModel: "ITC-0001", ExportLicenseNo: "ID-001", Stock: 5, Remain: 5, HasRemain: true, UpdatedAt: base},
	}

	rows := itStockRows(list)
	if rows[0].ExportLicenseNo != "ID-001" {
		t.Fatalf("แถวแรก = %s ต้องการ ID-001 (เวลาเท่ากันระดับนาที จึงเรียงตามเลข)", rows[0].ExportLicenseNo)
	}
}
