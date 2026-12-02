// Package pishgamsim is an in-process HTTP simulator of the PishgamRayan
// web service (API 2.3) and SmartSMS (API 2.8) APIs, for tests and local
// development (cmd/pishgamsim). It never talks to the real provider.
//
// It reproduces what the adapters depend on: the token and allowed-IP
// checks (33/34/35), per-method success codes (1, 2, 32, 41, 50, 0), the
// chunk limits (26, 23), blacklist and invalid-input handling
// (blackListCount, invalidInputs, 22), credit (66), sending windows (12),
// template parameters (29/31), delivery progression over time (35 → 3 → 1),
// inbound messages with markAsRead, voice file approval, and the SmartSMS
// request lifecycle (pending → completed, running/stopped/finished
// campaigns, statistics and financial settlement).
//
// It deliberately does NOT share wire types with package pishgamrayan: its
// request/response shapes are written from the guides independently, so a
// wrong JSON tag in the adapter fails a test instead of agreeing with
// itself. Request bodies are decoded strictly by default (unknown fields
// are HTTP 400, like a typo would silently be ignored upstream).
//
// Scripting: Go methods (FailNext, FailNextHTTP, Delay, Forbid,
// ScriptNumber, SetDelivery, AddInbound, SetCredit, SetVoiceStatus,
// SetVoiceOTPErrors, SetSmartStatus, Blacklist, Requests) and, when
// Options.ControlAPI is set, the same over HTTP under /__sim/ (see
// control.go).
package pishgamsim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"tekmapayamak/internal/platform/clock"
)

// DefaultToken is accepted when Options.Tokens is empty.
const DefaultToken = "sim-token"

// Line is a private number of the simulated account.
type Line struct {
	Number string `json:"number"`
	Type   int    `json:"type"` // 1 SMS, 4 voice
}

// Template is an approved OTP template: Text with {0}, {1}… placeholders.
type Template struct {
	Text string `json:"text"`
}

// Step is one point of the delivery progression: from After (since the
// send) on, a recipient reports Status (a deliveryStatus value).
type Step struct {
	After  time.Duration `json:"after"`
	Status int           `json:"status"`
}

// Options configure the simulator. Zero values get the defaults noted.
type Options struct {
	// Tokens accepted in the Authorization header (default DefaultToken).
	Tokens []string
	// AllowedIPs, when not empty, are the only client IPs accepted (35).
	AllowedIPs []string
	Clock      clock.Clock
	Log        *slog.Logger
	// Credit is the initial balance in rial (default 1,000,000,000).
	Credit int64
	// PricePerPart is charged per SMS part sent (default 1,200 rial).
	PricePerPart int64
	// Lines of the account (default SMS 5000123321123 and 50004000, voice
	// 913000000).
	Lines []Line
	// Templates are the approved OTP templates by otpId (default 1025:
	// "سلام {0}، کد ورود شما: {1}" and 1026: "کد تایید: {0}").
	Templates map[int64]Template
	// Blacklist holds canonical numbers removed before sending.
	Blacklist []string
	// FilteredWords make a text "filtered" (5, 57, invalidInputs in P2P).
	// Default: "فیلترشده", "filteredword".
	FilteredWords []string
	// BlockLinks rejects texts with a link (6).
	BlockLinks bool
	// SendWindow, when set, is the organization's allowed sending window
	// for Send in minutes after Tehran midnight [start, end) (12 outside).
	SendWindow *[2]int
	// Progression is the default delivery progression (default 35 at once,
	// 3 after 1s, 1 after 3s).
	Progression []Step
	// VoiceApproveAfter approves uploaded voice files (default 2s).
	VoiceApproveAfter time.Duration
	// SmartReadyAfter completes SmartSMS requests (default 1s).
	SmartReadyAfter time.Duration
	// ErrorsAsHTTP answers every error code with a non-2xx HTTP status
	// (401 for 33–35, 403 for 62, 400 otherwise). By default only methods
	// whose success answer is not an object (GetIp, the list methods) do;
	// the others answer 200 with the statusCode in the body.
	ErrorsAsHTTP bool
	// LenientJSON accepts unknown request fields (ASP.NET's behaviour); by
	// default they are HTTP 400 so adapter typos surface in tests.
	LenientJSON bool
	// ControlAPI mounts the scripting endpoints under /__sim/ (no auth).
	ControlAPI bool
}

