package pishgamrayan

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"tekmapayamak/internal/providers"
)

// SmartSMS endpoints (guide API 2.8). Every method succeeds with
// statusCode 0; list methods return bare arrays.
var (
	epCreateCampaign        = smartEP("CreateSmartSmsCampaign", http.MethodPost, true, shapeObject)
	epDeleteCampaign        = smartEP("DeleteSmartSmsCampaign", http.MethodDelete, true, shapeObject)
	epListCampaigns         = smartEP("GetCurrentOrganizationSmartSmsCampaigns", http.MethodGet, false, shapeArray)
	epCampaignCreateStatus  = smartEP("GetSmartSmsCampaignCreateStatus", http.MethodGet, false, shapeObject)
	epCreateClub            = smartEP("CreateSmartSmsClub", http.MethodPost, true, shapeObject)
	epDeleteClub            = smartEP("DeleteSmartSmsClub", http.MethodDelete, true, shapeObject)
	epAddClubNumbers        = smartEP("AddNumbersToSmartSmsClub", http.MethodPost, true, shapeObject)
	epListClubs             = smartEP("GetCurrentOrganizationSmartSmsClubs", http.MethodGet, false, shapeArray)
	epRefreshRequest        = smartEP("RefreshSmartSmsRequest", http.MethodPost, false, shapeObject)
	epCreateSimple          = smartEP("CreateSimpleSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcome         = smartEP("CreateWelcomeSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcomeCells    = smartEP("CreateWelcomeSmartSmsRequestWithCellList", http.MethodPost, true, shapeObject)
	epCreateClubRequest     = smartEP("CreateClubSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcomeCity     = smartEP("CreateWelcomeCitySmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcomeProvince = smartEP("CreateWelcomeProvinceSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcomeAirport  = smartEP("CreateWelcomeAirportSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreatePeriodic        = smartEP("CreatePeriodicSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateWelcomePeriodic = smartEP("CreateWelcomePeriodicSmartSmsRequest", http.MethodPost, true, shapeObject)
	epCreateClubPeriodic    = smartEP("CreateClubPeriodicSmartSmsRequest", http.MethodPost, true, shapeObject)
	epDeleteRequest         = smartEP("DeleteSmartSmsRequest", http.MethodDelete, true, shapeObject)
	epActivation            = smartEP("UpdatePeriodicSmartSmsRequestActivation", http.MethodPut, true, shapeObject)
	epGetRequest            = smartEP("GetSmartSmsRequestById", http.MethodGet, false, shapeObject)
	epListRequests          = smartEP("GetCurrentOrganizationSmartSmsRequests", http.MethodGet, false, shapeArray)
	epSendSimple            = smartEP("SendSimpleSmartSms", http.MethodPost, true, shapeObject)
	epSendPercentage        = smartEP("SendPercentagePeriodicSmartSms", http.MethodPost, true, shapeObject)
	epSendCount             = smartEP("SendCountPeriodicSmartSms", http.MethodPost, true, shapeObject)
	epUpdatePercentage      = smartEP("UpdatePercentagePeriodicSmartSms", http.MethodPut, true, shapeObject)
	epUpdateCount           = smartEP("UpdateCountPeriodicSmartSms", http.MethodPut, true, shapeObject)
	epPeriodicStats         = smartEP("GetPeriodicSmartSmsStatistics", http.MethodGet, false, shapeArray)
	epDailyStats            = smartEP("GetSmartSmsRequestDailyStatistics", http.MethodGet, false, shapeArray)
	epFinancialStats        = smartEP("GetSmartSmsFinancialStatistics", http.MethodGet, false, shapeObject)
	epOutboxStats           = smartEP("GetSmartOutboxMessageAggregatedStatistics", http.MethodGet, false, shapeRaw)
	epDeviceBrands          = smartEP("GetDeviceBrands", http.MethodGet, false, shapeArray)
	epDeviceTypes           = smartEP("GetDeviceTypes", http.MethodGet, false, shapeArray)
	epProvinces             = smartEP("GetProvinces", http.MethodGet, false, shapeArray)
	epCities                = smartEP("GetCities", http.MethodGet, false, shapeArray)
	epAirports              = smartEP("GetAirports", http.MethodGet, false, shapeArray)
	epCheckPolygonCells     = smartEP("CheckPolygonCells", http.MethodPost, false, shapeObject)
	epSmartPrivateNumbers   = smartEP("GetSmartSmsPrivateNumbersByOperator", http.MethodGet, false, shapeRaw)

	_ SmartAPI = (*SmartClient)(nil)
)

// SmartAPI is a typed client for every method of the PishgamRayan SmartSMS
// guide (API 2.8), for the future internal/smart module. Errors follow
// WebServiceAPI's rules (classified *providers.Error, StatusOf,
// ValidationErrorsOf for code 61).
//
// The flow: optionally CheckPolygonCells; Create*SmartSmsRequest; poll
// RefreshSmartSmsRequest / GetSmartSmsRequestByID until SmartCompleted;
// quote count × parts × price per operator; SendSimpleSmartSms per
// operator (or Send*PeriodicSmartSms for a periodic request); then the
// statistics and GetSmartSmsFinancialStatistics for settlement.
//
// The request types have Validate methods for the guide's documented
// limits; the client does not call them, so the provider stays the judge.
type SmartAPI interface {
	// Group 1: campaigns (gray lists).
	CreateSmartSmsCampaign(ctx context.Context, title string) (*CreateCampaignResponse, error)
	DeleteSmartSmsCampaign(ctx context.Context, id int64) (*MessageResult, error)
	GetCurrentOrganizationSmartSmsCampaigns(ctx context.Context) ([]TitleItem, error)
	GetSmartSmsCampaignCreateStatus(ctx context.Context, campaignID int64) (*CampaignCreateStatusResponse, error)
	// Group 2: clubs.
	CreateSmartSmsClub(ctx context.Context, title string) (*CreateClubResponse, error)
	DeleteSmartSmsClub(ctx context.Context, id int64) (*MessageResult, error)
	AddNumbersToSmartSmsClub(ctx context.Context, r AddNumbersRequest) (*AddNumbersResponse, error)
	GetCurrentOrganizationSmartSmsClubs(ctx context.Context) ([]TitleItem, error)
	// Group 3: audience definition.
	RefreshSmartSmsRequest(ctx context.Context, id int64) (*RefreshResponse, error)
	CreateSimpleSmartSmsRequest(ctx context.Context, r CreateSimpleSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateWelcomeSmartSmsRequest(ctx context.Context, r CreateWelcomeSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateWelcomeSmartSmsRequestWithCellList(ctx context.Context, r CreateWelcomeSmartSmsRequestWithCellList) (*CreateSmartRequestResponse, error)
	CreateClubSmartSmsRequest(ctx context.Context, r CreateClubSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateWelcomeCitySmartSmsRequest(ctx context.Context, r CreateWelcomeCitySmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateWelcomeProvinceSmartSmsRequest(ctx context.Context, r CreateWelcomeProvinceSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateWelcomeAirportSmartSmsRequest(ctx context.Context, r CreateWelcomeAirportSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreatePeriodicSmartSmsRequest(ctx context.Context, r CreatePeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error)
	// CreateWelcomePeriodicSmartSmsRequest and CreateClubPeriodicSmartSmsRequest
	// are named but not documented by the guide; paths and shapes are
	// inferred.
	CreateWelcomePeriodicSmartSmsRequest(ctx context.Context, r CreateWelcomePeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error)
	CreateClubPeriodicSmartSmsRequest(ctx context.Context, r CreateClubPeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error)
	DeleteSmartSmsRequest(ctx context.Context, id int64) (*MessageResult, error)
	UpdatePeriodicSmartSmsRequestActivation(ctx context.Context, r ActivationRequest) (*ActivationResponse, error)
	GetSmartSmsRequestByID(ctx context.Context, id int64) (*GetSmartRequestResponse, error)
	GetCurrentOrganizationSmartSmsRequests(ctx context.Context) ([]SmartRequestSummary, error)
	// Group 4: sending.
	SendSimpleSmartSms(ctx context.Context, r SendSimpleSmartSmsRequest) (*SendSimpleSmartSmsResponse, error)
	SendPercentagePeriodicSmartSms(ctx context.Context, r SendPercentagePeriodicRequest) (*MessageResult, error)
	SendCountPeriodicSmartSms(ctx context.Context, r SendCountPeriodicRequest) (*MessageResult, error)
	UpdatePercentagePeriodicSmartSms(ctx context.Context, r UpdatePercentagePeriodicRequest) (*MessageResult, error)
	UpdateCountPeriodicSmartSms(ctx context.Context, r UpdateCountPeriodicRequest) (*MessageResult, error)
	// Group 5: statistics.
	GetPeriodicSmartSmsStatistics(ctx context.Context, requestID int64) ([]SendStatistic, error)
	// GetSmartSmsRequestDailyStatistics: zero from/to are omitted.
	GetSmartSmsRequestDailyStatistics(ctx context.Context, requestID int64, from, to JalaliDate) ([]SendStatistic, error)
	GetSmartSmsFinancialStatistics(ctx context.Context, requestID int64) (*FinancialResponse, error)
	GetSmartOutboxMessageAggregatedStatistics(ctx context.Context, scheduledMessageID int64) ([]SendStatistic, error)
	// Group 6: lookups and tools.
	GetDeviceBrands(ctx context.Context) ([]LookupItem, error)
	GetDeviceTypes(ctx context.Context) ([]LookupItem, error)
	GetProvinces(ctx context.Context) ([]LookupItem, error)
	GetCities(ctx context.Context, provinceID int64) ([]LookupItem, error)
	GetAirports(ctx context.Context) ([]LookupItem, error)
	CheckPolygonCells(ctx context.Context, r PolygonCheckRequest) (*PolygonCheckResponse, error)
	// GetSmartSmsPrivateNumbersByOperator is named by the guide without a
	// description; it is called with ?operator=<n> and returns the raw JSON
	// answer until PishgamRayan documents it.
	GetSmartSmsPrivateNumbersByOperator(ctx context.Context, operator Operator) (json.RawMessage, error)
}

// SmartClient is the SmartSMS client.
type SmartClient struct{ t *transport }

// NewSmartClient returns a SmartSMS client.
func NewSmartClient(o ClientOptions) *SmartClient {
	return &SmartClient{t: newTransport(o.BaseURL, o.Token, o.HTTPClient, o.Timeout, o.Log)}
}

func idQuery(name string, id int64) url.Values {
	return url.Values{name: {strconv.FormatInt(id, 10)}}
}

// CreateSmartSmsCampaign creates a gray list.
func (c *SmartClient) CreateSmartSmsCampaign(ctx context.Context, title string) (*CreateCampaignResponse, error) {
	return callObj[CreateCampaignResponse](ctx, c.t, epCreateCampaign, nil, TitleRequest{Title: title})
}

// DeleteSmartSmsCampaign deletes a gray list (DELETE with {id} body).
func (c *SmartClient) DeleteSmartSmsCampaign(ctx context.Context, id int64) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epDeleteCampaign, nil, IDRequest{ID: id})
}

// GetCurrentOrganizationSmartSmsCampaigns lists gray lists.
func (c *SmartClient) GetCurrentOrganizationSmartSmsCampaigns(ctx context.Context) ([]TitleItem, error) {
	return callList[TitleItem](ctx, c.t, epListCampaigns, nil, nil)
}

// GetSmartSmsCampaignCreateStatus reports per operator whether the gray
// list exists in its gateway.
func (c *SmartClient) GetSmartSmsCampaignCreateStatus(ctx context.Context, campaignID int64) (*CampaignCreateStatusResponse, error) {
	return callObj[CampaignCreateStatusResponse](ctx, c.t, epCampaignCreateStatus, idQuery("smartSmsCampaignId", campaignID), nil)
}

// CreateSmartSmsClub creates a club.
func (c *SmartClient) CreateSmartSmsClub(ctx context.Context, title string) (*CreateClubResponse, error) {
	return callObj[CreateClubResponse](ctx, c.t, epCreateClub, nil, TitleRequest{Title: title})
}

// DeleteSmartSmsClub deletes a club.
func (c *SmartClient) DeleteSmartSmsClub(ctx context.Context, id int64) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epDeleteClub, nil, IDRequest{ID: id})
}

// AddNumbersToSmartSmsClub adds at most SmartMaxClubNumbers numbers; more
// fail locally with the provider's code 60 and nothing is sent.
func (c *SmartClient) AddNumbersToSmartSmsClub(ctx context.Context, r AddNumbersRequest) (*AddNumbersResponse, error) {
	if len(r.Numbers) > SmartMaxClubNumbers {
		pe := classify(epAddClubNumbers, CodeSmartClubTooManyNumbers)
		pe.Err = &StatusError{Endpoint: epAddClubNumbers.name, Code: CodeSmartClubTooManyNumbers, HasCode: true, ProviderMessage: "checked locally, not sent"}
		return nil, pe
	}
	return callObj[AddNumbersResponse](ctx, c.t, epAddClubNumbers, nil, r)
}

// GetCurrentOrganizationSmartSmsClubs lists clubs.
func (c *SmartClient) GetCurrentOrganizationSmartSmsClubs(ctx context.Context) ([]TitleItem, error) {
	return callList[TitleItem](ctx, c.t, epListClubs, nil, nil)
}

// RefreshSmartSmsRequest re-reads a request's status.
func (c *SmartClient) RefreshSmartSmsRequest(ctx context.Context, id int64) (*RefreshResponse, error) {
	return callObj[RefreshResponse](ctx, c.t, epRefreshRequest, nil, IDRequest{ID: id})
}

func (c *SmartClient) create(ctx context.Context, ep endpoint, r any) (*CreateSmartRequestResponse, error) {
	return callObj[CreateSmartRequestResponse](ctx, c.t, ep, nil, r)
}

// CreateSimpleSmartSmsRequest defines a one-time audience.
func (c *SmartClient) CreateSimpleSmartSmsRequest(ctx context.Context, r CreateSimpleSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateSimple, r)
}

// CreateWelcomeSmartSmsRequest defines a welcome audience with a gray list.
func (c *SmartClient) CreateWelcomeSmartSmsRequest(ctx context.Context, r CreateWelcomeSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcome, r)
}

// CreateWelcomeSmartSmsRequestWithCellList is the welcome request by cell
// ids.
func (c *SmartClient) CreateWelcomeSmartSmsRequestWithCellList(ctx context.Context, r CreateWelcomeSmartSmsRequestWithCellList) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcomeCells, r)
}

// CreateClubSmartSmsRequest defines an audience by club membership.
func (c *SmartClient) CreateClubSmartSmsRequest(ctx context.Context, r CreateClubSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateClubRequest, r)
}

// CreateWelcomeCitySmartSmsRequest welcomes people entering cities.
func (c *SmartClient) CreateWelcomeCitySmartSmsRequest(ctx context.Context, r CreateWelcomeCitySmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcomeCity, r)
}

