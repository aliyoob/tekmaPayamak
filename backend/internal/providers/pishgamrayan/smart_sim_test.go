package pishgamrayan

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/providers"
	"tekmapayamak/internal/providers/pishgamrayan/pishgamsim"
)

var milad = Polygon{LngLat(51.3753, 35.7448), LngLat(51.3760, 35.7440), LngLat(51.3745, 35.7432), LngLat(51.3753, 35.7448)}

func window(from time.Time, d time.Duration) SmartWindow {
	return SmartWindow{StartDatetime: At(from), EndDatetime: At(from.Add(d))}
}

func TestSmartOneTimeLifecycle(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	api := e.smart.Smart()
	if err := e.smart.Health(ctx); err != nil {
		t.Fatal(err)
	}

	// Check the area, then define the audience.
	chk, err := api.CheckPolygonCells(ctx, PolygonCheckRequest{MobileOperators: []Operator{OperatorMCI, OperatorIrancell}, Polygon: []Polygon{milad}})
	if err != nil || len(chk.Data) != 2 || !chk.Data[0].IsValid || !chk.Data[1].IsValidArea {
		t.Fatalf("check %+v %v", chk, err)
	}
	e.sim.SetPolygonValid(2, false)
	if chk, _ := api.CheckPolygonCells(ctx, PolygonCheckRequest{MobileOperators: []Operator{OperatorIrancell}, Polygon: []Polygon{milad}}); chk.Data[0].IsValid {
		t.Error("scripted invalid operator")
	}
	if _, err := api.CheckPolygonCells(ctx, PolygonCheckRequest{}); asPE(t, err).Code != "pishgamrayan.25" {
		t.Errorf("empty check: %v", err)
	}

	req := CreateSimpleSmartSmsRequest{
		SmartRequestBase: SmartRequestBase{Title: "برج میلاد", Operators: []Operator{OperatorMCI, OperatorIrancell}, Polygons: []Polygon{milad},
			AudienceFilters: AudienceFilters{FromAge: 25, ToAge: 35, Gender: []SmartGender{SmartMale, SmartFemale}, NumberPrefixes: JoinPrefixes("98912", "98935")}},
		SmartWindow: window(t0, 9*time.Hour),
	}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	created, err := api.CreateSimpleSmartSmsRequest(ctx, req)
	if err != nil || created.SmartSmsRequestID == 0 || len(created.Items) != 2 {
		t.Fatalf("create %+v %v", created, err)
	}
	id := created.SmartSmsRequestID

	// Pending until the provider computed the audience.
	if r, _ := api.RefreshSmartSmsRequest(ctx, id); r.SmartSmsRequestStatus != SmartPending {
		t.Errorf("status %v", r.SmartSmsRequestStatus)
	}
	if _, err := api.SendSimpleSmartSms(ctx, SendSimpleSmartSmsRequest{SmartSmsRequestID: id, SmsBody: "x", PrivateNumber: smsLine, SendDateTime: At(t0), Operator: OperatorMCI,
		Recipients: []SmartRecipientRange{{ID: 1, FromIndex: 1, Count: 1}}}); asPE(t, err).Code != "pishgamrayan.64" {
		t.Errorf("send while pending: %v", err)
	}
	e.clk.Advance(2 * time.Second)
	got, err := api.GetSmartSmsRequestByID(ctx, id)
	if err != nil || got.Result.Status != SmartCompleted || len(got.Result.Recipients) != 2 {
		t.Fatalf("get %+v %v", got, err)
	}
	mci := got.Result.Recipients[0]
	if mci.Operator != OperatorMCI || mci.Count == 0 || mci.PersianPrice != 500 || mci.EnglishPrice != 1200 {
		t.Errorf("recipient %+v", mci)
	}
	if pg, err := mci.Polygon(); err != nil || len(pg) != 4 {
		t.Errorf("coordinates %v %v", pg, err)
	}
	if exp, err := ParseTime(got.Result.ExpireDate); err != nil || !exp.Equal(t0.Add(24*time.Hour)) {
		t.Errorf("expireDate %q", got.Result.ExpireDate)
	}

	// Quote: count × parts × price; send the first 500 (A/B test).
	before := e.sim.Credit()
	sent, err := api.SendSimpleSmartSms(ctx, SendSimpleSmartSmsRequest{SmartSmsRequestID: id, SmsBody: "تخفیف ویژه برج میلاد", PrivateNumber: smsLine,
		SendDateTime: At(t0.Add(time.Hour)), Operator: OperatorMCI, Recipients: []SmartRecipientRange{{ID: mci.ID, FromIndex: 1, Count: 500}}})
	if err != nil || sent.ScheduledMessageID == 0 {
		t.Fatalf("send %+v %v", sent, err)
	}
	if spent := before - e.sim.Credit(); spent != 500*1*500 {
		t.Errorf("charged %d, want 500 × 1 part × 500", spent)
	}
	// Errors of the send.
	for name, r := range map[string]SendSimpleSmartSmsRequest{
		"65 operator not in request": {SmartSmsRequestID: id, SmsBody: "x", PrivateNumber: smsLine, SendDateTime: At(t0), Operator: OperatorRightel, Recipients: []SmartRecipientRange{{ID: 3, FromIndex: 1, Count: 1}}},
		"61 range beyond audience":   {SmartSmsRequestID: id, SmsBody: "x", PrivateNumber: smsLine, SendDateTime: At(t0), Operator: OperatorMCI, Recipients: []SmartRecipientRange{{ID: mci.ID, FromIndex: mci.Count, Count: 2}}},
		"63 unknown request":         {SmartSmsRequestID: 1, SmsBody: "x", PrivateNumber: smsLine, SendDateTime: At(t0), Operator: OperatorMCI},
		"17 unknown line":            {SmartSmsRequestID: id, SmsBody: "x", PrivateNumber: "123", SendDateTime: At(t0), Operator: OperatorMCI, Recipients: []SmartRecipientRange{{ID: mci.ID, FromIndex: 1, Count: 1}}},
		"5 filtered":                 {SmartSmsRequestID: id, SmsBody: "filteredword", PrivateNumber: smsLine, SendDateTime: At(t0), Operator: OperatorMCI, Recipients: []SmartRecipientRange{{ID: mci.ID, FromIndex: 1, Count: 1}}},
	} {
		_, err := api.SendSimpleSmartSms(ctx, r)
		if want := "pishgamrayan." + strings.Fields(name)[0]; asPE(t, err).Code != want {
			t.Errorf("%s: %v", name, err)
		}
	}

	// Statistics and settlement.
	stats, err := api.GetSmartOutboxMessageAggregatedStatistics(ctx, sent.ScheduledMessageID)
	if err != nil || len(stats) != 1 || stats[0].StatisticsSendStatus != SendSentToTelecom {
		t.Errorf("outbox before delivery %+v %v", stats, err)
	}
	e.clk.Advance(5 * time.Second)
	stats, _ = api.GetSmartOutboxMessageAggregatedStatistics(ctx, sent.ScheduledMessageID)
	var total int64
	for _, s := range stats {
		total += s.SmsCount
	}
	if total != 500 || stats[0].StatisticsSendStatus != SendDelivered || stats[0].SmsCount != 450 {
		t.Errorf("outbox %+v", stats)
	}
	fin, err := api.GetSmartSmsFinancialStatistics(ctx, id)
	if err != nil || fin.Data.TotalPrice != 250000 || fin.Data.RefundedPrice != 40*500 || fin.Data.PurePrice != fin.Data.TotalPrice-fin.Data.RefundedPrice {
		t.Errorf("financial %+v %v", fin, err)
	}
	daily, err := api.GetSmartSmsRequestDailyStatistics(ctx, id, JalaliDate{t0}, JalaliDate{t0})
	if err != nil || len(daily) == 0 || daily[0].StatisticsDateTime != "1405/09/10" {
		t.Errorf("daily %+v %v", daily, err)
	}
	if none, _ := api.GetSmartSmsRequestDailyStatistics(ctx, id, JalaliDate{t0.Add(48 * time.Hour)}, JalaliDate{}); len(none) != 0 {
		t.Errorf("daily after %+v", none)
	}
	list, err := api.GetCurrentOrganizationSmartSmsRequests(ctx)
	if err != nil || len(list) != 1 || list[0].ID != id || list[0].IsPeriodic {
		t.Errorf("list %+v %v", list, err)
	}
	if _, err := api.DeleteSmartSmsRequest(ctx, id); err != nil {
		t.Error(err)
	}
	if _, err := api.GetSmartSmsRequestByID(ctx, id); asPE(t, err).Code != "pishgamrayan.63" {
		t.Errorf("deleted: %v", err)
	}
}

