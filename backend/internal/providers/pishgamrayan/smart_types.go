package pishgamrayan

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Wire types of the SmartSMS guide (API 2.8). Field tags are the guide's
// JSON names exactly (including "numberprefixes" in lower case). Times are
// Jalali in Tehran (JalaliTime); response times are kept raw (ParseTime).

// Operator is the SmartSMS mobile operator enum (also used by
// statistics). It is unrelated to msisdn.Operator.
type Operator int

const (
	OperatorMCI      Operator = 1 // همراه اول
	OperatorIrancell Operator = 2 // ایرانسل
	OperatorRightel  Operator = 3 // رایتل
)

// Valid reports whether o is a documented operator.
func (o Operator) Valid() bool { return o >= OperatorMCI && o <= OperatorRightel }

// SmartGender is the SmartSMS gender filter (0 male, 1 female) — not the
// TTS or AddContact enum.
type SmartGender int

const (
	SmartMale   SmartGender = 0
	SmartFemale SmartGender = 1
)

// ResidenceState filters by residence in the area (0 resident, 1 guest, 2
// all).
type ResidenceState int

const (
	ResidenceResident ResidenceState = 0
	ResidenceGuest    ResidenceState = 1
	ResidenceAll      ResidenceState = 2
)

// EmploymentStatus filters by work place (0 works in the area, 1 lives in
// the area, 2 all).
type EmploymentStatus int

const (
	EmploymentWorksInArea EmploymentStatus = 0
	EmploymentLivesInArea EmploymentStatus = 1
	EmploymentAll         EmploymentStatus = 2
)

// PassengerState filters travellers (0 resident of the province, 1
// traveller from another province, 2 all).
type PassengerState int

const (
	PassengerResident  PassengerState = 0
	PassengerTraveller PassengerState = 1
	PassengerAll       PassengerState = 2
)

// ClubOperation is CreateClubSmartSmsRequest.operationType.
type ClubOperation int

const (
	ClubOnlyMembers      ClubOperation = 0 // ExistInClub: send only to club members
	ClubAllExceptMembers ClubOperation = 1 // NotExistInClub: everyone in the area except members
)

// PeriodType is the unit of PeriodValue (1 minute, 2 hour).
type PeriodType int

const (
	PeriodMinute PeriodType = 1
	PeriodHour   PeriodType = 2
)

// SmartRequestStatus is smartSmsRequestStatus / result.status ("کدهای
// وضعیت درخواست هوشمند").
type SmartRequestStatus int

const (
	SmartCompleted          SmartRequestStatus = 0 // تکمیل شده: audience ready, SendSimpleSmartSms allowed
	SmartPending            SmartRequestStatus = 1 // در انتظار
	SmartFailed             SmartRequestStatus = 2 // ناموفق
	SmartForbidden          SmartRequestStatus = 3 // غیرمجاز
	SmartExpired            SmartRequestStatus = 4 // منقضی شده
	SmartRunning            SmartRequestStatus = 5 // در حال اجرا (campaign)
	SmartStopped            SmartRequestStatus = 6 // متوقف شده (campaign)
	SmartPartiallyCompleted SmartRequestStatus = 7 // بخشی از درخواست تکمیل شده است
	SmartFinished           SmartRequestStatus = 8 // تمام شده (campaign)
)

// Final reports whether the status will not change any more without our
// action (failed, forbidden, expired, finished).
func (s SmartRequestStatus) Final() bool {
	switch s {
	case SmartFailed, SmartForbidden, SmartExpired, SmartFinished:
		return true
	}
	return false
}

// SendStatus is statisticsSendStatus ("کدهای وضعیت تحویل گیرندگان").
type SendStatus int

const (
	SendDelivered     SendStatus = 1 // رسیده به گوشی
	SendUndelivered   SendStatus = 2 // نرسیده به گوشی
	SendSentToTelecom SendStatus = 3 // ارسال شده به مخابرات
	SendNotSent       SendStatus = 4 // نرسیده به مخابرات
	SendBlacklisted   SendStatus = 5 // لیست سیاه
	SendInvalidSender SendStatus = 6 // خط ارسال کننده نامعتبر
)

// Point is a polygon vertex as the guide sends it: [longitude, latitude]
// (e.g. [51.3753, 35.7448] in Tehran).
type Point [2]float64

// LngLat builds a Point.
func LngLat(lng, lat float64) Point { return Point{lng, lat} }

// Lng returns the longitude.
func (p Point) Lng() float64 { return p[0] }