// CreateWelcomeProvinceSmartSmsRequest welcomes people entering provinces.
func (c *SmartClient) CreateWelcomeProvinceSmartSmsRequest(ctx context.Context, r CreateWelcomeProvinceSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcomeProvince, r)
}

// CreateWelcomeAirportSmartSmsRequest welcomes travellers at an airport.
func (c *SmartClient) CreateWelcomeAirportSmartSmsRequest(ctx context.Context, r CreateWelcomeAirportSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcomeAirport, r)
}

// CreatePeriodicSmartSmsRequest defines a periodic audience.
func (c *SmartClient) CreatePeriodicSmartSmsRequest(ctx context.Context, r CreatePeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreatePeriodic, r)
}

// CreateWelcomePeriodicSmartSmsRequest (inferred, undocumented).
func (c *SmartClient) CreateWelcomePeriodicSmartSmsRequest(ctx context.Context, r CreateWelcomePeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateWelcomePeriodic, r)
}

// CreateClubPeriodicSmartSmsRequest (inferred, undocumented).
func (c *SmartClient) CreateClubPeriodicSmartSmsRequest(ctx context.Context, r CreateClubPeriodicSmartSmsRequest) (*CreateSmartRequestResponse, error) {
	return c.create(ctx, epCreateClubPeriodic, r)
}

