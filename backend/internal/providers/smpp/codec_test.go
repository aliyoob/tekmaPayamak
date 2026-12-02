package smpp

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"

	"tekmapayamak/internal/platform/smsparts"
	"tekmapayamak/internal/providers"
)

func TestParseConfig(t *testing.T) {
	ok := `{"kind":"smpp","host":"smsc.example","systemId":"tekma"}`
	c, err := ParseConfig(json.RawMessage(ok))
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultConfig()
	want.Host, want.SystemID = "smsc.example", "tekma"
	if c != want {
		t.Fatalf("defaults: got %+v want %+v", c, want)
	}
	full := `{"host":"h","port":2776,"systemId":"s","systemType":"VMA","bindType":"tx_rx","binds":4,"tps":300,
		"windowSize":50,"enquireLinkSeconds":60,"sourceTon":5,"sourceNpi":0,"destTon":2,"destNpi":1,"concatMode":"sar","egressNote":"vpn"}`
	if c, err = ParseConfig(json.RawMessage(full)); err != nil || c.BindType != BindTxRx || c.Binds != 4 || c.ConcatMode != ConcatSAR || c.DestTON != 2 {
		t.Fatalf("full: %+v %v", c, err)
	}
	for name, raw := range map[string]string{
		"empty":          ``,
		"null":           `null`,
		"wrong kind":     `{"kind":"fake","host":"h","systemId":"s"}`,
		"unknown key":    `{"host":"h","systemId":"s","password":"x"}`,
		"no host":        `{"systemId":"s"}`,
		"long system id": `{"host":"h","systemId":"0123456789abcdef"}`,
		"bad bind type":  `{"host":"h","systemId":"s","bindType":"rx"}`,
		"binds range":    `{"host":"h","systemId":"s","binds":17}`,
		"tps range":      `{"host":"h","systemId":"s","tps":0}`,
		"window range":   `{"host":"h","systemId":"s","windowSize":1001}`,
		"enquire range":  `{"host":"h","systemId":"s","enquireLinkSeconds":4}`,
		"ton range":      `{"host":"h","systemId":"s","sourceTon":7}`,
		"npi range":      `{"host":"h","systemId":"s","destNpi":19}`,
		"concat mode":    `{"host":"h","systemId":"s","concatMode":"udh"}`,
		"not an object":  `[1]`,
		"port range":     `{"host":"h","systemId":"s","port":70000}`,
	} {
		if _, err := ParseConfig(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted %s", name, raw)
		} else if strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: error mentions a secret: %v", name, err)
		}
	}
	// The registered ConfigCheck is the same parser (core validates in cmd/api).
	reg := providers.NewRegistry()
	NewRuntime(NewMemStore(), nil, nil, Options{}).Register(reg)
	if err := reg.CheckConfig(providers.KindSMPP, json.RawMessage(ok)); err != nil {
		t.Fatal(err)
	}
	if err := reg.CheckConfig(providers.KindSMPP, json.RawMessage(`{"host":"h"}`)); err == nil {
		t.Fatal("CheckConfig accepted a config without systemId")
	}
	if reg.Placement(providers.KindSMPP) != providers.PlacementGateway {
		t.Fatal("smpp must be gateway-only")
	}
}

func TestGSM7CoversSmsparts(t *testing.T) {
	// Every character smsparts counts as GSM-7 must encode, at the cost
	// smsparts charges, and decode back.
	var all []rune
	for r := rune(0); r < 0x2100; r++ {
		if smsparts.Detect(string(r)) == smsparts.GSM7 {
			all = append(all, r)
		}
	}
	all = append(all, '€')
	if len(all) < 128 {
		t.Fatalf("only %d GSM-7 characters found", len(all))
	}
	for _, r := range all {
		b, err := encodeGSM7(string(r))
		if err != nil {
			t.Fatalf("%q: %v", r, err)
		}
		if got, want := len(b), smsparts.Count(string(r)).Units; got != want {
			t.Fatalf("%q: %d septets, smsparts says %d", r, got, want)
		}
		if back := decodeGSM7(b); back != string(r) {
			t.Fatalf("%q round-trips to %q", r, back)
		}
	}
	if _, err := encodeGSM7("سلام"); err == nil {
		t.Fatal("Persian must not encode as GSM-7")
	}
	b, _ := encodeGSM7("@A{")
	if !bytes.Equal(b, []byte{0x00, 0x41, 0x1b, 0x28}) {
		t.Fatalf("encoding %x", b)
	}
}

