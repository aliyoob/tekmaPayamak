// Package settings owns system-wide, admin-editable settings: the
// advertising sending window, default tenant limits, content rules toggles
// and alert recipients (GET/PUT /admin/v1/settings in api/admin/core.yaml).
//
// Owner: core session. Other modules read settings only through the
// Reader contract in contract.go and never query the app_settings table
// directly.
package settings