// DeleteSmartSmsRequest deletes a request (simple or periodic).
func (c *SmartClient) DeleteSmartSmsRequest(ctx context.Context, id int64) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epDeleteRequest, nil, IDRequest{ID: id})
}

// UpdatePeriodicSmartSmsRequestActivation pauses or resumes a periodic
// request (code 63 when it is not a periodic request in an active or
// inactive state).
func (c *SmartClient) UpdatePeriodicSmartSmsRequestActivation(ctx context.Context, r ActivationRequest) (*ActivationResponse, error) {
	return callObj[ActivationResponse](ctx, c.t, epActivation, nil, r)
}

// GetSmartSmsRequestByID returns a request with its per-operator audience
// counts and prices.
func (c *SmartClient) GetSmartSmsRequestByID(ctx context.Context, id int64) (*GetSmartRequestResponse, error) {
	return callObj[GetSmartRequestResponse](ctx, c.t, epGetRequest, idQuery("smartSmsRequestId", id), nil)
}

// GetCurrentOrganizationSmartSmsRequests lists requests.
func (c *SmartClient) GetCurrentOrganizationSmartSmsRequests(ctx context.Context) ([]SmartRequestSummary, error) {
	return callList[SmartRequestSummary](ctx, c.t, epListRequests, nil, nil)
}

