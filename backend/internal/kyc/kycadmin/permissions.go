// Package kycadmin serves the KYC and online payments part of the Admin API
// (api/admin/kyc.yaml), mounted with a.AddAdminRoutes("kyc", …).
package kycadmin

import "tekmapayamak/internal/iam"

// OperationPermissions maps every operation of api/admin/kyc.yaml, by the
// operation name the generated strict server passes to its middlewares, to
// the x-permission the caller must hold. The middleware fails closed: an
// operation missing from this map is answered 403. spec_test.go keeps the
// map and the spec in sync.
var OperationPermissions = map[string]iam.Permission{
	"ListKycCases":          iam.PermTenantsKYC,
	"GetKycCase":            iam.PermTenantsKYC,
	"GetKycDocumentContent": iam.PermTenantsKYC,
	"GetKycLivenessMedia":   iam.PermTenantsKYC,
	"ReviewKycDocument":     iam.PermKYCReview,
	"DecideKycCase":         iam.PermKYCReview,
	"ExportKycCase":         iam.PermKYCExport,
	"ListOnlinePayments":    iam.PermWalletRead,
	"GetOnlinePayment":      iam.PermWalletRead,
}
