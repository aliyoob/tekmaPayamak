package pishgamsim

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"tekmapayamak/internal/platform/jalali"
)

// Control API (Options.ControlAPI): JSON endpoints under /__sim/ to script
// the simulator from scripts, the admin panel or another process. No
// authentication: bind cmd/pishgamsim to 127.0.0.1.
//
//	POST /__sim/inbound        {"line","from","text","at"?}         add an MO message ("at": Jalali or RFC 3339, default now)
//	POST /__sim/fail-next      {"method","codes":[…]}               next calls of a method answer these statusCodes
//	POST /__sim/fail-next-http {"method","status","body"}           next call answers a raw HTTP status
//	POST /__sim/delay          {"method","ms"}                      delay every call of a method
//	POST /__sim/forbid         {"method","on"}                      answer 62 (Forbidden)
//	POST /__sim/delivery       {"messageId","number","status"}      pin a recipient's deliveryStatus
//	POST /__sim/script-number  {"number","status"}                  final deliveryStatus of future sends to a number
//	POST /__sim/blacklist      {"numbers":[…]}                      blacklist canonical numbers
//	POST /__sim/credit         {"credit"}                           set the balance (rial)
//	POST /__sim/voice-status   {"voiceId","status"}                 pin a voice file's voiceStatus
//	POST /__sim/voice-otp-errors {"number","otpError","authError"}  nested errors of voice OTPs to a number
//	POST /__sim/smart-status   {"id","status"}                      pin a SmartSMS request's status
//	POST /__sim/reset                                               restore the initial state
//	GET  /__sim/requests                                            requests received so far
//	GET  /__sim/state                                               counts and balance
func (s *Server) controlRoutes() {
	post := func(path string, fn func(dec *json.Decoder) error) {
		s.mux.HandleFunc("POST /__sim/"+path, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(json.NewDecoder(r.Body)); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		})
	}
	post("inbound", func(dec *json.Decoder) error {
		var v struct{ Line, From, Text, At string }
		if err := dec.Decode(&v); err != nil {
			return err
		}
		at := s.clk.Now()
		if v.At != "" {
			t, err := parseAt(v.At)
			if err != nil {
				return err
			}
			at = t
		}
		s.AddInbound(v.Line, v.From, v.Text, at)
		return nil
	})
	post("fail-next", func(dec *json.Decoder) error {
		var v struct {
			Method string
			Codes  []int
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.FailNext(v.Method, v.Codes...)
		return nil
	})
	post("fail-next-http", func(dec *json.Decoder) error {
		var v struct {
			Method string
			Status int
			Body   string
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.FailNextHTTP(v.Method, v.Status, v.Body)
		return nil
	})
	post("delay", func(dec *json.Decoder) error {
		var v struct {
			Method string
			MS     int `json:"ms"`
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.Delay(v.Method, time.Duration(v.MS)*time.Millisecond)
		return nil
	})
	post("forbid", func(dec *json.Decoder) error {
		var v struct {
			Method string
			On     bool
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.Forbid(v.Method, v.On)
		return nil
	})
	post("delivery", func(dec *json.Decoder) error {
		var v struct {
			MessageID int64 `json:"messageId"`
			Number    string
			Status    int
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		return s.SetDelivery(v.MessageID, v.Number, v.Status)
	})
	post("script-number", func(dec *json.Decoder) error {
		var v struct {
			Number string
			Status int
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.ScriptNumber(v.Number, v.Status)
		return nil
	})
	post("blacklist", func(dec *json.Decoder) error {
		var v struct{ Numbers []string }
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.Blacklist(v.Numbers...)
		return nil
	})
	post("credit", func(dec *json.Decoder) error {
		var v struct{ Credit int64 }
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.SetCredit(v.Credit)
		return nil
	})
	post("voice-status", func(dec *json.Decoder) error {
		var v struct {
			VoiceID int64 `json:"voiceId"`
			Status  int
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		return s.SetVoiceStatus(v.VoiceID, v.Status)
	})
	post("voice-otp-errors", func(dec *json.Decoder) error {
		var v struct {
			Number    string
			OTPError  int `json:"otpError"`
			AuthError int `json:"authError"`
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		s.SetVoiceOTPErrors(v.Number, v.OTPError, v.AuthError)
		return nil
	})
	post("smart-status", func(dec *json.Decoder) error {
		var v struct {
			ID     int64 `json:"id"`
			Status int
		}
		if err := dec.Decode(&v); err != nil {
			return err
		}
		return s.SetSmartStatus(v.ID, v.Status)
	})
	s.mux.HandleFunc("POST /__sim/reset", func(w http.ResponseWriter, r *http.Request) {
		s.Reset()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	s.mux.HandleFunc("GET /__sim/requests", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Requests())
	})
	s.mux.HandleFunc("GET /__sim/state", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		state := map[string]any{
			"credit": s.credit, "sends": len(s.sends), "inbound": len(s.inbound), "voices": len(s.voices),
			"campaigns": len(s.campaigns), "clubs": len(s.clubs), "smartRequests": len(s.smart), "smartSends": len(s.outbox),
			"requests": len(s.requests), "lines": s.opts.Lines,
		}
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, state)
	})
}

func parseAt(v string) (time.Time, error) {
	if strings.Contains(v, "/") {
		return jalali.Parse(v)
	}
	return time.Parse(time.RFC3339Nano, v)
}