// Lat returns the latitude.
func (p Point) Lat() float64 { return p[1] }

// Polygon is a closed ring of points.
type Polygon []Point

// Validate checks the ring has at least three distinct vertices and valid
// coordinates (it does not require the first point to be repeated).
func (pg Polygon) Validate() error {
	distinct := map[Point]bool{}
	for _, p := range pg {
		if p.Lng() < -180 || p.Lng() > 180 || p.Lat() < -90 || p.Lat() > 90 {
			return fmt.Errorf("point %v out of range ([lng, lat])", p)
		}
		distinct[p] = true
	}
	if len(distinct) < 3 {
		return errors.New("a polygon needs at least 3 distinct points")
	}
	return nil
}

// Guide limits of SmartSMS requests.
const (
	SmartMaxWindow         = 11 * time.Hour // endDatetime - startDatetime
	SmartMinAge            = 18
	SmartMaxNumberPrefixes = 3
	SmartMaxClubNumbers    = 100 // AddNumbersToSmartSmsClub (code 60)
	SmartMinPeriod         = 10 * time.Minute
	SmartMaxPeriod         = 11 * time.Hour
	SmartMinClubSize       = 500 // members needed when a club request is created
)

// AudienceFilters are the optional filters of
// CreateSmartSmsRequestBaseModel.
type AudienceFilters struct {
	FromAge            int               `json:"fromAge,omitempty"` // >= 18
	ToAge              int               `json:"toAge,omitempty"`
	Gender             []SmartGender     `json:"gender,omitempty"`
	DeviceType         []int64           `json:"deviceType,omitempty"`  // GetDeviceTypes ids
	DeviceBrand        []int64           `json:"deviceBrand,omitempty"` // GetDeviceBrands ids
	ResidenceProvinces []int64           `json:"residenceProvinces,omitempty"`
	ResidenceState     *ResidenceState   `json:"residenceState,omitempty"`
	EmploymentStatus   *EmploymentStatus `json:"employmentStatus,omitempty"`
	PassengerState     *PassengerState   `json:"passengerState,omitempty"`
	// NumberPrefixes: up to 3 prefixes of 4–8 digits starting with 98. The
	// guide types the field as a single string; we send them comma
	// separated (unconfirmed, see docs/handoff/pishgamrayan.md). Use
	// JoinPrefixes.
	NumberPrefixes string `json:"numberprefixes,omitempty"`
}

// JoinPrefixes renders number prefixes for AudienceFilters.NumberPrefixes.
func JoinPrefixes(prefixes ...string) string { return strings.Join(prefixes, ",") }

// Validate checks the documented limits.
func (f AudienceFilters) Validate() error {
	if f.FromAge != 0 && f.FromAge < SmartMinAge {
		return fmt.Errorf("fromAge must be at least %d", SmartMinAge)
	}
	if f.ToAge != 0 && f.ToAge < max(f.FromAge, SmartMinAge) {
		return errors.New("toAge must be at least fromAge (and 18)")
	}
	if f.NumberPrefixes != "" {
		ps := strings.Split(f.NumberPrefixes, ",")
		if len(ps) > SmartMaxNumberPrefixes {
			return fmt.Errorf("at most %d number prefixes", SmartMaxNumberPrefixes)
		}
		for _, p := range ps {
			p = strings.TrimSpace(p)
			if len(p) < 4 || len(p) > 8 || !strings.HasPrefix(p, "98") || strings.Trim(p, "0123456789") != "" {
				return errors.New("number prefixes must be 4–8 digits starting with 98")
			}
		}
	}
	return nil
}

func validOperators(ops []Operator) error {
	if len(ops) == 0 {
		return errors.New("operators must not be empty")
	}
	for _, o := range ops {
		if !o.Valid() {
			return fmt.Errorf("unknown operator %d", o)
		}
	}
	return nil
}

func validPolygons(ps []Polygon) error {
	if len(ps) == 0 {
		return errors.New("polygons must not be empty")
	}
	for i, p := range ps {
		if err := p.Validate(); err != nil {
			return fmt.Errorf("polygon %d: %w", i, err)
		}
	}
	return nil
}

// SmartRequestBase is CreateSmartSmsRequestBaseModel: title (unique),
// target operators, polygons and filters.
type SmartRequestBase struct {
	Title     string     `json:"title"`
	Operators []Operator `json:"operators"`
	Polygons  []Polygon  `json:"polygons"`
	AudienceFilters
}

