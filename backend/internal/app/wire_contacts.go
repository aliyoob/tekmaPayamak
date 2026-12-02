package app

import "context"

// wireContacts wires contacts (phone book, import), support (tickets) and line requests, plus their admin routes. Accessor: App.Contacts().
// Owner: portal session.
func (a *App) wireContacts(_ context.Context) error {
	return nil
}
