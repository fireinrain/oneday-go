package exchange

import (
	"archive/zip"
	"bytes"
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSSEAmount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("SEARCH_DATE"); got != "2026-12-04" {
			t.Errorf("SEARCH_DATE = %s", got)
		}
		if r.URL.Query().Get("sqlId") != "COMMON_SSE_SJ_GPSJ_CJGK_MRGK_C" {
			t.Errorf("sqlId = %s", r.URL.Query().Get("sqlId"))
		}
		_, _ = w.Write([]byte(`{"result":[
			{"PRODUCT_CODE":"01","TRADE_AMT":"5878.3"},
			{"PRODUCT_CODE":"17","TRADE_AMT":"9348.69"},
			{"PRODUCT_CODE":"02","TRADE_AMT":"1.86"}
		]}`))
	}))
	defer srv.Close()

	src := New(time.Second)
	src.sseURL = srv.URL
	v, err := src.SSEAmount(context.Background(), "20261204")
	if err != nil {
		t.Fatal(err)
	}
	if v == nil || *v != 9348.69 {
		t.Fatalf("amount = %v（应优先 PRODUCT_CODE=17）", v)
	}
}

// buildXLSX 生成最小 xlsx（inlineStr 单元格）。
func buildXLSX(t *testing.T, rows [][]string) []byte {
	t.Helper()
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for ri, row := range rows {
		sheet.WriteString(`<row r="` + itoa(ri+1) + `">`)
		for ci, val := range row {
			ref := string(rune('A'+ci)) + itoa(ri+1)
			sheet.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscape(val) + `</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = w.Write([]byte(sheet.String()))
	_ = zw.Close()
	return buf.Bytes()
}

func TestSZSEAmount(t *testing.T) {
	data := buildXLSX(t, [][]string{
		{"证券类别", "数量(只)", "成交金额(元)", "总市值(元)"},
		{"股票", "2941", "1,090,288,285,153.95", "35,715,394,240,673.67"},
		{"      主板A股", "1494", "565,679,268,426.49", "1"},
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("txtQueryDate"); got != "2026-12-04" {
			t.Errorf("txtQueryDate = %s", got)
		}
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	src := New(time.Second)
	src.szseURL = srv.URL
	v, err := src.SZSEAmount(context.Background(), "20261204")
	if err != nil {
		t.Fatal(err)
	}
	want := 1_090_288_285_153.95 / 1e8
	if v == nil || math.Abs(*v-want) > 1e-9 {
		t.Fatalf("amount = %v, want %v", v, want)
	}
}

func TestReadXLSXSharedStrings(t *testing.T) {
	sheet := `<?xml version="1.0"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
		<row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c></row>
	</sheetData></worksheet>`
	shared := `<?xml version="1.0"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
		<si><t>证券类别</t></si><si><t>股票</t></si></sst>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("xl/worksheets/sheet1.xml")
	_, _ = w.Write([]byte(sheet))
	w, _ = zw.Create("xl/sharedStrings.xml")
	_, _ = w.Write([]byte(shared))
	_ = zw.Close()

	rows, err := ReadXLSXRows(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0]) != 3 || rows[0][0] != "证券类别" || rows[0][2] != "股票" {
		t.Fatalf("rows = %v", rows)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func xmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