func TestSmartCreateValidation(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	api := e.smart.Smart()
	base := SmartRequestBase{Title: "a", Operators: []Operator{OperatorMCI}, Polygons: []Polygon{milad}}

	cases := []struct {
		name string
		req  CreateSimpleSmartSmsRequest
		code string
	}{
		{"window over 11h", CreateSimpleSmartSmsRequest{base, window(t0, 12*time.Hour)}, "pishgamrayan.61"},
		{"under 18", CreateSimpleSmartSmsRequest{SmartRequestBase{Title: "b", Operators: base.Operators, Polygons: base.Polygons, AudienceFilters: AudienceFilters{FromAge: 16}}, window(t0, time.Hour)}, "pishgamrayan.61"},
		{"four prefixes", CreateSimpleSmartSmsRequest{SmartRequestBase{Title: "c", Operators: base.Operators, Polygons: base.Polygons, AudienceFilters: AudienceFilters{NumberPrefixes: JoinPrefixes("9891", "9892", "9893", "9894")}}, window(t0, time.Hour)}, "pishgamrayan.61"},
		{"polygon outside Iran", CreateSimpleSmartSmsRequest{SmartRequestBase{Title: "d", Operators: base.Operators, Polygons: []Polygon{{LngLat(2.35, 48.85), LngLat(2.36, 48.85), LngLat(2.35, 48.86)}}}, window(t0, time.Hour)}, "pishgamrayan.61"},
		{"unknown operator", CreateSimpleSmartSmsRequest{SmartRequestBase{Title: "e", Operators: []Operator{7}, Polygons: base.Polygons}, window(t0, time.Hour)}, "pishgamrayan.65"},
	}
	for _, tc := range cases {
		_, err := api.CreateSimpleSmartSmsRequest(ctx, tc.req)
		pe := asPE(t, err)
		if pe.Code != tc.code || pe.Class != providers.ClassPermanent {
			t.Errorf("%s: %+v", tc.name, pe)
		}
		if tc.code == "pishgamrayan.61" && len(ValidationErrorsOf(err)) == 0 {
			t.Errorf("%s: no validation errors", tc.name)
		}
		// The area check is the provider's (Validate only checks ranges).
		if tc.name != "polygon outside Iran" && tc.req.Validate() == nil {
			t.Errorf("%s: Validate accepted it", tc.name)
		}
	}
	// Duplicate title.
	if _, err := api.CreateSimpleSmartSmsRequest(ctx, CreateSimpleSmartSmsRequest{base, window(t0, time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.CreateSimpleSmartSmsRequest(ctx, CreateSimpleSmartSmsRequest{base, window(t0, time.Hour)}); asPE(t, err).Code != "pishgamrayan.61" {
		t.Errorf("duplicate title: %v", err)
	}
	// Welcome needs an existing gray list (58).
	_, err := api.CreateWelcomeSmartSmsRequest(ctx, CreateWelcomeSmartSmsRequest{SmartRequestBase{Title: "w", Operators: base.Operators, Polygons: base.Polygons}, window(t0, time.Hour), GrayList{CampaignID: 1, GrayListExpireDate: 24}})
	if asPE(t, err).Code != "pishgamrayan.58" {
		t.Errorf("unknown campaign: %v", err)
	}
}

func TestSmartGrayListsClubsAndWelcome(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	api := e.smart.Smart()

	camp, err := api.CreateSmartSmsCampaign(ctx, "کمپین نمایشگاه")
	if err != nil || camp.CampaignID == 0 || len(camp.OperatorsResult) != 3 {
		t.Fatalf("campaign %+v %v", camp, err)
	}
	if st, _ := api.GetSmartSmsCampaignCreateStatus(ctx, camp.CampaignID); st.Data[0].IsCreated {
		t.Error("created at once")
	}
	e.clk.Advance(time.Second)
	if st, _ := api.GetSmartSmsCampaignCreateStatus(ctx, camp.CampaignID); !st.Data[2].IsCreated {
		t.Error("not created after the delay")
	}
	if _, err := api.CreateSmartSmsCampaign(ctx, "کمپین نمایشگاه"); asPE(t, err).Code != "pishgamrayan.61" {
		t.Errorf("duplicate campaign: %v", err)
	}
	if l, _ := api.GetCurrentOrganizationSmartSmsCampaigns(ctx); len(l) != 1 || l[0].Title != "کمپین نمایشگاه" {
		t.Errorf("campaigns %+v", l)
	}
	gray := GrayList{CampaignID: camp.CampaignID, GrayListExpireDate: 24}
	win := window(t0, 10*time.Hour)

	if _, err := api.CreateWelcomeSmartSmsRequest(ctx, CreateWelcomeSmartSmsRequest{SmartRequestBase{Title: "welcome", Operators: []Operator{OperatorMCI}, Polygons: []Polygon{milad}}, win, gray}); err != nil {
		t.Errorf("welcome: %v", err)
	}
	if _, err := api.CreateWelcomeSmartSmsRequestWithCellList(ctx, CreateWelcomeSmartSmsRequestWithCellList{Title: "cells", Operators: []Operator{OperatorMCI}, CellList: []int64{4300012345}, SmartWindow: win, GrayList: gray}); err != nil {
		t.Errorf("cells: %v", err)
	}
	if _, err := api.CreateWelcomeCitySmartSmsRequest(ctx, CreateWelcomeCitySmartSmsRequest{Title: "city", Operators: []Operator{OperatorMCI}, SmartWindow: win, Cities: []int64{401, 402}, GrayList: gray}); err != nil {
		t.Errorf("city: %v", err)
	}
	if _, err := api.CreateWelcomeCitySmartSmsRequest(ctx, CreateWelcomeCitySmartSmsRequest{Title: "city2", Operators: []Operator{OperatorMCI}, SmartWindow: win, Cities: []int64{99999}, GrayList: gray}); asPE(t, err).Code != "pishgamrayan.61" {
		t.Errorf("unknown city: %v", err)
	}
	if _, err := api.CreateWelcomeProvinceSmartSmsRequest(ctx, CreateWelcomeProvinceSmartSmsRequest{Title: "province", Operators: []Operator{OperatorMCI}, SmartWindow: win, Provinces: []int64{10, 24}, GrayList: gray}); err != nil {
		t.Errorf("province: %v", err)
	}
	if _, err := api.CreateWelcomeAirportSmartSmsRequest(ctx, CreateWelcomeAirportSmartSmsRequest{Title: "airport", Operators: []Operator{OperatorMCI}, SmartWindow: win, TargetAirportID: 1, GrayList: gray}); err != nil {
		t.Errorf("airport: %v", err)
	}

	// Clubs.
	club, err := api.CreateSmartSmsClub(ctx, "VIP")
	if err != nil || club.ClubID == 0 {
		t.Fatalf("club %+v %v", club, err)
	}
	clubReq := CreateClubSmartSmsRequest{SmartRequestBase{Title: "club", Operators: []Operator{OperatorMCI}, Polygons: []Polygon{milad}}, win, club.ClubID, ClubOnlyMembers, gray}
	if _, err := api.CreateClubSmartSmsRequest(ctx, clubReq); asPE(t, err).Code != "pishgamrayan.61" {
		t.Errorf("club under 500 members: %v", err)
	}
	for batch := range 6 {
		nums := make([]string, 100)
		for i := range nums {
			nums[i] = fmt.Sprintf("0912%03d%04d", batch, i)
		}
		added, err := api.AddNumbersToSmartSmsClub(ctx, AddNumbersRequest{ClubID: club.ClubID, Numbers: nums})
		if err != nil || len(added.Items) != 1 || added.Items[0].AddedCount != 100 || added.Items[0].Operator != OperatorMCI {
			t.Fatalf("add numbers %+v %v", added, err)
		}
	}
	if _, err := api.CreateClubSmartSmsRequest(ctx, clubReq); err != nil {
		t.Errorf("club request: %v", err)
	}
	if _, err := api.AddNumbersToSmartSmsClub(ctx, AddNumbersRequest{ClubID: 1, Numbers: []string{"09121111111"}}); asPE(t, err).Code != "pishgamrayan.59" {
		t.Errorf("unknown club: %v", err)
	}
	if l, _ := api.GetCurrentOrganizationSmartSmsClubs(ctx); len(l) != 1 {
		t.Errorf("clubs %+v", l)
	}
	if _, err := api.DeleteSmartSmsClub(ctx, club.ClubID); err != nil {
		t.Error(err)
	}
	if _, err := api.DeleteSmartSmsClub(ctx, club.ClubID); asPE(t, err).Code != "pishgamrayan.59" {
		t.Errorf("deleted club: %v", err)
	}
	if _, err := api.DeleteSmartSmsCampaign(ctx, camp.CampaignID); err != nil {
		t.Error(err)
	}
	if _, err := api.DeleteSmartSmsCampaign(ctx, camp.CampaignID); asPE(t, err).Code != "pishgamrayan.58" {
		t.Errorf("deleted campaign: %v", err)
	}
}

func TestSmartPeriodicLifecycle(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	api := e.smart.Smart()
	created, err := api.CreatePeriodicSmartSmsRequest(ctx, CreatePeriodicSmartSmsRequest{SmartRequestBase{Title: "منطقه ۲۲", Operators: []Operator{OperatorMCI, OperatorIrancell}, Polygons: []Polygon{milad}, AudienceFilters: AudienceFilters{FromAge: 30, ToAge: 50}}})
	if err != nil || created.SmartSmsRequestID == 0 {
		t.Fatalf("create %+v %v", created, err)
	}
	id := created.SmartSmsRequestID
	// Activation of a campaign that never started → 63.
	if _, err := api.UpdatePeriodicSmartSmsRequestActivation(ctx, ActivationRequest{SmartSmsRequestID: id, IsActive: false}); asPE(t, err).Code != "pishgamrayan.63" {
		t.Errorf("activation before start: %v", err)
	}
	e.clk.Advance(2 * time.Second)

	yes := true
	sched := PeriodicSchedule{SmartSmsRequestID: id, PeriodEnd: At(t0.Add(48 * time.Hour)), PeriodType: PeriodHour, PeriodValue: 1,
		SmsBody: "تخفیف ساکنین منطقه ۲۲", PrivateNumber: smsLine, StartTimeAtDay: "10:00:00", EndTimeAtDay: "18:00:00", ContinueSendIfAnyOperatorHaveError: &yes}
	if err := sched.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := sched
	bad.PeriodType, bad.PeriodValue = PeriodMinute, 5
	if _, err := api.SendCountPeriodicSmartSms(ctx, SendCountPeriodicRequest{PeriodicSchedule: bad, PeriodStart: At(t0), SendCount: 100}); asPE(t, err).Code != "pishgamrayan.61" || bad.Validate() == nil {
		t.Errorf("5-minute period: %v", err)
	}
	if _, err := api.SendCountPeriodicSmartSms(ctx, SendCountPeriodicRequest{PeriodicSchedule: sched, PeriodStart: At(t0), Operators: []Operator{OperatorMCI}, SendCount: 100}); err != nil {
		t.Fatalf("start: %v", err)
	}
	if r, _ := api.RefreshSmartSmsRequest(ctx, id); r.SmartSmsRequestStatus != SmartRunning {
		t.Errorf("status %v", r.SmartSmsRequestStatus)
	}
	act, err := api.UpdatePeriodicSmartSmsRequestActivation(ctx, ActivationRequest{SmartSmsRequestID: id, IsActive: false})
	if err != nil || act.SmartSmsRequestStatus != SmartStopped {
		t.Errorf("pause %+v %v", act, err)
	}
	if act, _ := api.UpdatePeriodicSmartSmsRequestActivation(ctx, ActivationRequest{SmartSmsRequestID: id, IsActive: true}); act.SmartSmsRequestStatus != SmartRunning {
		t.Errorf("resume %+v", act)
	}
	// Two periods later: statistics of 3 batches of 100 on MCI.
	e.clk.Advance(2*time.Hour + 5*time.Second)
	stats, err := api.GetPeriodicSmartSmsStatistics(ctx, id)
	var sent int64
	for _, s := range stats {
		sent += s.SmsCount
	}
	if err != nil || sent != 300 {
		t.Errorf("periodic stats %d %+v %v", sent, stats, err)
	}
	// Switch to percentage with an update.
	if _, err := api.UpdatePercentagePeriodicSmartSms(ctx, UpdatePercentagePeriodicRequest{PeriodicSchedule: sched, SendPercent: 15}); err != nil {
		t.Errorf("update: %v", err)
	}
	if _, err := api.UpdateCountPeriodicSmartSms(ctx, UpdateCountPeriodicRequest{PeriodicSchedule: sched, SendCount: 150}); err != nil {
		t.Errorf("update count: %v", err)
	}
	// After periodEnd the campaign is finished and cannot be edited.
	e.clk.Advance(72 * time.Hour)
	if r, _ := api.RefreshSmartSmsRequest(ctx, id); r.SmartSmsRequestStatus != SmartFinished || !r.SmartSmsRequestStatus.Final() {
		t.Errorf("finished %v", r.SmartSmsRequestStatus)
	}
	if _, err := api.UpdateCountPeriodicSmartSms(ctx, UpdateCountPeriodicRequest{PeriodicSchedule: sched, SendCount: 150}); asPE(t, err).Code != "pishgamrayan.64" {
		t.Errorf("update finished: %v", err)
	}
	if fin, err := api.GetSmartSmsFinancialStatistics(ctx, id); err != nil || fin.Data.TotalPrice == 0 {
		t.Errorf("financial %+v %v", fin, err)
	}
	if _, err := api.SendCountPeriodicSmartSms(ctx, SendCountPeriodicRequest{PeriodicSchedule: sched, PeriodStart: At(t0), SendCount: 1}); asPE(t, err).Code != "pishgamrayan.64" {
		t.Errorf("restart finished: %v", err)
	}
	// Welcome and club periodic variants (inferred shapes) are accepted.
	camp, _ := api.CreateSmartSmsCampaign(ctx, "gray")
	if _, err := api.CreateWelcomePeriodicSmartSmsRequest(ctx, CreateWelcomePeriodicSmartSmsRequest{SmartRequestBase{Title: "wp", Operators: []Operator{OperatorMCI}, Polygons: []Polygon{milad}}, GrayList{camp.CampaignID, 12}}); err != nil {
		t.Errorf("welcome periodic: %v", err)
	}
}

func TestSmartLookupsAndRaw(t *testing.T) {
	e := newSimEnv(t, pishgamsim.Options{}, "")
	ctx := context.Background()
	api := e.smart.Smart()
	provinces, err := api.GetProvinces(ctx)
	if err != nil || len(provinces) != 31 {
		t.Errorf("provinces %d %v", len(provinces), err)
	}
	if cities, _ := api.GetCities(ctx, 10); len(cities) != 3 || cities[0].ID != 401 {
		t.Errorf("cities %+v", cities)
	}
	if cities, err := api.GetCities(ctx, 999); err != nil || len(cities) != 0 {
		t.Errorf("unknown province %+v %v", cities, err)
	}
	for name, f := range map[string]func(context.Context) ([]LookupItem, error){"airports": api.GetAirports, "brands": api.GetDeviceBrands, "types": api.GetDeviceTypes} {
		if l, err := f(ctx); err != nil || len(l) == 0 {
			t.Errorf("%s %v", name, err)
		}
	}
	raw, err := api.GetSmartSmsPrivateNumbersByOperator(ctx, OperatorMCI)
	if err != nil || !json.Valid(raw) || !strings.Contains(string(raw), smsLine) {
		t.Errorf("private numbers %s %v", raw, err)
	}
	// List methods answer a non-2xx with the code in the body.
	e.sim.FailNext("GetProvinces", 35)
	if _, err := api.GetProvinces(ctx); asPE(t, err).Code != "pishgamrayan.35" {
		t.Errorf("provinces 35: %v", err)
	}
	e.sim.Forbid("GetCurrentOrganizationSmartSmsCampaigns", true)
	if pe := asPE(t, e.smart.Health(ctx)); pe.Code != "pishgamrayan.62" {
		t.Errorf("health forbidden %+v", pe)
	}
}

func TestDecodeStatistics(t *testing.T) {
	row := `{"smsCount": 5, "partsCount": 10, "statisticsSendStatus": 1, "mobileOperator": 2}`
	for name, body := range map[string]string{
		"array":         `[` + row + `]`,
		"object":        row,
		"wrapped array": `{"statusCode": 0, "data": [` + row + `]}`,
		"wrapped one":   `{"statusCode": 0, "result": ` + row + `}`,
	} {
		got, err := decodeStatistics(json.RawMessage(body))
		if err != nil || len(got) != 1 || got[0].PartsCount != 10 || got[0].MobileOperator != OperatorIrancell {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if got, err := decodeStatistics(json.RawMessage(`{"statusCode": 0}`)); err != nil || got != nil {
		t.Errorf("no rows: %+v %v", got, err)
	}
	if _, err := decodeStatistics(json.RawMessage(`  `)); err == nil {
		t.Error("empty accepted")
	}
}

func TestSmartValidate(t *testing.T) {
	ok := SmartRequestBase{Title: "x", Operators: []Operator{OperatorMCI}, Polygons: []Polygon{milad}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := map[string]SmartRequestBase{
		"no title":     {Operators: ok.Operators, Polygons: ok.Polygons},
		"no operators": {Title: "x", Polygons: ok.Polygons},
		"operator 4":   {Title: "x", Operators: []Operator{4}, Polygons: ok.Polygons},
		"no polygons":  {Title: "x", Operators: ok.Operators},
		"2 points":     {Title: "x", Operators: ok.Operators, Polygons: []Polygon{{LngLat(51, 35), LngLat(51.1, 35), LngLat(51, 35)}}},
		"lat 95":       {Title: "x", Operators: ok.Operators, Polygons: []Polygon{{LngLat(51, 95), LngLat(51.1, 35), LngLat(51, 35.1)}}},
		"toAge < 18":   {Title: "x", Operators: ok.Operators, Polygons: ok.Polygons, AudienceFilters: AudienceFilters{ToAge: 15}},
		"prefix 97":    {Title: "x", Operators: ok.Operators, Polygons: ok.Polygons, AudienceFilters: AudienceFilters{NumberPrefixes: "97912"}},
		"prefix short": {Title: "x", Operators: ok.Operators, Polygons: ok.Polygons, AudienceFilters: AudienceFilters{NumberPrefixes: "989"}},
	}
	for name, b := range bad {
		if b.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if (SmartWindow{}).Validate() == nil || window(t0, -time.Hour).Validate() == nil || window(t0, 11*time.Hour).Validate() != nil {
		t.Error("window validation")
	}
	s := PeriodicSchedule{PeriodType: PeriodMinute, PeriodValue: 10, SmsBody: "x", PrivateNumber: "1"}
	if s.Validate() != nil || s.Period() != 10*time.Minute {
		t.Error("10 minutes is allowed")
	}
	for _, bad := range []PeriodicSchedule{
		{PeriodType: PeriodHour, PeriodValue: 12, SmsBody: "x", PrivateNumber: "1"},
		{PeriodType: 3, PeriodValue: 1, SmsBody: "x", PrivateNumber: "1"},
		{PeriodType: PeriodHour, PeriodValue: 1, SmsBody: "x", PrivateNumber: "1", StartTimeAtDay: "10:00"},
		{PeriodType: PeriodHour, PeriodValue: 1, PrivateNumber: "1"},
	} {
		if bad.Validate() == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for st, final := range map[SmartRequestStatus]bool{SmartCompleted: false, SmartPending: false, SmartFailed: true, SmartForbidden: true, SmartExpired: true, SmartRunning: false, SmartStopped: false, SmartPartiallyCompleted: false, SmartFinished: true} {
		if st.Final() != final {
			t.Errorf("%d.Final() = %v", st, st.Final())
		}
	}
}
