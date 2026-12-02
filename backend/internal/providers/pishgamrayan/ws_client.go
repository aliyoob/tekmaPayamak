package pishgamrayan

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"tekmapayamak/internal/providers"
)

// Web service endpoints (guide API 2.3) with their per-method success
// codes.
var (
	epGetIP                             = wsEP("GetIp", http.MethodGet, false, shapeText)
	epGetCredit                         = wsEP("GetCredit", http.MethodGet, false, shapeObject)
	epPrivateNumberList                 = wsEP("PrivateNumberList", http.MethodGet, false, shapeObject)
	epAccountOverview                   = wsEP("GetIpCreditPrivateNumberPhonebook", http.MethodGet, false, shapeObject)
	epSend                              = wsEP("Send", http.MethodPost, true, shapeObject, CodeSingleSent, CodeP2PSent)
	epSendOtp                           = wsEP("SendOtp", http.MethodPost, true, shapeObject, CodeOTPSent)
	epSendP2POtp                        = wsEP("SendP2POtpSms", http.MethodPost, true, shapeObject, CodeOTPSent)
	epGetDelivery                       = wsEP("GetDelivery", http.MethodPost, false, shapeObject)
	epGetMultipleDelivery               = wsEP("GetMultipleSmsDeliveries", http.MethodPost, false, shapeObject)
	epGetMessage                        = wsEP("GetMessage", http.MethodPost, false, shapeObject)
	epSendVoiceWithText                 = wsEP("SendVoiceWithText", http.MethodPost, true, shapeObject, CodeSingleSent)
	epSendVoiceOtp                      = wsEP("SendVoiceOtp", http.MethodPost, true, shapeObject, CodeVoiceOTPSent)
	epSendVoice                         = wsEP("SendVoice", http.MethodPost, true, shapeObject, CodeSingleSent)
	epUploadVoice                       = wsEP("UploadVoiceMessage", http.MethodPost, true, shapeObject, CodeVoiceUploaded)
	epGetVoiceStatus                    = wsEP("GetVoiceStatus", http.MethodPost, false, shapeObject)
	epCreateVoiceGroup                  = wsEP("CreateVoiceMessageGroup", http.MethodPost, true, shapeObject)
	epGetVoiceGroups                    = wsEP("GetVoiceMessageGroups", http.MethodGet, false, shapeArray)
	epPhonebookList                     = wsEP("PhonebookList", http.MethodGet, false, shapeObject)
	epAddContact                        = wsEP("AddContact", http.MethodPost, true, shapeObject)
	wsEndpoints                         = []endpoint{epGetIP, epGetCredit, epPrivateNumberList, epAccountOverview, epSend, epSendOtp, epSendP2POtp, epGetDelivery, epGetMultipleDelivery, epGetMessage, epSendVoiceWithText, epSendVoiceOtp, epSendVoice, epUploadVoice, epGetVoiceStatus, epCreateVoiceGroup, epGetVoiceGroups, epPhonebookList, epAddContact}
	_                     WebServiceAPI = (*Client)(nil)
)

// WebServiceAPI is a typed client for every method of the PishgamRayan web
// service guide (API 2.3). Every error is a classified *providers.Error
// (Class + Scope + FinalStatus per docs/execution-plan.md §5.1) whose Err is
// a *StatusError when the provider answered; StatusOf reads the raw code.
// When the provider answered with an error code, the decoded response is
// returned next to the error.
//
// SendVoiceOtp and UploadVoiceMessage check the nested error fields too: a
// success statusCode with a non-zero sendVoiceOtpErrors,
// sendVoiceOtpAuthorizationErrors or uploadVoiceErrors is an error.
type WebServiceAPI interface {
	// Group 1: account and tools.
	GetIP(ctx context.Context) (string, error)
	GetCredit(ctx context.Context) (*CreditResponse, error)
	PrivateNumberList(ctx context.Context) (*PrivateNumbersResponse, error)
	GetIPCreditPrivateNumberPhonebook(ctx context.Context) (*AccountOverview, error)
	// Group 2: SMS.
	Send(ctx context.Context, r SendRequest) (*MessageResponse, error)
	SendOtp(ctx context.Context, r SendOtpRequest) (*MessageResponse, error)
	SendP2POtpSms(ctx context.Context, r SendP2POtpRequest) (*MessageResponse, error)
	GetDelivery(ctx context.Context, r GetDeliveryRequest) (*GetDeliveryResponse, error)
	GetMultipleSmsDeliveries(ctx context.Context, r GetMultipleDeliveriesRequest) (*GetMultipleDeliveriesResponse, error)
	GetMessage(ctx context.Context, r GetMessageRequest) (*GetMessageResponse, error)
	// Group 3: voice.
	SendVoiceWithText(ctx context.Context, r SendVoiceWithTextRequest) (*VoiceSendResponse, error)
	SendVoiceOtp(ctx context.Context, r SendVoiceOtpRequest) (*SendVoiceOtpResponse, error)
	SendVoice(ctx context.Context, r SendVoiceRequest) (*VoiceSendResponse, error)
	// Group 4: voice files and groups.
	UploadVoiceMessage(ctx context.Context, r UploadVoiceRequest) (*UploadVoiceResponse, error)
	GetVoiceStatus(ctx context.Context, r VoiceStatusRequest) (*VoiceStatusResponse, error)
	CreateVoiceMessageGroup(ctx context.Context, r CreateVoiceGroupRequest) (*CreateVoiceGroupResponse, error)
	GetVoiceMessageGroups(ctx context.Context) ([]VoiceGroup, error)
	// Group 5: phonebook (provided for completeness; tekma keeps contacts
	// in its own database).
	PhonebookList(ctx context.Context) (*PhonebooksResponse, error)
	AddContact(ctx context.Context, r AddContactRequest) (*AddContactResponse, error)
}