// Recorded is one request the simulator received.
type Recorded struct {
	Endpoint string          `json:"endpoint"`
	Method   string          `json:"method"`
	Query    string          `json:"query,omitempty"`
	Body     json.RawMessage `json:"body,omitempty"`
	At       time.Time       `json:"at"`
}

type httpFailure struct {
	status int
	body   string
}

// Server is the simulator. Use New; Handler serves it.
type Server struct {
	opts Options
	clk  clock.Clock
	log  *slog.Logger

	mu        sync.Mutex
	credit    int64
	nextID    int64
	blacklist map[string]bool
	scripts   map[string]int // canonical number → final deliveryStatus for new sends
	sends     map[int64]*sendRecord
	inbound   []*inboundMsg
	voices    map[int64]*voiceFile
	groups    map[int64]string
	books     []phonebook
	otpErrs   map[string][2]int // wire number → (sendVoiceOtpErrors, authorization errors)

	failNext map[string][]int
	failHTTP map[string][]httpFailure
	delays   map[string]time.Duration
	forbid   map[string]bool
	requests []Recorded

	campaigns map[int64]*campaign
	clubs     map[int64]*club
	smart     map[int64]*smartRequest
	outbox    map[int64]*smartSend
	polygonOK map[int]bool // operator → CheckPolygonCells isValid

	mux *http.ServeMux
}

// New returns a simulator.
func New(o Options) *Server {
	if len(o.Tokens) == 0 {
		o.Tokens = []string{DefaultToken}
	}
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Credit == 0 {
		o.Credit = 1_000_000_000
	}
	if o.PricePerPart == 0 {
		o.PricePerPart = 1_200
	}
	if o.Lines == nil {
		o.Lines = []Line{{Number: "5000123321123", Type: 1}, {Number: "50004000", Type: 1}, {Number: "913000000", Type: 4}}
	}
	if o.Templates == nil {
		o.Templates = map[int64]Template{
			1025: {Text: "سلام {0}، کد ورود شما: {1}"},
			1026: {Text: "کد تایید: {0}"},
		}
	}
	if o.FilteredWords == nil {
		o.FilteredWords = []string{"فیلترشده", "filteredword"}
	}
	if o.Progression == nil {
		o.Progression = []Step{{0, 35}, {time.Second, 3}, {3 * time.Second, 1}}
	}
	if o.VoiceApproveAfter == 0 {
		o.VoiceApproveAfter = 2 * time.Second
	}
	if o.SmartReadyAfter == 0 {
		o.SmartReadyAfter = time.Second
	}
	s := &Server{opts: o, clk: o.Clock, log: o.Log}
	s.resetLocked()
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

// resetLocked restores the initial state (mu held or not yet shared).
func (s *Server) resetLocked() {
	s.credit = s.opts.Credit
	s.nextID = 100_000
	s.blacklist = map[string]bool{}
	for _, n := range s.opts.Blacklist {
		s.blacklist[n] = true
	}
	s.scripts = map[string]int{}
	s.sends = map[int64]*sendRecord{}
	s.inbound = nil
	s.voices = map[int64]*voiceFile{}
	s.groups = map[int64]string{1: "پیش‌فرض"}
	s.books = []phonebook{{ID: 1, Name: "مشتریان تهران"}, {ID: 2, Name: "کارمندان"}}
	s.otpErrs = map[string][2]int{}
	s.failNext = map[string][]int{}
	s.failHTTP = map[string][]httpFailure{}
	s.delays = map[string]time.Duration{}
	s.forbid = map[string]bool{}
	s.requests = nil
	s.campaigns = map[int64]*campaign{}
	s.clubs = map[int64]*club{}
	s.smart = map[int64]*smartRequest{}
	s.outbox = map[int64]*smartSend{}
	s.polygonOK = map[int]bool{1: true, 2: true, 3: true}
}

func (s *Server) id() int64 {
	s.nextID++
	return s.nextID
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

// method is one simulated API method.
type method struct {
	name     string
	verb     string
	prefix   string // "/Messages/" or "/SmartSms/"
	objectOK bool   // success answer is a JSON object (errors default to HTTP 200)
	handle   func(s *Server, c *call) (any, int)
}

// call is one request being served.
type call struct {
	r      *http.Request
	body   []byte
	remote string
	now    time.Time
	strict bool
}

// decode reads the JSON body into dst; strict mode refuses unknown fields.
func (c *call) decode(dst any) error {
	if len(bytes.TrimSpace(c.body)) == 0 {
		return errors.New("empty body")
	}
	dec := json.NewDecoder(bytes.NewReader(c.body))
	if c.strict {
		dec.DisallowUnknownFields()
	}
	return dec.Decode(dst)
}

// badJSON is the ASP.NET model-binding failure answer.
type badJSON struct{ err error }

func (s *Server) routes() {
	for _, m := range wsMethods() {
		s.mount(m)
	}
	for _, m := range smartMethods() {
		s.mount(m)
	}
	if s.opts.ControlAPI {
		s.controlRoutes()
	}
}

func (s *Server) mount(m method) {
	path := m.prefix + m.name
	s.mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != m.verb {
			w.Header().Set("Allow", m.verb)
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"title": "Method Not Allowed", "status": 405})
			return
		}
		s.serve(w, r, m)
	})
}

