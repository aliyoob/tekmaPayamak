package pishgamsim

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
)

// SmartSMS prices per message part (rial), as in the guide's sample.
const (
	smartPersianPrice = 500
	smartEnglishPrice = 1200
	smartMinClubSize  = 500
)

// ---- state

type campaign struct {
	id      int64
	title   string
	created time.Time
}

type club struct {
	id      int64
	title   string
	members map[string]int // canonical number → operator
}

type smartRequest struct {
	id        int64
	title     string
	periodic  bool
	operators []int
	created   time.Time
	pinned    *int
	audience  map[int]int64 // operator → audience size
	entryID   map[int]int64 // operator → recipients[].id
	polygon   [][2]float64  // first polygon, echoed as coordinates

	// periodic campaign
	state       int // 0 not started, 5 running, 6 stopped
	periodStart time.Time
	periodEnd   time.Time
	period      time.Duration
	sendCount   int64 // per period; 0 when percentage
	sendPercent int   // per period; 0 when count
	parts       int
	persian     bool
	ops         []int // operators of the campaign
}

type smartSend struct {
	id        int64
	requestID int64
	operator  int
	count     int64
	parts     int
	price     int64
	at        time.Time
}

func (s *Server) smartStatusLocked(r *smartRequest, now time.Time) int {
	switch {
	case r.pinned != nil:
		return *r.pinned
	case r.periodic && r.state != 0:
		if now.After(r.periodEnd) {
			return 8
		}
		return r.state
	case now.Sub(r.created) < s.opts.SmartReadyAfter:
		return 1
	}
	return 0
}

func smartMethods() []method {
	m := func(name, verb string, objectOK bool, h func(*Server, *call) (any, int)) method {
		return method{name: name, verb: verb, prefix: "/SmartSms/", objectOK: objectOK, handle: h}
	}
	return []method{
		m("CreateSmartSmsCampaign", http.MethodPost, true, handleCreateCampaign),
		m("DeleteSmartSmsCampaign", http.MethodDelete, true, handleDeleteCampaign),
		m("GetCurrentOrganizationSmartSmsCampaigns", http.MethodGet, false, func(s *Server, c *call) (any, int) {
			out := []map[string]any{}
			for _, id := range sortedKeys(s.campaigns) {
				out = append(out, map[string]any{"id": id, "title": s.campaigns[id].title})
			}
			return out, http.StatusOK
		}),
		m("GetSmartSmsCampaignCreateStatus", http.MethodGet, true, handleCampaignStatus),
		m("CreateSmartSmsClub", http.MethodPost, true, handleCreateClub),
		m("DeleteSmartSmsClub", http.MethodDelete, true, handleDeleteClub),
		m("AddNumbersToSmartSmsClub", http.MethodPost, true, handleAddClubNumbers),
		m("GetCurrentOrganizationSmartSmsClubs", http.MethodGet, false, func(s *Server, c *call) (any, int) {
			out := []map[string]any{}
			for _, id := range sortedKeys(s.clubs) {
				out = append(out, map[string]any{"id": id, "title": s.clubs[id].title})
			}
			return out, http.StatusOK
		}),
		m("RefreshSmartSmsRequest", http.MethodPost, true, handleRefresh),
		m("CreateSimpleSmartSmsRequest", http.MethodPost, true, createHandler[simpleReq]),
		m("CreateWelcomeSmartSmsRequest", http.MethodPost, true, createHandler[welcomeReq]),
		m("CreateWelcomeSmartSmsRequestWithCellList", http.MethodPost, true, createHandler[cellsReq]),
		m("CreateClubSmartSmsRequest", http.MethodPost, true, createHandler[clubReq]),
		m("CreateWelcomeCitySmartSmsRequest", http.MethodPost, true, createHandler[cityReq]),
		m("CreateWelcomeProvinceSmartSmsRequest", http.MethodPost, true, createHandler[provinceReq]),
		m("CreateWelcomeAirportSmartSmsRequest", http.MethodPost, true, createHandler[airportReq]),
		m("CreatePeriodicSmartSmsRequest", http.MethodPost, true, createHandler[periodicReq]),
		m("CreateWelcomePeriodicSmartSmsRequest", http.MethodPost, true, createHandler[welcomePeriodicReq]),
		m("CreateClubPeriodicSmartSmsRequest", http.MethodPost, true, createHandler[clubPeriodicReq]),
		m("DeleteSmartSmsRequest", http.MethodDelete, true, handleDeleteRequest),
		m("UpdatePeriodicSmartSmsRequestActivation", http.MethodPut, true, handleActivation),
		m("GetSmartSmsRequestById", http.MethodGet, true, handleGetRequest),
		m("GetCurrentOrganizationSmartSmsRequests", http.MethodGet, false, func(s *Server, c *call) (any, int) {
			out := []map[string]any{}
			for _, id := range sortedKeys(s.smart) {
				r := s.smart[id]
				out = append(out, map[string]any{"id": id, "title": r.title, "status": s.smartStatusLocked(r, c.now), "isPeriodic": r.periodic})
			}
			return out, http.StatusOK
		}),
		m("SendSimpleSmartSms", http.MethodPost, true, handleSendSimple),
		m("SendPercentagePeriodicSmartSms", http.MethodPost, true, periodicHandler(true, false)),
		m("SendCountPeriodicSmartSms", http.MethodPost, true, periodicHandler(false, false)),
		m("UpdatePercentagePeriodicSmartSms", http.MethodPut, true, periodicHandler(true, true)),
		m("UpdateCountPeriodicSmartSms", http.MethodPut, true, periodicHandler(false, true)),
		m("GetPeriodicSmartSmsStatistics", http.MethodGet, false, handlePeriodicStats),
		m("GetSmartSmsRequestDailyStatistics", http.MethodGet, false, handleDailyStats),
		m("GetSmartSmsFinancialStatistics", http.MethodGet, true, handleFinancial),
		m("GetSmartOutboxMessageAggregatedStatistics", http.MethodGet, false, handleOutboxStats),
		m("GetDeviceBrands", http.MethodGet, false, lookup(deviceBrands)),
		m("GetDeviceTypes", http.MethodGet, false, lookup(deviceTypes)),
		m("GetProvinces", http.MethodGet, false, lookup(provinces)),
		m("GetCities", http.MethodGet, false, func(s *Server, c *call) (any, int) {
			id, _ := strconv.ParseInt(c.r.URL.Query().Get("ProvinceId"), 10, 64)
			out := cities[id]
			if out == nil {
				out = []item{}
			}
			return out, http.StatusOK
		}),
		m("GetAirports", http.MethodGet, false, lookup(airports)),
		m("CheckPolygonCells", http.MethodPost, true, handleCheckPolygon),
		m("GetSmartSmsPrivateNumbersByOperator", http.MethodGet, false, func(s *Server, c *call) (any, int) {
			op, _ := strconv.Atoi(c.r.URL.Query().Get("operator"))
			out := []map[string]any{}
			for _, l := range s.opts.Lines {
				if l.Type == 1 {
					out = append(out, map[string]any{"number": l.Number, "operator": op})
				}
			}
			return out, http.StatusOK
		}),
	}
}

