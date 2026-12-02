package pishgamsim

import (
	"encoding/base64"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"tekmapayamak/internal/platform/jalali"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
)

// ---- state

type recipState struct {
	final  int  // deliveryStatus reached at the end of the progression
	fixed  *int // status from the start (14 blacklisted)
	pinned *int // SetDelivery
}

type sendRecord struct {
	id         int64
	at         time.Time
	recipients map[string]*recipState // canonical number → state
}

type inboundMsg struct {
	line, from, text string
	at               time.Time
	read             bool
}

type voiceFile struct {
	id      int64
	sender  string
	title   string
	created time.Time
	pinned  *int
}

type phonebook struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func canonicalOr(n string) string {
	if c, err := msisdn.Normalize(n); err == nil {
		return c
	}
	return strings.TrimSpace(n)
}

func (s *Server) lineLocked(number string) *Line {
	for i := range s.opts.Lines {
		if s.opts.Lines[i].Number == number {
			return &s.opts.Lines[i]
		}
	}
	return nil
}

// deliveryLocked is a recipient's current deliveryStatus.
func (s *Server) deliveryLocked(rec *sendRecord, rs *recipState, now time.Time) int {
	switch {
	case rs.pinned != nil:
		return *rs.pinned
	case rs.fixed != nil:
		return *rs.fixed
	}
	steps := s.opts.Progression
	elapsed := now.Sub(rec.at)
	st, last := 0, -1
	for i, step := range steps {
		if elapsed >= step.After {
			st, last = step.Status, i
		}
	}
	if last == len(steps)-1 {
		return rs.final
	}
	return st
}

func wsMethods() []method {
	get := func(name string, objectOK bool, h func(*Server, *call) (any, int)) method {
		return method{name: name, verb: http.MethodGet, prefix: "/Messages/", objectOK: objectOK, handle: h}
	}
	post := func(name string, h func(*Server, *call) (any, int)) method {
		return method{name: name, verb: http.MethodPost, prefix: "/Messages/", objectOK: true, handle: h}
	}
	return []method{
		get("GetIp", false, func(s *Server, c *call) (any, int) { return c.remote, http.StatusOK }),
		get("GetCredit", true, func(s *Server, c *call) (any, int) {
			return map[string]any{"statusCode": 0, "credit": s.credit}, http.StatusOK
		}),
		get("PrivateNumberList", true, func(s *Server, c *call) (any, int) {
			return map[string]any{"statusCode": 0, "numbers": s.opts.Lines}, http.StatusOK
		}),
		get("GetIpCreditPrivateNumberPhonebook", true, func(s *Server, c *call) (any, int) {
			return map[string]any{"statusCode": 0, "ip": c.remote, "credit": s.credit, "numbers": s.opts.Lines, "organizationPhonebooks": s.books}, http.StatusOK
		}),
		post("Send", handleSend),
		post("SendOtp", handleSendOtp),
		post("SendP2POtpSms", handleSendP2POtp),
		post("GetDelivery", handleGetDelivery),
		post("GetMultipleSmsDeliveries", handleGetMultipleDeliveries),
		post("GetMessage", handleGetMessage),
		post("SendVoiceWithText", handleSendVoiceWithText),
		post("SendVoiceOtp", handleSendVoiceOtp),
		post("SendVoice", handleSendVoice),
		post("UploadVoiceMessage", handleUploadVoice),
		post("GetVoiceStatus", handleGetVoiceStatus),
		post("CreateVoiceMessageGroup", handleCreateVoiceGroup),
		get("GetVoiceMessageGroups", false, func(s *Server, c *call) (any, int) {
			ids := make([]int64, 0, len(s.groups))
			for id := range s.groups {
				ids = append(ids, id)
			}
			slices.Sort(ids)
			out := make([]map[string]any, 0, len(ids))
			for _, id := range ids {
				out = append(out, map[string]any{"id": id, "title": s.groups[id]})
			}
			return out, http.StatusOK
		}),
		get("PhonebookList", true, func(s *Server, c *call) (any, int) {
			return map[string]any{"statusCode": 0, "organizationPhonebooks": s.books}, http.StatusOK
		}),
		post("AddContact", handleAddContact),
	}
}

// ---- SMS

type sendReq struct {
	SenderNumber     string   `json:"senderNumber"`
	MessageBodies    []string `json:"messageBodies"`
	RecipientNumbers []string `json:"recipientNumbers"`
	SendDateTime     *string  `json:"sendDateTime"`
}

