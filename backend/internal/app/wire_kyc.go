package app

import "context"

// wireKYC wires kyc (inquiries, levels, reviews; kyc/fake) and payments (online top-up; payments/fake), plus their admin routes. Accessor: App.KYC().
// Owner: portal session.
func (a *App) wireKYC(_ context.Context) error {
	return nil
}