func TestUCS2(t *testing.T) {
	s := "سلام 😀"
	b := encodeUCS2(s)
	if len(b) != 2*smsparts.Count(s).Units {
		t.Fatalf("%d bytes for %d units", len(b), smsparts.Count(s).Units)
	}
	if decodeUCS2(b) != s {
		t.Fatal("round trip")
	}
	if decodeText(codingUCS2, b) != s || decodeText(0x18, b) != s {
		t.Fatal("decodeText ucs2")
	}
	if decodeText(codingLatin1, []byte{0xe9}) != "é" || decodeText(codingASCII, []byte("ok")) != "ok" {
		t.Fatal("latin1/ascii")
	}
}

func TestSplitBodyMatchesPricing(t *testing.T) {
	bodies := []string{
		"short",
		strings.Repeat("a", 160),
		strings.Repeat("a", 161),
		strings.Repeat("a", 306),
		strings.Repeat("{", 77) + "a",
		strings.Repeat("س", 70),
		strings.Repeat("س", 71),
		strings.Repeat("س", 134),
		strings.Repeat("😀", 40),
	}
	for _, b := range bodies {
		want := smsparts.Count(b).Parts
		for _, mode := range []string{ConcatUDH8, ConcatSAR} {
			_, parts := splitBody(b, mode)
			if len(parts) != want || strings.Join(parts, "") != b {
				t.Fatalf("%s %q: %d parts, smsparts %d", mode, b, len(parts), want)
			}
		}
		if _, parts := splitBody(b, ConcatPayload); len(parts) != 1 {
			t.Fatalf("payload must be one PDU")
		}
		_, parts := splitBody(b, ConcatUDH16)
		if strings.Join(parts, "") != b || len(parts) < want {
			t.Fatalf("udh16 %q: %d parts", b, len(parts))
		}
		for _, p := range parts {
			enc := smsparts.Detect(b)
			units := smsparts.Count(p).Units
			if len(parts) > 1 && ((enc == smsparts.GSM7 && units > 152) || (enc == smsparts.UCS2 && units > 66)) {
				t.Fatalf("udh16 part too long: %d units", units)
			}
		}
	}
	// udh16 needs one more part right at the boundary.
	if _, p := splitBody(strings.Repeat("a", 306), ConcatUDH16); len(p) != 3 {
		t.Fatalf("306 GSM-7 chars in udh16: %d parts", len(p))
	}
}

func builderFor(cfg Config) builder {
	var n uint16 = 0x1233
	return builder{cfg: cfg, nextRef: func() uint16 { n++; return n }}
}

// roundTrip marshals sm and parses it back through the read path.
func roundTrip(t *testing.T, sm *pdu.SubmitSM) *pdu.SubmitSM {
	t.Helper()
	sm.SetSequenceNumber(7)
	f, err := readFrame(bytes.NewReader(marshal(sm)))
	if err != nil || f.Err != nil {
		t.Fatalf("read back: %v %v", err, f.Err)
	}
	return f.P.(*pdu.SubmitSM)
}

func TestPlanSingleGSM(t *testing.T) {
	cfg := DefaultConfig()
	p, err := builderFor(cfg).plan("3000", "989121234567", "Hi [x]", 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.PDUs) != 1 {
		t.Fatalf("%d pdus", len(p.PDUs))
	}
	sm := roundTrip(t, p.PDUs[0])
	if sm.EsmClass != 0 || sm.RegisteredDelivery != 1 || sm.ValidityPeriod != "000000000500000R" {
		t.Fatalf("fields: esm %x reg %d vp %q", sm.EsmClass, sm.RegisteredDelivery, sm.ValidityPeriod)
	}
	if sm.SourceAddr.Address() != "3000" || sm.SourceAddr.Ton() != 0 || sm.DestAddr.Address() != "989121234567" || sm.DestAddr.Ton() != 1 || sm.DestAddr.Npi() != 1 {
		t.Fatalf("addresses %+v %+v", sm.SourceAddr, sm.DestAddr)
	}
	d, _ := sm.Message.GetMessageData()
	if decodeGSM7(d) != "Hi [x]" || sm.Message.Encoding().DataCoding() != 0 {
		t.Fatalf("message %x", d)
	}
}

