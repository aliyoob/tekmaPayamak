package contacts

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

// A minimal reader of the first worksheet of an Office Open XML workbook
// (.xlsx): cell texts only, which is all a phone book import needs. Every
// part is read through a size limit, so a zip bomb fails instead of
// exhausting memory.

const (
	maxXLSXPart    = 64 << 20 // uncompressed bytes of one part
	maxXLSXColumns = 100
)

var errBadXLSX = errors.New("contacts: not a readable .xlsx workbook")

// sheetRow is one row of a table with its 1-based number in the file.
type sheetRow struct {
	Num   int
	Cells []string
}

func readZipPart(zr *zip.Reader, name string) ([]byte, error) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, errBadXLSX
		}
		defer rc.Close()
		b, err := io.ReadAll(io.LimitReader(rc, maxXLSXPart+1))
		if err != nil {
			return nil, errBadXLSX
		}
		if len(b) > maxXLSXPart {
			return nil, ErrFileTooLarge
		}
		return b, nil
	}
	return nil, nil
}

// firstSheetPath resolves the first <sheet> of xl/workbook.xml through its
// relationship (default xl/worksheets/sheet1.xml).
func firstSheetPath(zr *zip.Reader) (string, error) {
	const fallback = "xl/worksheets/sheet1.xml"
	wb, err := readZipPart(zr, "xl/workbook.xml")
	if err != nil || wb == nil {
		return fallback, err
	}
	var book struct {
		Sheets []struct {
			RID string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(wb, &book); err != nil || len(book.Sheets) == 0 {
		return fallback, nil
	}
	rels, err := readZipPart(zr, "xl/_rels/workbook.xml.rels")
	if err != nil || rels == nil {
		return fallback, err
	}
	var rs struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(rels, &rs); err != nil {
		return fallback, nil
	}
	for _, r := range rs.Rel {
		if r.ID != book.Sheets[0].RID {
			continue
		}
		if strings.HasPrefix(r.Target, "/") {
			return strings.TrimPrefix(r.Target, "/"), nil
		}
		return path.Clean(path.Join("xl", r.Target)), nil
	}
	return fallback, nil
}

// sharedStrings reads xl/sharedStrings.xml (rich text runs joined,
// phonetic runs skipped).
func sharedStrings(zr *zip.Reader) ([]string, error) {
	b, err := readZipPart(zr, "xl/sharedStrings.xml")
	if err != nil || b == nil {
		return nil, err
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var (
		out     []string
		cur     strings.Builder
		inSI    bool
		inT     bool
		phonDep int
	)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errBadXLSX
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "rPh":
				phonDep++
			case "t":
				inT = inSI && phonDep == 0
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				inSI = false
				out = append(out, cur.String())
			case "rPh":
				phonDep--
			case "t":
				inT = false
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		}
	}
	return out, nil
}

// columnIndex converts the letters of a cell reference ("C7") to a 0-based
// column; -1 when there are none.
func columnIndex(ref string) int {
	col := 0
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		col = col*26 + int(r-'A'+1)
		n++
	}
	if n == 0 {
		return -1
	}
	return col - 1
}

// numericText renders a numeric cell the way it was typed: integers
// without exponent or decimals (9121234567, not 9.121234567E9).
func numericText(v string) string {
	if !strings.ContainsAny(v, ".eE") {
		return v
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return v
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}

// readXLSX returns the rows of the first worksheet (at most maxRows rows
// with content; more → errTooManyRows).
func readXLSX(data []byte, maxRows int) ([]sheetRow, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errBadXLSX
	}
	sheet, err := firstSheetPath(zr)
	if err != nil {
		return nil, err
	}
	shared, err := sharedStrings(zr)
	if err != nil {
		return nil, err
	}
	b, err := readZipPart(zr, sheet)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, errBadXLSX
	}
	d := xml.NewDecoder(bytes.NewReader(b))
	var (
		rows    []sheetRow
		row     *sheetRow
		nextRow = 1
		col     int
		typ     string
		val     strings.Builder
		inV     bool
		inIS    bool
	)
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errBadXLSX
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				num := nextRow
				for _, a := range t.Attr {
					if a.Name.Local == "r" {
						if n, err := strconv.Atoi(a.Value); err == nil && n > 0 {
							num = n
						}
					}
				}
				nextRow = num + 1
				row = &sheetRow{Num: num}
				col = -1
			case "c":
				typ = ""
				ref := ""
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						typ = a.Value
					case "r":
						ref = a.Value
					}
				}
				if c := columnIndex(ref); c >= 0 {
					col = c
				} else {
					col++
				}
				val.Reset()
			case "v":
				inV = true
			case "is":
				inIS = true
			case "t":
				if inIS {
					inV = true
				}
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "t":
				if inIS {
					inV = false
				}
			case "is":
				inIS = false
			case "c":
				if row == nil || col < 0 || col >= maxXLSXColumns {
					continue
				}
				text := val.String()
				switch typ {
				case "s":
					i, err := strconv.Atoi(strings.TrimSpace(text))
					if err != nil || i < 0 || i >= len(shared) {
						return nil, errBadXLSX
					}
					text = shared[i]
				case "", "n":
					text = numericText(strings.TrimSpace(text))
				case "e":
					text = ""
				}
				for len(row.Cells) <= col {
					row.Cells = append(row.Cells, "")
				}
				row.Cells[col] = text
			case "row":
				if row != nil && !emptyRow(row.Cells) {
					if len(rows) >= maxRows {
						return nil, errTooManyRows
					}
					rows = append(rows, *row)
				}
				row = nil
			}
		case xml.CharData:
			if inV {
				val.Write(t)
			}
		}
	}
	return rows, nil
}

func emptyRow(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

var errTooManyRows = fmt.Errorf("contacts: too many rows")