// Validate checks the documented limits.
func (b SmartRequestBase) Validate() error {
	if strings.TrimSpace(b.Title) == "" {
		return errors.New("title is required")
	}
	if err := validOperators(b.Operators); err != nil {
		return err
	}
	if err := validPolygons(b.Polygons); err != nil {
		return err
	}
	return b.AudienceFilters.Validate()
}

// SmartWindow is the time range in which the audience is observed (at most
// 11 hours).
type SmartWindow struct {
	StartDatetime JalaliTime `json:"startDatetime"`
	EndDatetime   JalaliTime `json:"endDatetime"`
}

// Validate checks start < end <= start + 11h.
func (w SmartWindow) Validate() error {
	if w.StartDatetime.IsZero() || w.EndDatetime.IsZero() || !w.EndDatetime.After(w.StartDatetime.Time) {
		return errors.New("startDatetime must be before endDatetime")
	}
	if w.EndDatetime.Sub(w.StartDatetime.Time) > SmartMaxWindow {
		return fmt.Errorf("window longer than %s", SmartMaxWindow)
	}
	return nil
}

// GrayList ties a welcome/club request to a gray list (campaign): a number
// that received the message is not messaged again for GrayListExpireDate
// hours.
type GrayList struct {
	CampaignID         int64 `json:"campaignId"`
	GrayListExpireDate int   `json:"grayListExpireDate"` // hours (despite the name)
}

// CreateSimpleSmartSmsRequest (POST /SmartSms/CreateSimpleSmartSmsRequest).
type CreateSimpleSmartSmsRequest struct {
	SmartRequestBase
	SmartWindow
}

// Validate checks the documented limits.
func (r CreateSimpleSmartSmsRequest) Validate() error {
	return errors.Join(r.SmartRequestBase.Validate(), r.SmartWindow.Validate())
}

// CreateWelcomeSmartSmsRequest (POST /SmartSms/CreateWelcomeSmartSmsRequest).
type CreateWelcomeSmartSmsRequest struct {
	SmartRequestBase
	SmartWindow
	GrayList
}

// CreateWelcomeSmartSmsRequestWithCellList is the welcome request with
// telecom cell ids instead of polygons.
type CreateWelcomeSmartSmsRequestWithCellList struct {
	Title     string     `json:"title"`
	Operators []Operator `json:"operators"`
	CellList  []int64    `json:"cellList"`
	AudienceFilters
	SmartWindow
	GrayList
}

// CreateClubSmartSmsRequest filters the audience by club membership
// (needs at least SmartMinClubSize members when created).
type CreateClubSmartSmsRequest struct {
	SmartRequestBase
	SmartWindow
	SmartSmsClubID int64         `json:"smartSmsClubId"`
	OperationType  ClubOperation `json:"operationType"`
	GrayList
}

// CityProvinceFilters are the filters the city/province/airport welcome
// requests accept.
type CityProvinceFilters struct {
	ResidenceProvinces []int64         `json:"residenceProvinces,omitempty"`
	ResidenceState     *ResidenceState `json:"residenceState,omitempty"`
}

// CreateWelcomeCitySmartSmsRequest welcomes people entering cities.
type CreateWelcomeCitySmartSmsRequest struct {
	Title     string     `json:"title"`
	Operators []Operator `json:"operators"`
	SmartWindow
	Cities []int64 `json:"cities"` // GetCities ids
	GrayList
	CityProvinceFilters
}

// CreateWelcomeProvinceSmartSmsRequest welcomes people entering provinces.
type CreateWelcomeProvinceSmartSmsRequest struct {
	Title     string     `json:"title"`
	Operators []Operator `json:"operators"`
	SmartWindow
	Provinces []int64 `json:"provinces"` // GetProvinces ids
	GrayList
	CityProvinceFilters
}

// CreateWelcomeAirportSmartSmsRequest welcomes travellers at an airport.
type CreateWelcomeAirportSmartSmsRequest struct {
	Title     string     `json:"title"`
	Operators []Operator `json:"operators"`
	SmartWindow
	TargetAirportID int64 `json:"targetAirportId"` // GetAirports id
	GrayList
	CityProvinceFilters
}

// CreatePeriodicSmartSmsRequest defines a periodic (campaign) audience:
// the base model without a window; scheduling comes with Send*Periodic.
type CreatePeriodicSmartSmsRequest struct {
	SmartRequestBase
}

