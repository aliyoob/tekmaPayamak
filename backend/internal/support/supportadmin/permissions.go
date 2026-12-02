// Package supportadmin serves the support part of the Admin API
// (api/admin/support.yaml): the ticket queue and line requests, mounted
// with a.AddAdminRoutes("support", …).
package supportadmin

import "tekmapayamak/internal/iam"

// OperationPermissions maps every operation of api/admin/support.yaml (by
// the strict operation name, the operationId with its first letter
// upper-cased) to the x-permission the caller must hold. The strict
// middleware fails closed: an operation missing here is answered 403.
// spec_test.go keeps the map and the spec in sync.
var OperationPermissions = map[string]iam.Permission{
	"ListSupportTickets":        iam.PermSupportManage,
	"GetSupportTicket":          iam.PermSupportManage,
	"ReplySupportTicket":        iam.PermSupportManage,
	"SetSupportTicketStatus":    iam.PermSupportManage,
	"UploadSupportAttachment":   iam.PermSupportManage,
	"DownloadSupportAttachment": iam.PermSupportManage,
	"ListLineRequests":          iam.PermSupportManage,
	"GetLineRequest":            iam.PermSupportManage,
	"UpdateLineRequest":         iam.PermSupportManage,
}
