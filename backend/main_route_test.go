package main

import (
	"strings"
	"testing"
)

// ตรรกะเดิมก่อนแก้ เก็บไว้ในเทสต์เพื่อยืนยันว่าบั๊กที่เจอเกิดจากตรงนี้จริง
func wantsHTMLOld(method, accept string) bool {
	return method == "GET" &&
		(accept == "" || strings.Contains(accept, "text/html") || strings.Contains(accept, "*/*"))
}

// เบราว์เซอร์จริงส่งอะไรมาบ้าง
//
//	เปิดหน้า/กด refresh : GET, Sec-Fetch-Dest: document, Accept: text/html,...
//	fetch() เรียก API   : GET, Sec-Fetch-Dest: empty,    Accept: */*
func TestFallbackTellsNavigationFromApiCall(t *testing.T) {
	cases := []struct {
		name          string
		method, dest  string
		accept        string
		html, oldHTML bool
	}{
		{"เปิดหน้าเว็บ / กด refresh", "GET", "document",
			"text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8", true, true},
		{"fetch เรียก API ที่ไม่มี", "GET", "empty", "*/*", false, true},
		{"fetch ขอ JSON", "GET", "empty", "application/json", false, false},
		{"POST ไปเส้นทางที่ไม่มี", "POST", "empty", "*/*", false, false},
		{"เบราว์เซอร์เก่าไม่มี Sec-Fetch-Dest เปิดหน้า", "GET", "",
			"text/html,application/xhtml+xml", true, true},
		{"เบราว์เซอร์เก่าไม่มี Sec-Fetch-Dest เรียก API", "GET", "", "*/*", false, true},
	}
	for _, c := range cases {
		if got := wantsHTMLPage(c.method, c.dest, c.accept); got != c.html {
			t.Errorf("%s: คืนหน้าเว็บ = %v ต้องการ %v", c.name, got, c.html)
		}
		if got := wantsHTMLOld(c.method, c.accept); got != c.oldHTML {
			t.Errorf("%s (ของเดิม): คืนหน้าเว็บ = %v ต้องการ %v", c.name, got, c.oldHTML)
		}
	}
}

// จุดที่เป็นต้นเหตุของปัญหาจริง
func TestApiCallNoLongerGetsHtml(t *testing.T) {
	const method, dest, accept = "GET", "empty", "*/*"
	if !wantsHTMLOld(method, accept) {
		t.Fatal("ของเดิมควรคืนหน้าเว็บ (คือบั๊กที่เจอ)")
	}
	if wantsHTMLPage(method, dest, accept) {
		t.Error("ของใหม่ยังคืนหน้าเว็บให้ fetch อยู่ — ยังไม่ได้แก้")
	}
}
