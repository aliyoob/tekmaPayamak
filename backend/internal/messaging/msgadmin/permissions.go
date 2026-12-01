// Package msgadmin serves the messaging part of the Admin API
// (api/admin/messaging.yaml), mounted with a.AddAdminRoutes("messaging", …).
package msgadmin

import "tekmapayamak/internal/iam"

// OperationPermissions maps every operation of api/admin/messaging.yaml, by
// the operation name the generated strict server passes to its middlewares
// (the operationId with its first letter upper-cased, e.g. "ListMessages"),
// to the x-permission the caller must hold. The strict middleware that
// enforces it fails closed: an operation missing from this map is answered
// 403. spec_test.go keeps the map and the spec in sync.
var OperationPermissions = map[string]iam.Permission{
	// messages
	"ListMessages":            iam.PermMessagesRead,
	"GetMessage":              iam.PermMessagesRead,
	"ResolveAmbiguousMessage": iam.PermMessagesManage,
	"ListAmbiguousMessages":   iam.PermMessagesRead,
	"ListMessageRequests":     iam.PermMessagesRead,
	"GetMessageRequest":       iam.PermMessagesRead,
	"CancelMessageRequest":    iam.PermMessagesManage,

	// inbound
	"ListInboundMessages": iam.PermMessagesRead,

	// compliance
	"ListBlacklist":        iam.PermMessagesRead,
	"AddBlacklistEntry":    iam.PermModerationReview,
	"RemoveBlacklistEntry": iam.PermModerationReview,
	"ListOptouts":          iam.PermMessagesRead,
	"AddOptout":            iam.PermModerationReview,
	"RemoveOptout":         iam.PermModerationReview,
	"ListContentRules":     iam.PermMessagesRead,
	"CreateContentRule":    iam.PermModerationReview,
	"UpdateContentRule":    iam.PermModerationReview,
	"DeleteContentRule":    iam.PermModerationReview,

	// routing
	"ListRoutingRules":  iam.PermProvidersRead,
	"CreateRoutingRule": iam.PermProvidersManage,
	"UpdateRoutingRule": iam.PermProvidersManage,
	"DeleteRoutingRule": iam.PermProvidersManage,
	"ListCircuits":      iam.PermProvidersRead,
	"ResetCircuit":      iam.PermProvidersManage,

	// webhooks
	"ListWebhookEndpoints":  iam.PermTenantsRead,
	"CreateWebhookEndpoint": iam.PermTenantsWrite,
	"GetWebhookEndpoint":    iam.PermTenantsRead,
	"UpdateWebhookEndpoint": iam.PermTenantsWrite,
	"DeleteWebhookEndpoint": iam.PermTenantsWrite,
	"RotateWebhookSecret":   iam.PermTenantsWrite,
	"ListWebhookDeliveries": iam.PermMessagesRead,
	"ReplayWebhookDelivery": iam.PermMessagesManage,
}