func TestPlanConcatModes(t *testing.T) {
	body := strings.Repeat("سلام دنیا ", 15) // UCS-2, 150 units → 3 parts
	n := smsparts.Count(body).Parts
	for _, mode := range []string{ConcatUDH8, ConcatUDH16, ConcatSAR, ConcatPayload} {
		cfg := DefaultConfig()
		cfg.ConcatMode = mode
		p, err := builderFor(cfg).plan("3000", "989121234567", body, 0)
		if err != nil {
			t.Fatal(mode, err)
		}
		var text []byte
		for i, sm0 := range p.PDUs {
			sm := roundTrip(t, sm0)
			if sm.Message.Encoding().DataCoding() != 8 {
				t.Fatalf("%s: data_coding %d", mode, sm.Message.Encoding().DataCoding())
			}
			if sm.ValidityPeriod != "" {
				t.Fatalf("validity %q", sm.ValidityPeriod)
			}
			d, _ := sm.Message.GetMessageData()
			switch mode {
			case ConcatUDH8:
				ie, ok := sm.Message.UDH().FindInfoElement(0x00)
				if sm.EsmClass&0x40 == 0 || !ok || !bytes.Equal(ie.Data, []byte{0x34, byte(n), byte(i + 1)}) {
					t.Fatalf("udh8 part %d: esm %x udh %+v", i, sm.EsmClass, sm.Message.UDH())
				}
			case ConcatUDH16:
				ie, ok := sm.Message.UDH().FindInfoElement(0x08)
				if sm.EsmClass&0x40 == 0 || !ok || !bytes.Equal(ie.Data, []byte{0x12, 0x34, byte(len(p.PDUs)), byte(i + 1)}) {
					t.Fatalf("udh16 part %d: %+v", i, sm.Message.UDH())
				}
			case ConcatSAR:
				ref := sm.OptionalParameters[pdu.TagSarMsgRefNum].Data
				if sm.EsmClass != 0 || binary.BigEndian.Uint16(ref) != 0x1234 ||
					sm.OptionalParameters[pdu.TagSarTotalSegments].Data[0] != byte(n) ||
					sm.OptionalParameters[pdu.TagSarSegmentSeqnum].Data[0] != byte(i+1) {
					t.Fatalf("sar part %d: %+v", i, sm.OptionalParameters)
				}
			case ConcatPayload:
				if len(d) != 0 {
					t.Fatalf("payload mode with short_message %x", d)
				}
				d = sm.OptionalParameters[pdu.TagMessagePayload].Data
			}
			text = append(text, d...)
		}
		if decodeUCS2(text) != body {
			t.Fatalf("%s: text does not reassemble", mode)
		}
		switch mode {
		case ConcatPayload:
			if len(p.PDUs) != 1 {
				t.Fatalf("payload: %d pdus", len(p.PDUs))
			}
		case ConcatUDH8, ConcatSAR:
			if len(p.PDUs) != n {
				t.Fatalf("%s: %d pdus, priced %d", mode, len(p.PDUs), n)
			}
		}
	}
}

func TestDestAddressAndValidity(t *testing.T) {
	for ton, want := range map[int]string{1: "989121234567", 2: "9121234567", 0: "09121234567"} {
		if got := destAddress("989121234567", ton); got != want {
			t.Errorf("ton %d: %s", ton, got)
		}
	}
	for d, want := range map[time.Duration]string{
		0:                          "",
		30 * time.Second:           "000000000030000R",
		26*time.Hour + time.Minute: "000001020100000R",
		200 * 24 * time.Hour:       "000099235959000R",
	} {
		if got := relativeValidity(d); got != want {
			t.Errorf("%v: %q want %q", d, got, want)
		}
	}
}

func TestReadFrameErrors(t *testing.T) {
	if _, err := readFrame(bytes.NewReader([]byte{0, 0, 0, 8, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 1})); err == nil {
		t.Fatal("command_length < 16 accepted")
	}
	// Unknown command id: frame returned, stream still in sync.
	raw := []byte{0, 0, 0, 16, 0x00, 0x00, 0x99, 0x99, 0, 0, 0, 0, 0, 0, 0, 5}
	f, err := readFrame(bytes.NewReader(raw))
	if err != nil || f.Err == nil || f.P != nil || f.Header.SequenceNumber != 5 {
		t.Fatalf("unknown command: %+v %v", f, err)
	}
}

