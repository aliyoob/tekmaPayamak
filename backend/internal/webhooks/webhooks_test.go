package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"tekmapayamak/internal/platform/clock"
)

func TestSignKnownVector(t *testing.T) {
	// Published Standard Webhooks / Svix example.
	const (
		secret = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
		msgID  = "msg_p5jXN8AQM9LWM0D4loKWxJek"
		want   = "v1,g0hM9SsE+OTPJTGt/tmIKtSyZlE3uFJELVlNIOLJ1OE="
	)
	payload := []byte(`{"test": 2432232314}`)
	got, err := Sign(secret, msgID, time.Unix(1614265330, 0), payload)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Sign = %q, want %q", got, want)
	}
}

func TestSignMatchesIndependentHMAC(t *testing.T) {
	key := []byte("0123456789abcdefghijklmn")
	secret := secretPrefix + base64.StdEncoding.EncodeToString(key)
	ts := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	payload := []byte(`{"type":"message.status_changed","data":{}}`)
	m := hmac.New(sha256.New, key)
	m.Write([]byte("evt_1." + "1796205600" + "."))
	m.Write(payload)
	want := "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
	if ts.Unix() != 1796205600 {
		t.Fatalf("unix = %d", ts.Unix())
	}
	got, err := Sign(secret, "evt_1", ts, payload)
	if err != nil || got != want {
		t.Fatalf("Sign = %q, %v; want %q", got, err, want)
	}
}

func TestSignRejectsBadSecret(t *testing.T) {
	for _, s := range []string{"", "whsec_", "nope", "whsec_!!!"} {
		if _, err := Sign(s, "m", time.Now(), nil); !errors.Is(err, ErrInvalidSecret) {
			t.Errorf("Sign(%q) = %v, want ErrInvalidSecret", s, err)
		}
	}
}

