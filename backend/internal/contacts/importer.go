package contacts

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/encoding/charmap"

	"tekmapayamak/internal/audit"
	"tekmapayamak/internal/platform/db"
	"tekmapayamak/internal/platform/ids"
	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
)

// Import limits (importContacts in the portal spec).
const (
	MaxImportRows   = 20000
	MaxImportBytes  = 10 << 20
	MaxImportIssues = 100
)

// Import errors (422 with the code in parentheses).
var (
	ErrNoMobileColumn  = errors.New("contacts: no mobile column")                 // no_mobile_column
	ErrUnsupportedFile = errors.New("contacts: not a CSV or .xlsx file")          // unsupported_file
	ErrTooManyRows     = fmt.Errorf("contacts: more than %d rows", MaxImportRows) // too_many_rows
	ErrFileTooLarge    = errors.New("contacts: file too large")                   // 413 payload_too_large
)

// Import issue reasons (ContactImportResult.issues[].reason).
const (
	IssueInvalidMobile = "invalid_mobile"
	IssueLandline      = "landline"
	IssueForeign       = "foreign"
	IssueEmpty         = "empty"
)

// ImportInput is an uploaded file.
type ImportInput struct {
	FileName string
	Data     []byte
	// GroupID, when set, also adds every imported contact to this group.
	GroupID string
}

// ImportIssue is a skipped row (Row is its number in the file, the header
// being row 1).
type ImportIssue struct {
	Row    int
	Value  string
	Reason string
}

// ImportReport summarizes an import.
type ImportReport struct {
	// Rows with content below the header.
	Rows int
	// Created new contacts; Updated existing ones (name/fields refreshed
	// from the file); Duplicates rows repeating an earlier row's mobile
	// (counted once); Invalid rows without a usable mobile.
	Created, Updated, Duplicates, Invalid int
	// Issues are the first MaxImportIssues invalid rows.
	Issues []ImportIssue
}

// header names, compared after normalizeHeader.
var (
	mobileHeaders = setOf("mobile", "mobilenumber", "mobileno", "phone", "phonenumber", "msisdn", "number", "cellphone",
		"cell", "tel", "موبایل", "شماره", "شمارهموبایل", "شمارههمراه", "تلفنهمراه", "همراه", "شمارهتلفن", "تلفن", "شمارهتماس")
	nameHeaders     = setOf("name", "fullname", "firstname", "نام", "نامکامل", "نامونامخانوادگی", "اسم")
	lastNameHeaders = setOf("lastname", "surname", "familyname", "family", "نامخانوادگی", "فامیل", "فامیلی")
)

func setOf(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

// normalizeHeader folds a header for matching: digits to ASCII, Arabic
// yeh/kaf to Persian, lower case, without spaces, ZWNJ and punctuation.
func normalizeHeader(s string) string {
	s = jalali.NormalizeDigits(strings.TrimPrefix(s, "\xef\xbb\xbf"))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'ي', 'ى':
			r = 'ی'
		case 'ك':
			r = 'ک'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// columns maps the header row to the columns an import reads.
type columns struct {
	mobile, name, lastName int
	fields                 map[int]string // column → field key
	headerless             bool
}

func mapColumns(header []string, fields []Field) (columns, error) {
	c := columns{mobile: -1, name: -1, lastName: -1, fields: map[int]string{}}
	byLabel := map[string]string{}
	for _, f := range fields {
		byLabel[normalizeHeader(f.Key)] = f.Key
		byLabel[normalizeHeader(f.Label)] = f.Key
	}
	for i, h := range header {
		n := normalizeHeader(h)
		switch {
		case n == "":
		case mobileHeaders[n] && c.mobile < 0:
			c.mobile = i
		case nameHeaders[n] && c.name < 0:
			c.name = i
		case lastNameHeaders[n] && c.lastName < 0:
			c.lastName = i
		case byLabel[n] != "":
			c.fields[i] = byLabel[n]
		}
	}
	if c.mobile >= 0 {
		return c, nil
	}
	// A file without headers whose first row holds a mobile number: that
	// column is the mobile and every row is data.
	for i, h := range header {
		if _, err := msisdn.Normalize(h); err == nil {
			return columns{mobile: i, name: -1, lastName: -1, fields: map[int]string{}, headerless: true}, nil
		}
	}
	return c, ErrNoMobileColumn
}

// parseTable reads a CSV or .xlsx upload into rows (empty rows skipped).
func parseTable(fileName string, data []byte, maxRows int) ([]sheetRow, error) {
	if len(data) > MaxImportBytes {
		return nil, ErrFileTooLarge
	}
	lower := strings.ToLower(fileName)
	switch {
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		rows, err := readXLSX(data, maxRows)
		if errors.Is(err, errBadXLSX) {
			return nil, ErrUnsupportedFile
		}
		return rows, err
	case strings.HasSuffix(lower, ".xlsx"), strings.HasSuffix(lower, ".xls"),
		bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}): // legacy .xls (OLE2)
		return nil, ErrUnsupportedFile
	}
	text, ok := decodeText(data)
	if !ok {
		return nil, ErrUnsupportedFile
	}
	return readCSV(text, maxRows)
}