// SendSimpleSmartSms sends once to (part of) a completed request's
// audience on one operator.
func (c *SmartClient) SendSimpleSmartSms(ctx context.Context, r SendSimpleSmartSmsRequest) (*SendSimpleSmartSmsResponse, error) {
	return callObj[SendSimpleSmartSmsResponse](ctx, c.t, epSendSimple, nil, r)
}

// SendPercentagePeriodicSmartSms starts a percentage campaign.
func (c *SmartClient) SendPercentagePeriodicSmartSms(ctx context.Context, r SendPercentagePeriodicRequest) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epSendPercentage, nil, r)
}

// SendCountPeriodicSmartSms starts a count campaign.
func (c *SmartClient) SendCountPeriodicSmartSms(ctx context.Context, r SendCountPeriodicRequest) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epSendCount, nil, r)
}

// UpdatePercentagePeriodicSmartSms changes a running campaign (and may
// switch it to percentage).
func (c *SmartClient) UpdatePercentagePeriodicSmartSms(ctx context.Context, r UpdatePercentagePeriodicRequest) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epUpdatePercentage, nil, r)
}

// UpdateCountPeriodicSmartSms changes a running campaign (and may switch it
// to count).
func (c *SmartClient) UpdateCountPeriodicSmartSms(ctx context.Context, r UpdateCountPeriodicRequest) (*MessageResult, error) {
	return callObj[MessageResult](ctx, c.t, epUpdateCount, nil, r)
}

