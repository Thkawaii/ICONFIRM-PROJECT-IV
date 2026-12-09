package controllers

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"time"

	"iconfirm/config"
	"iconfirm/models"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

// ---------------------------------------------------------------------------
// รายงานใบอนุญาตที่ยังคงเหลือ (Excel)
//
// 1 บรรทัด = 1 สายประเทศของใบนำเข้าใบหนึ่ง และแสดงใบนำออก "ฉบับล่าสุด" ของสายนั้น
// เหมือนที่ตารางบนหน้าจอแสดง เพื่อให้ไฟล์กับหน้าจอตรงกัน
//
// ใบที่ต่ออายุไปแล้วไม่ได้อยู่ในไฟล์นี้ เพราะเป็นประวัติ ไม่ใช่ใบที่ใช้อยู่
// ถ้าเอามารวมด้วย ยอด "คงเหลือ" จะถูกนับซ้ำทุกรอบที่เคยต่อ
// ---------------------------------------------------------------------------

// exportLicenseReportRow = 1 บรรทัดในไฟล์
type exportLicenseReportRow struct {
	ImportLicenseNo string
	Country         string
	ExportLicenseNo string
	Total           int
	Used            int
	Remain          int
}

// buildExportLicenseReport: ย่อแถวต่ออายุทั้งหมดให้เหลือใบปัจจุบันของแต่ละสาย
//
// ใช้ ledgerBranchList ตัวเดียวกับที่หน้าสืบ S/N ใช้ ใบนำเข้าที่แบ่งโควต้าหลายประเทศ
// จึงถูกแยกเป็นหลายบรรทัด และแต่ละบรรทัดได้ใบล่าสุดของประเทศตัวเอง ไม่ปนกัน
func buildExportLicenseReport(all []models.LicenseRenewal) []exportLicenseReportRow {
	byImport := map[string][]models.LicenseRenewal{}
	var order []string
	for _, r := range all {
		key := strings.ToUpper(strings.TrimSpace(r.ImportLicenseNo))
		if key == "" {
			continue
		}
		if _, ok := byImport[key]; !ok {
			order = append(order, key)
		}
		byImport[key] = append(byImport[key], r)
	}
	sort.Strings(order)

	var out []exportLicenseReportRow
	for _, key := range order {
		rows := byImport[key]
		for _, b := range ledgerBranchList(rows) {
			last := latestRenewalOf(ledgerPick(rows, b.Index))
			if last == nil {
				continue
			}
			used := last.Stock - last.Remain
			if used < 0 || !last.HasRemain {
				used = 0
			}
			remain := 0
			if last.HasRemain {
				remain = last.Remain
			}
			country := strings.Join(b.Countries, ", ")
			if country == "" {
				country = strings.TrimSpace(last.Country)
			}
			out = append(out, exportLicenseReportRow{
				ImportLicenseNo: last.ImportLicenseNo,
				Country:         country,
				ExportLicenseNo: last.ExportLicenseNo,
				Total:           last.Stock,
				Used:            used,
				Remain:          remain,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ImportLicenseNo != out[j].ImportLicenseNo {
			return out[i].ImportLicenseNo < out[j].ImportLicenseNo
		}
		return out[i].Country < out[j].Country
	})
	return out
}

// ExportLicenseRemaining: GET /license-renewal/export
//
// ไฟล์สำหรับตรวจว่าใบไหนยังเหลือโควต้าเท่าไหร่ ที่ยังไม่ได้ใช้
//
// แยกชีตตามประเทศเหมือนไฟล์ IT Controller — เปิดไฟล์มาแต่ละชีตจะเห็นแค่ของ
// ประเทศนั้นประเทศเดียว ไม่ต้องกรองคอลัมน์ประเทศเองทุกครั้งที่เปิดดู
// แต่ละชีตเรียงลำดับ (คอลัมน์แรก) ใหม่เริ่มจาก 1 เพราะถือเป็นตารางของตัวเอง
func ExportLicenseRemaining(c *gin.Context) {
	var all []models.LicenseRenewal
	config.DB.Find(&all)
	rows := buildExportLicenseReport(all)
	if len(rows) == 0 {
		c.JSON(404, gin.H{"message": "ยังไม่มีข้อมูลในระบบ"})
		return
	}

	xl := excelize.NewFile()
	defer xl.Close()

	cols := []xlColumn{
		{Head: "ลำดับ", Width: 7, Num: true},
		{Head: "Import License", Width: 22},
		{Head: "ประเทศ", Width: 24},
		{Head: "Export License ล่าสุด", Width: 22},
		{Head: "จำนวน\n(เครื่อง)", Width: 11, Num: true},
		{Head: "ใช้ไป\n(เครื่อง)", Width: 11, Num: true},
		{Head: "คงเหลือ\n(เครื่อง)", Width: 11, Num: true},
	}

	// จัดกลุ่มตามประเทศ โดยคงลำดับแถวเดิมไว้ภายในกลุ่มเดียวกัน
	byCountry := map[string][]exportLicenseReportRow{}
	var countries []string
	for _, r := range rows {
		key := strings.TrimSpace(r.Country)
		if _, ok := byCountry[key]; !ok {
			countries = append(countries, key)
		}
		byCountry[key] = append(byCountry[key], r)
	}
	// เรียงชื่อประเทศตามตัวอักษร ยกเว้นที่ไม่ระบุประเทศให้ไปอยู่ชีตท้ายสุด
	// (ถ้าปล่อยให้สตริงว่างเรียงแบบปกติ จะไปโผล่ชีตแรกสุดเพราะ "" มาก่อนทุกตัวอักษร)
	sort.Slice(countries, func(i, j int) bool {
		if countries[i] == "" || countries[j] == "" {
			return countries[j] == "" && countries[i] != ""
		}
		return countries[i] < countries[j]
	})

	usedSheetNames := map[string]bool{}
	for i, key := range countries {
		label := key
		if label == "" {
			label = "ไม่ระบุประเทศ"
		}
		sheetName := safeSheetName(label, usedSheetNames)

		if i == 0 {
			// ไฟล์ใหม่มีชีตแรกชื่อ "Sheet1" ติดมาด้วยเสมอ ใช้ชีตนั้นแทนการสร้างซ้ำ
			xl.SetSheetName(xl.GetSheetName(0), sheetName)
		} else if _, err := xl.NewSheet(sheetName); err != nil {
			continue
		}

		sheetRows := byCountry[key]
		data := make([][]any, 0, len(sheetRows))
		for ri, r := range sheetRows {
			data = append(data, []any{
				ri + 1, r.ImportLicenseNo, r.Country, r.ExportLicenseNo, r.Total, r.Used, r.Remain,
			})
		}
		writeStyledSheet(xl, sheetName, cols, data)
	}

	// เปิดไฟล์มาให้โฟกัสชีตแรก (เรียงตามตัวอักษร) เสมอ ไม่ใช่ชีตที่สร้างทีหลังสุด
	if idx, err := xl.GetSheetIndex(xl.GetSheetName(0)); err == nil {
		xl.SetActiveSheet(idx)
	}

	sendWorkbook(c, xl, "license-remaining-"+time.Now().Format("20060102-1504")+".xlsx")
}

// ---------------------------------------------------------------------------
// รูปแบบตารางในไฟล์ Excel (ใช้ร่วมกันทั้งสองรายงาน)
//
// ไฟล์เปล่าไม่มีเส้นขอบ พอมีหลายสิบบรรทัดแล้วสายตาไหลข้ามแถว อ่านผิดบรรทัดง่าย
// ใส่เส้นขอบทุกช่อง หัวตารางสีเข้ม และแถบสลับสีอ่อน ๆ เพื่อให้กวาดตาตามแถวได้
//
// สีใช้ชุดเดียวกับหน้าเว็บ ไฟล์กับหน้าจอจะได้ดูเป็นระบบเดียวกัน
// ---------------------------------------------------------------------------

const (
	xlBrand  = "06E0D4" // สีหลักของระบบ ใช้กับหัวตาราง
	xlInk    = "0B3B39" // ตัวอักษรบนหัวตาราง
	xlLine   = "D7DEE7" // เส้นขอบ
	xlStripe = "F6F9FC" // แถบสลับ
)

// sheetStyles = ชุดรูปแบบของชีตหนึ่ง สร้างครั้งเดียวแล้วใช้ซ้ำทุกช่อง
//
// excelize เก็บรูปแบบเป็นหมายเลข ถ้าสร้างใหม่ทุกช่องไฟล์จะบวมและช้า
type sheetStyles struct {
	head int
	text [2]int // [แถวปกติ, แถวแถบสลับ]
	num  [2]int
}

func thinBorders() []excelize.Border {
	var out []excelize.Border
	for _, side := range []string{"left", "top", "right", "bottom"} {
		out = append(out, excelize.Border{Type: side, Color: xlLine, Style: 1})
	}
	return out
}

func newSheetStyles(xl *excelize.File) sheetStyles {
	var s sheetStyles

	s.head, _ = xl.NewStyle(&excelize.Style{
		Border: thinBorders(),
		Fill:   excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{xlBrand}},
		Font:   &excelize.Font{Bold: true, Size: 11, Color: xlInk},
		Alignment: &excelize.Alignment{
			Horizontal: "center",
			Vertical:   "center",
			WrapText:   true,
		},
	})

	for i, bg := range []string{"FFFFFF", xlStripe} {
		fill := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{bg}}

		// ข้อความชิดซ้าย อ่านไล่ลงมาได้เร็วกว่า
		s.text[i], _ = xl.NewStyle(&excelize.Style{
			Border:    thinBorders(),
			Fill:      fill,
			Alignment: &excelize.Alignment{Horizontal: "left", Vertical: "center"},
		})

		// ตัวเลขชิดกลาง คอลัมน์พวกนี้เป็นจำนวนหลักเดียวถึงสองหลัก
		// ชิดขวาแล้วจะลอยห่างจากหัวคอลัมน์จนดูไม่ออกว่าเป็นของคอลัมน์ไหน
		s.num[i], _ = xl.NewStyle(&excelize.Style{
			Border:    thinBorders(),
			Fill:      fill,
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
		})
	}
	return s
}

