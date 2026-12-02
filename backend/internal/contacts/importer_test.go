package contacts

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

// xlsxFile builds a minimal workbook: shared strings for text cells,
// numbers stored as numeric cells (like Excel does for typed mobiles).
func xlsxFile(t *testing.T, rows [][]any) []byte {
	t.Helper()
	var shared []string
	idx := map[string]int{}
	var sheet strings.Builder
	sheet.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for r, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, r+1)
		for c, v := range row {
			ref := fmt.Sprintf("%c%d", 'A'+c, r+1)
			switch x := v.(type) {
			case nil:
			case string:
				i, ok := idx[x]
				if !ok {
					i = len(shared)
					idx[x] = i
					shared = append(shared, x)
				}
				fmt.Fprintf(&sheet, `<c r="%s" t="s"><v>%d</v></c>`, ref, i)
			case float64:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%s</v></c>`, ref, strconv.FormatFloat(x, 'E', -1, 64))
			case int:
				fmt.Fprintf(&sheet, `<c r="%s"><v>%d</v></c>`, ref, x)
			}
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	var sst strings.Builder
	sst.WriteString(`<?xml version="1.0" encoding="UTF-8"?><sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	for _, s := range shared {
		// Rich text runs and a phonetic run that must be skipped.
		if len([]rune(s)) > 2 {
			rs := []rune(s)
			fmt.Fprintf(&sst, `<si><r><t>%s</t></r><r><t>%s</t></r><rPh><t>xx</t></rPh></si>`, string(rs[:2]), string(rs[2:]))
		} else {
			fmt.Fprintf(&sst, `<si><t>%s</t></si>`, s)
		}
	}
	sst.WriteString(`</sst>`)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"xl/workbook.xml": `<?xml version="1.0"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" ` +
			`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId7"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId7" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/data.xml"/></Relationships>`,
		"xl/worksheets/data.xml": sheet.String(),
		"xl/sharedStrings.xml":   sst.String(),
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestParseTablesAndPlan(t *testing.T) {
	fields := []Field{{Key: "city", Label: "شهر"}, {Key: "code", Label: "Customer code"}}
	persianCSV := "نام,نام خانوادگی,شماره موبایل,شهر\n" +
		"علی,رضایی,۰۹۱۲۱۲۳۴۵۶۷,تهران\n" +
		"مینا,,+98 912 123 4567,شیراز\n" + // duplicate of row 2
		",,,\n" + // empty: skipped
		"رضا,,02112345678,\n" +
		"سارا,,,\n" +
		"نوید,,0935 111 2233,کرج\n"
	win1256, err := charmap.Windows1256.NewEncoder().String("موبايل;نام\n09121112233;كاظم\n")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		file     string
		data     []byte
		wantRows []importRow
		want     ImportReport
		wantErr  error
	}{
		{
			name: "persian csv", file: "book.csv", data: []byte(persianCSV),
			wantRows: []importRow{
				{msisdn: "989121234567", name: "علی رضایی", fields: map[string]string{"city": "تهران"}},
				{msisdn: "989351112233", name: "نوید", fields: map[string]string{"city": "کرج"}},
			},
			want: ImportReport{Rows: 5, Duplicates: 1, Invalid: 2, Issues: []ImportIssue{
				{Row: 5, Value: "02112345678", Reason: IssueLandline}, {Row: 6, Value: "", Reason: IssueEmpty}}},
		},
		{
			name: "windows-1256 with semicolons", file: "old.csv", data: []byte(win1256),
			wantRows: []importRow{{msisdn: "989121112233", name: "کاظم", fields: map[string]string{}}},
			want:     ImportReport{Rows: 1, Issues: []ImportIssue{}},
		},
		{
			name: "utf-8 bom, english headers, field by key and label", file: "x.CSV",
			data: []byte("\xef\xbb\xbfMobile,Full Name,customer code,unknown\n9121234567,Bob,C-1,zzz\n00989121234568,,C-2,\n+14155550100,x,,\n"),
			wantRows: []importRow{
				{msisdn: "989121234567", name: "Bob", fields: map[string]string{"code": "C-1"}},
				{msisdn: "989121234568", fields: map[string]string{"code": "C-2"}},
			},
			want: ImportReport{Rows: 3, Invalid: 1, Issues: []ImportIssue{{Row: 4, Value: "+14155550100", Reason: IssueForeign}}},
		},
		{
			name: "headerless list of numbers", file: "nums.txt", data: []byte("09121234567\n09121234568\nabc\n"),
			wantRows: []importRow{
				{msisdn: "989121234567", fields: map[string]string{}},
				{msisdn: "989121234568", fields: map[string]string{}},
			},
			want: ImportReport{Rows: 3, Invalid: 1, Issues: []ImportIssue{{Row: 3, Value: "abc", Reason: IssueInvalidMobile}}},
		},
		{
			name: "xlsx with numeric mobiles", file: "book.xlsx",
			data: xlsxFile(t, [][]any{{"نام", "موبايل", "شهر"}, {"علی", 9121234567, "تهران"}, {nil, 9.121234568e9, nil}, {}, {"x", "09121234567", nil}}),
			wantRows: []importRow{
				{msisdn: "989121234567", name: "علی", fields: map[string]string{"city": "تهران"}},
				{msisdn: "989121234568", fields: map[string]string{}},
			},
			want: ImportReport{Rows: 3, Duplicates: 1, Issues: []ImportIssue{}},
		},
		{name: "no mobile column", file: "a.csv", data: []byte("name,city\nali,tehran\n"), wantErr: ErrNoMobileColumn},
		{name: "legacy xls", file: "a.xls", data: []byte{0xD0, 0xCF, 0x11, 0xE0, 0, 0}, wantErr: ErrUnsupportedFile},
		{name: "binary", file: "a.bin", data: []byte{1, 0, 2, 0}, wantErr: ErrUnsupportedFile},
		{name: "broken xlsx", file: "a.xlsx", data: []byte("PK\x03\x04garbage"), wantErr: ErrUnsupportedFile},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := parseTable(tt.file, tt.data, MaxImportRows+1)
			var plan []importRow
			var rep ImportReport
			if err == nil {
				plan, rep, err = planImport(rows, fields)
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(plan) != fmt.Sprint(tt.wantRows) {
				t.Errorf("rows = %+v\nwant   %+v", plan, tt.wantRows)
			}
			if fmt.Sprint(rep) != fmt.Sprint(tt.want) {
				t.Errorf("report = %+v\nwant     %+v", rep, tt.want)
			}
		})
	}
}

