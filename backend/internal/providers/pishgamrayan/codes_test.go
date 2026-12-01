package pishgamrayan

import (
	"slices"
	"testing"

	"tekmapayamak/internal/providers"
)

// planClass is docs/execution-plan.md §5.1 as data: what every documented
// error code must classify as.
type planClass struct {
	class  providers.ErrorClass
	scope  providers.ErrorScope
	status providers.Status // providers.Error.FinalStatus()
}

func expectedClassification() map[StatusCode]planClass {
	m := map[StatusCode]planClass{}
	set := func(cls providers.ErrorClass, scope providers.ErrorScope, final providers.Status, codes ...StatusCode) {
		for _, c := range codes {
			m[c] = planClass{cls, scope, final}
		}
	}
	// Permanent request errors (plan list + 23 + SmartSMS/voice codes the
	// plan predates).
	set(providers.ClassPermanent, providers.ScopeRequest, providers.StatusFailed,
		4, 7, 23, 24, 26, 30, 37, 42, 43, 44, 47, 48, 49, 51, 52, 53, 55, 61, 65, 58, 59, 60, 63, 64, 67, 69)
	set(providers.ClassPermanent, providers.ScopeRequest, providers.StatusRejectedContent, 5, 6, 57)
	set(providers.ClassPermanent, providers.ScopeRequest, providers.StatusRejectedBlacklist, 22)
	set(providers.ClassPermanent, providers.ScopeTemplate, providers.StatusFailed, 29, 31)
	set(providers.ClassOutsideWindow, providers.ScopeAccount, providers.StatusFailed, 12, 56)
	set(providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, 8, 9, 10, 11, 13, 14, 15, 16, 33, 34, 35, 39, 66)
	set(providers.ClassAccountBlocked, providers.ScopeSenderLine, providers.StatusFailedProvider, 17, 18, 19)
	set(providers.ClassAccountBlocked, providers.ScopeCapability, providers.StatusFailedProvider, 40, 62)
	set(providers.ClassTransient, providers.ScopeAccount, providers.StatusFailed, 20, 21, 25, 27, 36, 38, 45, 46, 54)
	return m
}

var successCodes = []StatusCode{0, 1, 2, 32, 41, 50}

func TestCodeTableCoversTheGuide(t *testing.T) {
	want := expectedClassification()
	for c := StatusCode(0); c <= 70; c++ {
		documented := c != 3 && c != 28 && c != 68 && c != 70
		if c.Known() != documented {
			t.Errorf("code %d: Known() = %v, want %v", c, c.Known(), documented)
		}
		if !documented {
			continue
		}
		if c.Description() == "" {
			t.Errorf("code %d has no description", c)
		}
		_, isErr := want[c]
		if isErr == slices.Contains(successCodes, c) {
			t.Errorf("code %d: test table must list it exactly once (error=%v)", c, isErr)
		}
	}
}

func TestClassifyMatchesPlan(t *testing.T) {
	for code, w := range expectedClassification() {
		for _, ep := range []endpoint{epSend, epGetCredit, epCreateSimple} {
			pe := classify(ep, code)
			if pe == nil {
				t.Fatalf("%s code %d: nil error", ep.name, code)
			}
			if pe.Class != w.class || pe.EffectiveScope() != w.scope || pe.FinalStatus() != w.status {
				t.Errorf("%s code %d = %s/%s/%s, want %s/%s/%s", ep.name, code,
					pe.Class, pe.EffectiveScope(), pe.FinalStatus(), w.class, w.scope, w.status)
			}
			if pe.Code != "pishgamrayan."+code.String() || pe.Message == "" {
				t.Errorf("code %d: Code %q Message %q", code, pe.Code, pe.Message)
			}
			if pe.Status != "" && !pe.Status.IsRejection() {
				t.Errorf("code %d: Status %s is not a rejection", code, pe.Status)
			}
		}
	}
}

func TestRouteIndependence(t *testing.T) {
	for code, w := range expectedClassification() {
		pe := classify(epSend, code)
		want := w.class == providers.ClassPermanent && w.scope == providers.ScopeRequest
		if pe.RouteIndependent() != want {
			t.Errorf("code %d: RouteIndependent = %v, want %v", code, pe.RouteIndependent(), want)
		}
	}
}

