package pishgamrayan

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/providers"
)

const testToken = "tok-123"

type seenRequest struct {
	method, path, query, auth, contentType string
	body                                   []byte
}

// stub answers every request with a canned response and records it.
type stub struct {
	mu     sync.Mutex
	seen   []seenRequest
	status int
	body   string
	header map[string]string
	delay  time.Duration
}

func (s *stub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.seen = append(s.seen, seenRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), b})
	status, body, header, delay := s.status, s.body, s.header, s.delay
	s.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	for k, v := range header {
		w.Header().Set(k, v)
	}
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (s *stub) last(t *testing.T) seenRequest {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.seen) == 0 {
		t.Fatal("no request reached the stub")
	}
	return s.seen[len(s.seen)-1]
}

func newStub(t *testing.T, status int, body string) (*stub, *Client, *SmartClient) {
	t.Helper()
	st := &stub{status: status, body: body}
	srv := httptest.NewServer(st)
	t.Cleanup(srv.Close)
	o := ClientOptions{BaseURL: srv.URL + "/", Token: testToken, HTTPClient: srv.Client(), Timeout: 5 * time.Second}
	return st, NewClient(o), NewSmartClient(o)
}

func jsonEqual(t *testing.T, what string, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%s: got invalid JSON %q: %v", what, got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("%s: bad expectation: %v", what, err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

func mustJalali(t *testing.T, s string) JalaliTime {
	t.Helper()
	tm, err := jalali.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return At(tm)
}

// contractCase is one endpoint checked against the guide's sample request
// and response.
type contractCase struct {
	name     string
	method   string
	path     string
	query    string
	reqBody  string // "" = no body
	respBody string
	call     func(ctx context.Context, t *testing.T, c *Client, sc *SmartClient) (any, error)
	check    func(t *testing.T, got any)
}

func wsContractCases() []contractCase {
	ptr := func(g ContactGender) *ContactGender { return &g }
	return []contractCase{
		{
			name: "GetIp", method: "GET", path: "/Messages/GetIp", respBody: `"123.123.123.123"`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) { return c.GetIP(ctx) },
			check: func(t *testing.T, got any) {
				if got.(string) != "123.123.123.123" {
					t.Errorf("ip %v", got)
				}
			},
		},
		{
			name: "GetCredit", method: "GET", path: "/Messages/GetCredit", respBody: `{"statusCode": 0, "credit": 653621601}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetCredit(ctx)
			},
			check: func(t *testing.T, got any) {
				if got.(*CreditResponse).Credit != 653621601 {
					t.Errorf("credit %+v", got)
				}
			},
		},
		{
			name: "PrivateNumberList", method: "GET", path: "/Messages/PrivateNumberList",
			respBody: `{"statusCode": 0, "numbers": [{"number": "5000123321123", "type": 1}, {"number": "913000000", "type": 4}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.PrivateNumberList(ctx)
			},
			check: func(t *testing.T, got any) {
				want := []PrivateNumber{{"5000123321123", LineKindSMS}, {"913000000", LineKindVoice}}
				if !reflect.DeepEqual(got.(*PrivateNumbersResponse).Numbers, want) {
					t.Errorf("numbers %+v", got)
				}
			},
		},
		{
			name: "GetIpCreditPrivateNumberPhonebook", method: "GET", path: "/Messages/GetIpCreditPrivateNumberPhonebook",
			respBody: `{"statusCode": 0, "ip": "123.123.123.123", "credit": 500747362, "numbers": [{"number": "5000123321123", "type": 1}, {"number": "913000000", "type": 4}],
				"organizationPhonebooks": [{"id": 1, "name": "پزشکان"}, {"id": 2, "name": "مهندسان"}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetIPCreditPrivateNumberPhonebook(ctx)
			},
			check: func(t *testing.T, got any) {
				o := got.(*AccountOverview)
				if o.IP != "123.123.123.123" || o.Credit != 500747362 || len(o.Numbers) != 2 || o.OrganizationPhonebooks[1].Name != "مهندسان" {
					t.Errorf("overview %+v", o)
				}
			},
		},
		{
			name: "Send broadcast", method: "POST", path: "/Messages/Send",
			reqBody: `{"senderNumber": "50003123", "messageBodies": ["سلام، به پیشگام رایان خوش آمدید."],
				"recipientNumbers": ["989121111111", "989122222222"], "sendDateTime": "1403/10/20 09:00:00"}`,
			respBody: `{"messageId": 127914, "blackListCount": 0, "invalidInputs": [], "statusCode": 1}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.Send(ctx, SendRequest{SenderNumber: "50003123", MessageBodies: []string{"سلام، به پیشگام رایان خوش آمدید."},
					RecipientNumbers: []string{"989121111111", "989122222222"}, SendDateTime: mustJalali(t, "1403/10/20 09:00:00")})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*MessageResponse); r.MessageID != 127914 || r.StatusCode != 1 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "Send P2P", method: "POST", path: "/Messages/Send",
			reqBody: `{"senderNumber": "50003123", "messageBodies": ["آقای احمدی، کد شما: 1234", "خانم رضایی، کد شما: 5678"],
				"recipientNumbers": ["989121111111", "989122222222"]}`,
			respBody: `{"messageId": 127914, "blackListCount": 1, "invalidInputs": [{"recipientNumber": "989122222222", "messageBody": "x"}], "statusCode": 2}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.Send(ctx, SendRequest{SenderNumber: "50003123", MessageBodies: []string{"آقای احمدی، کد شما: 1234", "خانم رضایی، کد شما: 5678"},
					RecipientNumbers: []string{"989121111111", "989122222222"}})
			},
			check: func(t *testing.T, got any) {
				r := got.(*MessageResponse)
				if r.BlackListCount != 1 || len(r.InvalidInputs) != 1 || r.InvalidInputs[0].RecipientNumber != "989122222222" || r.StatusCode != 2 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "SendOtp", method: "POST", path: "/Messages/SendOtp",
			reqBody:  `{"otpId": 1025, "parameters": ["علی رضایی", "7591"], "senderNumber": "50003123", "recipientNumbers": ["989131234567"]}`,
			respBody: `{"messageId": 9611, "statusCode": 32, "blackListCount": 0, "invalidInputs": null}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.SendOtp(ctx, SendOtpRequest{OtpID: 1025, Parameters: []string{"علی رضایی", "7591"}, SenderNumber: "50003123", RecipientNumbers: []string{"989131234567"}})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*MessageResponse); r.MessageID != 9611 || r.StatusCode != 32 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "SendP2POtpSms", method: "POST", path: "/Messages/SendP2POtpSms",
			reqBody: `{"otpId": 1025, "senderNumber": "50003123", "recipients": [
				{"recipientNumber": "989122222222", "parameters": ["علی رضایی", "4518"]},
				{"recipientNumber": "989111111111", "parameters": ["امیر کاظمی", "1269"]}]}`,
			respBody: `{"messageId": 9612, "statusCode": 32, "blackListCount": 0, "invalidInputs": []}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.SendP2POtpSms(ctx, SendP2POtpRequest{OtpID: 1025, SenderNumber: "50003123", Recipients: []P2POtpRecipient{
					{"989122222222", []string{"علی رضایی", "4518"}}, {"989111111111", []string{"امیر کاظمی", "1269"}}}})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*MessageResponse); r.MessageID != 9612 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "GetDelivery", method: "POST", path: "/Messages/GetDelivery",
			reqBody:  `{"messageId": 19201, "recipientNumbers": ["989131234567", "989137654321"]}`,
			respBody: `{"statusCode": 0, "numberDeliveryStatus": [{"toNumber": "989131234567", "deliveryStatus": 1}, {"toNumber": "989137654321", "deliveryStatus": 35}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetDelivery(ctx, GetDeliveryRequest{MessageID: 19201, RecipientNumbers: []string{"989131234567", "989137654321"}})
			},
			check: func(t *testing.T, got any) {
				want := []Delivery{{"989131234567", DeliveryDelivered}, {"989137654321", DeliveryInQueue}}
				if !reflect.DeepEqual(got.(*GetDeliveryResponse).NumberDeliveryStatus, want) {
					t.Errorf("resp %+v", got)
				}
			},
		},
		{
			name: "GetMultipleSmsDeliveries", method: "POST", path: "/Messages/GetMultipleSmsDeliveries",
			reqBody:  `{"items": [{"messageId": 1000, "recipientNumber": "989121234567"}, {"messageId": 2000, "recipientNumber": "989131234567"}]}`,
			respBody: `{"statusCode": 0, "numberDeliveryStatus": [{"scheduledMessageId": 1000, "toNumber": "989121234567", "deliveryStatus": 3}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetMultipleSmsDeliveries(ctx, GetMultipleDeliveriesRequest{Items: []DeliveryItem{{1000, "989121234567"}, {2000, "989131234567"}}})
			},
			check: func(t *testing.T, got any) {
				want := []MultipleDelivery{{1000, "989121234567", DeliverySentToOp}}
				if !reflect.DeepEqual(got.(*GetMultipleDeliveriesResponse).NumberDeliveryStatus, want) {
					t.Errorf("resp %+v", got)
				}
			},
		},
		{
			name: "GetMessage", method: "POST", path: "/Messages/GetMessage",
			reqBody:  `{"dateTimeFrom": "1401/12/03 16:00:05", "dateTimeTo": "1401/12/03 16:37:01", "privateNumber": "50003123", "markAsRead": false}`,
			respBody: `{"statusCode": 0, "messages": [{"privateNumber": "50003123", "senderMobile": "09121234567", "smsText": "لغو11", "dateTimeReceive": "1401/12/03 16:10:00"}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetMessage(ctx, GetMessageRequest{DateTimeFrom: mustJalali(t, "1401/12/03 16:00:05"), DateTimeTo: mustJalali(t, "1401/12/03 16:37:01"), PrivateNumber: "50003123"})
			},
			check: func(t *testing.T, got any) {
				m := got.(*GetMessageResponse).Messages
				if len(m) != 1 || m[0].SenderMobile != "09121234567" || m[0].SMSText != "لغو11" || m[0].DateTimeReceive != "1401/12/03 16:10:00" {
					t.Errorf("resp %+v", m)
				}
			},
		},
		{
			name: "SendVoiceWithText", method: "POST", path: "/Messages/SendVoiceWithText",
			reqBody: `{"title": "اطلاعیه مهم", "senderNumber": "913000000", "recipientNumbers": ["989131234567", "03131234567"],
				"voiceText": "این یک پیام آزمایشی است.", "gender": 1, "maxTryCount": 2, "minuteBetweenTries": 3, "voiceMessageGroupId": 1}`,
			respBody: `{"messageId": 27942, "statusCode": 1}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.SendVoiceWithText(ctx, SendVoiceWithTextRequest{Title: "اطلاعیه مهم", SenderNumber: "913000000",
					RecipientNumbers: []string{"989131234567", "03131234567"}, VoiceText: "این یک پیام آزمایشی است.", Gender: TTSMale,
					MaxTryCount: 2, MinuteBetweenTries: 3, VoiceMessageGroupID: 1})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*VoiceSendResponse); r.MessageID != 27942 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "SendVoiceOtp", method: "POST", path: "/Messages/SendVoiceOtp",
			reqBody:  `{"senderNumber": "913000000", "number": "989131234567", "optionalCode": 1374}`,
			respBody: `{"statusCode": 41, "messageId": 29146, "quickSendId": 43258188, "generatedCode": "1374", "sendVoiceOtpErrors": 0, "sendVoiceOtpAuthorizationErrors": 0}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.SendVoiceOtp(ctx, SendVoiceOtpRequest{SenderNumber: "913000000", Number: "989131234567", OptionalCode: 1374})
			},
			check: func(t *testing.T, got any) {
				r := got.(*SendVoiceOtpResponse)
				if r.MessageID != 29146 || r.QuickSendID != 43258188 || r.GeneratedCode != "1374" {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "SendVoice", method: "POST", path: "/Messages/SendVoice",
			reqBody:  `{"senderNumber": "913000000", "recipientNumbers": ["989131234567", "03131234567"], "voiceId": 90, "maxTryCount": 2, "minuteBetweenTries": 3}`,
			respBody: `{"messageId": 18489, "statusCode": 1}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.SendVoice(ctx, SendVoiceRequest{SenderNumber: "913000000", RecipientNumbers: []string{"989131234567", "03131234567"}, VoiceID: 90, MaxTryCount: 2, MinuteBetweenTries: 3})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*VoiceSendResponse); r.MessageID != 18489 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "UploadVoiceMessage", method: "POST", path: "/Messages/UploadVoiceMessage",
			reqBody:  `{"senderNumber": "913000000", "title": "پیام تبریک عید", "file": "SGVsbG8gV29ybGQ=", "isPersist": true, "voiceMessageGroupId": 1}`,
			respBody: `{"statusCode": 50, "voiceId": 90, "uploadVoiceErrors": 0}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.UploadVoiceMessage(ctx, UploadVoiceRequest{SenderNumber: "913000000", Title: "پیام تبریک عید", File: []byte("Hello World"), IsPersist: true, VoiceMessageGroupID: 1})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*UploadVoiceResponse); r.VoiceID != 90 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "GetVoiceStatus", method: "POST", path: "/Messages/GetVoiceStatus",
			reqBody: `{"senderNumber": "913000000", "voiceId": 90}`, respBody: `{"statusCode": 0, "voiceStatus": 1}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetVoiceStatus(ctx, VoiceStatusRequest{SenderNumber: "913000000", VoiceID: 90})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*VoiceStatusResponse); r.VoiceStatus != VoiceStatusApproved {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "CreateVoiceMessageGroup", method: "POST", path: "/Messages/CreateVoiceMessageGroup",
			reqBody: `{"title": "اطلاعیه"}`, respBody: `{"statusCode": 0, "errorMessage": null, "voiceMessageGroupId": 3}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.CreateVoiceMessageGroup(ctx, CreateVoiceGroupRequest{Title: "اطلاعیه"})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*CreateVoiceGroupResponse); r.VoiceMessageGroupID != 3 || r.ErrorMessage != nil {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "GetVoiceMessageGroups", method: "GET", path: "/Messages/GetVoiceMessageGroups",
			respBody: `[{"id": 32, "title": "گروه تست"}, {"id": 33, "title": "اطلاعیه"}]`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.GetVoiceMessageGroups(ctx)
			},
			check: func(t *testing.T, got any) {
				if !reflect.DeepEqual(got, []VoiceGroup{{32, "گروه تست"}, {33, "اطلاعیه"}}) {
					t.Errorf("resp %+v", got)
				}
			},
		},
		{
			name: "PhonebookList", method: "GET", path: "/Messages/PhonebookList",
			respBody: `{"statusCode": 0, "organizationPhonebooks": [{"id": 1, "name": "مشتریان تهران"}, {"id": 2, "name": "کارمندان"}]}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.PhonebookList(ctx)
			},
			check: func(t *testing.T, got any) {
				if r := got.(*PhonebooksResponse); len(r.OrganizationPhonebooks) != 2 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "AddContact", method: "POST", path: "/Messages/AddContact",
			reqBody: `{"phonebookId": 1, "firstName": "مریم", "lastName": "صادقی", "telephone": "03134567890", "cellPhone": "989131112233",
				"gender": 2, "email": "m.sadeghi@example.com", "job": "مدیر فروش", "address": "اصفهان"}`,
			respBody: `{"statusCode": 0, "errorMessage": null}`,
			call: func(ctx context.Context, t *testing.T, c *Client, _ *SmartClient) (any, error) {
				return c.AddContact(ctx, AddContactRequest{PhonebookID: 1, FirstName: "مریم", LastName: "صادقی", Telephone: "03134567890",
					CellPhone: "989131112233", Gender: ptr(ContactFemale), Email: "m.sadeghi@example.com", Job: "مدیر فروش", Address: "اصفهان"})
			},
			check: func(t *testing.T, got any) {},
		},
	}
}

func smartContractCases() []contractCase {
	b := func(v bool) *bool { return &v }
	rs := func(v ResidenceState) *ResidenceState { return &v }
	return []contractCase{
		{
			name: "CreateSmartSmsCampaign", method: "POST", path: "/SmartSms/CreateSmartSmsCampaign",
			reqBody: `{"title": "کمپین نمایشگاه"}`,
			respBody: `{"campaignId": 12345, "operatorsResult": [{"operator": "MCI", "message": "Campaign created successfully."},
				{"operator": "Irancell", "message": "Campaign created successfully."}], "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateSmartSmsCampaign(ctx, "کمپین نمایشگاه")
			},
			check: func(t *testing.T, got any) {
				r := got.(*CreateCampaignResponse)
				if r.CampaignID != 12345 || len(r.OperatorsResult) != 2 || r.OperatorsResult[1].Operator != "Irancell" {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "DeleteSmartSmsCampaign", method: "DELETE", path: "/SmartSms/DeleteSmartSmsCampaign",
			reqBody: `{"id": 12345}`, respBody: `{"message": "کمپین با موفقیت حذف شد", "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.DeleteSmartSmsCampaign(ctx, 12345)
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "GetCurrentOrganizationSmartSmsCampaigns", method: "GET", path: "/SmartSms/GetCurrentOrganizationSmartSmsCampaigns",
			respBody: `[{"id": 12345, "title": "کمپین خوشامدگویی ورودی‌های نمایشگاه"}, {"id": 12346, "title": "کمپین تخفیف ورود به مرکز خرید"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetCurrentOrganizationSmartSmsCampaigns(ctx)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]TitleItem); len(l) != 2 || l[1].ID != 12346 {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetSmartSmsCampaignCreateStatus", method: "GET", path: "/SmartSms/GetSmartSmsCampaignCreateStatus", query: "smartSmsCampaignId=12345",
			respBody: `{"data": [{"operator": 1, "isCreated": true}, {"operator": 2, "isCreated": true}], "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetSmartSmsCampaignCreateStatus(ctx, 12345)
			},
			check: func(t *testing.T, got any) {
				if d := got.(*CampaignCreateStatusResponse).Data; len(d) != 2 || d[1].Operator != OperatorIrancell || !d[1].IsCreated {
					t.Errorf("resp %+v", d)
				}
			},
		},
		{
			name: "CreateSmartSmsClub", method: "POST", path: "/SmartSms/CreateSmartSmsClub", reqBody: `{"title": "باشگاه VIP"}`,
			respBody: `{"clubId": 501, "operatorsResult": [{"operator": "MCI", "message": "عملیات با موفقیت انجام شد"}], "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateSmartSmsClub(ctx, "باشگاه VIP")
			},
			check: func(t *testing.T, got any) {
				if r := got.(*CreateClubResponse); r.ClubID != 501 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "DeleteSmartSmsClub", method: "DELETE", path: "/SmartSms/DeleteSmartSmsClub", reqBody: `{"id": 501}`,
			respBody: `{"statusCode": 0, "message": "ok"}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.DeleteSmartSmsClub(ctx, 501)
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "AddNumbersToSmartSmsClub", method: "POST", path: "/SmartSms/AddNumbersToSmartSmsClub",
			reqBody: `{"clubId": 501, "numbers": ["989121111111", "989132222222"]}`,
			respBody: `{"items": [{"isSuccessful": true, "operator": 1, "addedCount": 1, "message": "با موفقیت تکمیل شد"},
				{"isSuccessful": true, "operator": 2, "addedCount": 1, "message": "با موفقیت تکمیل شد"}], "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.AddNumbersToSmartSmsClub(ctx, AddNumbersRequest{ClubID: 501, Numbers: []string{"989121111111", "989132222222"}})
			},
			check: func(t *testing.T, got any) {
				if it := got.(*AddNumbersResponse).Items; len(it) != 2 || it[1].AddedCount != 1 {
					t.Errorf("resp %+v", it)
				}
			},
		},
		{
			name: "GetCurrentOrganizationSmartSmsClubs", method: "GET", path: "/SmartSms/GetCurrentOrganizationSmartSmsClubs",
			respBody: `[{"id": 501, "Title": "باشگاه مشتریان VIP"}, {"id": 502, "title": "کارمندان شرکت"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetCurrentOrganizationSmartSmsClubs(ctx)
			},
			check: func(t *testing.T, got any) {
				// The guide's table spells the field "Title"; decoding is case-insensitive.
				if l := got.([]TitleItem); l[0].Title != "باشگاه مشتریان VIP" {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "RefreshSmartSmsRequest", method: "POST", path: "/SmartSms/RefreshSmartSmsRequest", reqBody: `{"id": 9876}`,
			respBody: `{"smartSmsRequestStatus": 1, "statusCode": 0, "message": "ok"}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.RefreshSmartSmsRequest(ctx, 9876)
			},
			check: func(t *testing.T, got any) {
				if r := got.(*RefreshResponse); r.SmartSmsRequestStatus != SmartPending {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "CreateSimpleSmartSmsRequest", method: "POST", path: "/SmartSms/CreateSimpleSmartSmsRequest",
			reqBody: `{"title": "ارسال به بازدیدکنندگان برج میلاد", "operators": [1],
				"polygons": [[[51.3753, 35.7448], [51.3760, 35.7440], [51.3745, 35.7432], [51.3753, 35.7448]]],
				"fromAge": 25, "toAge": 35, "gender": [0, 1], "startDatetime": "1403/08/01 09:00:00", "endDatetime": "1403/08/01 18:00:00"}`,
			respBody: `{"items": [{"isSuccessful": true, "operator": 1, "message": "با موفقیت تکمیل شد"}], "message": "عملیات با موفقیت انجام شد",
				"smartSmsRequestId": 9876, "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateSimpleSmartSmsRequest(ctx, CreateSimpleSmartSmsRequest{
					SmartRequestBase: SmartRequestBase{Title: "ارسال به بازدیدکنندگان برج میلاد", Operators: []Operator{OperatorMCI},
						Polygons:        []Polygon{{LngLat(51.3753, 35.7448), LngLat(51.3760, 35.7440), LngLat(51.3745, 35.7432), LngLat(51.3753, 35.7448)}},
						AudienceFilters: AudienceFilters{FromAge: 25, ToAge: 35, Gender: []SmartGender{SmartMale, SmartFemale}}},
					SmartWindow: SmartWindow{StartDatetime: mustJalali(t, "1403/08/01 09:00:00"), EndDatetime: mustJalali(t, "1403/08/01 18:00:00")},
				})
			},
			check: func(t *testing.T, got any) {
				r := got.(*CreateSmartRequestResponse)
				if r.SmartSmsRequestID != 9876 || len(r.Items) != 1 || !r.Items[0].IsSuccessful {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "CreateWelcomeSmartSmsRequest", method: "POST", path: "/SmartSms/CreateWelcomeSmartSmsRequest",
			reqBody: `{"title": "خوشامدگویی به مشتریان جدید فروشگاه", "operators": [1],
				"polygons": [[[51.422, 35.701], [51.423, 35.700], [51.421, 35.699], [51.422, 35.701]]],
				"campaignId": 12345, "grayListExpireDate": 24, "startDatetime": "1403/09/01 10:00:00", "endDatetime": "1403/09/01 20:00:00"}`,
			respBody: `{"items": [], "message": "ok", "smartSmsRequestId": 9877, "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomeSmartSmsRequest(ctx, CreateWelcomeSmartSmsRequest{
					SmartRequestBase: SmartRequestBase{Title: "خوشامدگویی به مشتریان جدید فروشگاه", Operators: []Operator{OperatorMCI},
						Polygons: []Polygon{{LngLat(51.422, 35.701), LngLat(51.423, 35.700), LngLat(51.421, 35.699), LngLat(51.422, 35.701)}}},
					SmartWindow: SmartWindow{StartDatetime: mustJalali(t, "1403/09/01 10:00:00"), EndDatetime: mustJalali(t, "1403/09/01 20:00:00")},
					GrayList:    GrayList{CampaignID: 12345, GrayListExpireDate: 24},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreateWelcomeSmartSmsRequestWithCellList", method: "POST", path: "/SmartSms/CreateWelcomeSmartSmsRequestWithCellList",
			reqBody: `{"title": "cells", "operators": [2], "cellList": [4300012345, 4300012346], "residenceState": 2,
				"campaignId": 12345, "grayListExpireDate": 48, "startDatetime": "1403/09/01 10:00:00", "endDatetime": "1403/09/01 20:00:00"}`,
			respBody: `{"smartSmsRequestId": 9878, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomeSmartSmsRequestWithCellList(ctx, CreateWelcomeSmartSmsRequestWithCellList{
					Title: "cells", Operators: []Operator{OperatorIrancell}, CellList: []int64{4300012345, 4300012346},
					AudienceFilters: AudienceFilters{ResidenceState: rs(ResidenceAll)},
					SmartWindow:     SmartWindow{StartDatetime: mustJalali(t, "1403/09/01 10:00:00"), EndDatetime: mustJalali(t, "1403/09/01 20:00:00")},
					GrayList:        GrayList{CampaignID: 12345, GrayListExpireDate: 48},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreateClubSmartSmsRequest", method: "POST", path: "/SmartSms/CreateClubSmartSmsRequest",
			reqBody: `{"title": "club", "operators": [1], "polygons": [[[51.42, 35.70], [51.43, 35.70], [51.42, 35.69]]],
				"startDatetime": "1403/09/01 10:00:00", "endDatetime": "1403/09/01 20:00:00",
				"smartSmsClubId": 501, "operationType": 1, "campaignId": 12345, "grayListExpireDate": 24}`,
			respBody: `{"smartSmsRequestId": 9879, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateClubSmartSmsRequest(ctx, CreateClubSmartSmsRequest{
					SmartRequestBase: SmartRequestBase{Title: "club", Operators: []Operator{OperatorMCI},
						Polygons: []Polygon{{LngLat(51.42, 35.70), LngLat(51.43, 35.70), LngLat(51.42, 35.69)}}},
					SmartWindow:    SmartWindow{StartDatetime: mustJalali(t, "1403/09/01 10:00:00"), EndDatetime: mustJalali(t, "1403/09/01 20:00:00")},
					SmartSmsClubID: 501, OperationType: ClubAllExceptMembers, GrayList: GrayList{CampaignID: 12345, GrayListExpireDate: 24},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreateWelcomeCitySmartSmsRequest", method: "POST", path: "/SmartSms/CreateWelcomeCitySmartSmsRequest",
			reqBody: `{"title": "خوشامدگویی به مسافران اصفهان", "operators": [1], "startDatetime": "1403/11/01 00:00:00",
				"endDatetime": "1403/11/30 23:59:59", "cities": [1, 2], "campaignId": 12346, "grayListExpireDate": 168, "residenceState": 1}`,
			respBody: `{"items": [{"isSuccessful": true, "operator": 1, "message": "ok"}], "message": "ok", "smartSmsRequestId": 9880, "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomeCitySmartSmsRequest(ctx, CreateWelcomeCitySmartSmsRequest{
					Title: "خوشامدگویی به مسافران اصفهان", Operators: []Operator{OperatorMCI},
					SmartWindow: SmartWindow{StartDatetime: mustJalali(t, "1403/11/01 00:00:00"), EndDatetime: mustJalali(t, "1403/11/30 23:59:59")},
					Cities:      []int64{1, 2}, GrayList: GrayList{CampaignID: 12346, GrayListExpireDate: 168},
					CityProvinceFilters: CityProvinceFilters{ResidenceState: rs(ResidenceGuest)},
				})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*CreateSmartRequestResponse); r.SmartSmsRequestID != 9880 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "CreateWelcomeProvinceSmartSmsRequest", method: "POST", path: "/SmartSms/CreateWelcomeProvinceSmartSmsRequest",
			reqBody: `{"title": "خوشامدگویی به مسافران استان فارس", "operators": [1, 2], "startDatetime": "1404/01/01 00:00:00",
				"endDatetime": "1404/01/15 23:59:59", "provinces": [1, 2], "campaignId": 12347, "grayListExpireDate": 360}`,
			respBody: `{"smartSmsRequestId": 9881, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomeProvinceSmartSmsRequest(ctx, CreateWelcomeProvinceSmartSmsRequest{
					Title: "خوشامدگویی به مسافران استان فارس", Operators: []Operator{OperatorMCI, OperatorIrancell},
					SmartWindow: SmartWindow{StartDatetime: mustJalali(t, "1404/01/01 00:00:00"), EndDatetime: mustJalali(t, "1404/01/15 23:59:59")},
					Provinces:   []int64{1, 2}, GrayList: GrayList{CampaignID: 12347, GrayListExpireDate: 360},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreateWelcomeAirportSmartSmsRequest", method: "POST", path: "/SmartSms/CreateWelcomeAirportSmartSmsRequest",
			reqBody: `{"title": "خوشامدگویی به مسافران فرودگاه مهرآباد", "operators": [1, 2], "startDatetime": "1403/12/20 00:00:00",
				"endDatetime": "1403/12/29 23:59:59", "targetAirportId": 1, "campaignId": 12348, "grayListExpireDate": 240}`,
			respBody: `{"smartSmsRequestId": 9882, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomeAirportSmartSmsRequest(ctx, CreateWelcomeAirportSmartSmsRequest{
					Title: "خوشامدگویی به مسافران فرودگاه مهرآباد", Operators: []Operator{OperatorMCI, OperatorIrancell},
					SmartWindow:     SmartWindow{StartDatetime: mustJalali(t, "1403/12/20 00:00:00"), EndDatetime: mustJalali(t, "1403/12/29 23:59:59")},
					TargetAirportID: 1, GrayList: GrayList{CampaignID: 12348, GrayListExpireDate: 240},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreatePeriodicSmartSmsRequest", method: "POST", path: "/SmartSms/CreatePeriodicSmartSmsRequest",
			reqBody: `{"title": "کمپین دوره ای ساکنین منطقه 22", "operators": [1, 2],
				"polygons": [[[51.21, 35.72], [51.22, 35.72], [51.215, 35.71], [51.21, 35.72]]], "fromAge": 30, "toAge": 50}`,
			respBody: `{"smartSmsRequestId": 1050, "statusCode": 0, "message": "ok"}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreatePeriodicSmartSmsRequest(ctx, CreatePeriodicSmartSmsRequest{SmartRequestBase{
					Title: "کمپین دوره ای ساکنین منطقه 22", Operators: []Operator{OperatorMCI, OperatorIrancell},
					Polygons:        []Polygon{{LngLat(51.21, 35.72), LngLat(51.22, 35.72), LngLat(51.215, 35.71), LngLat(51.21, 35.72)}},
					AudienceFilters: AudienceFilters{FromAge: 30, ToAge: 50},
				}})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*CreateSmartRequestResponse); r.SmartSmsRequestID != 1050 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "CreateWelcomePeriodicSmartSmsRequest", method: "POST", path: "/SmartSms/CreateWelcomePeriodicSmartSmsRequest",
			reqBody:  `{"title": "wp", "operators": [3], "polygons": [[[51.21, 35.72], [51.22, 35.72], [51.215, 35.71]]], "campaignId": 7, "grayListExpireDate": 12}`,
			respBody: `{"smartSmsRequestId": 1051, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateWelcomePeriodicSmartSmsRequest(ctx, CreateWelcomePeriodicSmartSmsRequest{
					SmartRequestBase: SmartRequestBase{Title: "wp", Operators: []Operator{OperatorRightel},
						Polygons: []Polygon{{LngLat(51.21, 35.72), LngLat(51.22, 35.72), LngLat(51.215, 35.71)}}},
					GrayList: GrayList{CampaignID: 7, GrayListExpireDate: 12},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CreateClubPeriodicSmartSmsRequest", method: "POST", path: "/SmartSms/CreateClubPeriodicSmartSmsRequest",
			reqBody: `{"title": "cp", "operators": [1], "polygons": [[[51.21, 35.72], [51.22, 35.72], [51.215, 35.71]]],
				"smartSmsClubId": 501, "operationType": 0, "campaignId": 7, "grayListExpireDate": 12}`,
			respBody: `{"smartSmsRequestId": 1052, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CreateClubPeriodicSmartSmsRequest(ctx, CreateClubPeriodicSmartSmsRequest{
					SmartRequestBase: SmartRequestBase{Title: "cp", Operators: []Operator{OperatorMCI},
						Polygons: []Polygon{{LngLat(51.21, 35.72), LngLat(51.22, 35.72), LngLat(51.215, 35.71)}}},
					SmartSmsClubID: 501, OperationType: ClubOnlyMembers, GrayList: GrayList{CampaignID: 7, GrayListExpireDate: 12},
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "DeleteSmartSmsRequest", method: "DELETE", path: "/SmartSms/DeleteSmartSmsRequest", reqBody: `{"id": 9876}`,
			respBody: `{"statusCode": 0, "message": "ok"}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.DeleteSmartSmsRequest(ctx, 9876)
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "UpdatePeriodicSmartSmsRequestActivation", method: "PUT", path: "/SmartSms/UpdatePeriodicSmartSmsRequestActivation",
			reqBody: `{"smartSmsRequestId": 1050, "isActive": false}`, respBody: `{"smartSmsRequestStatus": 6, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.UpdatePeriodicSmartSmsRequestActivation(ctx, ActivationRequest{SmartSmsRequestID: 1050, IsActive: false})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*ActivationResponse); r.SmartSmsRequestStatus != SmartStopped {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "GetSmartSmsRequestById", method: "GET", path: "/SmartSms/GetSmartSmsRequestById", query: "smartSmsRequestId=9876",
			respBody: `{"message": "درخواست ارسال هوشمند یافت شد", "result": {"status": 0, "expireDate": "1403/08/02 18:00:00", "recipients": [
				{"id": 1, "operator": 1, "count": 1520, "persianPrice": 500, "englishPrice": 1200, "coordinates": [[51.67588852826441, 32.66002420834282]]}]}, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetSmartSmsRequestByID(ctx, 9876)
			},
			check: func(t *testing.T, got any) {
				r := got.(*GetSmartRequestResponse).Result
				if r.Status != SmartCompleted || len(r.Recipients) != 1 || r.Recipients[0].Count != 1520 || r.Recipients[0].PersianPrice != 500 {
					t.Fatalf("resp %+v", r)
				}
				pg, err := r.Recipients[0].Polygon()
				if err != nil || len(pg) != 1 || pg[0].Lat() != 32.66002420834282 {
					t.Errorf("coordinates %v %v", pg, err)
				}
				if exp, err := ParseTime(r.ExpireDate); err != nil || jalaliString(exp) != "1403/08/02 18:00:00" {
					t.Errorf("expireDate %v %v", exp, err)
				}
			},
		},
		{
			name: "GetCurrentOrganizationSmartSmsRequests", method: "GET", path: "/SmartSms/GetCurrentOrganizationSmartSmsRequests",
			respBody: `[{"id": 9876, "title": "a", "status": 0, "isPeriodic": false}, {"id": 1050, "title": "b", "status": 5, "isPeriodic": true}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetCurrentOrganizationSmartSmsRequests(ctx)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]SmartRequestSummary); len(l) != 2 || !l[1].IsPeriodic || l[1].Status != SmartRunning {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "SendSimpleSmartSms", method: "POST", path: "/SmartSms/SendSimpleSmartSms",
			reqBody: `{"smartSmsRequestId": 9876, "smsBody": "تخفیف ویژه برای شما که امروز از برج میلاد بازدید کردید!", "privateNumber": "500010002000",
				"sendDateTime": "1403/09/10 15:00:00", "operator": 1, "recipients": [{"id": 1, "fromIndex": 1, "count": 500}]}`,
			respBody: `{"message": "ارسال هوشمند با موفقیت در صف ارسال قرار گرفت", "scheduledMessageId": 789123, "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.SendSimpleSmartSms(ctx, SendSimpleSmartSmsRequest{SmartSmsRequestID: 9876, SmsBody: "تخفیف ویژه برای شما که امروز از برج میلاد بازدید کردید!",
					PrivateNumber: "500010002000", SendDateTime: mustJalali(t, "1403/09/10 15:00:00"), Operator: OperatorMCI,
					Recipients: []SmartRecipientRange{{ID: 1, FromIndex: 1, Count: 500}}})
			},
			check: func(t *testing.T, got any) {
				if r := got.(*SendSimpleSmartSmsResponse); r.ScheduledMessageID != 789123 {
					t.Errorf("resp %+v", r)
				}
			},
		},
		{
			name: "SendPercentagePeriodicSmartSms", method: "POST", path: "/SmartSms/SendPercentagePeriodicSmartSms",
			reqBody: `{"smartSmsRequestId": 1050, "periodStart": "1403/10/01 08:00:00", "periodEnd": "1403/10/30 20:00:00", "periodType": 2,
				"periodValue": 1, "smsBody": "از تخفیف ویژه ما بهره‌مند شوید.", "privateNumber": "500010002000", "operators": [1, 2], "sendPercent": 100,
				"startTimeAtDay": "10:00:00", "endTimeAtDay": "18:00:00", "continueSendIfAnyOperatorHaveError": true}`,
			respBody: `{"message": "ارسال دوره ای با موفقیت ثبت شد", "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.SendPercentagePeriodicSmartSms(ctx, SendPercentagePeriodicRequest{
					PeriodicSchedule: PeriodicSchedule{SmartSmsRequestID: 1050, PeriodEnd: mustJalali(t, "1403/10/30 20:00:00"), PeriodType: PeriodHour,
						PeriodValue: 1, SmsBody: "از تخفیف ویژه ما بهره‌مند شوید.", PrivateNumber: "500010002000", StartTimeAtDay: "10:00:00",
						EndTimeAtDay: "18:00:00", ContinueSendIfAnyOperatorHaveError: b(true)},
					PeriodStart: mustJalali(t, "1403/10/01 08:00:00"), Operators: []Operator{OperatorMCI, OperatorIrancell}, SendPercent: 100,
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "SendCountPeriodicSmartSms", method: "POST", path: "/SmartSms/SendCountPeriodicSmartSms",
			reqBody: `{"smartSmsRequestId": 1050, "periodStart": "1403/10/01 08:00:00", "periodEnd": "1403/10/30 20:00:00", "periodType": 2,
				"periodValue": 1, "smsBody": "x", "privateNumber": "500030002000", "operators": [1, 2], "sendCount": 100,
				"startTimeAtDay": "10:00:00", "endTimeAtDay": "18:00:00", "maxSendCount": 5000, "maxDailySendCount": 500, "continueSendIfAnyOperatorHaveError": true}`,
			respBody: `{"message": "ok", "statusCode": 0, "validationErrors": null}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.SendCountPeriodicSmartSms(ctx, SendCountPeriodicRequest{
					PeriodicSchedule: PeriodicSchedule{SmartSmsRequestID: 1050, PeriodEnd: mustJalali(t, "1403/10/30 20:00:00"), PeriodType: PeriodHour,
						PeriodValue: 1, SmsBody: "x", PrivateNumber: "500030002000", StartTimeAtDay: "10:00:00", EndTimeAtDay: "18:00:00",
						MaxSendCount: 5000, MaxDailySendCount: 500, ContinueSendIfAnyOperatorHaveError: b(true)},
					PeriodStart: mustJalali(t, "1403/10/01 08:00:00"), Operators: []Operator{OperatorMCI, OperatorIrancell}, SendCount: 100,
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "UpdatePercentagePeriodicSmartSms", method: "PUT", path: "/SmartSms/UpdatePercentagePeriodicSmartSms",
			reqBody: `{"smartSmsRequestId": 1051, "periodEnd": "1403/11/10 20:00:00", "periodType": 2, "periodValue": 2, "smsBody": "پیام جدید کمپین.",
				"privateNumber": "500010002000", "sendPercent": 15, "continueSendIfAnyOperatorHaveError": true}`,
			respBody: `{"message": "ok", "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.UpdatePercentagePeriodicSmartSms(ctx, UpdatePercentagePeriodicRequest{
					PeriodicSchedule: PeriodicSchedule{SmartSmsRequestID: 1051, PeriodEnd: mustJalali(t, "1403/11/10 20:00:00"), PeriodType: PeriodHour,
						PeriodValue: 2, SmsBody: "پیام جدید کمپین.", PrivateNumber: "500010002000", ContinueSendIfAnyOperatorHaveError: b(true)},
					SendPercent: 15,
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "UpdateCountPeriodicSmartSms", method: "PUT", path: "/SmartSms/UpdateCountPeriodicSmartSms",
			reqBody: `{"smartSmsRequestId": 1050, "periodEnd": "1403/11/15 20:00:00", "periodType": 2, "periodValue": 1, "smsBody": "یادآوری",
				"privateNumber": "500010002000", "sendCount": 150, "continueSendIfAnyOperatorHaveError": true}`,
			respBody: `{"message": "ok", "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.UpdateCountPeriodicSmartSms(ctx, UpdateCountPeriodicRequest{
					PeriodicSchedule: PeriodicSchedule{SmartSmsRequestID: 1050, PeriodEnd: mustJalali(t, "1403/11/15 20:00:00"), PeriodType: PeriodHour,
						PeriodValue: 1, SmsBody: "یادآوری", PrivateNumber: "500010002000", ContinueSendIfAnyOperatorHaveError: b(true)},
					SendCount: 150,
				})
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "GetPeriodicSmartSmsStatistics", method: "GET", path: "/SmartSms/GetPeriodicSmartSmsStatistics", query: "SmartSmsRequestId=1050",
			respBody: `[{"smsCount": 90, "partsCount": 180, "statisticsSendStatus": 1, "mobileOperator": 1}, {"smsCount": 10, "partsCount": 20, "statisticsSendStatus": 2, "mobileOperator": 1}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetPeriodicSmartSmsStatistics(ctx, 1050)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]SendStatistic); len(l) != 2 || l[0].PartsCount != 180 || l[1].StatisticsSendStatus != SendUndelivered {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetSmartSmsRequestDailyStatistics", method: "GET", path: "/SmartSms/GetSmartSmsRequestDailyStatistics",
			query:    "EndDateTime=1403%2F10%2F02&SmartSmsRequestId=1050&StartDateTime=1403%2F10%2F01",
			respBody: `[{"smsCount": 90, "partsCount": 90, "statisticsSendStatus": 1, "mobileOperator": 2, "statisticsDateTime": "1403/10/01"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				from, to := mustJalali(t, "1403/10/01"), mustJalali(t, "1403/10/02 23:00:00")
				return c.GetSmartSmsRequestDailyStatistics(ctx, 1050, JalaliDate{from.Time}, JalaliDate{to.Time})
			},
			check: func(t *testing.T, got any) {
				if l := got.([]SendStatistic); len(l) != 1 || l[0].StatisticsDateTime != "1403/10/01" {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetSmartSmsFinancialStatistics", method: "GET", path: "/SmartSms/GetSmartSmsFinancialStatistics", query: "smartSmsRequestId=1050",
			respBody: `{"data": {"totalPrice": 100000, "refundedPrice": 5000, "purePrice": 95000}, "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetSmartSmsFinancialStatistics(ctx, 1050)
			},
			check: func(t *testing.T, got any) {
				if d := got.(*FinancialResponse).Data; d != (FinancialStatistics{100000, 5000, 95000}) {
					t.Errorf("resp %+v", d)
				}
			},
		},
		{
			name: "GetSmartOutboxMessageAggregatedStatistics", method: "GET", path: "/SmartSms/GetSmartOutboxMessageAggregatedStatistics", query: "scheduledMessageId=789123",
			respBody: `{"smsCount": 500, "partsCount": 500, "statisticsSendStatus": 3, "mobileOperator": 1}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetSmartOutboxMessageAggregatedStatistics(ctx, 789123)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]SendStatistic); len(l) != 1 || l[0].SmsCount != 500 || l[0].StatisticsSendStatus != SendSentToTelecom {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetDeviceBrands", method: "GET", path: "/SmartSms/GetDeviceBrands", respBody: `[{"id": 1, "name": "Samsung"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetDeviceBrands(ctx)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]LookupItem); l[0].Name != "Samsung" {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetDeviceTypes", method: "GET", path: "/SmartSms/GetDeviceTypes", respBody: `[{"id": 1, "name": "هوشمند"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetDeviceTypes(ctx)
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "GetProvinces", method: "GET", path: "/SmartSms/GetProvinces",
			respBody: `[{"id": 10, "name": "تهران"}, {"id": 11, "name": "گیلان"}, {"id": 24, "name": "فارس"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetProvinces(ctx)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]LookupItem); len(l) != 3 || l[2].ID != 24 {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetCities", method: "GET", path: "/SmartSms/GetCities", query: "ProvinceId=10",
			respBody: `[{"id": 401, "name": "تهران"}, {"id": 402, "name": "شهریار"}, {"id": 403, "name": "اسلامشهر"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetCities(ctx, 10)
			},
			check: func(t *testing.T, got any) {
				if l := got.([]LookupItem); len(l) != 3 || l[1].Name != "شهریار" {
					t.Errorf("resp %+v", l)
				}
			},
		},
		{
			name: "GetAirports", method: "GET", path: "/SmartSms/GetAirports",
			respBody: `[{"id": 1, "name": "فرودگاه بین المللی مهرآباد"}, {"id": 2, "name": "فرودگاه بین المللی امام خمینی"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetAirports(ctx)
			},
			check: func(t *testing.T, got any) {},
		},
		{
			name: "CheckPolygonCells", method: "POST", path: "/SmartSms/CheckPolygonCells",
			reqBody: `{"mobileOperators": [1, 2], "polygon": [[[51.3753, 35.7448], [51.376, 35.744], [51.3745, 35.7432]]]}`,
			respBody: `{"message": "اعتبارسنجی با موفقیت انجام شد", "data": [{"mobileOperator": 1, "isValid": true, "isValidArea": true},
				{"mobileOperator": 2, "isValid": false, "isValidArea": true}], "statusCode": 0}`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.CheckPolygonCells(ctx, PolygonCheckRequest{MobileOperators: []Operator{OperatorMCI, OperatorIrancell},
					Polygon: []Polygon{{LngLat(51.3753, 35.7448), LngLat(51.376, 35.744), LngLat(51.3745, 35.7432)}}})
			},
			check: func(t *testing.T, got any) {
				d := got.(*PolygonCheckResponse).Data
				if len(d) != 2 || d[1].IsValid || !d[1].IsValidArea {
					t.Errorf("resp %+v", d)
				}
			},
		},
		{
			name: "GetSmartSmsPrivateNumbersByOperator", method: "GET", path: "/SmartSms/GetSmartSmsPrivateNumbersByOperator", query: "operator=2",
			respBody: `[{"number": "500010002000"}]`,
			call: func(ctx context.Context, t *testing.T, _ *Client, c *SmartClient) (any, error) {
				return c.GetSmartSmsPrivateNumbersByOperator(ctx, OperatorIrancell)
			},
			check: func(t *testing.T, got any) {
				if !strings.Contains(string(got.(json.RawMessage)), "500010002000") {
					t.Errorf("resp %s", got)
				}
			},
		},
	}
}

func jalaliString(t time.Time) string { return jalali.Format(t) }

// TestContract checks every endpoint against the guide: HTTP method, path,
// query, the raw token in Authorization (no "Bearer"), the JSON body
// (built from the guide's sample request) and the decoding of the guide's
// sample response.
func TestContract(t *testing.T) {
	cases := append(wsContractCases(), smartContractCases()...)
	if got, want := len(cases), len(wsEndpoints)+1+39; got != want {
		t.Errorf("%d contract cases, want one per endpoint (%d)", got, want)
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, c, sc := newStub(t, http.StatusOK, tc.respBody)
			got, err := tc.call(context.Background(), t, c, sc)
			if err != nil {
				t.Fatalf("call: %v", err)
			}
			r := st.last(t)
			if r.method != tc.method || r.path != tc.path || r.query != tc.query {
				t.Errorf("request %s %s?%s, want %s %s?%s", r.method, r.path, r.query, tc.method, tc.path, tc.query)
			}
			if r.auth != testToken {
				t.Errorf("Authorization %q, want the raw token", r.auth)
			}
			if tc.reqBody == "" {
				if len(r.body) != 0 {
					t.Errorf("unexpected body %s", r.body)
				}
			} else {
				if r.contentType != "application/json" {
					t.Errorf("Content-Type %q", r.contentType)
				}
				jsonEqual(t, "request body", r.body, tc.reqBody)
			}
			tc.check(t, got)
		})
	}
}

func TestErrorAnswers(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		status int
		body   string
		header map[string]string
		call   func(c *Client) error
		class  providers.ErrorClass
		scope  providers.ErrorScope
		code   string
	}{
		{"code in 200 body", 200, `{"statusCode": 66, "messageId": 0}`, nil,
			func(c *Client) error { _, err := c.Send(ctx, SendRequest{}); return err },
			providers.ClassAccountBlocked, providers.ScopeAccount, "pishgamrayan.66"},
		{"code in 401 body of an array method", 401, `{"statusCode": 34, "message": "توکن یافت نشد"}`, nil,
			func(c *Client) error { _, err := c.GetVoiceMessageGroups(ctx); return err },
			providers.ClassAccountBlocked, providers.ScopeAccount, "pishgamrayan.34"},
		{"code in 400 body of GetIp", 400, `{"statusCode": 35}`, nil,
			func(c *Client) error { _, err := c.GetIP(ctx); return err },
			providers.ClassAccountBlocked, providers.ScopeAccount, "pishgamrayan.35"},
		{"503 html", 503, `<html>down</html>`, nil,
			func(c *Client) error { _, err := c.Send(ctx, SendRequest{}); return err },
			providers.ClassTransient, providers.ScopeAccount, "pishgamrayan.http_503"},
		{"500 on a send is ambiguous", 500, `oops`, nil,
			func(c *Client) error { _, err := c.Send(ctx, SendRequest{}); return err },
			providers.ClassAmbiguous, providers.ScopeAccount, "pishgamrayan.http_500"},
		{"500 on a read is transient", 500, `oops`, nil,
			func(c *Client) error { _, err := c.GetCredit(ctx); return err },
			providers.ClassTransient, providers.ScopeAccount, "pishgamrayan.http_500"},
		{"429", 429, ``, map[string]string{"Retry-After": "7"},
			func(c *Client) error { _, err := c.GetCredit(ctx); return err },
			providers.ClassRateLimited, providers.ScopeAccount, "pishgamrayan.http_429"},
		{"400 model validation", 400, `{"title": "One or more validation errors occurred.", "status": 400, "errors": {"$.otpId": ["bad"]}}`, nil,
			func(c *Client) error { _, err := c.SendOtp(ctx, SendOtpRequest{}); return err },
			providers.ClassPermanent, providers.ScopeRequest, "pishgamrayan.http_400"},
		{"404", 404, ``, nil,
			func(c *Client) error { _, err := c.GetCredit(ctx); return err },
			providers.ClassAccountBlocked, providers.ScopeAccount, "pishgamrayan.http_404"},
		{"garbage 200 on a send is ambiguous", 200, `{"messageId": 5`, nil,
			func(c *Client) error { _, err := c.SendOtp(ctx, SendOtpRequest{}); return err },
			providers.ClassAmbiguous, providers.ScopeAccount, CodeBadResponse},
		{"200 without statusCode on a read", 200, `{"credit": 5}`, nil,
			func(c *Client) error { _, err := c.GetCredit(ctx); return err },
			providers.ClassTransient, providers.ScopeAccount, CodeBadResponse},
		{"voice OTP nested error", 200, `{"statusCode": 41, "messageId": 1, "sendVoiceOtpErrors": -6, "sendVoiceOtpAuthorizationErrors": 0}`, nil,
			func(c *Client) error { _, err := c.SendVoiceOtp(ctx, SendVoiceOtpRequest{}); return err },
			providers.ClassOutsideWindow, providers.ScopeAccount, "pishgamrayan.voice_otp.-6"},
		{"upload nested error", 200, `{"statusCode": 50, "voiceId": 0, "uploadVoiceErrors": -10}`, nil,
			func(c *Client) error { _, err := c.UploadVoiceMessage(ctx, UploadVoiceRequest{}); return err },
			providers.ClassPermanent, providers.ScopeRequest, "pishgamrayan.upload_voice.-10"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st, c, _ := newStub(t, tc.status, tc.body)
			st.header = tc.header
			err := tc.call(c)
			pe := providers.AsError(err)
			if pe == nil || pe.Class != tc.class || pe.EffectiveScope() != tc.scope || pe.Code != tc.code {
				t.Fatalf("err = %+v (%v), want %s/%s %s", pe, err, tc.class, tc.scope, tc.code)
			}
			if tc.name == "429" && pe.RetryAfter != 7*time.Second {
				t.Errorf("RetryAfter %s", pe.RetryAfter)
			}
		})
	}
}

func TestValidationErrorsAreReported(t *testing.T) {
	_, _, sc := newStub(t, 200, `{"statusCode": 61, "message": "خطای اعتبارسنجی", "validationErrors": ["عنوان تکراری است", "شماره 09121234567 نامعتبر"]}`)
	resp, err := sc.CreateSmartSmsCampaign(context.Background(), "dup")
	if c, ok := StatusOf(err); !ok || c != CodeValidationError {
		t.Fatalf("StatusOf = %d %v (%v)", c, ok, err)
	}
	if resp == nil {
		t.Fatal("the decoded error response must be returned")
	}
	ve := ValidationErrorsOf(err)
	if len(ve) != 2 || ve[0] != "عنوان تکراری است" {
		t.Fatalf("validation errors %q", ve)
	}
	if strings.Contains(err.Error(), "09121234567") || strings.Contains(ve[1], "1234567") {
		t.Errorf("phone number leaked: %v / %q", err, ve[1])
	}
}

func TestLocalChecksSendNothing(t *testing.T) {
	st, _, sc := newStub(t, 200, `{"statusCode": 0}`)
	nums := make([]string, SmartMaxClubNumbers+1)
	_, err := sc.AddNumbersToSmartSmsClub(context.Background(), AddNumbersRequest{ClubID: 1, Numbers: nums})
	if c, ok := StatusOf(err); !ok || c != CodeSmartClubTooManyNumbers {
		t.Fatalf("err %v", err)
	}
	noToken := NewClient(ClientOptions{BaseURL: "http://127.0.0.1:1", HTTPClient: http.DefaultClient})
	_, err = noToken.Send(context.Background(), SendRequest{})
	if pe := providers.AsError(err); pe.Code != CodeNoToken || pe.Class != providers.ClassAccountBlocked {
		t.Fatalf("no token: %+v", pe)
	}
	if len(st.seen) != 0 {
		t.Errorf("%d requests sent", len(st.seen))
	}
}

func TestTransportFailures(t *testing.T) {
	// Connection refused: nothing was sent, so even a send is transient.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	c := NewClient(ClientOptions{BaseURL: "http://" + addr, Token: testToken, HTTPClient: &http.Client{}, Timeout: time.Second})
	_, err = c.Send(context.Background(), SendRequest{})
	if pe := providers.AsError(err); pe.Class != providers.ClassTransient || pe.Code != CodeTransport {
		t.Errorf("refused: %+v", pe)
	}

	// Already-cancelled context: not sent.
	st, c2, _ := newStub(t, 200, `{"statusCode": 1, "messageId": 1}`)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = c2.Send(ctx, SendRequest{})
	if pe := providers.AsError(err); pe.Class != providers.ClassTransient {
		t.Errorf("cancelled before: %+v", pe)
	}
	if len(st.seen) != 0 {
		t.Errorf("a cancelled call reached the server")
	}
}

func TestTimeoutAfterSending(t *testing.T) {
	st := &stub{status: 200, body: `{"statusCode": 1, "messageId": 1}`, delay: 2 * time.Second}
	srv := httptest.NewServer(st)
	defer srv.Close()
	c := NewClient(ClientOptions{BaseURL: srv.URL, Token: testToken, HTTPClient: srv.Client(), Timeout: 150 * time.Millisecond})

	_, err := c.Send(context.Background(), SendRequest{})
	if pe := providers.AsError(err); pe.Class != providers.ClassAmbiguous || pe.Code != CodeTimeout {
		t.Errorf("send timeout: %+v", pe)
	}
	_, err = c.GetCredit(context.Background())
	if pe := providers.AsError(err); pe.Class != providers.ClassTransient || pe.Code != CodeTimeout {
		t.Errorf("read timeout: %+v", pe)
	}
}

func TestMutatingCallSurvivesCallerCancel(t *testing.T) {
	st := &stub{status: 200, body: `{"statusCode": 1, "messageId": 42, "blackListCount": 0, "invalidInputs": []}`, delay: 300 * time.Millisecond}
	srv := httptest.NewServer(st)
	defer srv.Close()
	c := NewClient(ClientOptions{BaseURL: srv.URL, Token: testToken, HTTPClient: srv.Client(), Timeout: 5 * time.Second})

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	resp, err := c.Send(ctx, SendRequest{})
	if err != nil || resp.MessageID != 42 {
		t.Fatalf("a send in flight must finish despite the caller's cancel: %v %+v", err, resp)
	}

	// A read honours the caller's cancel.
	ctx2, cancel2 := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel2)
	_, err = c.GetCredit(ctx2)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("read after cancel: %v", err)
	}
}
