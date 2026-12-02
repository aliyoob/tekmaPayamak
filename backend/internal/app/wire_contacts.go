package app

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"tekmapayamak/internal/contacts"
	"tekmapayamak/internal/lines"
	"tekmapayamak/internal/notify"
	"tekmapayamak/internal/support"
	"tekmapayamak/internal/support/supportadmin"
)

// ContactServices are the portal's phone book, support and line request
// services of one App. The portal API reaches them through App.Contacts().
type ContactServices struct {
	Contacts *contacts.Service
	Tickets  *support.Service
	// LineRequests: dedicated line and service conversion requests.
	LineRequests *lines.RequestService
}

var contactsByApp sync.Map // *App → *ContactServices

// Contacts returns the services wired for a (nil before wireContacts ran).
func (a *App) Contacts() *ContactServices {
	v, ok := contactsByApp.Load(a)
	if !ok {
		return nil
	}
	return v.(*ContactServices)
}

// lazyNotifier resolves the App's notifier at call time, so the services
// built here use whatever wireCustomers published.
type lazyNotifier struct{ a *App }

func (n lazyNotifier) Notify(ctx context.Context, tx pgx.Tx, e notify.Event) error {
	return n.a.NotifierOrNop().Notify(ctx, tx, e)
}

// lineRequestStatusFa names a line request status for customers.
var lineRequestStatusFa = map[lines.RequestStatus]string{
	lines.RequestSubmitted:       "ثبت شد",
	lines.RequestInReview:        "در حال بررسی است",
	lines.RequestWaitingOperator: "در انتظار تأیید اپراتور است",
	lines.RequestApproved:        "تأیید شد",
	lines.RequestRejected:        "رد شد",
	lines.RequestCanceled:        "لغو شد",
}

// wireContacts wires contacts (phone book, import), support (tickets) and
// line requests, plus their admin routes (api/admin/support.yaml).
// Accessor: App.Contacts(). Owner: portal session (messaging agent). It
// runs after wireMessaging (opt-out marking) and wireCustomers
// (notifications); the attachment cleanup worker and its periodic job are
// registered unconditionally and run on the control queue.
func (a *App) wireContacts(_ context.Context) error {
	msg := a.Messaging()
	if msg == nil {
		return errors.New("contacts: messaging is not wired")
	}
	notifier := lazyNotifier{a}
	book := &contacts.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Lists: msg.Messages}
	tickets := &support.Service{DB: a.DB, Clock: a.Clock, Log: a.Log, Notifier: notifier}
	requests := &lines.RequestService{DB: a.DB, Clock: a.Clock,
		OnUpdated: func(ctx context.Context, tx pgx.Tx, before, after lines.Request) error {
			if before.Status == after.Status {
				return nil
			}
			body := after.AdminNote
			if body == "" {
				body = "وضعیت درخواست را در بخش خطوط ببینید."
			}
			kind := "خط اختصاصی"
			if after.Kind == lines.RequestServiceConversion {
				kind = "تبدیل به خط خدماتی"
			}
			return notifier.Notify(ctx, tx, notify.Event{TenantID: after.TenantID, UserID: after.CreatedBy,
				Kind: notify.KindLineRequestUpdated, Title: "درخواست " + kind + " " + lineRequestStatusFa[after.Status],
				Body: body, Link: "/lines"})
		}}
	contactsByApp.Store(a, &ContactServices{Contacts: book, Tickets: tickets, LineRequests: requests})
	a.OnClose(func() { contactsByApp.Delete(a) })

	a.AddWorkers(func(w *river.Workers) error {
		return river.AddWorkerSafely(w, &support.CleanupWorker{S: tickets})
	})
	a.AddPeriodicJob(support.PeriodicJob())

	admin := &supportadmin.Server{Tickets: tickets, Requests: requests, Log: a.Log}
	a.AddAdminRoutes("support", func(r chi.Router) { admin.Mount(r) })
	// Staff attachments are multipart uploads of up to 10 MB: the Admin API
	// gate lets this route exceed the 1 MiB JSON limit.
	a.AddAdminUploadRoute(http.MethodPost, "/support/attachments")
	return nil
}
