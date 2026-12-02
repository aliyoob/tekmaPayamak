package pishgamsim

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"tekmapayamak/internal/platform/clock"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type client struct {
	t   *testing.T
	url string
	tok string
}

func start(t *testing.T, o Options) (*Server, *client, *clock.Fake) {
	t.Helper()
	clk := clock.NewFake(t0)
	o.Clock = clk
	s := New(o)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	return s, &client{t: t, url: srv.URL, tok: DefaultToken}, clk
}

func (c *client) do(method, path, body string) (int, map[string]any, string) {
	c.t.Helper()
	req, _ := http.NewRequest(method, c.url+path, strings.NewReader(body))
	if c.tok != "" {
		req.Header.Set("Authorization", c.tok)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	return resp.StatusCode, m, string(raw)
}

func code(m map[string]any) int {
	f, _ := m["statusCode"].(float64)
	return int(f)
}

func TestAuthentication(t *testing.T) {
	_, c, _ := start(t, Options{AllowedIPs: []string{"127.0.0.1"}})
	if st, m, _ := c.do("GET", "/Messages/GetCredit", ""); st != 200 || code(m) != 0 || m["credit"].(float64) != 1e9 {
		t.Errorf("ok: %d %v", st, m)
	}
	c.tok = ""
	if st, m, _ := c.do("GET", "/Messages/GetCredit", ""); st != 200 || code(m) != 33 {
		t.Errorf("no token: %d %v", st, m)
	}
	c.tok = "Bearer " + DefaultToken // the guide sends the raw token
	if st, m, _ := c.do("GET", "/Messages/GetCredit", ""); code(m) != 34 || st != 200 {
		t.Errorf("bearer: %d %v", st, m)
	}
	// Methods whose success is not an object answer errors with non-2xx.
	if st, m, _ := c.do("GET", "/SmartSms/GetProvinces", ""); st != 401 || code(m) != 34 {
		t.Errorf("array method: %d %v", st, m)
	}
	_, c2, _ := start(t, Options{AllowedIPs: []string{"10.0.0.1"}})
	if _, m, _ := c2.do("GET", "/Messages/GetCredit", ""); code(m) != 35 {
		t.Errorf("ip: %v", m)
	}
	_, c3, _ := start(t, Options{ErrorsAsHTTP: true})
	c3.tok = "nope"
	if st, m, _ := c3.do("GET", "/Messages/GetCredit", ""); st != 401 || code(m) != 34 {
		t.Errorf("errors as HTTP: %d %v", st, m)
	}
	if st, _, _ := c.do("POST", "/Messages/GetCredit", ""); st != 405 {
		t.Errorf("method not allowed: %d", st)
	}
}

func TestStrictJSON(t *testing.T) {
	_, c, _ := start(t, Options{})
	st, m, _ := c.do("POST", "/Messages/Send", `{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["09121111111"],"sendAt":"x"}`)
	if st != 400 || m["errors"] == nil {
		t.Errorf("unknown field: %d %v", st, m)
	}
	if st, _, _ := c.do("POST", "/Messages/Send", `{"otpId":"1"}`); st != 400 {
		t.Errorf("wrong type: %d", st)
	}
	_, lc, _ := start(t, Options{LenientJSON: true})
	if st, m, _ := lc.do("POST", "/Messages/Send", `{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["09121111111"],"extra":1}`); st != 200 || code(m) != 1 {
		t.Errorf("lenient: %d %v", st, m)
	}
}

func TestSendRules(t *testing.T) {
	s, c, clk := start(t, Options{BlockLinks: true, Blacklist: []string{"989123333333"}})
	send := func(body string) map[string]any {
		_, m, _ := c.do("POST", "/Messages/Send", body)
		return m
	}
	many := make([]string, 101)
	for i := range many {
		many[i] = fmt.Sprintf(`"98912%07d"`, i)
	}
	cases := map[string]struct {
		body string
		code int
	}{
		"unknown sender":     {`{"senderNumber":"1","messageBodies":["x"],"recipientNumbers":["09121111111"]}`, 17},
		"voice line for sms": {`{"senderNumber":"913000000","messageBodies":["x"],"recipientNumbers":["09121111111"]}`, 17},
		"no recipients":      {`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":[]}`, 7},
		"101 recipients":     {`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":[` + strings.Join(many, ",") + `]}`, 26},
		"no bodies":          {`{"senderNumber":"5000123321123","messageBodies":[],"recipientNumbers":["09121111111"]}`, 24},
		"count mismatch":     {`{"senderNumber":"5000123321123","messageBodies":["a","b"],"recipientNumbers":["09121111111"]}`, 4},
		"filtered":           {`{"senderNumber":"5000123321123","messageBodies":["filteredword"],"recipientNumbers":["09121111111"]}`, 5},
		"link":               {`{"senderNumber":"5000123321123","messageBodies":["see https://x.ir"],"recipientNumbers":["09121111111"]}`, 6},
		"bad date":           {`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["09121111111"],"sendDateTime":"2024-01-01"}`, 37},
		"all blacklisted":    {`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["989123333333"]}`, 22},
		"parts over 100":     {`{"senderNumber":"5000123321123","messageBodies":["` + strings.Repeat("س", 140) + `"],"recipientNumbers":[` + strings.Join(many[:34], ",") + `]}`, 23},
	}
	for name, tc := range cases {
		if m := send(tc.body); code(m) != tc.code {
			t.Errorf("%s: %v", name, m)
		}
	}
	m := send(`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["09121111111","989121111111","123","989123333333"]}`)
	if code(m) != 1 || m["blackListCount"].(float64) != 1 || len(m["invalidInputs"].([]any)) != 1 {
		t.Fatalf("mixed: %v", m)
	}
	id := int64(m["messageId"].(float64))
	// 1 accepted recipient × 1 part.
	if s.Credit() != 1e9-1200 {
		t.Errorf("credit %d", s.Credit())
	}
	status := func() []any {
		_, d, _ := c.do("POST", "/Messages/GetDelivery", fmt.Sprintf(`{"messageId":%d,"recipientNumbers":["09121111111","989123333333","989129999999"]}`, id))
		return d["numberDeliveryStatus"].([]any)
	}
	st := func(i int) int { return int(status()[i].(map[string]any)["deliveryStatus"].(float64)) }
	if st(0) != 35 || st(1) != 14 || st(2) != 34 {
		t.Errorf("t0 %v", status())
	}
	clk.Advance(5 * time.Second)
	if st(0) != 1 {
		t.Errorf("delivered %v", status())
	}
	s.SetCredit(0)
	if m := send(`{"senderNumber":"5000123321123","messageBodies":["x"],"recipientNumbers":["09121111111"]}`); code(m) != 66 {
		t.Errorf("no credit %v", m)
	}
}

func TestGetMessageMarkAsRead(t *testing.T) {
	s, c, _ := start(t, Options{})
	s.AddInbound("5000123321123", "09121234567", "a", t0.Add(time.Second))
	s.AddInbound("5000123321123", "09121234567", "b", t0.Add(2*time.Second))
	get := func(mark bool) int {
		_, m, _ := c.do("POST", "/Messages/GetMessage", fmt.Sprintf(`{"dateTimeFrom":"1405/09/10 13:30:00","dateTimeTo":"1405/09/10 13:31:00","privateNumber":"5000123321123","markAsRead":%v}`, mark))
		return len(m["messages"].([]any))
	}
	if get(false) != 2 || get(false) != 2 {
		t.Error("markAsRead=false must not consume")
	}
	if get(true) != 2 || get(true) != 0 || get(false) != 2 {
		t.Error("markAsRead=true hides read messages from later markAsRead=true calls")
	}
	if st, _, _ := c.do("POST", "/Messages/GetMessage", `{"dateTimeFrom":"1405/09/10 13:30:00","dateTimeTo":"1405/09/10 13:31:00","privateNumber":"5000123321123"}`); st != 400 {
		t.Errorf("markAsRead is required: %d", st)
	}
	if _, m, _ := c.do("POST", "/Messages/GetMessage", `{"dateTimeFrom":"1405/09/10 13:32:00","dateTimeTo":"1405/09/10 13:31:00","privateNumber":"5000123321123","markAsRead":false}`); code(m) != 37 {
		t.Errorf("reversed window: %v", m)
	}
}

func TestControlAPI(t *testing.T) {
	s, c, _ := start(t, Options{ControlAPI: true})
	post := func(path, body string) int {
		resp, err := http.Post(c.url+"/__sim/"+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post("inbound", `{"line":"5000123321123","from":"09121234567","text":"لغو11","at":"1405/09/10 13:30:05"}`) != 200 {
		t.Fatal("inbound")
	}
	if post("fail-next", `{"method":"GetCredit","codes":[66]}`) != 200 || post("credit", `{"credit":5}`) != 200 {
		t.Fatal("scripting")
	}
	if _, m, _ := c.do("GET", "/Messages/GetCredit", ""); code(m) != 66 {
		t.Errorf("fail-next %v", m)
	}
	if _, m, _ := c.do("GET", "/Messages/GetCredit", ""); m["credit"].(float64) != 5 {
		t.Errorf("credit %v", m)
	}
	if post("delivery", `{"messageId":1,"number":"x","status":1}`) != 400 {
		t.Error("unknown send must be refused")
	}
	if post("fail-next-http", `{"method":"GetCredit","status":502,"body":"bad gateway"}`) != 200 {
		t.Fatal("fail-next-http")
	}
	if st, _, raw := c.do("GET", "/Messages/GetCredit", ""); st != 502 || raw != "bad gateway" {
		t.Errorf("raw failure %d %q", st, raw)
	}
	resp, _ := http.Get(c.url + "/__sim/state")
	var state map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&state)
	resp.Body.Close()
	if state["inbound"].(float64) != 1 || state["credit"].(float64) != 5 {
		t.Errorf("state %v", state)
	}
	resp, _ = http.Get(c.url + "/__sim/requests")
	var reqs []Recorded
	_ = json.NewDecoder(resp.Body).Decode(&reqs)
	resp.Body.Close()
	if len(reqs) != 3 || reqs[0].Endpoint != "GetCredit" {
		t.Errorf("requests %+v", reqs)
	}
	if post("reset", ``) != 200 || s.Credit() != 1e9 || len(s.Requests()) != 0 {
		t.Error("reset")
	}
	// The control API is not mounted by default.
	_, plain, _ := start(t, Options{})
	if r, _ := http.Post(plain.url+"/__sim/reset", "application/json", nil); r.StatusCode != 404 {
		t.Errorf("control API mounted without ControlAPI: %d", r.StatusCode)
	}
}

func TestRender(t *testing.T) {
	cases := []struct {
		tpl    string
		params []string
		want   string
		code   int
	}{
		{"سلام {0}، کد ورود شما: {1}", []string{"علی", "1234"}, "سلام علی، کد ورود شما: 1234", 0},
		{"کد: {0} {0}", []string{"9"}, "کد: 9 9", 0},
		{"کد: {0}", []string{"1", "2"}, "", 29},
		{"کد: {0}", []string{" "}, "", 30},
	}
	for _, tc := range cases {
		got, code := render(tc.tpl, tc.params)
		if got != tc.want || code != tc.code {
			t.Errorf("render(%q, %q) = %q, %d", tc.tpl, tc.params, got, code)
		}
	}
}