// CreateWelcomePeriodicSmartSmsRequest and CreateClubPeriodicSmartSmsRequest
// are named by the guide ("combinations of the base models") but not
// documented; their shapes here are inferred and unconfirmed.
type CreateWelcomePeriodicSmartSmsRequest struct {
	SmartRequestBase
	GrayList
}

// CreateClubPeriodicSmartSmsRequest: see CreateWelcomePeriodicSmartSmsRequest.
type CreateClubPeriodicSmartSmsRequest struct {
	SmartRequestBase
	SmartSmsClubID int64         `json:"smartSmsClubId"`
	OperationType  ClubOperation `json:"operationType"`
	GrayList
}

// OperatorResult is one per-operator outcome of a create.
type OperatorResult struct {
	IsSuccessful bool     `json:"isSuccessful"`
	Operator     Operator `json:"operator"`
	Message      string   `json:"message"`
}

// CreateSmartRequestResponse is CreateSmartSmsRequestDto (and
// CreatePeriodicSmartSmsRequestResult, which lacks items).
type CreateSmartRequestResponse struct {
	StatusCode        StatusCode       `json:"statusCode"`
	SmartSmsRequestID int64            `json:"smartSmsRequestId"`
	Message           string           `json:"message"`
	Items             []OperatorResult `json:"items"`
	ValidationErrors  json.RawMessage  `json:"validationErrors,omitempty"`
}

// IDRequest is the {id} body of Refresh and the Delete methods.
type IDRequest struct {
	ID int64 `json:"id"`
}

// RefreshResponse is RefreshSmartSmsRequest's answer.
type RefreshResponse struct {
	StatusCode            StatusCode         `json:"statusCode"`
	SmartSmsRequestStatus SmartRequestStatus `json:"smartSmsRequestStatus"`
	Message               string             `json:"message"`
}

// SmartRequestRecipient is one per-operator audience part of a request.
// Prices are per message part, in rial (unconfirmed unit).
type SmartRequestRecipient struct {
	ID           int64           `json:"id"`
	Operator     Operator        `json:"operator"`
	Count        int64           `json:"count"`
	PersianPrice int64           `json:"persianPrice"`
	EnglishPrice int64           `json:"englishPrice"`
	Coordinates  json.RawMessage `json:"coordinates,omitempty"`
}

// Polygon decodes Coordinates as a ring of [lng, lat] points.
func (r SmartRequestRecipient) Polygon() (Polygon, error) {
	var p Polygon
	if len(r.Coordinates) == 0 || string(r.Coordinates) == "null" {
		return nil, nil
	}
	err := json.Unmarshal(r.Coordinates, &p)
	return p, err
}

// SmartRequestDetail is GetSmartSmsRequestByIdDto.result.
type SmartRequestDetail struct {
	Status     SmartRequestStatus      `json:"status"`
	ExpireDate string                  `json:"expireDate"` // Jalali, ParseTime
	Recipients []SmartRequestRecipient `json:"recipients"`
}

// GetSmartRequestResponse is GetSmartSmsRequestByIdDto.
type GetSmartRequestResponse struct {
	StatusCode StatusCode         `json:"statusCode"`
	Message    string             `json:"message"`
	Result     SmartRequestDetail `json:"result"`
}

// SmartRequestSummary is one entry of GetCurrentOrganizationSmartSmsRequests.
type SmartRequestSummary struct {
	ID         int64              `json:"id"`
	Title      string             `json:"title"`
	Status     SmartRequestStatus `json:"status"`
	IsPeriodic bool               `json:"isPeriodic"`
}

// MessageResult is the {statusCode, message} answer of deletes, periodic
// sends and updates.
type MessageResult struct {
	StatusCode       StatusCode      `json:"statusCode"`
	Message          string          `json:"message"`
	ValidationErrors json.RawMessage `json:"validationErrors,omitempty"`
}

// ActivationRequest is UpdatePeriodicSmartSmsRequestActivationRequest.
type ActivationRequest struct {
	SmartSmsRequestID int64 `json:"smartSmsRequestId"`
	IsActive          bool  `json:"isActive"`
}

// ActivationResponse carries the request's new status.
type ActivationResponse struct {
	StatusCode            StatusCode         `json:"statusCode"`
	SmartSmsRequestStatus SmartRequestStatus `json:"smartSmsRequestStatus"`
}

// SmartRecipientRange selects count audience members of one recipients
// entry (SmartRequestRecipient.ID) starting at FromIndex (1-based in the
// guide's sample), e.g. the first 500 for an A/B test.
type SmartRecipientRange struct {
	ID        int64 `json:"id"`
	FromIndex int64 `json:"fromIndex"`
	Count     int64 `json:"count"`
}