func TestVerify(t *testing.T) {
	secret, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	other, _ := newSecret()
	now := time.Unix(1_800_000_000, 0)
	payload := []byte(`{"a":1}`)
	sig, _ := Sign(secret, "evt_x", now, payload)
	otherSig, _ := Sign(other, "evt_x", now, payload)
	ts := "1800000000"
	tests := []struct {
		name   string
		secret string
		ts     string
		sig    string
		body   []byte
		now    time.Time
		want   error
	}{
		{"valid", secret, ts, sig, payload, now, nil},
		{"valid among several", secret, ts, "v2,abc " + otherSig + " " + sig, payload, now, nil},
		{"wrong secret", other, ts, sig, payload, now, ErrSignatureMismatch},
		{"tampered body", secret, ts, sig, []byte(`{"a":2}`), now, ErrSignatureMismatch},
		{"other version only", secret, ts, strings.Replace(sig, "v1,", "v2,", 1), payload, now, ErrSignatureMismatch},
		{"too old", secret, ts, sig, payload, now.Add(6 * time.Minute), ErrTimestampOutOfRange},
		{"in the future", secret, ts, sig, payload, now.Add(-6 * time.Minute), ErrTimestampOutOfRange},
		{"bad timestamp", secret, "x", sig, payload, now, ErrTimestampOutOfRange},
		{"bad secret", "whsec_", ts, sig, payload, now, ErrInvalidSecret},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Verify(tt.secret, "evt_x", tt.ts, tt.sig, tt.body, 5*time.Minute, tt.now)
			if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
				t.Fatalf("Verify = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestNewSecretFormat(t *testing.T) {
	s, err := newSecret()
	if err != nil {
		t.Fatal(err)
	}
	key, err := secretKey(s)
	if err != nil || len(key) != secretBytes {
		t.Fatalf("secret %q: key len %d, err %v", s, len(key), err)
	}
	s2, _ := newSecret()
	if s == s2 {
		t.Fatal("secrets repeat")
	}
}

func TestValidateURL(t *testing.T) {
	tests := []struct {
		url          string
		allowPrivate bool
		ok           bool
	}{
		{"https://example.com/hook", false, true},
		{"https://example.com:8443/hook?token=x", false, true},
		{"http://example.com/hook", false, false},
		{"http://example.com/hook", true, true},
		{"http://127.0.0.1:9000/hook", true, true},
		{"https://127.0.0.1/hook", false, false},
		{"https://10.1.2.3/hook", false, false},
		{"https://[::1]/hook", false, false},
		{"https://100.64.0.1/hook", false, false},
		{"https://localhost/hook", false, false},
		{"https://api.localhost/hook", false, false},
		{"https://8.8.8.8/hook", false, true},
		{"ftp://example.com/hook", true, false},
		{"https://user:pw@example.com/hook", false, false},
		{"https://example.com/hook#frag", false, false},
		{"/relative", true, false},
		{"https://", true, false},
		{"", true, false},
		{"https://example.com/" + strings.Repeat("a", 2000), false, false},
	}
	for _, tt := range tests {
		err := validateURL(tt.url, tt.allowPrivate)
		if (err == nil) != tt.ok {
			t.Errorf("validateURL(%.60q, %v) = %v, want ok=%v", tt.url, tt.allowPrivate, err, tt.ok)
		}
		if err != nil && !errors.Is(err, ErrInvalidURL) {
			t.Errorf("validateURL(%.60q) error %v does not wrap ErrInvalidURL", tt.url, err)
		}
	}
}

func TestNormalizeEvents(t *testing.T) {
	got, err := normalizeEvents([]string{EventInboundReceived, EventMessageStatusChanged, EventInboundReceived})
	if err != nil || len(got) != 2 || got[0] != EventInboundReceived || got[1] != EventMessageStatusChanged {
		t.Fatalf("normalizeEvents = %v, %v", got, err)
	}
	for _, bad := range [][]string{nil, {}, {"message.deleted"}, {EventInboundReceived, ""}} {
		if _, err := normalizeEvents(bad); !errors.Is(err, ErrInvalidEvents) {
			t.Errorf("normalizeEvents(%v) = %v, want ErrInvalidEvents", bad, err)
		}
	}
	if !ValidEvent(EventMessageStatusChanged) || ValidEvent("x") || len(EventTypes()) != 2 {
		t.Fatal("ValidEvent/EventTypes")
	}
}

func TestNextRetrySchedule(t *testing.T) {
	fc := clock.NewFake(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	w := &DeliverWorker{s: &Service{Clock: fc}}
	want := []time.Duration{5 * time.Second, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 5 * time.Hour,
		10 * time.Hour, 10 * time.Hour, 10 * time.Hour, 10 * time.Hour, 12 * time.Hour, 12 * time.Hour}
	var total time.Duration
	for i, d := range want {
		job := &river.Job[DeliverArgs]{JobRow: &rivertype.JobRow{Attempt: i + 1, MaxAttempts: MaxDeliveryAttempts}}
		if got := w.NextRetry(job).Sub(fc.Now()); got != d {
			t.Errorf("after attempt %d: %v, want %v", i+1, got, d)
		}
		total += d
	}
	if len(want) != MaxDeliveryAttempts-1 {
		t.Fatalf("schedule has %d retries for %d attempts", len(want), MaxDeliveryAttempts)
	}
	if total < 71*time.Hour || total > 73*time.Hour {
		t.Fatalf("retries span %v, want ≈72h", total)
	}
	if retryDelay(0) != 5*time.Second || retryDelay(99) != 12*time.Hour {
		t.Fatal("retryDelay bounds")
	}
	if a := (DeliverArgs{}).InsertOpts(); a.MaxAttempts != MaxDeliveryAttempts || a.Queue != "webhooks" {
		t.Fatalf("InsertOpts = %+v", a)
	}
}

func TestPublicIPAndDialGuard(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.0.0.1", "172.16.5.4", "192.168.1.1", "169.254.169.254", "100.64.1.1",
		"0.0.0.0", "224.0.0.1", "255.255.255.255", "::1", "::", "fe80::1", "fc00::1", "::ffff:127.0.0.1",
		"64:ff9b::7f00:1", "198.18.0.1"}
	for _, s := range blocked {
		if publicIP(netip.MustParseAddr(s)) {
			t.Errorf("publicIP(%s) = true", s)
		}
		if err := guardDial("tcp", netip.AddrPortFrom(netip.MustParseAddr(s), 443).String(), nil); !errors.Is(err, errBlockedAddress) {
			t.Errorf("guardDial(%s) = %v", s, err)
		}
	}
	for _, s := range []string{"8.8.8.8", "185.143.232.1", "2001:4860:4860::8888"} {
		if !publicIP(netip.MustParseAddr(s)) {
			t.Errorf("publicIP(%s) = false", s)
		}
		if err := guardDial("tcp", netip.AddrPortFrom(netip.MustParseAddr(s), 443).String(), nil); err != nil {
			t.Errorf("guardDial(%s) = %v", s, err)
		}
	}
	if err := guardDial("tcp", "not-an-address", nil); err == nil {
		t.Error("guardDial accepted a malformed address")
	}
}

func TestSanitizeError(t *testing.T) {
	long := strings.Repeat("خطا", 200) // 2-byte runes
	got := sanitizeError(long)
	if len(got) > maxErrorLen || !strings.HasPrefix(long, got) {
		t.Fatalf("len %d", len(got))
	}
	if got := sanitizeError("a\x00b\xffc"); got != "ab?c" {
		t.Fatalf("sanitizeError = %q", got)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 2, 1, 2, 3, 456789000, time.UTC)
	id := "01938a2e-7c4b-7000-8000-000000000001"
	gotAt, gotID, err := decodeCursor(encodeCursor(at, id))
	if err != nil || !gotAt.Equal(at) || gotID != id {
		t.Fatalf("decode = %v %q %v", gotAt, gotID, err)
	}
	for _, bad := range []string{"!!", base64.RawURLEncoding.EncodeToString([]byte("x|y")), base64.RawURLEncoding.EncodeToString([]byte("nobar"))} {
		if _, _, err := decodeCursor(bad); !errors.Is(err, ErrInvalidCursor) {
			t.Errorf("decodeCursor(%q) = %v", bad, err)
		}
	}
	if clampLimit(0) != 50 || clampLimit(500) != 200 || clampLimit(7) != 7 {
		t.Fatal("clampLimit")
	}
}
