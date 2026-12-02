package app

import (
	"context"
	"sync"

	"tekmapayamak/internal/notify"
)

// CustomerServices are the identity services of one App (customers and
// notify). Other portal modules reach them through App.Customers(): they
// run after wireCustomers, so it is non-nil there.
type CustomerServices struct {
	// OTP sends and checks one-time SMS codes.
	OTP notify.OTP
	// Notifier records in-panel notifications and their deliveries.
	Notifier notify.Notifier
}

var customersByApp sync.Map // *App → *CustomerServices

// Customers returns the identity services wired for a (nil before
// wireCustomers ran).
func (a *App) Customers() *CustomerServices {
	v, ok := customersByApp.Load(a)
	if !ok {
		return nil
	}
	return v.(*CustomerServices)
}

// NotifierOrNop is a.Customers().Notifier, or notify.Nop when identity is
// not wired (unit tests of other modules).
func (a *App) NotifierOrNop() notify.Notifier {
	if cs := a.Customers(); cs != nil && cs.Notifier != nil {
		return cs.Notifier
	}
	return notify.Nop{}
}

// wireCustomers wires customers and notify (customer users, sessions,
// invitations, one-time codes, notifications). Owner: portal session.
func (a *App) wireCustomers(_ context.Context) error {
	svc := &CustomerServices{Notifier: notify.Nop{}}
	customersByApp.Store(a, svc)
	a.OnClose(func() { customersByApp.Delete(a) })
	return nil
}
