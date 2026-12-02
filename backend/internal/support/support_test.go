package support

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/platform/clock"
	"tekmapayamak/internal/platform/dbtest"
	"tekmapayamak/internal/platform/ids"
)

var (
	pngFile  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	jpegFile = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, make([]byte, 64)...)
	pdfFile  = []byte("%PDF-1.7\n%âãÏÓ\n1 0 obj\n")
)

func TestSniffAndFileNames(t *testing.T) {
	for _, tt := range []struct {
		data []byte
		ct   string
		ok   bool
	}{
		{pngFile, "image/png", true}, {jpegFile, "image/jpeg", true}, {pdfFile, "application/pdf", true},
		{[]byte("<html><script>"), "", false}, {[]byte("GIF89a......"), "", false},
	} {
		if ct, ok := sniff(tt.data); ct != tt.ct || ok != tt.ok {
			t.Errorf("sniff(%q) = %q, %v", tt.data[:4], ct, ok)
		}
	}
	for in, want := range map[string]string{
		`C:\Users\a\رسید.pdf`: "رسید.pdf",
		"../../etc/passwd":    "passwd",
		"a\"b\r\n.png":        "ab.png",
		"":                    "attachment.pdf",
	} {
		if got := cleanFileName(in, "application/pdf"); got != want {
			t.Errorf("cleanFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

type recorder struct{ events []notify.Event }

func (r *recorder) Notify(_ context.Context, _ pgx.Tx, e notify.Event) error {
	r.events = append(r.events, e)
	return nil
}

func newTenant(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := ids.NewString()
	if _, err := pool.Exec(context.Background(), `INSERT INTO tenants (id, name, type, contact_mobile, created_at, updated_at)
		VALUES ($1, 'acme', 'company', '989120000000', now(), now())`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTickets(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	clk := clock.NewFake(time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC))
	rec := &recorder{}
	s := &Service{DB: pool, Clock: clk, Notifier: rec}
	tn, other := newTenant(t, pool), newTenant(t, pool)
	user := ids.NewString()
	cust := Actor{Author: AuthorCustomer, ID: user, Name: "علی", TenantID: tn}
	stranger := Actor{Author: AuthorCustomer, ID: ids.NewString(), Name: "x", TenantID: other}
	staff := Actor{Author: AuthorStaff, ID: ids.NewString(), Name: "Admin"}

	if _, err := s.Upload(ctx, cust, "x.gif", []byte("GIF89a")); !errors.Is(err, ErrUnsupportedFile) {
		t.Fatalf("gif = %v", err)
	}
	if _, err := s.Upload(ctx, cust, "x.png", make([]byte, MaxAttachment+1)); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("large = %v", err)
	}
	att, err := s.Upload(ctx, cust, "screen.png", pngFile)
	if err != nil || att.ContentType != "image/png" || att.Size != int64(len(pngFile)) {
		t.Fatalf("upload = %+v, %v", att, err)
	}
	// Another account can neither attach nor download it.
	if _, err := s.Create(ctx, stranger, CreateInput{Subject: "سلام", Category: CategoryOther, Body: "متن",
		AttachmentIDs: []string{att.ID}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("attach another account's upload = %v", err)
	}
	if _, _, err := s.Download(ctx, other, att.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("download another account's upload = %v", err)
	}
	var ie *InputError
	if _, err := s.Create(ctx, cust, CreateInput{Subject: "ab", Category: CategoryOther, Body: "متن"}); !errors.As(err, &ie) || ie.Field != "subject" {
		t.Fatalf("short subject = %v", err)
	}

	d, err := s.Create(ctx, cust, CreateInput{Subject: "مشکل ارسال", Category: CategoryTechnical, Body: "پیامک نمی‌رسد",
		AttachmentIDs: []string{att.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Number < 1001 || d.Status != StatusOpen || len(d.Messages) != 1 || len(d.Messages[0].Attachments) != 1 ||
		d.Messages[0].Author != AuthorCustomer || d.CreatedBy != user {
		t.Fatalf("created = %+v", d)
	}
	if _, err := s.Create(ctx, cust, CreateInput{Subject: "دوباره", Category: CategoryOther, Body: "متن",
		AttachmentIDs: []string{att.ID}}); !errors.As(err, &ie) || ie.Code != "already_attached" {
		t.Fatalf("attach twice = %v", err)
	}
	if _, _, err := s.Download(ctx, other, att.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("download from another account = %v", err)
	}
	if a, data, err := s.Download(ctx, tn, att.ID); err != nil || !bytes.Equal(data, pngFile) || a.FileName != "screen.png" {
		t.Fatalf("download = %+v, %v", a, err)
	}
	if _, err := s.Get(ctx, other, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get from another account = %v", err)
	}
	if _, err := s.Reply(ctx, stranger, d.ID, "x", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reply from another account = %v", err)
	}
	if _, err := s.Close(ctx, other, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("close from another account = %v", err)
	}

	// Staff answer with an attachment, the customer is notified.
	clk.Advance(time.Minute)
	satt, err := s.Upload(ctx, staff, "guide.pdf", pdfFile)
	if err != nil {
		t.Fatal(err)
	}
	if d, err = s.AdminReply(ctx, staff, d.ID, "بررسی شد", []string{satt.ID}); err != nil || d.Status != StatusAnswered ||
		len(d.Messages) != 2 || len(d.Messages[1].Attachments) != 1 {
		t.Fatalf("staff reply = %+v, %v", d, err)
	}
	if len(rec.events) != 1 || rec.events[0].Kind != notify.KindTicketAnswered || rec.events[0].TenantID != tn ||
		rec.events[0].UserID != user {
		t.Fatalf("events = %+v", rec.events)
	}
	if _, _, err := s.Download(ctx, tn, satt.ID); err != nil {
		t.Fatalf("customer downloads the staff attachment: %v", err)
	}
	if d, err = s.Reply(ctx, cust, d.ID, "ممنون", nil); err != nil || d.Status != StatusOpen {
		t.Fatalf("customer reply = %+v, %v", d, err)
	}
	if d, err = s.Close(ctx, tn, d.ID); err != nil || d.Status != StatusClosed {
		t.Fatalf("close = %+v, %v", d, err)
	}
	if _, err := s.Reply(ctx, cust, d.ID, "x", nil); !errors.Is(err, ErrTicketClosed) {
		t.Fatalf("reply to closed = %v", err)
	}
	if d, err = s.AdminSetStatus(ctx, d.ID, StatusOpen); err != nil || d.Status != StatusOpen {
		t.Fatalf("reopen = %+v, %v", d, err)
	}

	// Lists: per account, recently active first, paged.
	clk.Advance(time.Minute)
	d2, err := s.Create(ctx, cust, CreateInput{Subject: "مالی", Category: CategoryBilling, Body: "فاکتور"})
	if err != nil {
		t.Fatal(err)
	}
	page, next, err := s.List(ctx, tn, "", 1, "")
	if err != nil || len(page) != 1 || page[0].ID != d2.ID || next == "" {
		t.Fatalf("page 1 = %+v %q, %v", page, next, err)
	}
	page, next, err = s.List(ctx, tn, "", 1, next)
	if err != nil || len(page) != 1 || page[0].ID != d.ID || next != "" {
		t.Fatalf("page 2 = %+v %q, %v", page, next, err)
	}
	if page, _, _ := s.List(ctx, other, "", 10, ""); len(page) != 0 {
		t.Fatalf("other account sees %d tickets", len(page))
	}
	if page, _, _ := s.AdminList(ctx, Filter{Category: CategoryBilling}, 10, ""); len(page) != 1 {
		t.Fatalf("admin filter = %d tickets", len(page))
	}

	// Stale uploads are cleaned up; attached ones stay.
	stale, _ := s.Upload(ctx, cust, "old.jpg", jpegFile)
	clk.Advance(AttachWithin + time.Minute)
	if _, err := s.Reply(ctx, cust, d2.ID, "x", []string{stale.ID}); !errors.As(err, &ie) || ie.Code != "expired" {
		t.Fatalf("attach expired = %v", err)
	}
	if n, err := s.CleanupAttachments(ctx); err != nil || n != 1 {
		t.Fatalf("cleanup = %d, %v", n, err)
	}
	if _, _, err := s.Download(ctx, tn, att.ID); err != nil {
		t.Fatalf("attached file after cleanup: %v", err)
	}

	// Rate limit.
	var rl *RateLimitError
	for i := range MaxTicketsPerHour + 1 {
		_, err = s.Create(ctx, cust, CreateInput{Subject: "تیکت زیاد", Category: CategoryOther, Body: "متن"})
		if i < MaxTicketsPerHour-1 && err != nil {
			t.Fatalf("ticket %d: %v", i, err)
		}
	}
	if !errors.As(err, &rl) || rl.RetryAfter <= 0 {
		t.Fatalf("rate limit = %v", err)
	}
}