type target struct {
	number string // as sent
	text   string
	// perText: the text is this recipient's own (P2P), so a bad text only
	// drops this recipient (invalidInputs) instead of failing the call.
	perText bool
}

func (s *Server) smsSender(sender string) (int, bool) {
	if sender == "" {
		return 17, false
	}
	if l := s.lineLocked(sender); l == nil || l.Type != 1 {
		return 17, false
	}
	return 0, true
}

func (s *Server) textCode(text string) int {
	switch {
	case strings.TrimSpace(text) == "":
		return 24
	case containsFold(text, s.opts.FilteredWords):
		return 5
	case s.opts.BlockLinks && hasLink(text):
		return 6
	}
	return 0
}

func handleSend(s *Server, c *call) (any, int) {
	var req sendReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if code, ok := s.smsSender(req.SenderNumber); !ok {
		return fail(code)
	}
	switch {
	case len(req.RecipientNumbers) == 0:
		return fail(7)
	case len(req.RecipientNumbers) > 100:
		return fail(26)
	case len(req.MessageBodies) == 0:
		return fail(24)
	}
	p2p := len(req.MessageBodies) > 1
	if p2p && len(req.MessageBodies) != len(req.RecipientNumbers) {
		return fail(4)
	}
	if w := s.opts.SendWindow; w != nil {
		lt := c.now.In(jalali.Tehran())
		m := lt.Hour()*60 + lt.Minute()
		if m < w[0] || m >= w[1] {
			return fail(12)
		}
	}
	if req.SendDateTime != nil && *req.SendDateTime != "" {
		if _, err := jalali.Parse(*req.SendDateTime); err != nil {
			return fail(37)
		}
	}
	targets := make([]target, len(req.RecipientNumbers))
	for i, n := range req.RecipientNumbers {
		if p2p {
			targets[i] = target{number: n, text: req.MessageBodies[i], perText: true}
		} else {
			targets[i] = target{number: n, text: req.MessageBodies[0]}
		}
	}
	if !p2p {
		if code := s.textCode(req.MessageBodies[0]); code != 0 {
			return fail(code)
		}
	}
	code := 1
	if p2p {
		code = 2
	}
	return s.dispatchLocked(c, targets, code)
}

// dispatchLocked removes invalid, duplicate and blacklisted recipients,
// enforces 23/22/57/66, records the send and builds MessageResponse.
func (s *Server) dispatchLocked(c *call, targets []target, success int) (any, int) {
	total := 0
	for _, t := range targets {
		total += max(smsparts.Count(t.text).Parts, 1)
	}
	if total > 100 {
		return fail(23)
	}
	type acc struct {
		number string
		parts  int
	}
	var (
		accepted    []acc
		blacklisted []string
		invalid     = []map[string]string{}
		textBad     = 0
		seen        = map[string]bool{}
	)
	for _, t := range targets {
		canon, err := msisdn.Normalize(t.number)
		if err != nil {
			invalid = append(invalid, map[string]string{"recipientNumber": t.number, "messageBody": t.text})
			continue
		}
		if seen[canon] {
			continue // duplicates are removed silently
		}
		seen[canon] = true
		if t.perText && s.textCode(t.text) != 0 {
			invalid = append(invalid, map[string]string{"recipientNumber": t.number, "messageBody": t.text})
			textBad++
			continue
		}
		if s.blacklist[canon] {
			blacklisted = append(blacklisted, canon)
			continue
		}
		accepted = append(accepted, acc{canon, max(smsparts.Count(t.text).Parts, 1)})
	}
	if len(accepted) == 0 {
		switch {
		case textBad > 0 && textBad == len(seen)-len(blacklisted):
			return fail(57)
		case len(blacklisted) > 0 && len(invalid) == 0:
			return fail(22)
		}
	}
	parts := 0
	for _, a := range accepted {
		parts += a.parts
	}
	cost := int64(parts) * s.opts.PricePerPart
	if cost > s.credit {
		return fail(66)
	}
	s.credit -= cost
	id := s.id()
	rec := &sendRecord{id: id, at: c.now, recipients: map[string]*recipState{}}
	for _, a := range accepted {
		final := 1
		if f, ok := s.scripts[a.number]; ok {
			final = f
		}
		rec.recipients[a.number] = &recipState{final: final}
	}
	for _, n := range blacklisted {
		st := 14
		rec.recipients[n] = &recipState{final: st, fixed: &st}
	}
	s.sends[id] = rec
	return map[string]any{"messageId": id, "blackListCount": len(blacklisted), "invalidInputs": invalid, "statusCode": success}, http.StatusOK
}