func TestClassifySubmitStatus(t *testing.T) {
	for _, st := range []data.CommandStatusType{
		data.ESME_RTHROTTLED, data.ESME_RMSGQFUL, data.ESME_RINVDSTADR, data.ESME_RINVSRCADR,
		data.ESME_RINVMSGLEN, data.ESME_RINVDSTTON, data.ESME_RSYSERR, data.ESME_RSUBMITFAIL,
		data.ESME_RINVBNDSTS, 0x00000401, 0x000000C4,
	} {
		out, e := classifySubmitStatus(st, time.Second)
		rr := providers.RecipientResult{MessageID: "m", Outcome: out, Err: e}
		if out == providers.OutcomeRejected {
			rr.Status = e.FinalStatus()
		}
		if err := rr.Validate(); err != nil {
			t.Errorf("0x%X: %v", uint32(st), err)
		}
		if !strings.HasPrefix(e.Code, "smpp.status.0x") {
			t.Errorf("code %s", e.Code)
		}
	}
	if o, e := classifySubmitStatus(data.ESME_RTHROTTLED, 3*time.Second); o != providers.OutcomeRetry || e.Class != providers.ClassRateLimited || e.RetryAfter != 3*time.Second {
		t.Fatalf("throttle: %v %+v", o, e)
	}
	if o, e := classifySubmitStatus(data.ESME_RINVDSTADR, 0); o != providers.OutcomeRejected || !e.RouteIndependent() {
		t.Fatalf("invalid dest: %v %+v", o, e)
	}
	if _, e := classifySubmitStatus(data.ESME_RINVSRCADR, 0); e.Scope != providers.ScopeSenderLine || e.RouteIndependent() {
		t.Fatalf("invalid source: %+v", e)
	}
}

// deliverRaw builds the raw bytes of a deliver_sm.
func deliverRaw(t *testing.T, esm, coding byte, sm []byte, tlvs map[pdu.Tag][]byte) []byte {
	t.Helper()
	d := pdu.NewDeliverSM().(*pdu.DeliverSM)
	d.SourceAddr, _ = pdu.NewAddressWithTonNpiAddr(1, 1, "989121234567")
	d.DestAddr, _ = pdu.NewAddressWithTonNpiAddr(0, 0, "3000")
	d.EsmClass = esm
	var enc data.Encoding = data.GSM7BIT
	if coding == 8 {
		enc = data.UCS2
	}
	msg, err := pdu.NewBinaryShortMessageWithEncoding(sm, enc)
	if err != nil {
		t.Fatal(err)
	}
	d.Message = msg
	for tag, v := range tlvs {
		d.RegisterOptionalParam(pdu.Field{Tag: tag, Data: v})
	}
	return marshal(d)
}

func TestParseReceipt(t *testing.T) {
	text := "id:0A1B sub:001 dlvrd:001 submit date:2612011200 done date:2612011201 stat:DELIVRD err:000 text:hello"
	d, err := parseDeliverSM(deliverRaw(t, 0x04, 0, []byte(text), nil))
	if err != nil || !d.isReceipt() {
		t.Fatalf("%v %+v", err, d)
	}
	r, ok := parseReceipt(d)
	if !ok || r.ID != "0A1B" || r.Status != providers.StatusDelivered || r.RawCode() != "DELIVRD err:000" {
		t.Fatalf("text receipt %+v", r)
	}
	// TLVs win over the text.
	d, _ = parseDeliverSM(deliverRaw(t, 0x04, 0, []byte("id:zzz stat:DELIVRD"), map[pdu.Tag][]byte{
		pdu.TagReceiptedMessageID: []byte("abc\x00"), pdu.TagMessageStateOption: {5}, pdu.TagNetworkErrorCode: {3, 0, 21},
	}))
	r, ok = parseReceipt(d)
	if !ok || r.ID != "abc" || r.Status != providers.StatusUndelivered || r.Err != "21" {
		t.Fatalf("tlv receipt %+v", r)
	}
	// Receipted id alone marks a receipt even with esm_class 0.
	d, _ = parseDeliverSM(deliverRaw(t, 0, 0, nil, map[pdu.Tag][]byte{pdu.TagReceiptedMessageID: []byte("q1"), pdu.TagMessageStateOption: {2}}))
	if !d.isReceipt() {
		t.Fatal("receipted_message_id must mark a receipt")
	}
	for stat, want := range map[string]providers.Status{
		"DELIVRD": providers.StatusDelivered, "UNDELIV": providers.StatusUndelivered, "EXPIRED": providers.StatusExpired,
		"REJECTD": providers.StatusRejectedInvalid, "UNKNOWN": providers.StatusUnknown, "DELETED": providers.StatusUndelivered,
		"ENROUTE": providers.StatusSentToOperator, "ACCEPTD": providers.StatusSentToOperator,
	} {
		d, _ := parseDeliverSM(deliverRaw(t, 0x04, 0, []byte("id:1 stat:"+stat), nil))
		r, _ := parseReceipt(d)
		if r.Status != want || !r.Known {
			t.Errorf("%s → %s", stat, r.Status)
		}
		if !providers.StatusSubmitted.Supersedes(r.Status) {
			t.Errorf("%s: %s is not a provider report", stat, r.Status)
		}
	}
	d, _ = parseDeliverSM(deliverRaw(t, 0x04, 0, []byte("id:1 stat:WEIRD"), nil))
	if r, ok := parseReceipt(d); !ok || r.Known {
		t.Fatalf("unknown stat %+v", r)
	}
	d, _ = parseDeliverSM(deliverRaw(t, 0x04, 0, []byte("stat:DELIVRD"), nil))
	if _, ok := parseReceipt(d); ok {
		t.Fatal("receipt without id accepted")
	}
	// "submit date:" must not be read as "id:"-like garbage; keys only after spaces.
	if receiptField("xid:1 id:2", "id") != "2" {
		t.Fatal("receiptField matched inside a word")
	}
}

