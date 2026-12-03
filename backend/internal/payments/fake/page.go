package fake

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"tekmapayamak/internal/payments"
)

// delayedSettlement is the settlement delay of «پرداخت موفق با تأخیر».
const delayedSettlement = 2 * time.Minute

// Mount registers the gateway page under r (the /portal/v1 router):
// GET /_fake/gateway/{token} and GET /_fake/gateway/{token}/pay?result=…
// (paid, canceled, failed, delayed). The links are plain GETs because the
// page is a dev-only simulator reached by a top-level navigation.
func (g *Gateway) Mount(r chi.Router) {
	r.Get("/_fake/gateway/{token}", g.page)
	r.Get("/_fake/gateway/{token}/pay", g.pay)
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="fa" dir="rtl">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>درگاه پرداخت آزمایشی تکما</title>
<style>
:root{--bg:#eef2f7;--card:#fff;--ink:#1f2937;--muted:#6b7280;--brand:#0b4f8a;--ok:#15803d;--err:#b91c1c;--gray:#64748b;--line:#e5e7eb}
@media (prefers-color-scheme:dark){:root{--bg:#0f172a;--card:#1e293b;--ink:#e2e8f0;--muted:#94a3b8;--line:#334155}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--ink);font-family:Vazirmatn,Tahoma,"Segoe UI",sans-serif;line-height:1.7}
.bar{background:var(--brand);color:#fff;padding:14px 20px;display:flex;justify-content:space-between;align-items:center}
.badge{background:#fef3c7;color:#92400e;border-radius:6px;padding:2px 10px;font-size:12px}
.wrap{max-width:460px;margin:32px auto;padding:0 16px}
.card{background:var(--card);border-radius:14px;box-shadow:0 6px 24px rgba(15,23,42,.10);overflow:hidden}
.head{padding:18px 20px;border-bottom:1px solid var(--line)}
.sub{color:var(--muted);font-size:13px}
.row{display:flex;justify-content:space-between;gap:12px;padding:12px 20px;border-bottom:1px dashed var(--line)}
.amount{font-size:22px;font-weight:700}
.actions{padding:20px;display:grid;gap:10px}
.btn{display:block;text-align:center;padding:12px;border-radius:10px;text-decoration:none;font-weight:600;color:#fff}
.ok{background:var(--ok)}.cancel{background:var(--gray)}.err{background:var(--err)}
.link{text-align:center;font-size:13px;color:var(--muted)}
.note{font-size:12px;color:var(--muted);text-align:center;margin-top:14px}
</style>
</head>
<body>
<div class="bar"><strong>درگاه پرداخت آزمایشی تکما</strong><span class="badge">شبیه‌ساز</span></div>
<div class="wrap">
<div class="card">
<div class="head"><div>پذیرنده: تکما پیامک</div><div class="sub">شارژ کیف پول</div></div>
<div class="row"><span>مبلغ قابل پرداخت</span><span class="amount">{{.Amount}}</span></div>
<div class="row"><span>شناسه پرداخت</span><span dir="ltr">{{.Short}}</span></div>
{{if .Open}}
<div class="actions">
<a class="btn ok" href="{{.PayURL}}">پرداخت موفق</a>
<a class="btn cancel" href="{{.CancelURL}}">انصراف</a>
<a class="btn err" href="{{.FailURL}}">خطا</a>
<a class="link" href="{{.DelayURL}}">پرداخت موفق با تأخیر در تسویه بانک</a>
</div>
{{else}}
<div class="actions">
<div>این پرداخت پیش‌تر {{.StatusText}} است.</div>
<a class="btn cancel" href="{{.ReturnURL}}">بازگشت به پنل</a>
</div>
{{end}}
</div>
<p class="note">این صفحه فقط در محیط توسعه و آزمایش وجود دارد و هیچ پولی جابه‌جا نمی‌شود.</p>
</div>
</body>
</html>`))

type pageData struct {
	Amount, Short, StatusText            string
	Open                                 bool
	PayURL, CancelURL, FailURL, DelayURL template.URL
	ReturnURL                            template.URL
}

var statusTexts = map[string]string{"paid": "پرداخت شده", "canceled": "لغو شده", "failed": "ناموفق بوده"}

func writeHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
}

func (g *Gateway) page(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	s, err := g.Session(r.Context(), token)
	writeHeaders(w)
	if errors.Is(err, ErrUnknownToken) {
		http.Error(w, "پرداخت پیدا نشد", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "خطای داخلی", http.StatusInternalServerError)
		return
	}
	base := PagePath + url.PathEscape(token) + "/pay?result="
	d := pageData{Amount: payments.TomanText(s.Amount), Short: strings.ToUpper(s.PaymentID[len(s.PaymentID)-8:]), Open: s.Status == "created",
		PayURL: template.URL(base + "paid"), CancelURL: template.URL(base + "canceled"), FailURL: template.URL(base + "failed"),
		DelayURL: template.URL(base + "delayed"), StatusText: statusTexts[s.Status], ReturnURL: template.URL(returnURL(s))}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTmpl.Execute(w, d)
}

// returnURL is the payment's return page with the outcome.
func returnURL(s Session) string {
	status := "failed"
	switch s.Status {
	case "paid":
		status = "ok"
	case "canceled":
		status = "canceled"
	}
	sep := "?"
	if strings.Contains(s.CallbackURL, "?") {
		sep = "&"
	}
	return s.CallbackURL + sep + "status=" + status
}

func (g *Gateway) pay(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	writeHeaders(w)
	var o Outcome
	var delay time.Duration
	switch r.URL.Query().Get("result") {
	case "paid":
		o = OutcomePaid
	case "delayed":
		o, delay = OutcomePaid, delayedSettlement
	case "canceled":
		o = OutcomeCanceled
	case "failed":
		o = OutcomeFailed
	default:
		http.Error(w, "نتیجه نامعتبر", http.StatusBadRequest)
		return
	}
	s, err := g.Complete(r.Context(), token, o, delay)
	if errors.Is(err, ErrUnknownToken) {
		http.Error(w, "پرداخت پیدا نشد", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "خطای داخلی", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, returnURL(s), http.StatusSeeOther)
}
