package pishgamrayan

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Wire types of the web service guide (API 2.3), named after the guide's
// DTOs. Field tags are the guide's JSON names exactly. Phone numbers are
// sent as the caller gives them: SMS recipients in canonical
// "989XXXXXXXXX" form (as in the guide's samples), voice landlines in the
// national "0…" form.

// DeliveryStatus is GetDelivery's deliveryStatus ("کدهای وضعیت تحویل").
type DeliveryStatus int

const (
	DeliveryUnknown       DeliveryStatus = 0  // نامشخص
	DeliveryDelivered     DeliveryStatus = 1  // رسیده به گوشی
	DeliveryUndelivered   DeliveryStatus = 2  // نرسیده به گوشی
	DeliverySentToOp      DeliveryStatus = 3  // ارسال شده به اپراتور
	DeliveryBlacklisted   DeliveryStatus = 14 // لیست سیاه
	DeliveryFiltered      DeliveryStatus = 15 // متن پیامک فیلتر شده است
	DeliveryNoCredit      DeliveryStatus = 18 // کمبود اعتبار
	DeliveryInvalidSender DeliveryStatus = 26 // فرستنده معتبر نیست
	DeliveryNotFound      DeliveryStatus = 34 // شناسه پیامک یافت نشد
	DeliveryInQueue       DeliveryStatus = 35 // در صف ارسال
)

// LineKind is PrivateNumber.type.
type LineKind int

const (
	LineKindSMS   LineKind = 1 // پیامک
	LineKindVoice LineKind = 4 // صوتی
)

// TTSGender is SendVoiceWithText's gender (1 male, 2 female). It differs
// from the SmartSMS and AddContact gender enums.
type TTSGender int

const (
	TTSMale   TTSGender = 1
	TTSFemale TTSGender = 2
)

// ContactGender is AddContact's gender (0 all, 1 male, 2 female).
type ContactGender int

const (
	ContactAll    ContactGender = 0
	ContactMale   ContactGender = 1
	ContactFemale ContactGender = 2
)

// VoiceStatus is GetVoiceStatus's voiceStatus.
type VoiceStatus int

const (
	VoiceStatusPending      VoiceStatus = 0 // در انتظار تأیید
	VoiceStatusApproved     VoiceStatus = 1 // تأیید شده
	VoiceStatusRejected     VoiceStatus = 2 // رد شده
	VoiceStatusPendingPhone VoiceStatus = 3 // در انتظار تأیید تلفنی
)

// VoiceOTPError is SendVoiceOtp's sendVoiceOtpErrors: the final voice
// service's error (0 = none) behind a successful statusCode 41.
type VoiceOTPError int

const (
	VoiceOTPNoError        VoiceOTPError = 0
	VoiceOTPBadCodeLength  VoiceOTPError = -5   // طول کد غیرمجاز
	VoiceOTPDisabled       VoiceOTPError = -25  // ثبت OTP غیرفعال میباشد
	VoiceOTPWrongNumber    VoiceOTPError = -2   // شماره اشتباه میباشد
	VoiceOTPTimeNotAllowed VoiceOTPError = -6   // زمان ارسال غیرمجاز میباشد
	VoiceOTPNoBalance      VoiceOTPError = -3   // عدم موجودی کافی
	VoiceOTPNoConnection   VoiceOTPError = -20  // امکان اتصال به سرور وجود ندارد
	VoiceOTPServerError    VoiceOTPError = -500 // خطایی رخ داده است
)

// VoiceOTPAuthError is SendVoiceOtp's sendVoiceOtpAuthorizationErrors: the
// provider's authentication against the final voice service (0 = none).
type VoiceOTPAuthError int

const (
	VoiceOTPAuthNoError        VoiceOTPAuthError = 0
	VoiceOTPAuthBadCredentials VoiceOTPAuthError = -1   // نام کاربری یا رمز عبور اشتباه است
	VoiceOTPAuthNotAuth        VoiceOTPAuthError = -10  // عدم احراز هویت
	VoiceOTPAuthUnknown        VoiceOTPAuthError = -20  // خطای ناشناخته
	VoiceOTPAuthNoPermission   VoiceOTPAuthError = -100 // عدم مجوز وب سرویس
	VoiceOTPAuthMobileNotAuth  VoiceOTPAuthError = -101 // عدم احراز موبایل
	VoiceOTPAuthExpiredUser    VoiceOTPAuthError = -102 // کاربری منقضی شده
)