func TestIDCandidates(t *testing.T) {
	got := idCandidates("000255")
	want := []string{"000255", "255", "ff", "FF", "597"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("%v", got)
	}
	if c := idCandidates("1a2b"); c[len(c)-1] != "6699" {
		t.Fatalf("hex → decimal: %v", c)
	}
	if c := idCandidates("not-an-id"); len(c) != 1 {
		t.Fatalf("%v", c)
	}
}

func TestParseMO(t *testing.T) {
	part := encodeUCS2("سلام")
	udh8 := append([]byte{5, 0, 3, 0x42, 3, 2}, part...)
	d, err := parseDeliverSM(deliverRaw(t, 0x40, 8, udh8, nil))
	if err != nil || d.isReceipt() {
		t.Fatalf("%v %+v", err, d)
	}
	ci, ok := d.moConcat()
	if !ok || ci != (concatInfo{Ref: 0x42, Total: 3, Seq: 2}) || decodeText(d.DataCoding, d.Data) != "سلام" {
		t.Fatalf("udh8 %+v %q", ci, decodeText(d.DataCoding, d.Data))
	}
	udh16 := append([]byte{6, 8, 4, 0x01, 0x02, 2, 1}, part...)
	d, _ = parseDeliverSM(deliverRaw(t, 0x40, 8, udh16, nil))
	if ci, ok := d.moConcat(); !ok || ci != (concatInfo{Ref: 0x0102, Total: 2, Seq: 1}) {
		t.Fatalf("udh16 %+v", ci)
	}
	d, _ = parseDeliverSM(deliverRaw(t, 0, 8, part, map[pdu.Tag][]byte{
		pdu.TagSarMsgRefNum: {0, 9}, pdu.TagSarTotalSegments: {2}, pdu.TagSarSegmentSeqnum: {2},
	}))
	if ci, ok := d.moConcat(); !ok || ci != (concatInfo{Ref: 9, Total: 2, Seq: 2}) {
		t.Fatalf("sar %+v", ci)
	}
	d, _ = parseDeliverSM(deliverRaw(t, 0, 0, nil, map[pdu.Tag][]byte{pdu.TagMessagePayload: []byte("payload")}))
	if string(d.Data) != "payload" {
		t.Fatalf("payload %q", d.Data)
	}
	if _, ok := d.moConcat(); ok {
		t.Fatal("single part reported as concatenated")
	}
	// Malformed UDH: kept as data, not an error.
	d, err = parseDeliverSM(deliverRaw(t, 0x40, 0, []byte{9, 1, 2}, nil))
	if err != nil || d.UDH != nil || len(d.Data) != 3 {
		t.Fatalf("bad udh: %v %+v", err, d)
	}
	if _, err := parseDeliverSM(make([]byte, 20)); err == nil {
		t.Fatal("truncated body accepted")
	}
}

func TestAssembleMOAndRef(t *testing.T) {
	// A surrogate pair split across two parts still decodes.
	b := encodeUCS2("a😀b")
	parts := []MOPart{{Seq: 1, Coding: 8, Data: b[:4]}, {Seq: 2, Coding: 8, Data: b[4:]}}
	if text, _, _ := assembleMO(parts); text != "a😀b" {
		t.Fatalf("assembled %q", text)
	}
	at := time.Date(2026, 12, 1, 10, 1, 0, 0, time.UTC)
	r1 := moRef("acc", "3000", "98912", "", 0, []byte("x"), at)
	if r1 != moRef("acc", "3000", "98912", "", 0, []byte("x"), at.Add(2*time.Minute)) {
		t.Fatal("redelivery within the bucket must keep the ref")
	}
	if r1 == moRef("acc", "3000", "98912", "", 0, []byte("x"), at.Add(10*time.Minute)) {
		t.Fatal("a later identical message must get a new ref")
	}
	if r1 == moRef("acc", "3000", "98913", "", 0, []byte("x"), at) {
		t.Fatal("sender must matter")
	}
}