var placeholder = regexp.MustCompile(`\{(\d+)\}`)

// render fills a template; code 29 when the parameter count differs, 30
// for an empty parameter.
func render(tpl string, params []string) (string, int) {
	want := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(tpl, -1) {
		want[m[1]] = true
	}
	if len(params) != len(want) {
		return "", 29
	}
	for _, p := range params {
		if strings.TrimSpace(p) == "" {
			return "", 30
		}
	}
	return placeholder.ReplaceAllStringFunc(tpl, func(m string) string {
		i, _ := strconv.Atoi(m[1 : len(m)-1])
		if i < len(params) {
			return params[i]
		}
		return m
	}), 0
}

type sendOtpReq struct {
	OtpID            int64    `json:"otpId"`
	Parameters       []string `json:"parameters"`
	SenderNumber     string   `json:"senderNumber"`
	RecipientNumbers []string `json:"recipientNumbers"`
}

func handleSendOtp(s *Server, c *call) (any, int) {
	var req sendOtpReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if code, ok := s.smsSender(req.SenderNumber); !ok {
		return fail(code)
	}
	switch {
	case len(req.RecipientNumbers) == 0:
		return fail(7)
	case len(req.RecipientNumbers) > 100:
		return fail(26)
	}
	tpl, ok := s.opts.Templates[req.OtpID]
	if !ok {
		return fail(31)
	}
	text, code := render(tpl.Text, req.Parameters)
	if code != 0 {
		return fail(code)
	}
	if code := s.textCode(text); code != 0 {
		return fail(code)
	}
	targets := make([]target, len(req.RecipientNumbers))
	for i, n := range req.RecipientNumbers {
		targets[i] = target{number: n, text: text}
	}
	return s.dispatchLocked(c, targets, 32)
}

type p2pOtpReq struct {
	OtpID        int64  `json:"otpId"`
	SenderNumber string `json:"senderNumber"`
	Recipients   []struct {
		RecipientNumber string   `json:"recipientNumber"`
		Parameters      []string `json:"parameters"`
	} `json:"recipients"`
}

func handleSendP2POtp(s *Server, c *call) (any, int) {
	var req p2pOtpReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if code, ok := s.smsSender(req.SenderNumber); !ok {
		return fail(code)
	}
	switch {
	case len(req.Recipients) == 0:
		return fail(7)
	case len(req.Recipients) > 100:
		return fail(26)
	}
	tpl, ok := s.opts.Templates[req.OtpID]
	if !ok {
		return fail(31)
	}
	targets := make([]target, len(req.Recipients))
	for i, r := range req.Recipients {
		text, code := render(tpl.Text, r.Parameters)
		if code != 0 {
			return fail(code)
		}
		targets[i] = target{number: r.RecipientNumber, text: text, perText: true}
	}
	return s.dispatchLocked(c, targets, 32)
}

type deliveryReq struct {
	MessageID        int64    `json:"messageId"`
	RecipientNumbers []string `json:"recipientNumbers"`
}

func (s *Server) statusOfLocked(id int64, number string, now time.Time) int {
	rec := s.sends[id]
	if rec == nil {
		return 34
	}
	rs := rec.recipients[canonicalOr(number)]
	if rs == nil {
		return 34
	}
	return s.deliveryLocked(rec, rs, now)
}

func handleGetDelivery(s *Server, c *call) (any, int) {
	var req deliveryReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	switch {
	case len(req.RecipientNumbers) == 0:
		return fail(7)
	case len(req.RecipientNumbers) > 100:
		return fail(26)
	}
	out := make([]map[string]any, 0, len(req.RecipientNumbers))
	for _, n := range req.RecipientNumbers {
		out = append(out, map[string]any{"toNumber": n, "deliveryStatus": s.statusOfLocked(req.MessageID, n, c.now)})
	}
	return map[string]any{"statusCode": 0, "numberDeliveryStatus": out}, http.StatusOK
}