// GetPeriodicSmartSmsStatistics aggregates a request by delivery status and
// operator.
func (c *SmartClient) GetPeriodicSmartSmsStatistics(ctx context.Context, requestID int64) ([]SendStatistic, error) {
	return callList[SendStatistic](ctx, c.t, epPeriodicStats, idQuery("SmartSmsRequestId", requestID), nil)
}

// GetSmartSmsRequestDailyStatistics aggregates a request per day.
func (c *SmartClient) GetSmartSmsRequestDailyStatistics(ctx context.Context, requestID int64, from, to JalaliDate) ([]SendStatistic, error) {
	q := idQuery("SmartSmsRequestId", requestID)
	if s := from.String(); s != "" {
		q.Set("StartDateTime", s)
	}
	if s := to.String(); s != "" {
		q.Set("EndDateTime", s)
	}
	return callList[SendStatistic](ctx, c.t, epDailyStats, q, nil)
}

// GetSmartSmsFinancialStatistics returns total, refunded (undelivered) and
// pure price of a request.
func (c *SmartClient) GetSmartSmsFinancialStatistics(ctx context.Context, requestID int64) (*FinancialResponse, error) {
	return callObj[FinancialResponse](ctx, c.t, epFinancialStats, idQuery("smartSmsRequestId", requestID), nil)
}

// GetSmartOutboxMessageAggregatedStatistics aggregates one send
// (scheduledMessageId). The guide does not say whether the answer is a
// bare array, one object or a wrapped list; all three are accepted.
func (c *SmartClient) GetSmartOutboxMessageAggregatedStatistics(ctx context.Context, scheduledMessageID int64) ([]SendStatistic, error) {
	var raw json.RawMessage
	if err := c.t.call(ctx, epOutboxStats, idQuery("scheduledMessageId", scheduledMessageID), nil, &raw); err != nil {
		return nil, err
	}
	stats, err := decodeStatistics(raw)
	if err != nil {
		return nil, badResponse(epOutboxStats, http.StatusOK, err)
	}
	return stats, nil
}

