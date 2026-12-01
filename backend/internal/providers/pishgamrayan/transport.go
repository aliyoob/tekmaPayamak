package pishgamrayan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"tekmapayamak/internal/providers"
)

// shape is the JSON shape of a successful response.
type shape uint8

const (
	shapeObject shape = iota // {"statusCode": …, …}
	shapeArray               // bare JSON array; errors come as an object with statusCode
	shapeText                // bare JSON string (GetIp)
	shapeRaw                 // undocumented shape: any 2xx JSON array/object without an error statusCode, into *json.RawMessage
)

// endpoint describes one provider method.
type endpoint struct {
	name   string // method name as in the guide, e.g. "SendOtp"
	method string // HTTP method
	path   string // e.g. "/Messages/SendOtp"
	// success lists the statusCodes meaning success for this method (the
	// guide's per-method code: 0 generally, 1 Send/voice, 2 P2P, 32 OTP, 41
	// voice OTP, 50 upload).
	success []StatusCode
	// mutating marks methods that send, create, change or delete something
	// upstream. Once such a request was written its outcome is unknown
	// until we read the answer, so lost answers are ClassAmbiguous; and the
	// request is not cancelled by the caller's context once it left (see
	// transport.call).
	mutating bool
	shape    shape
}

func wsEP(name, method string, mutating bool, sh shape, success ...StatusCode) endpoint {
	if len(success) == 0 {
		success = []StatusCode{CodeSuccess}
	}
	return endpoint{name: name, method: method, path: "/Messages/" + name, success: success, mutating: mutating, shape: sh}
}

func smartEP(name, method string, mutating bool, sh shape) endpoint {
	return endpoint{name: name, method: method, path: "/SmartSms/" + name, success: []StatusCode{CodeSuccess}, mutating: mutating, shape: sh}
}

// maxResponseBytes bounds every response body we read.
const maxResponseBytes = 8 << 20

// transport performs authenticated JSON calls against one base URL with
// one account's token.
type transport struct {
	base    string // absolute URL without trailing slash
	token   string
	hc      *http.Client
	timeout time.Duration
	log     *slog.Logger
}

func newTransport(baseURL, token string, hc *http.Client, timeout time.Duration, log *slog.Logger) *transport {
	if hc == nil {
		hc = http.DefaultClient
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &transport{base: strings.TrimRight(baseURL, "/"), token: token, hc: hc, timeout: timeout, log: log}
}

// call sends in (nil = no body) to ep and decodes a successful answer into
// out. Every error is a classified *providers.Error.
//
// Context: a canceled or expired ctx before sending returns ClassTransient
// (nothing was sent). Reads use ctx bounded by the account timeout. A
// mutating call, once started, runs under context.WithoutCancel(ctx)
// bounded only by the account timeout (and the shared client's Timeout),
// so a worker's soft-stop cancellation never turns a request the provider
// already executed into an AMBIGUOUS one.
func (t *transport) call(ctx context.Context, ep endpoint, query url.Values, in, out any) error {
	if t.token == "" {
		return noTokenError()
	}
	if err := ctx.Err(); err != nil {
		return transportError(ep, err, false)
	}
	var body io.Reader
	var payload []byte
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return badRequest(providers.ScopeRequest, "encode "+ep.name+" request: "+err.Error())
		}
		payload = b
		body = bytes.NewReader(b)
	}
	u := t.base + ep.path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}

	rctx := ctx
	if ep.mutating {
		rctx = context.WithoutCancel(ctx)
	}
	if t.timeout > 0 {
		var cancel context.CancelFunc
		rctx, cancel = context.WithTimeout(rctx, t.timeout)
		defer cancel()
	}
	var wrote atomic.Bool
	rctx = httptrace.WithClientTrace(rctx, &httptrace.ClientTrace{
		WroteRequest: func(i httptrace.WroteRequestInfo) {
			if i.Err == nil {
				wrote.Store(true)
			}
		},
	})
	req, err := http.NewRequestWithContext(rctx, ep.method, u, body)
	if err != nil {
		return badRequest(providers.ScopeAccount, "build "+ep.name+" request: "+err.Error())
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	// The guide: "Authorization: <token>" — the raw token, no "Bearer".
	req.Header.Set("Authorization", t.token)

	start := time.Now()
	resp, err := t.hc.Do(req)
	if err != nil {
		pe := transportError(ep, err, wrote.Load())
		t.log.WarnContext(ctx, "pishgamrayan call failed", slog.String("method", ep.name),
			slog.String("class", string(pe.Class)), slog.Duration("took", time.Since(start)), slog.String("err", err.Error()))
		return pe
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		// The provider answered (it processed the request) but the body
		// was cut: the outcome is unknown for a mutating call.
		return badResponse(ep, resp.StatusCode, err)
	}
	if len(raw) > maxResponseBytes {
		return badResponse(ep, resp.StatusCode, errors.New("response body too large"))
	}
	derr := decode(ep, resp, raw, out)
	if derr != nil {
		t.log.InfoContext(ctx, "pishgamrayan call returned an error", slog.String("method", ep.name),
			slog.Int("http", resp.StatusCode), slog.String("code", derr.Code), slog.String("class", string(derr.Class)),
			slog.Duration("took", time.Since(start)))
		return derr
	}
	return nil
}