// decodeText decodes a CSV upload: UTF-8 (BOM optional), UTF-16 with a
// BOM, or Windows-1256 (what Excel writes for "CSV" on Persian Windows).
func decodeText(data []byte) (string, bool) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		le := data[0] == 0xFF
		data = data[2:]
		u := make([]uint16, len(data)/2)
		for i := range u {
			if le {
				u[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
			} else {
				u[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
			}
		}
		return string(utf16.Decode(u)), true
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", false // binary
	}
	if utf8.Valid(data) {
		return string(data), true
	}
	s, err := charmap.Windows1256.NewDecoder().Bytes(data)
	if err != nil {
		return "", false
	}
	return string(s), true
}

func readCSV(text string, maxRows int) ([]sheetRow, error) {
	firstLine, _, _ := strings.Cut(text, "\n")
	delim := ','
	best := strings.Count(firstLine, ",")
	for _, d := range []rune{';', '\t', '،'} {
		if n := strings.Count(firstLine, string(d)); n > best {
			delim, best = d, n
		}
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = delim
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.ReuseRecord = false
	var rows []sheetRow
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, ErrUnsupportedFile
		}
		if emptyRow(rec) {
			continue
		}
		if len(rows) >= maxRows {
			return nil, errTooManyRows
		}
		line, _ := r.FieldPos(0)
		if len(rec) > maxXLSXColumns {
			rec = rec[:maxXLSXColumns]
		}
		rows = append(rows, sheetRow{Num: line, Cells: rec})
	}
	return rows, nil
}

func cell(row sheetRow, i int) string {
	if i < 0 || i >= len(row.Cells) {
		return ""
	}
	return strings.TrimSpace(row.Cells[i])
}

// importRow is one valid, first-seen row.
type importRow struct {
	msisdn string
	name   string
	fields map[string]string
}

// planImport validates rows (the header first unless headerless) and
// returns the rows to upsert with the report counts filled.
func planImport(rows []sheetRow, fields []Field) ([]importRow, ImportReport, error) {
	rep := ImportReport{Issues: []ImportIssue{}}
	if len(rows) == 0 {
		return nil, rep, ErrNoMobileColumn
	}
	cols, err := mapColumns(rows[0].Cells, fields)
	if err != nil {
		return nil, rep, err
	}
	data := rows
	if !cols.headerless {
		data = rows[1:]
	}
	if len(data) > MaxImportRows {
		return nil, rep, ErrTooManyRows
	}
	seen := map[string]bool{}
	var out []importRow
	for _, row := range data {
		rep.Rows++
		raw := cell(row, cols.mobile)
		if raw == "" {
			rep.Invalid++
			rep.addIssue(row.Num, raw, IssueEmpty)
			continue
		}
		n, err := msisdn.Normalize(raw)
		if err != nil {
			reason := IssueInvalidMobile
			switch {
			case errors.Is(err, msisdn.ErrLandline):
				reason = IssueLandline
			case errors.Is(err, msisdn.ErrForeign):
				reason = IssueForeign
			}
			rep.Invalid++
			rep.addIssue(row.Num, raw, reason)
			continue
		}
		if seen[n] {
			rep.Duplicates++
			continue
		}
		seen[n] = true
		ir := importRow{msisdn: n, fields: map[string]string{}}
		name := persianLetters.Replace(strings.TrimSpace(cell(row, cols.name) + " " + cell(row, cols.lastName)))
		ir.name = truncateRunes(name, MaxNameLen)
		for i, key := range cols.fields {
			if v := cell(row, i); v != "" {
				ir.fields[key] = truncateRunes(v, MaxFieldValue)
			}
		}
		out = append(out, ir)
	}
	return out, rep, nil
}