// ClientOptions configure a Client or SmartClient.
type ClientOptions struct {
	// BaseURL is the API root, e.g. config.DefaultPishgamRayanBaseURL.
	BaseURL string
	// Token is the raw token sent in the Authorization header. Empty makes
	// every call fail with CodeNoToken without touching the network.
	Token string
	// HTTPClient is used unchanged (providers.FactoryDeps.HTTPClient).
	HTTPClient *http.Client
	// Timeout is the per-request deadline (account timeoutSeconds); 0 means
	// only the HTTP client's own Timeout applies.
	Timeout time.Duration
	Log     *slog.Logger
}

// Client is the web service client.
type Client struct{ t *transport }

// NewClient returns a web service client.
func NewClient(o ClientOptions) *Client {
	return &Client{t: newTransport(o.BaseURL, o.Token, o.HTTPClient, o.Timeout, o.Log)}
}

// callObj performs one object-shaped call, returning the decoded response
// also when the provider answered with an error code.
func callObj[T any](ctx context.Context, t *transport, ep endpoint, q url.Values, in any) (*T, error) {
	out := new(T)
	if err := t.call(ctx, ep, q, in, out); err != nil {
		if _, ok := StatusOf(err); ok {
			return out, err
		}
		return nil, err
	}
	return out, nil
}

