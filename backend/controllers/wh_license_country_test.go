package controllers

import "testing"

// ประเทศเดียวกันที่สองไฟล์เขียนคนละแบบ ต้องถือว่าตรงกัน
// ไม่งั้นหน้างานยิงไม่ผ่านทั้งที่ของถูกและไม่มีใครเปลี่ยนสเปก
func TestSameCountryNameAcceptsFileSpellings(t *testing.T) {
	same := [][2]string{
		{"Indonesia", "INDONESIA"},
		{"Indonesia", "Indonesia "},
		{"Indonesia", `="Indonesia"`},
		{"Indonesia", "INDONESIA (PT. XXX)"},
		{"Indonesia", "PT KOBELCO INDONESIA"},
		{"Indonesia", "Indonesia."},
		{"Malaysia", "KOBELCO (MALAYSIA) SDN BHD"},
	}
	for _, c := range same {
		if !sameCountryName(c[0], c[1]) {
			t.Errorf("%q กับ %q ต้องถือว่าประเทศเดียวกัน", c[0], c[1])
		}
	}
}

// คนละประเทศต้องไม่ผ่าน ไม่งั้นด่านนี้หมดความหมาย
func TestSameCountryNameRejectsDifferent(t *testing.T) {
	diff := [][2]string{
		{"Indonesia", "Malaysia"},
		{"Indonesia", "India"},
		{"Malaysia", "Singapore"},
		{"Indonesia", ""},
	}
	for _, c := range diff {
		if sameCountryName(c[0], c[1]) {
			t.Errorf("%q กับ %q ต้องถือว่าคนละประเทศ", c[0], c[1])
		}
	}
}

// ค่าที่อ่านแล้วไม่รู้ว่าประเทศอะไร = ไม่มีอะไรให้เทียบ ต้องข้าม ไม่ใช่ตีว่าผิด
func TestCountryValueEmpty(t *testing.T) {
	empty := []string{"", "  ", "-", "N/A", "TBD", "อินโดนีเซีย"}
	for _, v := range empty {
		if !countryValueEmpty(v) {
			t.Errorf("%q ต้องถือว่าไม่ได้ระบุประเทศ", v)
		}
	}
	if countryValueEmpty("Indonesia") {
		t.Error("Indonesia ต้องถือว่าระบุประเทศไว้แล้ว")
	}
}

// ด่านนี้ตรวจเฉพาะ Indonesia / Malaysia และต้องจับได้แม้แผนเขียนชื่อยาว
func TestCountryNeedsLicenseCheck(t *testing.T) {
	yes := []string{"Indonesia", "INDONESIA (PT. XXX)", `="Malaysia"`, "malaysia "}
	for _, v := range yes {
		if !countryNeedsLicenseCheck(v) {
			t.Errorf("%q ต้องเข้าเงื่อนไขตรวจกับทะเบียนใบอนุญาต", v)
		}
	}
	no := []string{"", "Singapore", "India", "-"}
	for _, v := range no {
		if countryNeedsLicenseCheck(v) {
			t.Errorf("%q ต้องไม่เข้าเงื่อนไขตรวจ", v)
		}
	}
}

// planCountryText: แกะ ="..." ที่ Excel ห่อมา และ "-" = ไม่ได้กรอก
func TestPlanCountryText(t *testing.T) {
	cases := map[string]string{
		`="Indonesia"`: "Indonesia",
		" Malaysia ":   "Malaysia",
		"-":            "",
		"":             "",
	}
	for in, want := range cases {
		if got := planCountryText(in); got != want {
			t.Errorf("planCountryText(%q) = %q ต้องการ %q", in, got, want)
		}
	}
}
