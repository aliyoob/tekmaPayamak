package app

import "context"

// wireCustomers wires customers and notify (customer users, sessions, invitations, one-time codes, notifications). Accessor: App.Customers().
// Owner: portal session.
func (a *App) wireCustomers(_ context.Context) error {
	return nil
}