type multiDeliveryReq struct {
	Items []struct {
		MessageID       int64  `json:"messageId"`
		RecipientNumber string `json:"recipientNumber"`
	} `json:"items"`
}

func handleGetMultipleDeliveries(s *Server, c *call) (any, int) {
	var req multiDeliveryReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	switch {
	case len(req.Items) == 0:
		return fail(7)
	case len(req.Items) > 100:
		return fail(26)
	}
	out := make([]map[string]any, 0, len(req.Items))
	for _, it := range req.Items {
		out = append(out, map[string]any{
			"scheduledMessageId": it.MessageID, "toNumber": it.RecipientNumber,
			"deliveryStatus": s.statusOfLocked(it.MessageID, it.RecipientNumber, c.now),
		})
	}
	return map[string]any{"statusCode": 0, "numberDeliveryStatus": out}, http.StatusOK
}

// ---- inbound

type getMessageReq struct {
	DateTimeFrom  string `json:"dateTimeFrom"`
	DateTimeTo    string `json:"dateTimeTo"`
	PrivateNumber string `json:"privateNumber"`
	MarkAsRead    *bool  `json:"markAsRead"`
}

// handleGetMessage returns up to 100 messages of the line received in
// [dateTimeFrom, dateTimeTo] (whole seconds, both ends included), oldest
// first. markAsRead=true hides messages already returned by an earlier
// markAsRead=true call and marks the returned ones; markAsRead=false
// neither hides nor marks (assumption, see docs/handoff/pishgamrayan.md).
func handleGetMessage(s *Server, c *call) (any, int) {
	var req getMessageReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if req.MarkAsRead == nil {
		return badJSON{errMissing("markAsRead")}, 0
	}
	from, err1 := jalali.Parse(req.DateTimeFrom)
	to, err2 := jalali.Parse(req.DateTimeTo)
	if err1 != nil || err2 != nil || to.Before(from) {
		return fail(37)
	}
	if l := s.lineLocked(req.PrivateNumber); l == nil {
		return fail(17)
	}
	var hits []*inboundMsg
	for _, m := range s.inbound {
		if m.line != req.PrivateNumber || m.at.Before(from) || m.at.Truncate(time.Second).After(to) {
			continue
		}
		if *req.MarkAsRead && m.read {
			continue
		}
		hits = append(hits, m)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].at.Before(hits[j].at) })
	if len(hits) > 100 {
		hits = hits[:100]
	}
	out := make([]map[string]any, 0, len(hits))
	for _, m := range hits {
		if *req.MarkAsRead {
			m.read = true
		}
		out = append(out, map[string]any{
			"privateNumber": m.line, "senderMobile": m.from, "smsText": m.text, "dateTimeReceive": jalali.Format(m.at),
		})
	}
	return map[string]any{"statusCode": 0, "messages": out}, http.StatusOK
}

type missingField string

func (m missingField) Error() string { return "the " + string(m) + " field is required" }

func errMissing(f string) error { return missingField(f) }

// ---- voice

// voiceSender checks a voice sender line: 44 empty, 17 unknown, 40 not a
// voice line.
func (s *Server) voiceSender(sender string) (int, bool) {
	if sender == "" {
		return 44, false
	}
	l := s.lineLocked(sender)
	if l == nil {
		return 17, false
	}
	if l.Type != 4 {
		return 40, false
	}
	return 0, true
}

func voiceNumbers(ns []string) (int, bool) {
	if len(ns) == 0 {
		return 43, false
	}
	if len(ns) > 100 {
		return 26, false
	}
	for _, n := range ns {
		if _, _, err := msisdn.NormalizeDestination(n); err != nil {
			return 43, false
		}
	}
	return 0, true
}

type ttsReq struct {
	Title               string   `json:"title"`
	SenderNumber        string   `json:"senderNumber"`
	RecipientNumbers    []string `json:"recipientNumbers"`
	VoiceText           string   `json:"voiceText"`
	Gender              int      `json:"gender"`
	MaxTryCount         int      `json:"maxTryCount"`
	MinuteBetweenTries  int      `json:"minuteBetweenTries"`
	SendDateTime        *string  `json:"sendDateTime"`
	VoiceMessageGroupID *int64   `json:"voiceMessageGroupId"`
}

func (s *Server) chargeVoiceLocked(n int) bool {
	cost := int64(n) * 3 * s.opts.PricePerPart
	if cost > s.credit {
		return false
	}
	s.credit -= cost
	return true
}