// UploadVoiceError is UploadVoiceMessage's uploadVoiceErrors (0 = none).
type UploadVoiceError int

const (
	UploadVoiceNoError     UploadVoiceError = 0
	UploadVoiceBadFormat   UploadVoiceError = -10  // فرمت فایل نامناسب
	UploadVoiceConversion  UploadVoiceError = -20  // خطا در تبدیل
	UploadVoiceServerError UploadVoiceError = -500 // خطای سرور، ممکن است نام کاربری یا رمز عبور اشتباه باشد
)

// FlexString decodes a JSON string or number (e.g. generatedCode, which
// the guide types as string but shows next to integer ids).
type FlexString string

// UnmarshalJSON accepts a string, a number or null.
func (f *FlexString) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = FlexString(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		if strings.TrimSpace(string(b)) == "null" {
			*f = ""
			return nil
		}
		return err
	}
	*f = FlexString(n.String())
	return nil
}

// ---- Group 1: account

// CreditResponse is GetUserCreditDto (GET /Messages/GetCredit).
type CreditResponse struct {
	StatusCode StatusCode `json:"statusCode"`
	Credit     int64      `json:"credit"` // rial
}

// PrivateNumber is one line (PrivateNumberList, overview).
type PrivateNumber struct {
	Number string   `json:"number"`
	Type   LineKind `json:"type"`
}

// PrivateNumbersResponse is GetPrivateNumbersForSendDto.
type PrivateNumbersResponse struct {
	StatusCode StatusCode      `json:"statusCode"`
	Numbers    []PrivateNumber `json:"numbers"`
}

// Phonebook is GetCurrentOrganizationPhonebooksDto.
type Phonebook struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// AccountOverview is GetIpCreditPrivateNumberPhonebookDto.
type AccountOverview struct {
	StatusCode             StatusCode      `json:"statusCode"`
	IP                     string          `json:"ip"`
	Credit                 int64           `json:"credit"` // rial
	Numbers                []PrivateNumber `json:"numbers"`
	OrganizationPhonebooks []Phonebook     `json:"organizationPhonebooks"`
}

// ---- Group 2: SMS

// SendRequest is SendWebServiceSmsRequest (POST /Messages/Send). One body
// for all recipients (broadcast, success code 1) or one body per recipient
// in the same order (P2P, success code 2). At most 100 recipients and
// recipients × parts ≤ 100.
type SendRequest struct {
	SenderNumber     string     `json:"senderNumber"`
	MessageBodies    []string   `json:"messageBodies"`
	RecipientNumbers []string   `json:"recipientNumbers"`
	SendDateTime     JalaliTime `json:"sendDateTime,omitzero"` // zero = now
}

// InvalidInput is one refused recipient of a send.
type InvalidInput struct {
	RecipientNumber string `json:"recipientNumber"`
	MessageBody     string `json:"messageBody"`
}

// MessageResponse is the answer of Send, SendOtp and SendP2POtpSms.
// BlackListCount recipients were removed (blacklist, duplicates) before
// sending and billing without being named; InvalidInputs name refused
// recipients (wrong number, filtered text, link).
type MessageResponse struct {
	StatusCode     StatusCode     `json:"statusCode"`
	MessageID      int64          `json:"messageId"`
	BlackListCount int            `json:"blackListCount"`
	InvalidInputs  []InvalidInput `json:"invalidInputs"`
}

// SendOtpRequest is SendOtpSmsRequest (POST /Messages/SendOtp): an approved
// template (otpId) with the same parameters for every recipient.
type SendOtpRequest struct {
	OtpID            int64    `json:"otpId"`
	Parameters       []string `json:"parameters"`
	SenderNumber     string   `json:"senderNumber"`
	RecipientNumbers []string `json:"recipientNumbers"`
}

// P2POtpRecipient is one entry of Sendp2pOtpSmsRequest.recipients.
type P2POtpRecipient struct {
	RecipientNumber string   `json:"recipientNumber"`
	Parameters      []string `json:"parameters"`
}

// SendP2POtpRequest is Sendp2pOtpSmsRequest (POST /Messages/SendP2POtpSms).
type SendP2POtpRequest struct {
	OtpID        int64             `json:"otpId"`
	SenderNumber string            `json:"senderNumber"`
	Recipients   []P2POtpRecipient `json:"recipients"`
}