// decode interprets a response according to ep.shape. It returns nil only
// for a success answer decoded into out.
func decode(ep endpoint, resp *http.Response, raw []byte, out any) *providers.Error {
	trimmed := bytes.TrimSpace(raw)
	ok2xx := resp.StatusCode >= 200 && resp.StatusCode < 300
	first := byte(0)
	if len(trimmed) > 0 {
		first = trimmed[0]
	}
	var probe errorProbe
	probed := first == '{' && json.Unmarshal(trimmed, &probe) == nil

	switch ep.shape {
	case shapeArray:
		if first == '[' && ok2xx {
			if err := json.Unmarshal(trimmed, out); err != nil {
				return badResponse(ep, resp.StatusCode, err)
			}
			return nil
		}
		if probed && probe.StatusCode != nil {
			if pe := codeError(ep, resp.StatusCode, *probe.StatusCode, probe); pe != nil {
				return pe
			}
			// statusCode 0 around the list: accept {"data"|"result"|"items": [...]}.
			if list := wrappedList(trimmed); list != nil {
				if err := json.Unmarshal(list, out); err != nil {
					return badResponse(ep, resp.StatusCode, err)
				}
				return nil
			}
			return badResponse(ep, resp.StatusCode, errors.New("success without a list"))
		}
	case shapeText:
		if ok2xx && first == '"' {
			if err := json.Unmarshal(trimmed, out); err != nil {
				return badResponse(ep, resp.StatusCode, err)
			}
			return nil
		}
		if probed && probe.StatusCode != nil {
			if pe := codeError(ep, resp.StatusCode, *probe.StatusCode, probe); pe != nil {
				return pe
			}
			return badResponse(ep, resp.StatusCode, errors.New("success without a value"))
		}
		if ok2xx && len(trimmed) > 0 && first != '{' && first != '[' {
			if s, ok := out.(*string); ok {
				*s = string(trimmed)
				return nil
			}
		}
	case shapeRaw:
		if probed && probe.StatusCode != nil {
			if pe := codeError(ep, resp.StatusCode, *probe.StatusCode, probe); pe != nil {
				return pe
			}
		}
		if ok2xx && (first == '[' || first == '{') {
			if raw, ok := out.(*json.RawMessage); ok {
				*raw = append(json.RawMessage(nil), trimmed...)
				return nil
			}
		}
	default:
		if probed && probe.StatusCode != nil {
			if pe := codeError(ep, resp.StatusCode, *probe.StatusCode, probe); pe != nil {
				// Decode what we can: callers may want the details.
				_ = json.Unmarshal(trimmed, out)
				return pe
			}
			if err := json.Unmarshal(trimmed, out); err != nil {
				return badResponse(ep, resp.StatusCode, err)
			}
			return nil
		}
	}
	if ok2xx {
		return badResponse(ep, resp.StatusCode, fmt.Errorf("unexpected %s response shape", ep.name))
	}
	return httpError(ep, resp, probe)
}

// wrappedList returns the array under "data", "result" or "items" of a
// JSON object, or nil.
func wrappedList(obj []byte) json.RawMessage {
	var m map[string]json.RawMessage
	if json.Unmarshal(obj, &m) != nil {
		return nil
	}
	for _, k := range []string{"data", "result", "items"} {
		if v := bytes.TrimSpace(m[k]); len(v) > 0 && v[0] == '[' {
			return v
		}
	}
	return nil
}