func handleSendVoiceWithText(s *Server, c *call) (any, int) {
	var req ttsReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if strings.TrimSpace(req.Title) == "" {
		return fail(47)
	}
	if code, ok := s.voiceSender(req.SenderNumber); !ok {
		return fail(code)
	}
	if code, ok := voiceNumbers(req.RecipientNumbers); !ok {
		return fail(code)
	}
	if strings.TrimSpace(req.VoiceText) == "" {
		return fail(24)
	}
	if req.Gender != 1 && req.Gender != 2 {
		return failWith(61, map[string]any{"validationErrors": []string{"gender must be 1 or 2"}})
	}
	if req.MaxTryCount <= 0 {
		return fail(53)
	}
	if req.SendDateTime != nil && *req.SendDateTime != "" {
		at, err := jalali.Parse(*req.SendDateTime)
		if err != nil || at.Before(c.now.Add(2*time.Minute)) {
			return fail(37)
		}
	}
	if req.VoiceMessageGroupID != nil && *req.VoiceMessageGroupID != 0 {
		if _, ok := s.groups[*req.VoiceMessageGroupID]; !ok {
			return fail(67)
		}
	} else {
		gid := s.id()
		s.groups[gid] = req.Title
	}
	if !s.chargeVoiceLocked(len(req.RecipientNumbers)) {
		return fail(66)
	}
	return map[string]any{"messageId": s.id(), "statusCode": 1}, http.StatusOK
}

type voiceOtpReq struct {
	SenderNumber string `json:"senderNumber"`
	Number       string `json:"number"`
	OptionalCode *int64 `json:"optionalCode"`
}

func handleSendVoiceOtp(s *Server, c *call) (any, int) {
	var req voiceOtpReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if code, ok := s.voiceSender(req.SenderNumber); !ok {
		return fail(code)
	}
	if req.Number == "" {
		return fail(43)
	}
	if _, _, err := msisdn.NormalizeDestination(req.Number); err != nil {
		return fail(43)
	}
	id := s.id()
	code := strconv.FormatInt(10000+id%90000, 10)
	if req.OptionalCode != nil {
		d := strconv.FormatInt(*req.OptionalCode, 10)
		if *req.OptionalCode < 0 || len(d) < 4 || len(d) > 8 {
			return fail(42)
		}
		code = d
	}
	errs := s.otpErrs[req.Number]
	if errs == ([2]int{}) && !s.chargeVoiceLocked(1) {
		return fail(66)
	}
	return map[string]any{
		"statusCode": 41, "messageId": id, "quickSendId": id*10 + 7, "generatedCode": code,
		"sendVoiceOtpErrors": errs[0], "sendVoiceOtpAuthorizationErrors": errs[1],
	}, http.StatusOK
}

type sendVoiceReq struct {
	SenderNumber       string   `json:"senderNumber"`
	RecipientNumbers   []string `json:"recipientNumbers"`
	VoiceID            int64    `json:"voiceId"`
	MaxTryCount        int      `json:"maxTryCount"`
	MinuteBetweenTries int      `json:"minuteBetweenTries"`
	SendDateTime       *string  `json:"sendDateTime"`
}

func (s *Server) voiceStatusLocked(v *voiceFile, now time.Time) int {
	if v.pinned != nil {
		return *v.pinned
	}
	if now.Sub(v.created) >= s.opts.VoiceApproveAfter {
		return 1
	}
	return 0
}

func handleSendVoice(s *Server, c *call) (any, int) {
	var req sendVoiceReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if code, ok := s.voiceSender(req.SenderNumber); !ok {
		return fail(code)
	}
	if code, ok := voiceNumbers(req.RecipientNumbers); !ok {
		return fail(code)
	}
	v := s.voices[req.VoiceID]
	if v == nil {
		return fail(52)
	}
	if s.voiceStatusLocked(v, c.now) != 1 {
		return fail(51)
	}
	if req.MaxTryCount <= 0 {
		return fail(53)
	}
	if req.SendDateTime != nil && *req.SendDateTime != "" {
		if _, err := jalali.Parse(*req.SendDateTime); err != nil {
			return fail(37)
		}
	}
	if !s.chargeVoiceLocked(len(req.RecipientNumbers)) {
		return fail(66)
	}
	return map[string]any{"messageId": s.id(), "statusCode": 1}, http.StatusOK
}