// GetDeliveryRequest is GetSmsDeliveriesRequest (POST /Messages/GetDelivery),
// at most 100 numbers of one messageId.
type GetDeliveryRequest struct {
	MessageID        int64    `json:"messageId"`
	RecipientNumbers []string `json:"recipientNumbers"`
}

// Delivery is DeliveryForApiDto.
type Delivery struct {
	ToNumber       string         `json:"toNumber"`
	DeliveryStatus DeliveryStatus `json:"deliveryStatus"`
}

// GetDeliveryResponse is GetSmsDeliveriesDto.
type GetDeliveryResponse struct {
	StatusCode           StatusCode `json:"statusCode"`
	NumberDeliveryStatus []Delivery `json:"numberDeliveryStatus"`
}

// DeliveryItem is one (messageId, recipientNumber) pair of
// GetMultipleSmsDeliveriesRequest.
type DeliveryItem struct {
	MessageID       int64  `json:"messageId"`
	RecipientNumber string `json:"recipientNumber"`
}

// GetMultipleDeliveriesRequest is GetMultipleSmsDeliveriesRequest.
type GetMultipleDeliveriesRequest struct {
	Items []DeliveryItem `json:"items"`
}

// MultipleDelivery is MultipleDeliveryForApiDto.
type MultipleDelivery struct {
	ScheduledMessageID int64          `json:"scheduledMessageId"`
	ToNumber           string         `json:"toNumber"`
	DeliveryStatus     DeliveryStatus `json:"deliveryStatus"`
}

// GetMultipleDeliveriesResponse is GetMultipleSmsDeliveriesDto.
type GetMultipleDeliveriesResponse struct {
	StatusCode           StatusCode         `json:"statusCode"`
	NumberDeliveryStatus []MultipleDelivery `json:"numberDeliveryStatus"`
}

// GetMessageRequest is GetReceivedMessagesReqeust (sic) (POST
// /Messages/GetMessage). MarkAsRead=true hides returned messages from later
// calls; the adapter always sends false.
type GetMessageRequest struct {
	DateTimeFrom  JalaliTime `json:"dateTimeFrom"`
	DateTimeTo    JalaliTime `json:"dateTimeTo"`
	PrivateNumber string     `json:"privateNumber"`
	MarkAsRead    bool       `json:"markAsRead"`
}

// InboxMessage is InboxesForApiDto. DateTimeReceive is kept raw (Jalali per
// the guide; parse with ParseTime).
type InboxMessage struct {
	PrivateNumber   string `json:"privateNumber"`
	SenderMobile    string `json:"senderMobile"`
	SMSText         string `json:"smsText"`
	DateTimeReceive string `json:"dateTimeReceive"`
}

// GetMessageResponse is GetReceivedMessagesDto (at most 100 messages).
type GetMessageResponse struct {
	StatusCode StatusCode     `json:"statusCode"`
	Messages   []InboxMessage `json:"messages"`
}

// ---- Group 3: voice

// SendVoiceWithTextRequest is SendVocalistVoiceMessageRequest (POST
// /Messages/SendVoiceWithText). SendDateTime must be at least 2 minutes
// ahead. VoiceMessageGroupID 0 lets the provider create a group.
type SendVoiceWithTextRequest struct {
	Title               string     `json:"title"`
	SenderNumber        string     `json:"senderNumber"`
	RecipientNumbers    []string   `json:"recipientNumbers"`
	VoiceText           string     `json:"voiceText"`
	Gender              TTSGender  `json:"gender"`
	MaxTryCount         int        `json:"maxTryCount"`
	MinuteBetweenTries  int        `json:"minuteBetweenTries"`
	SendDateTime        JalaliTime `json:"sendDateTime,omitzero"`
	VoiceMessageGroupID int64      `json:"voiceMessageGroupId,omitempty"`
}

// VoiceSendResponse is SendVocalistVoiceMessageDto / SendVoiceResponse.
type VoiceSendResponse struct {
	StatusCode StatusCode `json:"statusCode"`
	MessageID  int64      `json:"messageId"`
}

// SendVoiceOtpRequest is SendOtpVoiceMessageRequest (POST
// /Messages/SendVoiceOtp). OptionalCode 0 lets the provider generate a
// 5-digit code; otherwise 4–8 digits (an integer, so no leading zero).
type SendVoiceOtpRequest struct {
	SenderNumber string `json:"senderNumber"`
	Number       string `json:"number"`
	OptionalCode int64  `json:"optionalCode,omitempty"`
}

