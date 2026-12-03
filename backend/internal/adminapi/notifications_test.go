package adminapi

import (
	"testing"

	"tekmapayamak/internal/billing"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/templates"
)

func TestDecisionEvents(t *testing.T) {
	ok := topupDecisionEvent(billing.Topup{TenantID: "t1", Amount: 12_345_670, Status: billing.ApprovalApproved})
	if ok.Kind != notify.KindTopupApproved || ok.Body != "۱٬۲۳۴٬۵۶۷ تومان به کیف پول اضافه شد." || ok.TenantID != "t1" {
		t.Fatalf("approved topup event = %+v", ok)
	}
	no := topupDecisionEvent(billing.Topup{TenantID: "t1", Amount: 5000, Status: billing.ApprovalRejected, DecisionNote: "رسید ناخوانا"})
	if no.Kind != notify.KindTopupRejected || no.Body != "واریز ۵۰۰ تومانی تأیید نشد. رسید ناخوانا" {
		t.Fatalf("rejected topup event = %+v", no)
	}
	tpl := templateDecisionEvent(templates.Record{Template: templates.Template{TenantID: "t2", Status: templates.StatusRejected}, RejectReason: "متغیر نامعتبر"})
	if tpl.Kind != notify.KindTemplateRejected || tpl.Body != "متغیر نامعتبر" || tpl.Link != "/templates" {
		t.Fatalf("template event = %+v", tpl)
	}
	if got := groupThousands(-1234); got != "-1٬234" {
		t.Fatalf("groupThousands = %q", got)
	}
}