// SendSimpleSmartSmsRequest sends once to a completed request's audience
// on one operator.
type SendSimpleSmartSmsRequest struct {
	SmartSmsRequestID int64                 `json:"smartSmsRequestId"`
	SmsBody           string                `json:"smsBody"`
	PrivateNumber     string                `json:"privateNumber"`
	SendDateTime      JalaliTime            `json:"sendDateTime"`
	Operator          Operator              `json:"operator"`
	Recipients        []SmartRecipientRange `json:"recipients"`
}

// SendSimpleSmartSmsResponse carries the outbox id used for statistics.
type SendSimpleSmartSmsResponse struct {
	StatusCode         StatusCode      `json:"statusCode"`
	Message            string          `json:"message"`
	ScheduledMessageID int64           `json:"scheduledMessageId"`
	ValidationErrors   json.RawMessage `json:"validationErrors,omitempty"`
}

// PeriodicSchedule is the part of SendPeriodicSmartSmsBaseModel shared by
// the periodic send and update methods. PeriodValue × PeriodType must be
// 10 minutes .. 11 hours; StartTimeAtDay/EndTimeAtDay are "HH:MM:SS".
type PeriodicSchedule struct {
	SmartSmsRequestID                  int64      `json:"smartSmsRequestId"`
	PeriodEnd                          JalaliTime `json:"periodEnd"`
	PeriodType                         PeriodType `json:"periodType"`
	PeriodValue                        int        `json:"periodValue"`
	SmsBody                            string     `json:"smsBody"`
	PrivateNumber                      string     `json:"privateNumber"`
	StartTimeAtDay                     string     `json:"startTimeAtDay,omitempty"`
	EndTimeAtDay                       string     `json:"endTimeAtDay,omitempty"`
	MaxSendCount                       int64      `json:"maxSendCount,omitempty"`
	MaxDailySendCount                  int64      `json:"maxDailySendCount,omitempty"`
	ContinueSendIfAnyOperatorHaveError *bool      `json:"continueSendIfAnyOperatorHaveError,omitempty"`
}

// Period returns PeriodValue in PeriodType units.
func (s PeriodicSchedule) Period() time.Duration {
	switch s.PeriodType {
	case PeriodMinute:
		return time.Duration(s.PeriodValue) * time.Minute
	case PeriodHour:
		return time.Duration(s.PeriodValue) * time.Hour
	}
	return 0
}

// Validate checks the documented limits.
func (s PeriodicSchedule) Validate() error {
	if p := s.Period(); p < SmartMinPeriod || p > SmartMaxPeriod {
		return fmt.Errorf("period must be %s..%s", SmartMinPeriod, SmartMaxPeriod)
	}
	for _, t := range []string{s.StartTimeAtDay, s.EndTimeAtDay} {
		if t == "" {
			continue
		}
		if _, err := time.Parse(time.TimeOnly, t); err != nil {
			return fmt.Errorf("time of day %q is not HH:MM:SS", t)
		}
	}
	if strings.TrimSpace(s.SmsBody) == "" || s.PrivateNumber == "" {
		return errors.New("smsBody and privateNumber are required")
	}
	return nil
}

// SendPercentagePeriodicRequest (POST /SmartSms/SendPercentagePeriodicSmartSms)
// sends SendPercent % of the new audience each period.
type SendPercentagePeriodicRequest struct {
	PeriodicSchedule
	PeriodStart JalaliTime `json:"periodStart"`
	Operators   []Operator `json:"operators,omitempty"`
	SendPercent int        `json:"sendPercent"`
}

// SendCountPeriodicRequest (POST /SmartSms/SendCountPeriodicSmartSms)
// sends SendCount audience members each period.
type SendCountPeriodicRequest struct {
	PeriodicSchedule
	PeriodStart JalaliTime `json:"periodStart"`
	Operators   []Operator `json:"operators,omitempty"`
	SendCount   int64      `json:"sendCount"`
}

// UpdatePercentagePeriodicRequest (PUT
// /SmartSms/UpdatePercentagePeriodicSmartSms): the send parameters without
// periodStart and operators. Either update method may switch a campaign
// between percentage and count.
type UpdatePercentagePeriodicRequest struct {
	PeriodicSchedule
	SendPercent int `json:"sendPercent"`
}

// UpdateCountPeriodicRequest (PUT /SmartSms/UpdateCountPeriodicSmartSms).
type UpdateCountPeriodicRequest struct {
	PeriodicSchedule
	SendCount int64 `json:"sendCount"`
}

