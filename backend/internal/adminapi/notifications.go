package adminapi

import (
	"strconv"
	"strings"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/templates"
)

// Customer portal notifications for decisions taken in the admin panel.
// Texts are Persian (shown in the portal and sent by SMS/email per the
// member's preferences).

func topupDecisionEvent(t billing.Topup) notify.Event {
	if t.Status == billing.ApprovalApproved {
		return notify.Event{TenantID: t.TenantID, Kind: notify.KindTopupApproved, Link: "/wallet",
			Title: "واریز شما تأیید شد",
			Body:  faDigits(groupThousands(int64(t.Amount)/10)) + " تومان به کیف پول اضافه شد."}
	}
	body := "واریز " + faDigits(groupThousands(int64(t.Amount)/10)) + " تومانی تأیید نشد."
	if t.DecisionNote != "" {
		body += " " + t.DecisionNote
	}
	return notify.Event{TenantID: t.TenantID, Kind: notify.KindTopupRejected, Link: "/wallet",
		Title: "واریز شما تأیید نشد", Body: body}
}

func templateDecisionEvent(r templates.Record) notify.Event {
	if r.Status == templates.StatusApproved {
		return notify.Event{TenantID: r.TenantID, Kind: notify.KindTemplateApproved, Link: "/templates",
			Title: "الگوی شما تأیید شد", Body: "اکنون می‌توانید با این الگو ارسال کنید."}
	}
	return notify.Event{TenantID: r.TenantID, Kind: notify.KindTemplateRejected, Link: "/templates",
		Title: "الگوی شما تأیید نشد", Body: r.RejectReason}
}

// faDigits replaces ASCII digits with Persian digits.
func faDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune('۰' + (r - '0'))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// groupThousands formats n with a Persian thousands separator (٬).
func groupThousands(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, "٬")
	if neg {
		out = "-" + out
	}
	return out
}