// serve runs auth, scripting and the method handler.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, m method) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"title": "bad body", "status": 400})
		return
	}
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	if remote == "" {
		remote = r.RemoteAddr
	}

	s.mu.Lock()
	s.requests = append(s.requests, Recorded{Endpoint: m.name, Method: r.Method, Query: r.URL.RawQuery, Body: recordBody(body), At: s.clk.Now()})
	delay := s.delays[m.name]
	s.mu.Unlock()

	if delay > 0 {
		// Like a real server, the request is executed even when the client
		// gave up waiting (that is what makes a lost answer AMBIGUOUS).
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if code, ok := s.authLocked(r, remote); !ok {
		s.writeCode(w, m, code, nil)
		return
	}
	if fs := s.failHTTP[m.name]; len(fs) > 0 {
		s.failHTTP[m.name] = fs[1:]
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(fs[0].status)
		_, _ = io.WriteString(w, fs[0].body)
		return
	}
	if codes := s.failNext[m.name]; len(codes) > 0 {
		s.failNext[m.name] = codes[1:]
		s.writeCode(w, m, codes[0], nil)
		return
	}
	if s.forbid[m.name] {
		s.writeCode(w, m, 62, nil)
		return
	}
	c := &call{r: r, body: body, remote: remote, now: s.clk.Now(), strict: !s.opts.LenientJSON}
	out, code := m.handle(s, c)
	switch v := out.(type) {
	case badJSON:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"type": "https://tools.ietf.org/html/rfc9110#section-15.5.1", "title": "One or more validation errors occurred.",
			"status": 400, "errors": map[string][]string{"$": {v.err.Error()}},
		})
	case codeAnswer:
		s.writeCode(w, m, v.code, v.extra)
	default:
		writeJSON(w, code, out)
	}
}

// codeAnswer is an error (or bare success) statusCode answer.
type codeAnswer struct {
	code  int
	extra map[string]any
}

// fail builds a statusCode answer for handlers.
func fail(code int) (any, int) { return codeAnswer{code: code}, 0 }

// failWith adds fields (message, validationErrors) to the answer.
func failWith(code int, extra map[string]any) (any, int) {
	return codeAnswer{code: code, extra: extra}, 0
}

func (s *Server) authLocked(r *http.Request, remote string) (int, bool) {
	tok := r.Header.Get("Authorization")
	if tok == "" {
		return 33, false
	}
	if !slices.Contains(s.opts.Tokens, tok) {
		return 34, false
	}
	if len(s.opts.AllowedIPs) > 0 && !slices.Contains(s.opts.AllowedIPs, remote) {
		return 35, false
	}
	return 0, true
}

// writeCode answers a statusCode-only body.
func (s *Server) writeCode(w http.ResponseWriter, m method, code int, extra map[string]any) {
	body := map[string]any{"statusCode": code}
	if msg, ok := messages[code]; ok {
		body["message"] = msg
	}
	for k, v := range extra {
		body[k] = v
	}
	status := http.StatusOK
	if !isSuccess(code) && (s.opts.ErrorsAsHTTP || !m.objectOK) {
		switch code {
		case 33, 34, 35:
			status = http.StatusUnauthorized
		case 62:
			status = http.StatusForbidden
		default:
			status = http.StatusBadRequest
		}
	}
	writeJSON(w, status, body)
}