func TestImportRowLimit(t *testing.T) {
	var b strings.Builder
	b.WriteString("mobile\n")
	for i := range MaxImportRows + 1 {
		fmt.Fprintf(&b, "0912%07d\n", i)
	}
	rows, err := parseTable("big.csv", []byte(b.String()), MaxImportRows+1)
	if err == nil {
		_, _, err = planImport(rows, nil)
	}
	if !errors.Is(err, errTooManyRows) && !errors.Is(err, ErrTooManyRows) {
		t.Fatalf("err = %v", err)
	}
	if _, err := parseTable("big.csv", make([]byte, MaxImportBytes+1), MaxImportRows+1); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("large file err = %v", err)
	}
}

func TestPlaceholders(t *testing.T) {
	keys := map[string]bool{"city": true}
	r := Recipient{MSISDN: "989121234567", Name: "علی", Fields: map[string]string{"city": "تهران"}}
	for _, tt := range []struct {
		body string
		has  bool
		want string
	}{
		{"سلام {name} از {city}", true, "سلام علی از تهران"},
		{"کد {0} و {unknown}", false, "کد {0} و {unknown}"},
		{"{city}", true, "تهران"},
		{"بدون متغیر", false, "بدون متغیر"},
	} {
		if got := HasPlaceholders(tt.body, keys); got != tt.has {
			t.Errorf("HasPlaceholders(%q) = %v", tt.body, got)
		}
		if got := Render(tt.body, r, keys); got != tt.want {
			t.Errorf("Render(%q) = %q, want %q", tt.body, got, tt.want)
		}
	}
	if got := Render("سلام {name}، {city}", Recipient{}, keys); got != "سلام ، " {
		t.Errorf("missing values = %q", got)
	}
}

func TestMobileFragment(t *testing.T) {
	for in, want := range map[string]string{
		"۰۹۱۲":           "912",
		"0912 123":       "912123",
		"+98912":         "98912",
		"00989121234567": "9121234567",
		"علی":            "",
		"12":             "",
		"0912abc":        "",
	} {
		if got := mobileFragment(in); got != want {
			t.Errorf("mobileFragment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCSVSafe(t *testing.T) {
	for in, want := range map[string]string{"=SUM(A1)": "'=SUM(A1)", "+98": "'+98", "علی": "علی", "": ""} {
		if got := csvSafe(in); got != want {
			t.Errorf("csvSafe(%q) = %q", in, got)
		}
	}
}