// SendStatistic is one aggregate row of the statistics methods.
type SendStatistic struct {
	SmsCount             int64      `json:"smsCount"`
	PartsCount           int64      `json:"partsCount"`
	StatisticsSendStatus SendStatus `json:"statisticsSendStatus"`
	MobileOperator       Operator   `json:"mobileOperator"`
	// StatisticsDateTime is set by GetSmartSmsRequestDailyStatistics only
	// (raw; ParseTime).
	StatisticsDateTime string `json:"statisticsDateTime,omitempty"`
}

// FinancialStatistics settles a request: TotalPrice − RefundedPrice
// (undelivered) = PurePrice.
type FinancialStatistics struct {
	TotalPrice    int64 `json:"totalPrice"`
	RefundedPrice int64 `json:"refundedPrice"`
	PurePrice     int64 `json:"purePrice"`
}

// FinancialResponse is GetSmartSmsFinancialStatistics's answer.
type FinancialResponse struct {
	StatusCode StatusCode          `json:"statusCode"`
	Data       FinancialStatistics `json:"data"`
}

// LookupItem is an {id, name} entry (provinces, cities, airports, device
// brands and types).
type LookupItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// PolygonCheckRequest is CheckPolygonCells's body ("polygon" holds an
// array of polygons, as in the guide).
type PolygonCheckRequest struct {
	MobileOperators []Operator `json:"mobileOperators"`
	Polygon         []Polygon  `json:"polygon"`
}

// PolygonCheck is one operator's verdict.
type PolygonCheck struct {
	MobileOperator Operator `json:"mobileOperator"`
	IsValid        bool     `json:"isValid"`
	IsValidArea    bool     `json:"isValidArea"`
}

// PolygonCheckResponse is CheckPolygonCells's answer.
type PolygonCheckResponse struct {
	StatusCode StatusCode     `json:"statusCode"`
	Message    string         `json:"message"`
	Data       []PolygonCheck `json:"data"`
}

// TitleRequest is the {title} body of the campaign and club creates.
type TitleRequest struct {
	Title string `json:"title"`
}

// OperatorMessage is one entry of operatorsResult. The guide shows the
// operator as a name ("MCI", "Irancell").
type OperatorMessage struct {
	Operator FlexString `json:"operator"`
	Message  string     `json:"message"`
}

// CreateCampaignResponse is CreateSmartSmsCampaignDto.
type CreateCampaignResponse struct {
	StatusCode       StatusCode        `json:"statusCode"`
	CampaignID       int64             `json:"campaignId"`
	OperatorsResult  []OperatorMessage `json:"operatorsResult"`
	ValidationErrors json.RawMessage   `json:"validationErrors,omitempty"`
}

// TitleItem is an {id, title} entry (campaigns, clubs).
type TitleItem struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// CampaignCreateStatus is one operator's gray-list creation state.
type CampaignCreateStatus struct {
	Operator  Operator `json:"operator"`
	IsCreated bool     `json:"isCreated"`
}

// CampaignCreateStatusResponse is GetSmartSmsCampaignStatusInGatewayDto.
type CampaignCreateStatusResponse struct {
	StatusCode StatusCode             `json:"statusCode"`
	Data       []CampaignCreateStatus `json:"data"`
}

// CreateClubResponse is CreateSmartSmsClubDto.
type CreateClubResponse struct {
	StatusCode       StatusCode        `json:"statusCode"`
	ClubID           int64             `json:"clubId"`
	OperatorsResult  []OperatorMessage `json:"operatorsResult"`
	ValidationErrors json.RawMessage   `json:"validationErrors,omitempty"`
}

// AddNumbersRequest is AddNumbersToSmartSmsClubRequest (at most 100
// numbers).
type AddNumbersRequest struct {
	ClubID  int64    `json:"clubId"`
	Numbers []string `json:"numbers"`
}

// ClubAddResult is one operator's result of AddNumbersToSmartSmsClub.
type ClubAddResult struct {
	IsSuccessful bool     `json:"isSuccessful"`
	Operator     Operator `json:"operator"`
	AddedCount   int64    `json:"addedCount"`
	Message      string   `json:"message"`
}

// AddNumbersResponse is AddNumbersToSmartSmsClub's answer.
type AddNumbersResponse struct {
	StatusCode StatusCode      `json:"statusCode"`
	Items      []ClubAddResult `json:"items"`
}