func isSuccess(code int) bool {
	switch code {
	case 0, 1, 2, 32, 41, 50:
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func recordBody(b []byte) json.RawMessage {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || !json.Valid(b) {
		return nil
	}
	return append(json.RawMessage(nil), b...)
}

// ---- scripting (Go API)

// FailNext makes the next call of each listed method answer code (any
// statusCode, including another method's success code). Calls queue.
func (s *Server) FailNext(methodName string, codes ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNext[methodName] = append(s.failNext[methodName], codes...)
}

// FailNextHTTP makes the next call of methodName answer a raw HTTP status
// and body (e.g. 503 with an HTML page).
func (s *Server) FailNextHTTP(methodName string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failHTTP[methodName] = append(s.failHTTP[methodName], httpFailure{status, body})
}

// Delay makes every call of methodName wait d before answering (0 clears),
// e.g. to exceed the client's timeout. The request is still executed
// (recorded and, after the delay, applied) unless the client went away.
func (s *Server) Delay(methodName string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delays[methodName] = d
}

// Forbid makes methodName answer 62 (Forbidden) until called with false.
func (s *Server) Forbid(methodName string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forbid[methodName] = on
}

// Requests returns the requests received so far (oldest first).
func (s *Server) Requests() []Recorded {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.requests)
}

// RequestsTo returns the requests to one method.
func (s *Server) RequestsTo(methodName string) []Recorded {
	var out []Recorded
	for _, r := range s.Requests() {
		if r.Endpoint == methodName {
			out = append(out, r)
		}
	}
	return out
}

// SetCredit sets the balance (rial).
func (s *Server) SetCredit(rial int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.credit = rial
}

// Credit returns the balance (rial).
func (s *Server) Credit() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.credit
}

// Blacklist adds canonical numbers to the blacklist.
func (s *Server) Blacklist(numbers ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range numbers {
		s.blacklist[n] = true
	}
}

// ScriptNumber sets the final deliveryStatus (e.g. 2 undelivered, 15
// filtered) that future sends to number reach at the end of the
// progression instead of 1 (delivered).
func (s *Server) ScriptNumber(number string, deliveryStatus int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scripts[canonicalOr(number)] = deliveryStatus
}

// SetDelivery pins the deliveryStatus of one recipient of a send.
func (s *Server) SetDelivery(messageID int64, number string, deliveryStatus int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.sends[messageID]
	if rec == nil {
		return fmt.Errorf("pishgamsim: no send %d", messageID)
	}
	rs := rec.recipients[canonicalOr(number)]
	if rs == nil {
		return fmt.Errorf("pishgamsim: send %d has no such recipient", messageID)
	}
	rs.pinned = &deliveryStatus
	return nil
}

// AddInbound adds an MO message on line.
func (s *Server) AddInbound(line, from, text string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inbound = append(s.inbound, &inboundMsg{line: line, from: from, text: text, at: at.UTC()})
}

// SetVoiceStatus pins a voice file's voiceStatus (0–3).
func (s *Server) SetVoiceStatus(voiceID int64, status int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.voices[voiceID]
	if v == nil {
		return fmt.Errorf("pishgamsim: no voice %d", voiceID)
	}
	v.pinned = &status
	return nil
}

// SetVoiceOTPErrors makes voice OTPs to number answer 41 with these nested
// errors (sendVoiceOtpErrors, sendVoiceOtpAuthorizationErrors).
func (s *Server) SetVoiceOTPErrors(number string, otpErr, authErr int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.otpErrs[number] = [2]int{otpErr, authErr}
}

// SetSmartStatus pins a SmartSMS request's status (0–8).
func (s *Server) SetSmartStatus(id int64, status int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.smart[id]
	if r == nil {
		return fmt.Errorf("pishgamsim: no smart request %d", id)
	}
	r.pinned = &status
	return nil
}

// SetPolygonValid sets CheckPolygonCells's isValid for an operator (1–3).
func (s *Server) SetPolygonValid(operator int, valid bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.polygonOK[operator] = valid
}

