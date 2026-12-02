package pishgamsim

import "net/http"

// item is a lookup entry ({id, name}).
type item struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func lookup(items []item) func(*Server, *call) (any, int) {
	return func(*Server, *call) (any, int) { return items, http.StatusOK }
}

func idSet(items ...[]item) map[int64]bool {
	m := map[int64]bool{}
	for _, list := range items {
		for _, it := range list {
			m[it.ID] = true
		}
	}
	return m
}

// provinces keeps the ids of the guide's sample (10 Tehran, 11 Gilan, 24
// Fars); the others are simulator ids.
var provinces = []item{
	{1, "آذربایجان شرقی"}, {2, "آذربایجان غربی"}, {3, "اردبیل"}, {4, "اصفهان"}, {5, "البرز"},
	{6, "ایلام"}, {7, "بوشهر"}, {8, "چهارمحال و بختیاری"}, {9, "خراسان جنوبی"}, {10, "تهران"},
	{11, "گیلان"}, {12, "خراسان رضوی"}, {13, "خراسان شمالی"}, {14, "خوزستان"}, {15, "زنجان"},
	{16, "سمنان"}, {17, "سیستان و بلوچستان"}, {18, "قزوین"}, {19, "قم"}, {20, "کردستان"},
	{21, "کرمان"}, {22, "کرمانشاه"}, {23, "کهگیلویه و بویراحمد"}, {24, "فارس"}, {25, "گلستان"},
	{26, "لرستان"}, {27, "مازندران"}, {28, "مرکزی"}, {29, "هرمزگان"}, {30, "همدان"}, {31, "یزد"},
}

// cities by province id (Tehran's ids are the guide's sample).
var cities = map[int64][]item{
	10: {{401, "تهران"}, {402, "شهریار"}, {403, "اسلامشهر"}},
	4:  {{101, "اصفهان"}, {102, "کاشان"}, {103, "نجف‌آباد"}},
	12: {{121, "مشهد"}, {122, "نیشابور"}},
	24: {{241, "شیراز"}, {242, "مرودشت"}},
	11: {{111, "رشت"}, {112, "بندر انزلی"}},
}

var airports = []item{
	{1, "فرودگاه بین المللی مهرآباد"}, {2, "فرودگاه بین المللی امام خمینی"}, {3, "فرودگاه بین المللی شهید هاشمی‌نژاد مشهد"},
	{4, "فرودگاه بین المللی شهید دستغیب شیراز"}, {5, "فرودگاه بین المللی شهید بهشتی اصفهان"}, {6, "فرودگاه بین المللی کیش"},
}

var deviceBrands = []item{{1, "Samsung"}, {2, "Apple"}, {3, "Xiaomi"}, {4, "Huawei"}, {5, "Nokia"}}

var deviceTypes = []item{{1, "هوشمند"}, {2, "ساده"}, {3, "تبلت"}, {4, "مودم"}}

var (
	knownProvinces = idSet(provinces)
	knownAirports  = idSet(airports)
	knownCities    = func() map[int64]bool {
		var all [][]item
		for _, cs := range cities {
			all = append(all, cs)
		}
		return idSet(all...)
	}()
)
