package adminapi

import "tekmapayamak/internal/iam"

// publicOps need no session (core.yaml `security: []`).
var publicOps = map[string]bool{
	"Login":      true,
	"VerifyTotp": true,
	"EnrollTotp": true,
}

// sessionOps need a session but no permission (core.yaml /auth/*). They
// stay available while the session must change its password.
var sessionOps = map[string]bool{
	"Logout":         true,
	"GetMe":          true,
	"ChangePassword": true,
	"SetupOwnTotp":   true,
	"ConfirmOwnTotp": true,
	"DisableOwnTotp": true,
}

// opPermissions is the x-permission of every other core.yaml operation,
// keyed by the generated Go operation name. permissions_test.go keeps it
// equal to the spec. An operation missing here is refused (fail closed).
var opPermissions = map[string]iam.Permission{
	// admins
	"ListAdmins":         iam.PermAdminsRead,
	"CreateAdmin":        iam.PermAdminsManage,
	"GetAdmin":           iam.PermAdminsRead,
	"UpdateAdmin":        iam.PermAdminsManage,
	"ResetAdminTotp":     iam.PermAdminsManage,
	"ResetAdminPassword": iam.PermAdminsManage,
	"ListRoles":          iam.PermAdminsRead,
	// tenants & kyc
	"ListTenants":         iam.PermTenantsRead,
	"CreateTenant":        iam.PermTenantsWrite,
	"GetTenant":           iam.PermTenantsRead,
	"UpdateTenant":        iam.PermTenantsWrite,
	"SetTenantStatus":     iam.PermTenantsWrite,
	"ListKycDocuments":    iam.PermTenantsRead,
	"UploadKycDocument":   iam.PermTenantsWrite,
	"DownloadKycDocument": iam.PermTenantsKYC,
	"DeleteKycDocument":   iam.PermTenantsWrite,
	"ReviewTenantKyc":     iam.PermTenantsKYC,
	// api keys
	"ListApiKeys":  iam.PermTenantsRead,
	"CreateApiKey": iam.PermAPIKeysManage,
	"UpdateApiKey": iam.PermAPIKeysManage,
	"RevokeApiKey": iam.PermAPIKeysManage,
	// lines
	"ListLines":         iam.PermLinesRead,
	"CreateLine":        iam.PermLinesWrite,
	"GetLine":           iam.PermLinesRead,
	"UpdateLine":        iam.PermLinesWrite,
	"AssignLine":        iam.PermLinesWrite,
	"SyncProviderLines": iam.PermLinesWrite,
	// provider accounts
	"ListProviderAccounts":         iam.PermProvidersRead,
	"CreateProviderAccount":        iam.PermProvidersManage,
	"ListProviderKinds":            iam.PermProvidersRead,
	"GetProviderAccount":           iam.PermProvidersRead,
	"UpdateProviderAccount":        iam.PermProvidersManage,
	"SetProviderAccountSecret":     iam.PermProvidersManage,
	"CheckProviderAccount":         iam.PermProvidersManage,
	"TestSendProviderAccount":      iam.PermProvidersManage,
	"ListProviderBalanceSnapshots": iam.PermProvidersRead,
	"ListProviderCostVersions":     iam.PermPriceListsRead,
	"CreateProviderCostVersion":    iam.PermPriceListsWrite,
	// wallet
	"GetWallet":            iam.PermWalletRead,
	"ListLedgerEntries":    iam.PermWalletRead,
	"ListHolds":            iam.PermWalletRead,
	"ListTopups":           iam.PermWalletRead,
	"CreateTopup":          iam.PermTopupCreate,
	"UploadTopupReceipt":   iam.PermTopupCreate,
	"GetTopup":             iam.PermWalletRead,
	"DownloadTopupReceipt": iam.PermWalletRead,
	"DecideTopup":          iam.PermTopupApprove,
	"ListAdjustments":      iam.PermWalletRead,
	"CreateAdjustment":     iam.PermAdjustCreate,
	"GetAdjustment":        iam.PermWalletRead,
	"DecideAdjustment":     iam.PermAdjustApprove,
	// price lists
	"ListPriceLists":         iam.PermPriceListsRead,
	"CreatePriceList":        iam.PermPriceListsWrite,
	"GetPriceList":           iam.PermPriceListsRead,
	"UpdatePriceList":        iam.PermPriceListsWrite,
	"ListPriceListVersions":  iam.PermPriceListsRead,
	"CreatePriceListVersion": iam.PermPriceListsWrite,
	"ListTaxRates":           iam.PermPriceListsRead,
	"CreateTaxRate":          iam.PermPriceListsWrite,
	// templates
	"ListTemplates":             iam.PermTemplatesRead,
	"CreateTemplate":            iam.PermTenantsWrite,
	"GetTemplate":               iam.PermTemplatesRead,
	"DecideTemplate":            iam.PermTemplatesReview,
	"SetTemplateProviderRef":    iam.PermTemplatesReview,
	"DeleteTemplateProviderRef": iam.PermTemplatesReview,
	// audit & settings
	"ListAuditLogs":  iam.PermAuditRead,
	"GetSettings":    iam.PermSettingsRead,
	"UpdateSettings": iam.PermSettingsManage,
}

// uploadOps accept multipart bodies up to maxUploadBody.
var uploadOps = map[string]bool{
	"UploadKycDocument":  true,
	"UploadTopupReceipt": true,
}