// xlColumn = หนึ่งคอลัมน์ในไฟล์: หัวคอลัมน์ ความกว้าง และเป็นตัวเลขหรือไม่
type xlColumn struct {
	Head  string
	Width float64
	Num   bool
}

// writeStyledSheet: เขียนทั้งตารางพร้อมจัดรูปแบบ
//
// รับข้อมูลเป็น [][]any ให้ลำดับช่องตรงกับ cols เสมอ
func writeStyledSheet(xl *excelize.File, sheet string, cols []xlColumn, rows [][]any) {
	st := newSheetStyles(xl)

	for i, c := range cols {
		name, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			continue
		}
		xl.SetColWidth(sheet, name, name, c.Width)

		cell := name + "1"
		xl.SetCellValue(sheet, cell, c.Head)
		_ = xl.SetCellStyle(sheet, cell, cell, st.head)
	}
	_ = xl.SetRowHeight(sheet, 1, 28)

	// ตรึงหัวตารางไว้ เลื่อนลงไปบรรทัดที่ร้อยก็ยังรู้ว่าช่องไหนคือคอลัมน์อะไร
	// ไฟล์พวกนี้ยาวหลายสิบถึงหลายร้อยบรรทัด ถ้าไม่ตรึงต้องเลื่อนขึ้นไปดูหัวทุกครั้ง
	_ = xl.SetPanes(sheet, &excelize.Panes{
		Freeze:      true,
		YSplit:      1,
		TopLeftCell: "A2",
		ActivePane:  "bottomLeft",
		Selection: []excelize.Selection{
			{Pane: "bottomLeft", ActiveCell: "A2", SQRef: "A2"},
		},
	})

	for r, row := range rows {
		band := 0
		if r%2 == 1 {
			band = 1
		}
		for i := range cols {
			name, err := excelize.ColumnNumberToName(i + 1)
			if err != nil {
				continue
			}
			cell := fmt.Sprintf("%s%d", name, r+2)

			if i < len(row) {
				xl.SetCellValue(sheet, cell, row[i])
			}

			style := st.text[band]
			if cols[i].Num {
				style = st.num[band]
			}
			_ = xl.SetCellStyle(sheet, cell, cell, style)
		}
	}

	// ใส่ปุ่มกรอง (AutoFilter) ที่หัวตารางทุกคอลัมน์ — เปิดไฟล์ใน Excel แล้ว
	// กดลูกศรที่หัวคอลัมน์ไหนก็กรอง/เรียงข้อมูลของคอลัมน์นั้นได้ทันที
	// ครอบช่วงตั้งแต่หัวตาราง (แถว 1) ถึงแถวข้อมูลสุดท้าย ไม่ใช่แค่แถวหัวเฉย ๆ
	// ไม่งั้น Excel จะมองว่าตารางมีแค่หัวตาราง ไม่มีข้อมูลให้กรอง
	if len(cols) > 0 {
		if lastCol, err := excelize.ColumnNumberToName(len(cols)); err == nil {
			rangeRef := fmt.Sprintf("A1:%s%d", lastCol, len(rows)+1)
			_ = xl.AutoFilter(sheet, rangeRef, []excelize.AutoFilterOptions{})
		}
	}
}

// sendWorkbook: ส่งไฟล์ออกไปเป็นดาวน์โหลด
//
// เขียนลงบัฟเฟอร์ให้เสร็จก่อน แล้วค่อยส่งทีเดียว
// ถ้าเขียนตรงเข้า response แล้วพังกลางทาง ของที่ส่งไปแล้วเรียกคืนไม่ได้
// สิ่งที่ปลายทางได้คือไฟล์ครึ่งใบที่มี JSON error ต่อท้าย เปิดไม่ขึ้นแบบไม่มีคำอธิบาย
func sendWorkbook(c *gin.Context, xl *excelize.File, name string) {
	var buf bytes.Buffer
	if err := xl.Write(&buf); err != nil {
		c.JSON(500, gin.H{"message": "สร้างไฟล์ไม่สำเร็จ: " + err.Error()})
		return
	}
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Data(200,
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		buf.Bytes())
}