type uploadReq struct {
	SenderNumber        string `json:"senderNumber"`
	Title               string `json:"title"`
	File                string `json:"file"`
	IsPersist           *bool  `json:"isPersist"`
	VoiceMessageGroupID *int64 `json:"voiceMessageGroupId"`
}

// isAudio recognises WAV, MP3 and OGG headers.
func isAudio(b []byte) bool {
	switch {
	case len(b) >= 4 && string(b[:4]) == "RIFF", len(b) >= 4 && string(b[:4]) == "OggS", len(b) >= 3 && string(b[:3]) == "ID3":
		return true
	case len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0:
		return true
	}
	return false
}

func handleUploadVoice(s *Server, c *call) (any, int) {
	var req uploadReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if req.IsPersist == nil {
		return badJSON{errMissing("isPersist")}, 0
	}
	if code, ok := s.voiceSender(req.SenderNumber); !ok {
		return fail(code)
	}
	if strings.TrimSpace(req.Title) == "" {
		return fail(47)
	}
	if req.File == "" {
		return fail(48)
	}
	audio, err := base64.StdEncoding.DecodeString(req.File)
	if err != nil {
		return fail(49)
	}
	if req.VoiceMessageGroupID != nil && *req.VoiceMessageGroupID != 0 {
		if _, ok := s.groups[*req.VoiceMessageGroupID]; !ok {
			return fail(67)
		}
	}
	if !isAudio(audio) {
		return map[string]any{"statusCode": 50, "voiceId": 0, "uploadVoiceErrors": -10}, http.StatusOK
	}
	id := s.id()
	s.voices[id] = &voiceFile{id: id, sender: req.SenderNumber, title: req.Title, created: c.now}
	return map[string]any{"statusCode": 50, "voiceId": id, "uploadVoiceErrors": 0}, http.StatusOK
}

type voiceStatusReq struct {
	SenderNumber string `json:"senderNumber"`
	VoiceID      int64  `json:"voiceId"`
}

func handleGetVoiceStatus(s *Server, c *call) (any, int) {
	var req voiceStatusReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if req.SenderNumber == "" {
		return fail(44)
	}
	v := s.voices[req.VoiceID]
	if v == nil || v.sender != req.SenderNumber {
		return fail(52)
	}
	return map[string]any{"statusCode": 0, "voiceStatus": s.voiceStatusLocked(v, c.now)}, http.StatusOK
}

type titleReq struct {
	Title string `json:"title"`
}

func handleCreateVoiceGroup(s *Server, c *call) (any, int) {
	var req titleReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	if strings.TrimSpace(req.Title) == "" {
		return failWith(61, map[string]any{"errorMessage": "عنوان الزامی است", "voiceMessageGroupId": 0})
	}
	for _, t := range s.groups {
		if t == req.Title {
			return failWith(61, map[string]any{"errorMessage": "عنوان تکراری است", "voiceMessageGroupId": 0})
		}
	}
	id := s.id()
	s.groups[id] = req.Title
	return map[string]any{"statusCode": 0, "errorMessage": nil, "voiceMessageGroupId": id}, http.StatusOK
}

type addContactReq struct {
	PhonebookID int64  `json:"phonebookId"`
	CellPhone   string `json:"cellPhone"`
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	Telephone   string `json:"telephone"`
	Gender      *int   `json:"gender"`
	Email       string `json:"email"`
	Job         string `json:"job"`
	Address     string `json:"address"`
}

func handleAddContact(s *Server, c *call) (any, int) {
	var req addContactReq
	if err := c.decode(&req); err != nil {
		return badJSON{err}, 0
	}
	found := false
	for _, b := range s.books {
		found = found || b.ID == req.PhonebookID
	}
	if !found {
		return failWith(61, map[string]any{"errorMessage": "دفترچه تلفن یافت نشد"})
	}
	if _, err := msisdn.Normalize(req.CellPhone); err != nil {
		return failWith(61, map[string]any{"errorMessage": "شماره همراه نامعتبر است"})
	}
	if req.Gender != nil && (*req.Gender < 0 || *req.Gender > 2) {
		return failWith(61, map[string]any{"errorMessage": "جنسیت نامعتبر است"})
	}
	return map[string]any{"statusCode": 0, "errorMessage": nil}, http.StatusOK
}