// SendVoiceOtpResponse is SendOtpVoiceMessageDto: success needs statusCode
// 41 AND both nested error fields 0.
type SendVoiceOtpResponse struct {
	StatusCode                      StatusCode        `json:"statusCode"`
	MessageID                       int64             `json:"messageId"`
	QuickSendID                     int64             `json:"quickSendId"`
	GeneratedCode                   FlexString        `json:"generatedCode"`
	SendVoiceOtpErrors              VoiceOTPError     `json:"sendVoiceOtpErrors"`
	SendVoiceOtpAuthorizationErrors VoiceOTPAuthError `json:"sendVoiceOtpAuthorizationErrors"`
}

// SendVoiceRequest is SendVoiceRequest (POST /Messages/SendVoice) for an
// uploaded and approved voice file.
type SendVoiceRequest struct {
	SenderNumber       string     `json:"senderNumber"`
	RecipientNumbers   []string   `json:"recipientNumbers"`
	VoiceID            int64      `json:"voiceId"`
	MaxTryCount        int        `json:"maxTryCount"`
	MinuteBetweenTries int        `json:"minuteBetweenTries"`
	SendDateTime       JalaliTime `json:"sendDateTime,omitzero"`
}

// ---- Group 4: voice files

// UploadVoiceRequest is UploadVoiceMessageRequest (POST
// /Messages/UploadVoiceMessage). File is sent Base64-encoded (encoding/json
// encodes []byte that way).
type UploadVoiceRequest struct {
	SenderNumber        string `json:"senderNumber"`
	Title               string `json:"title"`
	File                []byte `json:"file"`
	IsPersist           bool   `json:"isPersist"`
	VoiceMessageGroupID int64  `json:"voiceMessageGroupId,omitempty"`
}

// UploadVoiceResponse is UploadVoiceMessageDto: success needs statusCode 50
// AND uploadVoiceErrors 0.
type UploadVoiceResponse struct {
	StatusCode        StatusCode       `json:"statusCode"`
	VoiceID           int64            `json:"voiceId"`
	UploadVoiceErrors UploadVoiceError `json:"uploadVoiceErrors"`
}

// VoiceStatusRequest is GetVoiceMessageStatusRequest.
type VoiceStatusRequest struct {
	SenderNumber string `json:"senderNumber"`
	VoiceID      int64  `json:"voiceId"`
}

// VoiceStatusResponse is GetVoiceMessageStatusDto.
type VoiceStatusResponse struct {
	StatusCode  StatusCode  `json:"statusCode"`
	VoiceStatus VoiceStatus `json:"voiceStatus"`
}

// CreateVoiceGroupRequest is CreateVoiceMessageGroupRequest.
type CreateVoiceGroupRequest struct {
	Title string `json:"title"`
}

// CreateVoiceGroupResponse is CreateVoiceMessageGroupDto (61 = duplicate
// title or other validation error, see ErrorMessage).
type CreateVoiceGroupResponse struct {
	StatusCode          StatusCode `json:"statusCode"`
	ErrorMessage        *string    `json:"errorMessage"`
	VoiceMessageGroupID int64      `json:"voiceMessageGroupId"`
}

// VoiceGroup is GetVoiceMessageGroupsDto (GetVoiceMessageGroups returns a
// bare array).
type VoiceGroup struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// ---- Group 5: phonebook (client only; contacts live in our database)

// PhonebooksResponse is GetPhonebooksDto.
type PhonebooksResponse struct {
	StatusCode             StatusCode  `json:"statusCode"`
	OrganizationPhonebooks []Phonebook `json:"organizationPhonebooks"`
}

// AddContactRequest is AddContactToPhonebookRequest.
type AddContactRequest struct {
	PhonebookID int64          `json:"phonebookId"`
	CellPhone   string         `json:"cellPhone"`
	FirstName   string         `json:"firstName,omitempty"`
	LastName    string         `json:"lastName,omitempty"`
	Telephone   string         `json:"telephone,omitempty"`
	Gender      *ContactGender `json:"gender,omitempty"`
	Email       string         `json:"email,omitempty"`
	Job         string         `json:"job,omitempty"`
	Address     string         `json:"address,omitempty"`
}

// AddContactResponse is AddContactToPhonebookDto.
type AddContactResponse struct {
	StatusCode   StatusCode `json:"statusCode"`
	ErrorMessage *string    `json:"errorMessage"`
}

// idString renders a provider id for providers.SubmitResult.BatchRef etc.
func idString(id int64) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}