func (r *ImportReport) addIssue(row int, value, reason string) {
	if len(r.Issues) < MaxImportIssues {
		r.Issues = append(r.Issues, ImportIssue{Row: row, Value: truncateRunes(value, 50), Reason: reason})
	}
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Import reads a CSV or .xlsx phone book (first row = headers; a mobile
// column is required, name and custom field columns are optional) and
// upserts its contacts: a new mobile is created, an existing one gets the
// file's non-empty name and field values. Rows repeating a mobile count
// once (the first wins). With GroupID, every imported contact also joins
// that group (ErrNotFound for a group of another tenant).
func (s *Service) Import(ctx context.Context, tenantID string, in ImportInput) (ImportReport, error) {
	tid, err := parseTenant(tenantID)
	if err != nil {
		return ImportReport{}, err
	}
	// One extra row for the header.
	rows, err := parseTable(in.FileName, in.Data, MaxImportRows+1)
	if errors.Is(err, errTooManyRows) {
		return ImportReport{}, ErrTooManyRows
	}
	if err != nil {
		return ImportReport{}, err
	}
	var rep ImportReport
	err = db.WithTx(ctx, s.DB, func(tx pgx.Tx) error {
		var groups []uuid.UUID
		if in.GroupID != "" {
			if groups, err = checkGroups(ctx, tx, tid, []string{in.GroupID}); err != nil {
				return err
			}
		}
		fields, err := listFields(ctx, tx, tid)
		if err != nil {
			return err
		}
		plan, r, err := planImport(rows, fields)
		if err != nil {
			return err
		}
		rep = r
		now := s.now()
		for start := 0; start < len(plan); start += 2000 {
			batch := plan[start:min(start+2000, len(plan))]
			idList := make([]uuid.UUID, len(batch))
			nums := make([]string, len(batch))
			names := make([]*string, len(batch))
			fj := make([]string, len(batch))
			for i, ir := range batch {
				idList[i], nums[i] = ids.New(), ir.msisdn
				if ir.name != "" {
					names[i] = &ir.name
				}
				b, _ := json.Marshal(ir.fields)
				fj[i] = string(b)
			}
			rows, err := tx.Query(ctx, `INSERT INTO contacts (id, tenant_id, msisdn, name, fields, created_at, updated_at)
				SELECT id, $1, msisdn, name, fields::jsonb, $6, $6
				  FROM unnest($2::uuid[], $3::text[], $4::text[], $5::text[]) AS t(id, msisdn, name, fields)
				ON CONFLICT (tenant_id, msisdn) DO UPDATE
				   SET name = coalesce(EXCLUDED.name, contacts.name), fields = contacts.fields || EXCLUDED.fields,
				       updated_at = EXCLUDED.updated_at
				RETURNING id, (xmax = 0)`, tid, idList, nums, names, fj, now)
			if err != nil {
				return fmt.Errorf("contacts: import: %w", err)
			}
			var touched []uuid.UUID
			for rows.Next() {
				var (
					id       uuid.UUID
					inserted bool
				)
				if err := rows.Scan(&id, &inserted); err != nil {
					rows.Close()
					return err
				}
				touched = append(touched, id)
				if inserted {
					rep.Created++
				} else {
					rep.Updated++
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return fmt.Errorf("contacts: import: %w", err)
			}
			if len(groups) > 0 {
				if _, err := tx.Exec(ctx, `INSERT INTO contact_group_members (group_id, contact_id, added_at)
					SELECT $1, c, $3 FROM unnest($2::uuid[]) c ON CONFLICT DO NOTHING`, groups[0], touched, now); err != nil {
					return fmt.Errorf("contacts: import group: %w", err)
				}
			}
		}
		return audit.Record(ctx, tx, now, audit.Entry{Action: "contact.import", EntityType: "contact",
			After: map[string]any{"rows": rep.Rows, "created": rep.Created, "updated": rep.Updated,
				"duplicates": rep.Duplicates, "invalid": rep.Invalid, "groupId": in.GroupID}, TenantID: tenantID})
	})
	if err != nil {
		return ImportReport{}, err
	}
	return rep, nil
}