// decodeStatistics accepts [stat...], {stat}, or {"data"|"items"|"result":
// [stat...] | {stat}}.
func decodeStatistics(raw json.RawMessage) ([]SendStatistic, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty statistics")
	}
	if raw[0] == '[' {
		var out []SendStatistic
		err := json.Unmarshal(raw, &out)
		return out, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	for _, k := range []string{"data", "items", "result"} {
		if v, ok := m[k]; ok && len(bytes.TrimSpace(v)) > 0 && string(v) != "null" {
			return decodeStatistics(v)
		}
	}
	if _, ok := m["smsCount"]; !ok {
		return nil, nil // statusCode 0 with no rows
	}
	var one SendStatistic
	if err := json.Unmarshal(raw, &one); err != nil {
		return nil, err
	}
	return []SendStatistic{one}, nil
}

// GetDeviceBrands lists device brands.
func (c *SmartClient) GetDeviceBrands(ctx context.Context) ([]LookupItem, error) {
	return callList[LookupItem](ctx, c.t, epDeviceBrands, nil, nil)
}

// GetDeviceTypes lists device types.
func (c *SmartClient) GetDeviceTypes(ctx context.Context) ([]LookupItem, error) {
	return callList[LookupItem](ctx, c.t, epDeviceTypes, nil, nil)
}

// GetProvinces lists provinces.
func (c *SmartClient) GetProvinces(ctx context.Context) ([]LookupItem, error) {
	return callList[LookupItem](ctx, c.t, epProvinces, nil, nil)
}

// GetCities lists a province's cities.
func (c *SmartClient) GetCities(ctx context.Context, provinceID int64) ([]LookupItem, error) {
	return callList[LookupItem](ctx, c.t, epCities, idQuery("ProvinceId", provinceID), nil)
}

// GetAirports lists airports.
func (c *SmartClient) GetAirports(ctx context.Context) ([]LookupItem, error) {
	return callList[LookupItem](ctx, c.t, epAirports, nil, nil)
}

// CheckPolygonCells validates polygons per operator (code 25 on failure).
func (c *SmartClient) CheckPolygonCells(ctx context.Context, r PolygonCheckRequest) (*PolygonCheckResponse, error) {
	return callObj[PolygonCheckResponse](ctx, c.t, epCheckPolygonCells, nil, r)
}

// GetSmartSmsPrivateNumbersByOperator returns the raw answer (undocumented).
func (c *SmartClient) GetSmartSmsPrivateNumbersByOperator(ctx context.Context, operator Operator) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.t.call(ctx, epSmartPrivateNumbers, url.Values{"operator": {strconv.Itoa(int(operator))}}, nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// SmartAdapter is the KindPishgamSmart adapter. It implements
// providers.Adapter and providers.HealthChecker only (SmartSMS has no
// recipients, so no SMSProvider); the SmartSMS module reaches the typed
// client through Smart().
type SmartAdapter struct {
	accountID string
	api       *SmartClient
}

var _ providers.HealthChecker = (*SmartAdapter)(nil)

// NewSmartAdapter builds the adapter for one account. It does no I/O.
func NewSmartAdapter(accountID string, cfg Config, token string, deps providers.FactoryDeps) *SmartAdapter {
	_, log := depsOrDefaults(deps)
	log = log.With("provider", string(providers.KindPishgamSmart), "provider_account", accountID)
	return &SmartAdapter{
		accountID: accountID,
		api:       NewSmartClient(ClientOptions{BaseURL: cfg.BaseURL, Token: token, HTTPClient: deps.HTTPClient, Timeout: cfg.Timeout(), Log: log}),
	}
}

// Kind implements providers.Adapter.
func (a *SmartAdapter) Kind() providers.Kind { return providers.KindPishgamSmart }

// Smart returns the typed SmartSMS client bound to this account.
func (a *SmartAdapter) Smart() SmartAPI { return a.api }

// Health implements providers.HealthChecker with
// GetCurrentOrganizationSmartSmsCampaigns: an organization-scoped read
// that checks the token, the IP and SmartSMS access in one cheap call.
func (a *SmartAdapter) Health(ctx context.Context) error {
	if _, err := a.api.GetCurrentOrganizationSmartSmsCampaigns(ctx); err != nil {
		return providers.AsError(err)
	}
	return nil
}