func TestPerMethodSuccess(t *testing.T) {
	cases := []struct {
		ep      endpoint
		success []StatusCode
	}{
		{epSend, []StatusCode{1, 2}},
		{epSendOtp, []StatusCode{32}},
		{epSendP2POtp, []StatusCode{32}},
		{epSendVoiceWithText, []StatusCode{1}},
		{epSendVoice, []StatusCode{1}},
		{epSendVoiceOtp, []StatusCode{41}},
		{epUploadVoice, []StatusCode{50}},
		{epGetCredit, []StatusCode{0}},
		{epGetDelivery, []StatusCode{0}},
		{epGetMultipleDelivery, []StatusCode{0}},
		{epGetMessage, []StatusCode{0}},
		{epGetVoiceStatus, []StatusCode{0}},
		{epCreateVoiceGroup, []StatusCode{0}},
		{epGetVoiceGroups, []StatusCode{0}},
		{epCreateSimple, []StatusCode{0}},
		{epSendSimple, []StatusCode{0}},
		{epListCampaigns, []StatusCode{0}},
		{epOutboxStats, []StatusCode{0}},
	}
	for _, tc := range cases {
		for _, c := range successCodes {
			pe := classify(tc.ep, c)
			if ok := slices.Contains(tc.success, c); ok != (pe == nil) {
				t.Errorf("%s code %d: success=%v, error=%v", tc.ep.name, c, ok, pe)
			}
			// Another method's success code is unexpected: ambiguous on
			// a mutating method, transient on a read.
			if pe != nil {
				want := providers.ClassTransient
				if tc.ep.mutating {
					want = providers.ClassAmbiguous
				}
				if pe.Class != want {
					t.Errorf("%s unexpected code %d class %s, want %s", tc.ep.name, c, pe.Class, want)
				}
			}
		}
	}
}

func TestUnknownCode(t *testing.T) {
	for _, c := range []StatusCode{3, 28, 68, 99, -1} {
		if pe := classify(epSendOtp, c); pe.Class != providers.ClassAmbiguous || pe.EffectiveScope() != providers.ScopeAccount {
			t.Errorf("SendOtp unknown %d: %s/%s", c, pe.Class, pe.EffectiveScope())
		}
		if pe := classify(epGetDelivery, c); pe.Class != providers.ClassTransient {
			t.Errorf("GetDelivery unknown %d: %s", c, pe.Class)
		}
	}
}

func TestEveryEndpointMutatingFlag(t *testing.T) {
	reads := map[string]bool{}
	for _, ep := range append(slices.Clone(wsEndpoints), epListCampaigns, epCampaignCreateStatus, epListClubs, epRefreshRequest,
		epGetRequest, epListRequests, epPeriodicStats, epDailyStats, epFinancialStats, epOutboxStats, epDeviceBrands,
		epDeviceTypes, epProvinces, epCities, epAirports, epCheckPolygonCells, epSmartPrivateNumbers) {
		if !ep.mutating {
			reads[ep.name] = true
		}
	}
	for _, name := range []string{"Send", "SendOtp", "SendP2POtpSms", "SendVoiceWithText", "SendVoice", "SendVoiceOtp", "UploadVoiceMessage", "CreateVoiceMessageGroup", "AddContact"} {
		if reads[name] {
			t.Errorf("%s must be mutating", name)
		}
	}
	for _, name := range []string{"GetIp", "GetCredit", "GetDelivery", "GetMultipleSmsDeliveries", "GetMessage", "GetVoiceStatus", "GetSmartSmsRequestById", "CheckPolygonCells"} {
		if !reads[name] {
			t.Errorf("%s must be a read", name)
		}
	}
	for _, ep := range []endpoint{epCreateCampaign, epDeleteCampaign, epCreateClub, epDeleteClub, epAddClubNumbers, epCreateSimple,
		epCreateWelcome, epCreateWelcomeCells, epCreateClubRequest, epCreateWelcomeCity, epCreateWelcomeProvince,
		epCreateWelcomeAirport, epCreatePeriodic, epCreateWelcomePeriodic, epCreateClubPeriodic, epDeleteRequest, epActivation,
		epSendSimple, epSendPercentage, epSendCount, epUpdatePercentage, epUpdateCount} {
		if !ep.mutating {
			t.Errorf("%s must be mutating", ep.name)
		}
	}
}

func TestDeliveryStatusMapping(t *testing.T) {
	cases := []struct {
		in       DeliveryStatus
		status   providers.Status
		notFound bool
		final    bool
	}{
		{DeliveryUnknown, providers.StatusSubmitted, false, false},
		{DeliveryInQueue, providers.StatusQueuedAtProvider, false, false},
		{DeliverySentToOp, providers.StatusSentToOperator, false, false},
		{DeliveryDelivered, providers.StatusDelivered, false, true},
		{DeliveryUndelivered, providers.StatusUndelivered, false, true},
		{DeliveryBlacklisted, providers.StatusRejectedBlacklist, false, true},
		{DeliveryFiltered, providers.StatusRejectedContent, false, true},
		{DeliveryNoCredit, providers.StatusFailedProvider, false, true},
		{DeliveryInvalidSender, providers.StatusRejectedSender, false, true},
		{DeliveryNotFound, "", true, false},
	}
	for _, tc := range cases {
		st, nf, ok := deliveryStatus(tc.in)
		if !ok || st != tc.status || nf != tc.notFound || st.IsFinal() != tc.final {
			t.Errorf("deliveryStatus(%d) = %q,%v,%v", tc.in, st, nf, ok)
		}
		// Every mapped status is one a provider report may carry.
		if st != "" && !providers.StatusSubmitted.Supersedes(st) && st != providers.StatusSubmitted {
			t.Errorf("deliveryStatus(%d) = %s, not a provider report status", tc.in, st)
		}
	}
	for _, d := range []DeliveryStatus{4, 5, 16, 99, -1} {
		if _, _, ok := deliveryStatus(d); ok {
			t.Errorf("undocumented deliveryStatus %d mapped", d)
		}
	}
}