// callList performs one array-shaped call.
func callList[T any](ctx context.Context, t *transport, ep endpoint, q url.Values, in any) ([]T, error) {
	var out []T
	if err := t.call(ctx, ep, q, in, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetIP returns the public IP the provider sees our requests from
// (GET /Messages/GetIp).
func (c *Client) GetIP(ctx context.Context) (string, error) {
	var ip string
	if err := c.t.call(ctx, epGetIP, nil, nil, &ip); err != nil {
		return "", err
	}
	return ip, nil
}

// GetCredit returns the remaining credit in rial.
func (c *Client) GetCredit(ctx context.Context) (*CreditResponse, error) {
	return callObj[CreditResponse](ctx, c.t, epGetCredit, nil, nil)
}

// PrivateNumberList lists the account's SMS and voice lines.
func (c *Client) PrivateNumberList(ctx context.Context) (*PrivateNumbersResponse, error) {
	return callObj[PrivateNumbersResponse](ctx, c.t, epPrivateNumberList, nil, nil)
}

// GetIPCreditPrivateNumberPhonebook returns IP, credit, lines and
// phonebooks in one call.
func (c *Client) GetIPCreditPrivateNumberPhonebook(ctx context.Context) (*AccountOverview, error) {
	return callObj[AccountOverview](ctx, c.t, epAccountOverview, nil, nil)
}

// Send sends one body to many recipients or one body per recipient.
func (c *Client) Send(ctx context.Context, r SendRequest) (*MessageResponse, error) {
	return callObj[MessageResponse](ctx, c.t, epSend, nil, r)
}

// SendOtp sends an approved template with shared parameters.
func (c *Client) SendOtp(ctx context.Context, r SendOtpRequest) (*MessageResponse, error) {
	if r.Parameters == nil {
		r.Parameters = []string{}
	}
	return callObj[MessageResponse](ctx, c.t, epSendOtp, nil, r)
}

// SendP2POtpSms sends an approved template with per-recipient parameters.
func (c *Client) SendP2POtpSms(ctx context.Context, r SendP2POtpRequest) (*MessageResponse, error) {
	for i := range r.Recipients {
		if r.Recipients[i].Parameters == nil {
			r.Recipients[i].Parameters = []string{}
		}
	}
	return callObj[MessageResponse](ctx, c.t, epSendP2POtp, nil, r)
}

// GetDelivery returns the delivery status of up to 100 numbers of one send.
func (c *Client) GetDelivery(ctx context.Context, r GetDeliveryRequest) (*GetDeliveryResponse, error) {
	return callObj[GetDeliveryResponse](ctx, c.t, epGetDelivery, nil, r)
}

// GetMultipleSmsDeliveries returns the delivery status of (messageId,
// number) pairs across sends.
func (c *Client) GetMultipleSmsDeliveries(ctx context.Context, r GetMultipleDeliveriesRequest) (*GetMultipleDeliveriesResponse, error) {
	return callObj[GetMultipleDeliveriesResponse](ctx, c.t, epGetMultipleDelivery, nil, r)
}

// GetMessage returns up to 100 messages received on a line in a window.
func (c *Client) GetMessage(ctx context.Context, r GetMessageRequest) (*GetMessageResponse, error) {
	return callObj[GetMessageResponse](ctx, c.t, epGetMessage, nil, r)
}

// SendVoiceWithText sends a text-to-speech call.
func (c *Client) SendVoiceWithText(ctx context.Context, r SendVoiceWithTextRequest) (*VoiceSendResponse, error) {
	return callObj[VoiceSendResponse](ctx, c.t, epSendVoiceWithText, nil, r)
}

// SendVoiceOtp calls one number and reads a code. A statusCode 41 with a
// non-zero nested error is returned as an error (see VoiceOTPErrorOf).
func (c *Client) SendVoiceOtp(ctx context.Context, r SendVoiceOtpRequest) (*SendVoiceOtpResponse, error) {
	resp, err := callObj[SendVoiceOtpResponse](ctx, c.t, epSendVoiceOtp, nil, r)
	if err != nil {
		return resp, err
	}
	if pe := voiceOTPNestedError(resp); pe != nil {
		return resp, pe
	}
	return resp, nil
}

// SendVoice plays an approved uploaded file to many recipients.
func (c *Client) SendVoice(ctx context.Context, r SendVoiceRequest) (*VoiceSendResponse, error) {
	return callObj[VoiceSendResponse](ctx, c.t, epSendVoice, nil, r)
}

// UploadVoiceMessage uploads an audio file. A statusCode 50 with a non-zero
// uploadVoiceErrors is returned as an error.
func (c *Client) UploadVoiceMessage(ctx context.Context, r UploadVoiceRequest) (*UploadVoiceResponse, error) {
	resp, err := callObj[UploadVoiceResponse](ctx, c.t, epUploadVoice, nil, r)
	if err != nil {
		return resp, err
	}
	if pe := uploadNestedError(resp.UploadVoiceErrors); pe != nil {
		return resp, pe
	}
	return resp, nil
}

// GetVoiceStatus returns the moderation state of an uploaded file.
func (c *Client) GetVoiceStatus(ctx context.Context, r VoiceStatusRequest) (*VoiceStatusResponse, error) {
	return callObj[VoiceStatusResponse](ctx, c.t, epGetVoiceStatus, nil, r)
}

// CreateVoiceMessageGroup creates a voice group.
func (c *Client) CreateVoiceMessageGroup(ctx context.Context, r CreateVoiceGroupRequest) (*CreateVoiceGroupResponse, error) {
	return callObj[CreateVoiceGroupResponse](ctx, c.t, epCreateVoiceGroup, nil, r)
}

// GetVoiceMessageGroups lists the organization's voice groups.
func (c *Client) GetVoiceMessageGroups(ctx context.Context) ([]VoiceGroup, error) {
	return callList[VoiceGroup](ctx, c.t, epGetVoiceGroups, nil, nil)
}

// PhonebookList lists the organization's phonebooks.
func (c *Client) PhonebookList(ctx context.Context) (*PhonebooksResponse, error) {
	return callObj[PhonebooksResponse](ctx, c.t, epPhonebookList, nil, nil)
}

// AddContact adds a contact to a phonebook.
func (c *Client) AddContact(ctx context.Context, r AddContactRequest) (*AddContactResponse, error) {
	return callObj[AddContactResponse](ctx, c.t, epAddContact, nil, r)
}

// ---- nested error fields

// voiceOTPInfo classifies sendVoiceOtpErrors values.
var voiceOTPInfo = map[VoiceOTPError]codeInfo{
	VoiceOTPBadCodeLength:  permanentRequest("طول کد غیرمجاز", ""),
	VoiceOTPDisabled:       blocked("ثبت OTP غیرفعال میباشد", providers.ScopeCapability),
	VoiceOTPWrongNumber:    {fa: "شماره اشتباه میباشد", class: providers.ClassPermanent, scope: providers.ScopeRecipient, status: providers.StatusRejectedInvalid},
	VoiceOTPTimeNotAllowed: outsideWindow("زمان ارسال غیرمجاز میباشد"),
	VoiceOTPNoBalance:      blocked("عدم موجودی کافی", providers.ScopeAccount),
	VoiceOTPNoConnection:   transient("امکان اتصال به سرور وجود ندارد"),
	VoiceOTPServerError:    transient("خطایی رخ داده است"),
}

// voiceOTPAuthInfo classifies sendVoiceOtpAuthorizationErrors values.
var voiceOTPAuthInfo = map[VoiceOTPAuthError]codeInfo{
	VoiceOTPAuthBadCredentials: blocked("نام کاربری یا رمز عبور اشتباه است", providers.ScopeAccount),
	VoiceOTPAuthNotAuth:        blocked("عدم احراز هویت", providers.ScopeAccount),
	VoiceOTPAuthUnknown:        transient("خطای ناشناخته"),
	VoiceOTPAuthNoPermission:   blocked("عدم مجوز وب سرویس", providers.ScopeCapability),
	VoiceOTPAuthMobileNotAuth:  blocked("عدم احراز موبایل", providers.ScopeAccount),
	VoiceOTPAuthExpiredUser:    blocked("کاربری منقضی شده", providers.ScopeAccount),
}

// uploadInfo classifies uploadVoiceErrors values.
var uploadInfo = map[UploadVoiceError]codeInfo{
	UploadVoiceBadFormat:   permanentRequest("فرمت فایل نامناسب", ""),
	UploadVoiceConversion:  permanentRequest("خطا در تبدیل", ""),
	UploadVoiceServerError: transient("خطای سرور، ممکن است نام کاربری یا رمز عبور اشتباه باشد"),
}

func nestedError(code, message string, info codeInfo, ok bool, unknown providers.ErrorClass) *providers.Error {
	if !ok {
		return &providers.Error{Class: unknown, Scope: providers.ScopeAccount, Code: code, Message: message}
	}
	return &providers.Error{Class: info.class, Scope: info.scope, Code: code, Message: info.fa, Status: info.status}
}

// voiceOTPNestedError checks the two nested fields of a statusCode-41
// answer ("مدیریت کدهای خطای چندلایه"): the authorization error first (it
// is about the provider's own access to the voice service), then the
// service error. Unknown non-zero values are ClassAmbiguous for the
// service error (the call may have been placed) and ClassAccountBlocked
// for the authorization error.
func voiceOTPNestedError(r *SendVoiceOtpResponse) *providers.Error {
	if a := r.SendVoiceOtpAuthorizationErrors; a != VoiceOTPAuthNoError {
		info, ok := voiceOTPAuthInfo[a]
		pe := nestedError(codePrefix+"voice_otp_auth."+strconv.Itoa(int(a)), "unknown sendVoiceOtpAuthorizationErrors "+strconv.Itoa(int(a)), info, ok, providers.ClassAccountBlocked)
		pe.Err = &StatusError{Endpoint: epSendVoiceOtp.name, Code: r.StatusCode, HasCode: true}
		return pe
	}
	if e := r.SendVoiceOtpErrors; e != VoiceOTPNoError {
		info, ok := voiceOTPInfo[e]
		pe := nestedError(codePrefix+"voice_otp."+strconv.Itoa(int(e)), "unknown sendVoiceOtpErrors "+strconv.Itoa(int(e)), info, ok, providers.ClassAmbiguous)
		pe.Err = &StatusError{Endpoint: epSendVoiceOtp.name, Code: r.StatusCode, HasCode: true}
		return pe
	}
	return nil
}

// uploadNestedError checks uploadVoiceErrors of a statusCode-50 answer.
// Unknown values are transient (an upload can be repeated safely; at worst
// it leaves an unused file).
func uploadNestedError(e UploadVoiceError) *providers.Error {
	if e == UploadVoiceNoError {
		return nil
	}
	info, ok := uploadInfo[e]
	pe := nestedError(codePrefix+"upload_voice."+strconv.Itoa(int(e)), "unknown uploadVoiceErrors "+strconv.Itoa(int(e)), info, ok, providers.ClassTransient)
	pe.Err = &StatusError{Endpoint: epUploadVoice.name, Code: CodeVoiceUploaded, HasCode: true}
	return pe
}
