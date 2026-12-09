package controllers

import (
	"strings"
	"testing"
	"time"

	"iconfirm/models"
)

// groupExportsForTest: ส่วนที่ไม่แตะฐานข้อมูลของ syncExportLicensesFromItems
//
// แยกออกมาเทียบเคสได้โดยไม่ต้องมี DB — ตรรกะที่พลาดง่ายคือการจัดกลุ่ม
// และการนับเครื่องรายใบ ไม่ใช่การเขียนลงตาราง
func groupExportsForTest(items []models.LicenseItem) []exportGroup {
	byExport := map[string]*exportGroup{}
	var order []string
	for i := range items {
		no := strings.TrimSpace(items[i].ExportLicenseNo)
		if no == "" {
			continue
		}
		key := NormalizeCodeValue(no)
		g, ok := byExport[key]
		if !ok {
			g = &exportGroup{exportNo: no}
			byExport[key] = g
			order = append(order, key)
		}
		g.count++
		if g.country == "" {
			g.country = strings.TrimSpace(items[i].ExportCountry)
		}
		if g.issue == nil && items[i].ExportIssueDate != nil {
			g.issue = items[i].ExportIssueDate
		}
	}
	out := make([]exportGroup, 0, len(order))
	for _, k := range order {
		out = append(out, *byExport[k])
	}
	return out
}

func expIssue(y int, m time.Month, d int) *time.Time {
	t := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return &t
}

// ใบนำเข้าใบเดียวในไฟล์ แบ่งออกสองประเทศ สองใบนำออก ต้องได้สองกลุ่ม
// นับเครื่องแยกใบ ไม่ใช่ยอดรวมทั้งไฟล์
func TestGroupExportsSplitsByExportLicense(t *testing.T) {
	var items []models.LicenseItem
	for i := 0; i < 50; i++ {
		items = append(items, models.LicenseItem{
			LicenseNo: "E05036903112", ExportLicenseNo: "E05046900717",
			ExportCountry: "Indonesia", ExportIssueDate: expIssue(2026, 9, 9),
		})
	}
	for i := 0; i < 10; i++ {
		items = append(items, models.LicenseItem{
			LicenseNo: "E05036903112", ExportLicenseNo: "E05046900718",
			ExportCountry: "Malaysia", ExportIssueDate: expIssue(2026, 9, 9),
		})
	}

	got := groupExportsForTest(items)
	if len(got) != 2 {
		t.Fatalf("ได้ %d ใบ ต้องการ 2", len(got))
	}
	if got[0].count != 50 || got[0].country != "Indonesia" {
		t.Errorf("ใบแรก: %d เครื่อง ประเทศ %q ต้องการ 50 Indonesia", got[0].count, got[0].country)
	}
	if got[1].count != 10 || got[1].country != "Malaysia" {
		t.Errorf("ใบสอง: %d เครื่อง ประเทศ %q ต้องการ 10 Malaysia", got[1].count, got[1].country)
	}
}

// เครื่องที่ยังไม่ระบุใบนำออก ต้องไม่กลายเป็นใบเปล่า
func TestGroupExportsIgnoresItemsWithoutExportNo(t *testing.T) {
	items := []models.LicenseItem{
		{LicenseNo: "E0503", ExportCountry: "Indonesia"},
		{LicenseNo: "E0503", ExportLicenseNo: "EXP-1", ExportCountry: "Indonesia",
			ExportIssueDate: expIssue(2026, 9, 9)},
	}

	got := groupExportsForTest(items)
	if len(got) != 1 || got[0].count != 1 {
		t.Fatalf("ได้ %+v ต้องการใบเดียวนับ 1 เครื่อง", got)
	}
}

// วันหมดอายุนับจากวันที่ออกใบ ด้วยกติกาเดียวกับที่เมลแจ้งเตือนใช้
func TestExportExpiryFollowsSystemRule(t *testing.T) {
	cases := []struct{ issue, want string }{
		{"2026-11-27", "2026-12-27"}, // ตัวอย่างที่ผู้ใช้ให้มา
		{"2026-09-09", "2026-10-09"}, // ไฟล์จริงที่อัปมา
		{"2026-01-31", "2026-02-28"}, // สิ้นเดือนต้อง clamp ไม่ใช่ล้นไปมีนาคม
	}
	for _, c := range cases {
		in, err := time.Parse("2006-01-02", c.issue)
		if err != nil {
			t.Fatal(err)
		}
		got := models.AddMonthsClamped(in, models.ExportLicenseValidityMonths).Format("2006-01-02")
		if got != c.want {
			t.Errorf("ออก %s → หมด %s ต้องการ %s", c.issue, got, c.want)
		}
	}
}