func TestVoiceOTPNestedErrors(t *testing.T) {
	cases := []struct {
		otp    VoiceOTPError
		auth   VoiceOTPAuthError
		class  providers.ErrorClass
		scope  providers.ErrorScope
		status providers.Status
		code   string
	}{
		{0, 0, "", "", "", ""},
		{VoiceOTPBadCodeLength, 0, providers.ClassPermanent, providers.ScopeRequest, providers.StatusFailed, "pishgamrayan.voice_otp.-5"},
		{VoiceOTPDisabled, 0, providers.ClassAccountBlocked, providers.ScopeCapability, providers.StatusFailedProvider, "pishgamrayan.voice_otp.-25"},
		{VoiceOTPWrongNumber, 0, providers.ClassPermanent, providers.ScopeRecipient, providers.StatusRejectedInvalid, "pishgamrayan.voice_otp.-2"},
		{VoiceOTPTimeNotAllowed, 0, providers.ClassOutsideWindow, providers.ScopeAccount, providers.StatusFailed, "pishgamrayan.voice_otp.-6"},
		{VoiceOTPNoBalance, 0, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp.-3"},
		{VoiceOTPNoConnection, 0, providers.ClassTransient, providers.ScopeAccount, providers.StatusFailed, "pishgamrayan.voice_otp.-20"},
		{VoiceOTPServerError, 0, providers.ClassTransient, providers.ScopeAccount, providers.StatusFailed, "pishgamrayan.voice_otp.-500"},
		{-77, 0, providers.ClassAmbiguous, providers.ScopeAccount, providers.StatusFailed, "pishgamrayan.voice_otp.-77"},
		{0, VoiceOTPAuthBadCredentials, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-1"},
		{0, VoiceOTPAuthNotAuth, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-10"},
		{0, VoiceOTPAuthUnknown, providers.ClassTransient, providers.ScopeAccount, providers.StatusFailed, "pishgamrayan.voice_otp_auth.-20"},
		{0, VoiceOTPAuthNoPermission, providers.ClassAccountBlocked, providers.ScopeCapability, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-100"},
		{0, VoiceOTPAuthMobileNotAuth, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-101"},
		{0, VoiceOTPAuthExpiredUser, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-102"},
		{0, -9, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-9"},
		// The authorization error wins over the service error.
		{VoiceOTPWrongNumber, VoiceOTPAuthExpiredUser, providers.ClassAccountBlocked, providers.ScopeAccount, providers.StatusFailedProvider, "pishgamrayan.voice_otp_auth.-102"},
	}
	for _, tc := range cases {
		pe := voiceOTPNestedError(&SendVoiceOtpResponse{StatusCode: 41, SendVoiceOtpErrors: tc.otp, SendVoiceOtpAuthorizationErrors: tc.auth})
		if tc.class == "" {
			if pe != nil {
				t.Errorf("(%d,%d): unexpected %v", tc.otp, tc.auth, pe)
			}
			continue
		}
		if pe == nil || pe.Class != tc.class || pe.EffectiveScope() != tc.scope || pe.FinalStatus() != tc.status || pe.Code != tc.code {
			t.Errorf("(%d,%d) = %+v, want %s/%s/%s %s", tc.otp, tc.auth, pe, tc.class, tc.scope, tc.status, tc.code)
			continue
		}
		if c, ok := StatusOf(pe); !ok || c != CodeVoiceOTPSent {
			t.Errorf("(%d,%d): StatusOf = %d,%v", tc.otp, tc.auth, c, ok)
		}
	}
}

func TestUploadNestedErrors(t *testing.T) {
	cases := map[UploadVoiceError]providers.ErrorClass{
		UploadVoiceNoError: "", UploadVoiceBadFormat: providers.ClassPermanent, UploadVoiceConversion: providers.ClassPermanent,
		UploadVoiceServerError: providers.ClassTransient, -3: providers.ClassTransient,
	}
	for in, want := range cases {
		pe := uploadNestedError(in)
		if (pe == nil) != (want == "") || (pe != nil && pe.Class != want) {
			t.Errorf("uploadNestedError(%d) = %v, want %s", in, pe, want)
		}
	}
}