// Reset restores the initial state (scripts, data and recorded requests).
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked()
}

// ListenAndServe serves on addr until ctx is done, then shuts down
// gracefully.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	srv := &http.Server{Addr: addr, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(sctx)
	}
}

// messages are the guide's descriptions, echoed in "message".
var messages = map[int]string{
	0: "موفقیت آمیز", 1: "ارسال تکی انجام شده است", 2: "ارسال نظیر به نظیر انجام شده است",
	4: "تعداد گیرندگان با تعداد پیامک همخوانی ندارد", 5: "متن پیامک دارای کلمه(کلمات) فیلتر شده است",
	6: "مجاز به ارسال لینک در متن پیام نمی باشید", 7: "لیست گیرندگان خالی است",
	8: "سازمان یافت نشد", 9: "سازمان غیر فعال است", 10: "سازمان منقضی شده است", 11: "سازمان جاری یا یکی از سازمان های پدر غیرفعال است",
	12: "زمان ارسال خارج از بازه مجاز سازمان می باشد", 13: "ارسال کاربر غیر فعال است", 14: "کاربر منقضی شده است",
	15: "اطلاعات کاربر پیدا نشد", 16: "سازمان والد منقضی شده است", 17: "شماره فرستنده یا عامل ارسال معتبر یا فعال نیست",
	18: "شماره فرستنده غیرفعال است", 19: "شماره فرستنده منقضی شده است", 20: "سرویس عامل ارسال در دسترس نمی باشد",
	21: "خطا در ثبت در صف ارسال", 22: "لیست گیرندگان با توجه به لیست سیاه خالی است",
	23: "تعداد گیرندگان با توجه به بخش های پیامک بیشتر از ۱۰۰ است", 24: "متن پیامک خالی است", 25: "ناموفق",
	26: "تعداد گیرندگان بیشتر از ۱۰۰ است", 27: "خطا در ثبت در صف", 29: "پارامترها با پیام تعریف شده همخوانی ندارد",
	30: "پارامترهای پیام نامعتبر", 31: "اطلاعات قالب پیامک احرازهویت یافت نشد", 32: "ارسال پیامک احرازهویت انجام شده است",
	33: "توکن وارد نشده است", 34: "توکن یافت نشد یا اشتباه وارد شده است یا تایید نشده است", 35: "آی پی نامعتبر است",
	37: "تاریخ به اشتباه وارد شده است", 40: "خط امکان ارسال صوتی را ندارد", 41: "ارسال رمز یکبار مصرف صوتی انجام شد",
	42: "کد دلخواه باید حداقل ۴ و حداکثر ۸ رقم باشد", 43: "شماره همراه یا ثابت وارد نشده است", 44: "شماره فرستنده وارد نشده است",
	47: "عنوان وارد نشده است", 48: "فایل وارد نشده است", 49: "فرمت فایل معتبر نیست", 50: "آپلود فایل صوتی انجام شد",
	51: "فایل صوتی تایید نشده", 52: "شناسه صوتی یافت نشد", 53: "حداکثر تلاش باید بزرگتر از صفر باشد",
	56: "زمان ارسال خارج از بازه مجاز عامل ارسال پیامک می باشد", 57: "در ارسال نظیر به نظیر تمام متون پیامک دارای کلمه فیلتر شده یا حاوی لینک است",
	58: "کمپین ارسال هوشمند یافت نشد", 59: "باشگاه ارسال هوشمند یافت نشد", 60: "حداکثر تعداد شماره برای افزودن به باشگاه ارسال هوشمند، ۱۰۰ عدد میباشد",
	61: "خطای اعتبارسنجی", 62: "عدم دسترسی", 63: "درخواست ارسال هوشمند یافت نشد", 64: "وضعیت درخواست ارسال هوشمند معتبر نیست",
	65: "اپراتور انتخابی معتبر نیست", 66: "کمبود موجودی", 67: "گروه صدا یافت نشد",
}

// strings helpers shared by the handlers.

func containsFold(text string, words []string) bool {
	low := strings.ToLower(text)
	for _, w := range words {
		if w != "" && strings.Contains(low, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

func hasLink(text string) bool {
	low := strings.ToLower(text)
	return strings.Contains(low, "http://") || strings.Contains(low, "https://") || strings.Contains(low, "www.")
}