func sortedKeys[V any](m map[int64]V) []int64 {
	ks := make([]int64, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

func queryID(c *call, name string) int64 {
	id, _ := strconv.ParseInt(c.r.URL.Query().Get(name), 10, 64)
	return id
}

var operatorNames = map[int]string{1: "MCI", 2: "Irancell", 3: "Rightel"}

func operatorsResult(msg string) []map[string]any {
	out := []map[string]any{}
	for _, op := range []int{1, 2, 3} {
		out = append(out, map[string]any{"operator": operatorNames[op], "message": msg})
	}
	return out
}

func invalid(errs ...string) (any, int) {
	return failWith(61, map[string]any{"validationErrors": errs})
}

// ---- campaigns and clubs

type idReq struct {
	ID int64 `json:"id"`
}

func (s *Server) titleTaken(title string, existing func(yield func(string) bool)) bool {
	for t := range existing {
		if t == title {
			return true
		}
	}
	return false
}

func handleCreateCampaign(s *Server, c *call) (any, int) {
	var req titleReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if strings.TrimSpace(req.Title) == "" {
		return invalid("عنوان الزامی است")
	}
	if s.titleTaken(req.Title, func(yield func(string) bool) {
		for _, x := range s.campaigns {
			if !yield(x.title) {
				return
			}
		}
	}) {
		return invalid("عنوان تکراری است")
	}
	id := s.id()
	s.campaigns[id] = &campaign{id: id, title: req.Title, created: c.now}
	return map[string]any{"campaignId": id, "operatorsResult": operatorsResult("Campaign created successfully."), "statusCode": 0, "validationErrors": nil}, http.StatusOK
}

func handleDeleteCampaign(s *Server, c *call) (any, int) {
	var req idReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if s.campaigns[req.ID] == nil {
		return fail(58)
	}
	delete(s.campaigns, req.ID)
	return map[string]any{"message": "کمپین با موفقیت حذف شد", "statusCode": 0}, http.StatusOK
}

func handleCampaignStatus(s *Server, c *call) (any, int) {
	cp := s.campaigns[queryID(c, "smartSmsCampaignId")]
	if cp == nil {
		return fail(58)
	}
	ready := c.now.Sub(cp.created) >= s.opts.SmartReadyAfter
	data := []map[string]any{}
	for _, op := range []int{1, 2, 3} {
		data = append(data, map[string]any{"operator": op, "isCreated": ready})
	}
	return map[string]any{"data": data, "statusCode": 0}, http.StatusOK
}

func handleCreateClub(s *Server, c *call) (any, int) {
	var req titleReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if strings.TrimSpace(req.Title) == "" {
		return invalid("عنوان الزامی است")
	}
	for _, cl := range s.clubs {
		if cl.title == req.Title {
			return invalid("عنوان تکراری است")
		}
	}
	id := s.id()
	s.clubs[id] = &club{id: id, title: req.Title, members: map[string]int{}}
	return map[string]any{"clubId": id, "operatorsResult": operatorsResult("عملیات با موفقیت انجام شد"), "statusCode": 0, "validationErrors": nil}, http.StatusOK
}

func handleDeleteClub(s *Server, c *call) (any, int) {
	var req idReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if s.clubs[req.ID] == nil {
		return fail(59)
	}
	delete(s.clubs, req.ID)
	return map[string]any{"message": "باشگاه با موفقیت حذف شد", "statusCode": 0}, http.StatusOK
}

type addNumbersReq struct {
	ClubID  int64    `json:"clubId"`
	Numbers []string `json:"numbers"`
}

func handleAddClubNumbers(s *Server, c *call) (any, int) {
	var req addNumbersReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if len(req.Numbers) > 100 {
		return fail(60)
	}
	cl := s.clubs[req.ClubID]
	if cl == nil {
		return fail(59)
	}
	added := map[int]int64{}
	for _, n := range req.Numbers {
		canon, err := msisdn.Normalize(n)
		if err != nil {
			continue
		}
		op := int(msisdn.OperatorOf(canon))
		if op < 1 || op > 3 {
			op = 1
		}
		if _, dup := cl.members[canon]; !dup {
			cl.members[canon] = op
			added[op]++
		}
	}
	items := []map[string]any{}
	for _, op := range []int{1, 2, 3} {
		if n := added[op]; n > 0 {
			items = append(items, map[string]any{"isSuccessful": true, "operator": op, "addedCount": n, "message": "با موفقیت تکمیل شد"})
		}
	}
	return map[string]any{"items": items, "statusCode": 0}, http.StatusOK
}

// ---- audience requests

type smartFilters struct {
	FromAge            *int    `json:"fromAge"`
	ToAge              *int    `json:"toAge"`
	Gender             []int   `json:"gender"`
	DeviceType         []int64 `json:"deviceType"`
	DeviceBrand        []int64 `json:"deviceBrand"`
	ResidenceProvinces []int64 `json:"residenceProvinces"`
	ResidenceState     *int    `json:"residenceState"`
	EmploymentStatus   *int    `json:"employmentStatus"`
	PassengerState     *int    `json:"passengerState"`
	NumberPrefixes     *string `json:"numberprefixes"`
}

type smartHead struct {
	Title     string `json:"title"`
	Operators []int  `json:"operators"`
}

type smartPolygons struct {
	Polygons [][][2]float64 `json:"polygons"`
}

type smartWindow struct {
	StartDatetime string `json:"startDatetime"`
	EndDatetime   string `json:"endDatetime"`
}

type smartGray struct {
	CampaignID         int64 `json:"campaignId"`
	GrayListExpireDate int   `json:"grayListExpireDate"`
}

type smartClub struct {
	SmartSmsClubID int64 `json:"smartSmsClubId"`
	OperationType  *int  `json:"operationType"`
}

type simpleReq struct {
	smartHead
	smartPolygons
	smartFilters
	smartWindow
}

type welcomeReq struct {
	smartHead
	smartPolygons
	smartFilters
	smartWindow
	smartGray
}

type cellsReq struct {
	smartHead
	CellList []int64 `json:"cellList"`
	smartFilters
	smartWindow
	smartGray
}

type clubReq struct {
	smartHead
	smartPolygons
	smartFilters
	smartWindow
	smartClub
	smartGray
}

type placeFilters struct {
	ResidenceProvinces []int64 `json:"residenceProvinces"`
	ResidenceState     *int    `json:"residenceState"`
}

type cityReq struct {
	smartHead
	smartWindow
	Cities []int64 `json:"cities"`
	smartGray
	placeFilters
}

type provinceReq struct {
	smartHead
	smartWindow
	Provinces []int64 `json:"provinces"`
	smartGray
	placeFilters
}

type airportReq struct {
	smartHead
	smartWindow
	TargetAirportID int64 `json:"targetAirportId"`
	smartGray
	placeFilters
}

type periodicReq struct {
	smartHead
	smartPolygons
	smartFilters
}

type welcomePeriodicReq struct {
	smartHead
	smartPolygons
	smartFilters
	smartGray
}

type clubPeriodicReq struct {
	smartHead
	smartPolygons
	smartFilters
	smartClub
	smartGray
}

// checker collects validation errors; code is set for errors with their
// own status code (37, 58, 59, 65).
type checker struct {
	code int
	errs []string
}

func (k *checker) add(msg string) { k.errs = append(k.errs, msg) }

func (k *checker) setCode(code int) {
	if k.code == 0 {
		k.code = code
	}
}

func (k *checker) head(s *Server, h smartHead) {
	if strings.TrimSpace(h.Title) == "" {
		k.add("عنوان الزامی است")
	}
	for _, r := range s.smart {
		if r.title == h.Title && h.Title != "" {
			k.add("عنوان درخواست تکراری است")
		}
	}
	if len(h.Operators) == 0 {
		k.add("حداقل یک اپراتور انتخاب شود")
	}
	for _, op := range h.Operators {
		if op < 1 || op > 3 {
			k.setCode(65)
		}
	}
}

// inIran is a coarse bounding box of Iran ([lng, lat]).
func inIran(p [2]float64) bool { return p[0] >= 44 && p[0] <= 63.5 && p[1] >= 25 && p[1] <= 40 }

func polygonOK(pg [][2]float64) bool {
	distinct := map[[2]float64]bool{}
	for _, p := range pg {
		if !inIran(p) {
			return false
		}
		distinct[p] = true
	}
	return len(distinct) >= 3
}

func (k *checker) polygons(ps [][][2]float64) {
	if len(ps) == 0 {
		k.add("حداقل یک چندضلعی لازم است")
	}
	for _, pg := range ps {
		if !polygonOK(pg) {
			k.add("چندضلعی نامعتبر است (حداقل ۳ نقطه [طول، عرض] داخل ایران)")
		}
	}
}

func (k *checker) window(w smartWindow) {
	start, err1 := jalali.Parse(w.StartDatetime)
	end, err2 := jalali.Parse(w.EndDatetime)
	if err1 != nil || err2 != nil {
		k.setCode(37)
		return
	}
	if !end.After(start) {
		k.add("تاریخ پایان باید بعد از تاریخ شروع باشد")
	}
	if end.Sub(start) > 11*time.Hour {
		k.add("اختلاف ساعت شروع و پایان حداکثر ۱۱ ساعت است")
	}
}

func (k *checker) filters(f smartFilters) {
	if f.FromAge != nil && *f.FromAge < 18 {
		k.add("حداقل سن ۱۸ سال است")
	}
	if f.ToAge != nil && f.FromAge != nil && *f.ToAge < *f.FromAge {
		k.add("حداکثر سن باید بیشتر از حداقل سن باشد")
	}
	for _, g := range f.Gender {
		if g != 0 && g != 1 {
			k.add("جنسیت نامعتبر است")
		}
	}
	for _, v := range []*int{f.ResidenceState, f.EmploymentStatus, f.PassengerState} {
		if v != nil && (*v < 0 || *v > 2) {
			k.add("وضعیت نامعتبر است")
		}
	}
	if f.NumberPrefixes != nil && *f.NumberPrefixes != "" {
		ps := strings.Split(*f.NumberPrefixes, ",")
		if len(ps) > 3 {
			k.add("حداکثر سه پیش شماره مجاز است")
		}
		for _, p := range ps {
			p = strings.TrimSpace(p)
			if len(p) < 4 || len(p) > 8 || !strings.HasPrefix(p, "98") || strings.Trim(p, "0123456789") != "" {
				k.add("پیش شماره باید ۴ تا ۸ رقم و با ۹۸ شروع شود")
			}
		}
	}
}

func (k *checker) gray(s *Server, g smartGray) {
	if s.campaigns[g.CampaignID] == nil {
		k.setCode(58)
	}
	if g.GrayListExpireDate <= 0 {
		k.add("مدت اعتبار لیست خاکستری باید بزرگتر از صفر باشد")
	}
}

func (k *checker) club(s *Server, cl smartClub) {
	club := s.clubs[cl.SmartSmsClubID]
	if club == nil {
		k.setCode(59)
		return
	}
	if cl.OperationType == nil || (*cl.OperationType != 0 && *cl.OperationType != 1) {
		k.add("نوع عملیات باشگاه نامعتبر است")
	}
	if len(club.members) < smartMinClubSize {
		k.add("تعداد اعضای باشگاه کمتر از ۵۰۰ است")
	}
}

func (k *checker) ids(what string, got []int64, known map[int64]bool) {
	if len(got) == 0 {
		k.add(what + " الزامی است")
	}
	for _, id := range got {
		if !known[id] {
			k.add(what + " نامعتبر است: " + strconv.FormatInt(id, 10))
		}
	}
}

func (k *checker) placeFilters(f placeFilters) {
	if f.ResidenceState != nil && (*f.ResidenceState < 0 || *f.ResidenceState > 2) {
		k.add("وضعیت سکونت نامعتبر است")
	}
}

// createSpec extracts what every create variant contributes.
type createSpec interface {
	check(s *Server, k *checker)
	head() smartHead
	shape() (periodic bool, polygon [][2]float64)
}

func firstPolygon(ps [][][2]float64) [][2]float64 {
	if len(ps) > 0 {
		return ps[0]
	}
	return nil
}

func (r simpleReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	k.polygons(r.Polygons)
	k.filters(r.smartFilters)
	k.window(r.smartWindow)
}
func (r simpleReq) head() smartHead             { return r.smartHead }
func (r simpleReq) shape() (bool, [][2]float64) { return false, firstPolygon(r.Polygons) }
func (r welcomeReq) check(s *Server, k *checker) {
	simpleReq{r.smartHead, r.smartPolygons, r.smartFilters, r.smartWindow}.check(s, k)
	k.gray(s, r.smartGray)
}
func (r welcomeReq) head() smartHead              { return r.smartHead }
func (r welcomeReq) shape() (bool, [][2]float64)  { return false, firstPolygon(r.Polygons) }
func (r cellsReq) head() smartHead                { return r.smartHead }
func (r cellsReq) shape() (bool, [][2]float64)    { return false, nil }
func (r clubReq) head() smartHead                 { return r.smartHead }
func (r clubReq) shape() (bool, [][2]float64)     { return false, firstPolygon(r.Polygons) }
func (r cityReq) head() smartHead                 { return r.smartHead }
func (r cityReq) shape() (bool, [][2]float64)     { return false, nil }
func (r provinceReq) head() smartHead             { return r.smartHead }
func (r provinceReq) shape() (bool, [][2]float64) { return false, nil }
func (r airportReq) head() smartHead              { return r.smartHead }
func (r airportReq) shape() (bool, [][2]float64)  { return false, nil }
func (r periodicReq) head() smartHead             { return r.smartHead }
func (r periodicReq) shape() (bool, [][2]float64) { return true, firstPolygon(r.Polygons) }
func (r welcomePeriodicReq) head() smartHead      { return r.smartHead }
func (r welcomePeriodicReq) shape() (bool, [][2]float64) {
	return true, firstPolygon(r.Polygons)
}
func (r clubPeriodicReq) head() smartHead { return r.smartHead }
func (r clubPeriodicReq) shape() (bool, [][2]float64) {
	return true, firstPolygon(r.Polygons)
}

func (r cellsReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	if len(r.CellList) == 0 {
		k.add("لیست سلول‌ها الزامی است")
	}
	k.filters(r.smartFilters)
	k.window(r.smartWindow)
	k.gray(s, r.smartGray)
}

func (r clubReq) check(s *Server, k *checker) {
	simpleReq{r.smartHead, r.smartPolygons, r.smartFilters, r.smartWindow}.check(s, k)
	k.club(s, r.smartClub)
	k.gray(s, r.smartGray)
}

func (r cityReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	k.window(r.smartWindow)
	k.ids("شهر", r.Cities, knownCities)
	k.gray(s, r.smartGray)
	k.placeFilters(r.placeFilters)
}

func (r provinceReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	k.window(r.smartWindow)
	k.ids("استان", r.Provinces, knownProvinces)
	k.gray(s, r.smartGray)
	k.placeFilters(r.placeFilters)
}

func (r airportReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	k.window(r.smartWindow)
	k.ids("فرودگاه", []int64{r.TargetAirportID}, knownAirports)
	k.gray(s, r.smartGray)
	k.placeFilters(r.placeFilters)
}

func (r periodicReq) check(s *Server, k *checker) {
	k.head(s, r.smartHead)
	k.polygons(r.Polygons)
	k.filters(r.smartFilters)
}

func (r welcomePeriodicReq) check(s *Server, k *checker) {
	periodicReq{r.smartHead, r.smartPolygons, r.smartFilters}.check(s, k)
	k.gray(s, r.smartGray)
}

func (r clubPeriodicReq) check(s *Server, k *checker) {
	periodicReq{r.smartHead, r.smartPolygons, r.smartFilters}.check(s, k)
	k.club(s, r.smartClub)
	k.gray(s, r.smartGray)
}

// createHandler decodes a create variant strictly, validates it and
// records a pending request.
func createHandler[T createSpec](s *Server, c *call) (any, int) {
	var req T
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	var k checker
	req.check(s, &k)
	if k.code != 0 {
		return fail(k.code)
	}
	if len(k.errs) > 0 {
		return invalid(k.errs...)
	}
	h := req.head()
	periodic, poly := req.shape()
	id := s.id()
	r := &smartRequest{
		id: id, title: h.Title, periodic: periodic, operators: slices.Clone(h.Operators), created: c.now,
		audience: map[int]int64{}, entryID: map[int]int64{}, polygon: poly,
	}
	slices.Sort(r.operators)
	r.operators = slices.Compact(r.operators)
	base := 1000 + (id%7)*120
	for _, op := range r.operators {
		size := base + 520
		switch op {
		case 2:
			size = base
		case 3:
			size = base / 4
		}
		r.audience[op] = size
		r.entryID[op] = int64(op)
	}
	s.smart[id] = r
	if periodic {
		return map[string]any{"smartSmsRequestId": id, "statusCode": 0, "message": "عملیات با موفقیت انجام شد"}, http.StatusOK
	}
	items := []map[string]any{}
	for _, op := range r.operators {
		items = append(items, map[string]any{"isSuccessful": true, "operator": op, "message": "با موفقیت تکمیل شد"})
	}
	return map[string]any{"items": items, "message": "عملیات با موفقیت انجام شد", "smartSmsRequestId": id, "statusCode": 0, "validationErrors": nil}, http.StatusOK
}

func handleRefresh(s *Server, c *call) (any, int) {
	var req idReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	r := s.smart[req.ID]
	if r == nil {
		return fail(63)
	}
	return map[string]any{"smartSmsRequestStatus": s.smartStatusLocked(r, c.now), "statusCode": 0, "message": "وضعیت درخواست به روز شد"}, http.StatusOK
}

func handleGetRequest(s *Server, c *call) (any, int) {
	r := s.smart[queryID(c, "smartSmsRequestId")]
	if r == nil {
		return fail(63)
	}
	st := s.smartStatusLocked(r, c.now)
	recipients := []map[string]any{}
	if st != 1 {
		for _, op := range r.operators {
			coords := r.polygon
			if coords == nil {
				coords = [][2]float64{}
			}
			recipients = append(recipients, map[string]any{
				"id": r.entryID[op], "operator": op, "count": r.audience[op],
				"persianPrice": smartPersianPrice, "englishPrice": smartEnglishPrice, "coordinates": coords,
			})
		}
	}
	return map[string]any{
		"message": "درخواست ارسال هوشمند یافت شد",
		"result": map[string]any{
			"status": st, "expireDate": jalali.Format(r.created.Add(24 * time.Hour)), "recipients": recipients,
		},
		"statusCode": 0,
	}, http.StatusOK
}

func handleDeleteRequest(s *Server, c *call) (any, int) {
	var req idReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if s.smart[req.ID] == nil {
		return fail(63)
	}
	delete(s.smart, req.ID)
	return map[string]any{"message": "درخواست با موفقیت حذف شد", "statusCode": 0}, http.StatusOK
}

type activationReq struct {
	SmartSmsRequestID int64 `json:"smartSmsRequestId"`
	IsActive          *bool `json:"isActive"`
}

func handleActivation(s *Server, c *call) (any, int) {
	var req activationReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if req.IsActive == nil {
		return badJSON{errMissing("isActive")}, 0
	}
	r := s.smart[req.SmartSmsRequestID]
	if r == nil || !r.periodic {
		return fail(63)
	}
	if st := s.smartStatusLocked(r, c.now); st != 5 && st != 6 {
		return fail(63)
	}
	r.state = 6
	if *req.IsActive {
		r.state = 5
	}
	r.pinned = nil
	return map[string]any{"smartSmsRequestStatus": r.state, "statusCode": 0}, http.StatusOK
}

// ---- sending

type rangeReq struct {
	ID        int64 `json:"id"`
	FromIndex int64 `json:"fromIndex"`
	Count     int64 `json:"count"`
}

type sendSimpleReq struct {
	SmartSmsRequestID int64      `json:"smartSmsRequestId"`
	SmsBody           string     `json:"smsBody"`
	PrivateNumber     string     `json:"privateNumber"`
	SendDateTime      string     `json:"sendDateTime"`
	Operator          int        `json:"operator"`
	Recipients        []rangeReq `json:"recipients"`
}

func smartPrice(text string) (parts int, price int64, persian bool) {
	info := smsparts.Count(text)
	parts = max(info.Parts, 1)
	if info.Encoding == smsparts.UCS2 {
		return parts, smartPersianPrice, true
	}
	return parts, smartEnglishPrice, false
}

func handleSendSimple(s *Server, c *call) (any, int) {
	var req sendSimpleReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	r := s.smart[req.SmartSmsRequestID]
	if r == nil {
		return fail(63)
	}
	if r.periodic || s.smartStatusLocked(r, c.now) != 0 {
		return fail(64)
	}
	if !slices.Contains(r.operators, req.Operator) {
		return fail(65)
	}
	if code := s.textCode(req.SmsBody); code != 0 {
		return fail(code)
	}
	if code, ok := s.smsSender(req.PrivateNumber); !ok {
		return fail(code)
	}
	if _, err := jalali.Parse(req.SendDateTime); err != nil {
		return fail(37)
	}
	if len(req.Recipients) == 0 {
		return invalid("گیرندگان الزامی است")
	}
	var count int64
	for _, rg := range req.Recipients {
		if rg.ID != r.entryID[req.Operator] || rg.FromIndex < 1 || rg.Count < 1 || rg.FromIndex+rg.Count-1 > r.audience[req.Operator] {
			return invalid("بازه گیرندگان نامعتبر است")
		}
		count += rg.Count
	}
	parts, price, _ := smartPrice(req.SmsBody)
	cost := count * int64(parts) * price
	if cost > s.credit {
		return fail(66)
	}
	s.credit -= cost
	id := s.id()
	s.outbox[id] = &smartSend{id: id, requestID: r.id, operator: req.Operator, count: count, parts: parts, price: price, at: c.now}
	return map[string]any{"message": "ارسال هوشمند با موفقیت در صف ارسال قرار گرفت", "scheduledMessageId": id, "statusCode": 0, "validationErrors": nil}, http.StatusOK
}

type periodicSendReq struct {
	SmartSmsRequestID                  int64   `json:"smartSmsRequestId"`
	PeriodStart                        *string `json:"periodStart"`
	PeriodEnd                          string  `json:"periodEnd"`
	PeriodType                         int     `json:"periodType"`
	PeriodValue                        int     `json:"periodValue"`
	SmsBody                            string  `json:"smsBody"`
	PrivateNumber                      string  `json:"privateNumber"`
	Operators                          []int   `json:"operators"`
	SendPercent                        *int    `json:"sendPercent"`
	SendCount                          *int64  `json:"sendCount"`
	StartTimeAtDay                     string  `json:"startTimeAtDay"`
	EndTimeAtDay                       string  `json:"endTimeAtDay"`
	MaxSendCount                       *int64  `json:"maxSendCount"`
	MaxDailySendCount                  *int64  `json:"maxDailySendCount"`
	ContinueSendIfAnyOperatorHaveError *bool   `json:"continueSendIfAnyOperatorHaveError"`
}

// periodicHandler serves the four periodic send/update methods. The send
// methods take periodStart and operators; the update methods must not
// (strict decoding refuses them, as their DTO lacks the fields).
func periodicHandler(percentage, update bool) func(*Server, *call) (any, int) {
	return func(s *Server, c *call) (any, int) {
		var req periodicSendReq
		if err := c.decode(&req); err != nil {
			return badJSON{err}, 0
		}
		if update && (req.PeriodStart != nil || req.Operators != nil) && c.strict {
			return badJSON{errMissing("no periodStart/operators on update")}, 0
		}
		if percentage && req.SendCount != nil || !percentage && req.SendPercent != nil {
			if c.strict {
				return badJSON{errMissing("send mode field")}, 0
			}
		}
		r := s.smart[req.SmartSmsRequestID]
		if r == nil || !r.periodic {
			return fail(63)
		}
		st := s.smartStatusLocked(r, c.now)
		switch {
		case update && st == 8:
			return fail(64) // "a finished request cannot be edited"
		case update && st != 5 && st != 6:
			return fail(63) // not started
		case !update && st != 0:
			return fail(64)
		}
		var k checker
		start := r.periodStart
		if !update {
			if req.PeriodStart == nil {
				return invalid("تاریخ شروع الزامی است")
			}
			t, err := jalali.Parse(*req.PeriodStart)
			if err != nil {
				return fail(37)
			}
			start = t
		}
		end, err := jalali.Parse(req.PeriodEnd)
		if err != nil {
			return fail(37)
		}
		if !end.After(start) {
			k.add("تاریخ پایان باید بعد از تاریخ شروع باشد")
		}
		var period time.Duration
		switch req.PeriodType {
		case 1:
			period = time.Duration(req.PeriodValue) * time.Minute
		case 2:
			period = time.Duration(req.PeriodValue) * time.Hour
		default:
			k.add("نوع دوره نامعتبر است")
		}
		if period < 10*time.Minute || period > 11*time.Hour {
			k.add("دوره باید بین ۱۰ دقیقه و ۱۱ ساعت باشد")
		}
		for _, t := range []string{req.StartTimeAtDay, req.EndTimeAtDay} {
			if t != "" {
				if _, err := time.Parse(time.TimeOnly, t); err != nil {
					k.add("ساعت روز نامعتبر است")
				}
			}
		}
		if percentage && (req.SendPercent == nil || *req.SendPercent < 1 || *req.SendPercent > 100) {
			k.add("درصد ارسال باید بین ۱ و ۱۰۰ باشد")
		}
		if !percentage && (req.SendCount == nil || *req.SendCount < 1) {
			k.add("تعداد ارسال باید بزرگتر از صفر باشد")
		}
		ops := r.operators
		if !update && req.Operators != nil {
			for _, op := range req.Operators {
				if !slices.Contains(r.operators, op) {
					return fail(65)
				}
			}
			ops = req.Operators
		}
		if code := s.textCode(req.SmsBody); code != 0 {
			return fail(code)
		}
		if code, ok := s.smsSender(req.PrivateNumber); !ok {
			return fail(code)
		}
		if len(k.errs) > 0 {
			return invalid(k.errs...)
		}
		if !update {
			r.periodStart = start
			r.ops = slices.Clone(ops)
			r.state = 5
		}
		r.pinned = nil
		r.periodEnd = end
		r.period = period
		r.sendPercent, r.sendCount = 0, 0
		if percentage {
			r.sendPercent = *req.SendPercent
		} else {
			r.sendCount = *req.SendCount
		}
		r.parts, _, r.persian = smartPrice(req.SmsBody)
		msg := "ارسال دوره ای با موفقیت ثبت شد"
		if update {
			msg = "ارسال دوره ای با موفقیت ویرایش شد"
		}
		return map[string]any{"message": msg, "statusCode": 0, "validationErrors": nil}, http.StatusOK
	}
}

// ---- statistics

// statRows splits a send into delivered 90%, undelivered 8% and
// blacklisted (the rest); before 3 seconds everything is "sent to
// telecom".
func statRows(op int, count int64, parts int, elapsed time.Duration) []map[string]any {
	row := func(st int, n int64) map[string]any {
		return map[string]any{"smsCount": n, "partsCount": n * int64(parts), "statisticsSendStatus": st, "mobileOperator": op}
	}
	if elapsed < 3*time.Second {
		return []map[string]any{row(3, count)}
	}
	delivered := count * 90 / 100
	undelivered := count * 8 / 100
	out := []map[string]any{row(1, delivered), row(2, undelivered)}
	if bl := count - delivered - undelivered; bl > 0 {
		out = append(out, row(5, bl))
	}
	return out
}

// sendsOfLocked lists a request's sends, including simulated periodic
// batches (one per elapsed period and operator).
func (s *Server) sendsOfLocked(r *smartRequest, now time.Time) []*smartSend {
	var out []*smartSend
	for _, id := range sortedKeys(s.outbox) {
		if o := s.outbox[id]; o.requestID == r.id {
			out = append(out, o)
		}
	}
	if r.periodic && r.state != 0 && r.period > 0 {
		end := now
		if r.periodEnd.Before(end) {
			end = r.periodEnd
		}
		price := int64(smartEnglishPrice)
		if r.persian {
			price = smartPersianPrice
		}
		for _, op := range r.ops {
			sent := int64(0)
			for at := r.periodStart; !at.After(end); at = at.Add(r.period) {
				n := r.sendCount
				if r.sendPercent > 0 {
					n = r.audience[op] * int64(r.sendPercent) / 100
				}
				n = min(n, r.audience[op]-sent)
				if n <= 0 {
					break
				}
				sent += n
				out = append(out, &smartSend{requestID: r.id, operator: op, count: n, parts: r.parts, price: price, at: at})
			}
		}
	}
	return out
}

func handlePeriodicStats(s *Server, c *call) (any, int) {
	r := s.smart[queryID(c, "SmartSmsRequestId")]
	if r == nil {
		return fail(63)
	}
	out := []map[string]any{}
	for _, o := range s.sendsOfLocked(r, c.now) {
		out = append(out, statRows(o.operator, o.count, o.parts, c.now.Sub(o.at))...)
	}
	return out, http.StatusOK
}

func handleDailyStats(s *Server, c *call) (any, int) {
	r := s.smart[queryID(c, "SmartSmsRequestId")]
	if r == nil {
		return fail(63)
	}
	var from, to time.Time
	q := c.r.URL.Query()
	if v := q.Get("StartDateTime"); v != "" {
		t, err := jalali.Parse(v)
		if err != nil {
			return fail(37)
		}
		from = t
	}
	if v := q.Get("EndDateTime"); v != "" {
		t, err := jalali.Parse(v)
		if err != nil {
			return fail(37)
		}
		to = t.Add(24 * time.Hour)
	}
	out := []map[string]any{}
	for _, o := range s.sendsOfLocked(r, c.now) {
		if (!from.IsZero() && o.at.Before(from)) || (!to.IsZero() && !o.at.Before(to)) {
			continue
		}
		for _, row := range statRows(o.operator, o.count, o.parts, c.now.Sub(o.at)) {
			row["statisticsDateTime"] = jalali.FromTime(o.at).String()
			out = append(out, row)
		}
	}
	return out, http.StatusOK
}

func handleFinancial(s *Server, c *call) (any, int) {
	r := s.smart[queryID(c, "smartSmsRequestId")]
	if r == nil {
		return fail(63)
	}
	var total, refunded int64
	for _, o := range s.sendsOfLocked(r, c.now) {
		total += o.count * int64(o.parts) * o.price
		if c.now.Sub(o.at) >= 3*time.Second {
			refunded += (o.count * 8 / 100) * int64(o.parts) * o.price
		}
	}
	return map[string]any{"data": map[string]any{"totalPrice": total, "refundedPrice": refunded, "purePrice": total - refunded}, "statusCode": 0}, http.StatusOK
}

func handleOutboxStats(s *Server, c *call) (any, int) {
	o := s.outbox[queryID(c, "scheduledMessageId")]
	if o == nil {
		return []map[string]any{}, http.StatusOK
	}
	return statRows(o.operator, o.count, o.parts, c.now.Sub(o.at)), http.StatusOK
}

// ---- tools

type polygonCheckReq struct {
	MobileOperators []int          `json:"mobileOperators"`
	Polygon         [][][2]float64 `json:"polygon"`
}

func handleCheckPolygon(s *Server, c *call) (any, int) {
	var req polygonCheckReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if len(req.MobileOperators) == 0 || len(req.Polygon) == 0 {
		return fail(25)
	}
	area := true
	for _, pg := range req.Polygon {
		area = area && polygonOK(pg)
	}
	data := []map[string]any{}
	for _, op := range req.MobileOperators {
		if op < 1 || op > 3 {
			return fail(65)
		}
		data = append(data, map[string]any{"mobileOperator": op, "isValid": area && s.polygonOK[op], "isValidArea": area})
	}
	return map[string]any{"message": "اعتبارسنجی با موفقیت انجام شد", "data": data, "statusCode": 0}, http.StatusOK
}
