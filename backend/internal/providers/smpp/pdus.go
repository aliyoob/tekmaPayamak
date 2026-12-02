package smpp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"

	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/platform/smsparts"
)

// Wire codec: github.com/linxGnu/gosmpp/pdu marshals and unmarshals the
// PDUs (header, mandatory fields, TLVs, UDH); framing, sequence numbers,
// windowing and binds are ours (bind.go). See docs/handoff/smpp.md for the
// library choice.

// maxPDULen bounds command_length of a PDU we read (SMPP has no limit;
// 64 KiB is what gosmpp accepts and far above any real PDU).
const maxPDULen = data.MAX_PDU_LEN

// ErrInvalidPDU means the peer sent a frame that cannot be a PDU; the
// connection is out of sync and must be closed.
var ErrInvalidPDU = errors.New("smpp: invalid pdu frame")

// frame is one PDU read from the wire: its header, its raw bytes, and the
// decoded PDU when the command is known and its body parsed (P is nil
// otherwise and Err says why: unknown command id or a malformed body).
// deliver_sm is decoded from Raw by parseDeliverSM, which keeps the raw
// data_coding and tolerates malformed UDHs.
type frame struct {
	Header pdu.Header
	Raw    []byte
	P      pdu.PDU
	Err    error
}

// readFrame reads one PDU from r. A non-nil error means the stream is
// unusable (I/O error, impossible command_length); a frame whose body does
// not parse is returned with frame.Err set and the stream still in sync.
func readFrame(r io.Reader) (frame, error) {
	var hdr [16]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return frame{}, err
	}
	h := pdu.ParseHeader(hdr)
	if h.CommandLength < 16 || h.CommandLength > maxPDULen {
		return frame{}, fmt.Errorf("%w: command_length %d", ErrInvalidPDU, h.CommandLength)
	}
	buf := make([]byte, h.CommandLength)
	copy(buf, hdr[:])
	if _, err := io.ReadFull(r, buf[16:]); err != nil {
		return frame{}, err
	}
	f := frame{Header: h, Raw: buf}
	p, err := pdu.CreatePDUFromCmdID(h.CommandID)
	if err != nil {
		f.Err = err
		return f, nil
	}
	if err := p.Unmarshal(pdu.NewBuffer(buf)); err != nil {
		f.Err = fmt.Errorf("smpp: parse %s: %w", h.CommandID, err)
		return f, nil
	}
	f.P = p
	return f, nil
}

// marshal returns the wire bytes of p.
func marshal(p pdu.PDU) []byte {
	b := pdu.NewBuffer(make([]byte, 0, 64))
	p.Marshal(b)
	return b.Bytes()
}

// statusOf returns the command_status of p.
func statusOf(p pdu.PDU) data.CommandStatusType { return p.GetHeader().CommandStatus }

// genericNack builds a generic_nack for seq with status.
func genericNack(seq int32, status data.CommandStatusType) pdu.PDU {
	n := pdu.NewGenericNack()
	n.SetSequenceNumber(seq)
	setStatus(n, status)
	return n
}

// setStatus sets command_status on a response PDU built by gosmpp.
func setStatus(p pdu.PDU, status data.CommandStatusType) {
	switch v := p.(type) {
	case *pdu.GenericNack:
		v.CommandStatus = status
	case *pdu.DeliverSMResp:
		v.CommandStatus = status
	case *pdu.SubmitSMResp:
		v.CommandStatus = status
	case *pdu.DataSMResp:
		v.CommandStatus = status
	case *pdu.EnquireLinkResp:
		v.CommandStatus = status
	case *pdu.UnbindResp:
		v.CommandStatus = status
	case *pdu.BindResp:
		v.CommandStatus = status
	}
}

// esmUDHI is the esm_class bit announcing a UDH in short_message.
const esmUDHI = data.SM_UDH_GSM

// registeredDelivery requests an SMSC delivery receipt on success and
// failure.
const registeredDelivery = data.SM_SMSC_RECEIPT_REQUESTED

// UDH information element identifiers for concatenation.
const (
	ieiConcat8  = 0x00
	ieiConcat16 = 0x08
)

// segmentPlan is one recipient's message cut into the submit_sm PDUs that
// carry it, in segment order (sequence numbers are set when sent).
type segmentPlan struct {
	Encoding smsparts.Encoding
	PDUs     []*pdu.SubmitSM
}

// builder builds submit_sm PDUs for one account config.
type builder struct {
	cfg Config
	// nextRef returns the next concatenation reference (16 bits; udh8
	// uses the low byte).
	nextRef func() uint16
}

// plan cuts body into segments for cfg.ConcatMode and builds one
// submit_sm per segment from sender to the canonical mobile dest.
// validity is the relative validity period (0 = SMSC default).
func (b builder) plan(sender, dest, body string, validity time.Duration) (segmentPlan, error) {
	enc, parts := splitBody(body, b.cfg.ConcatMode)
	if len(parts) == 0 {
		return segmentPlan{}, errors.New("smpp: empty body")
	}
	if len(parts) > smsparts.MaxPartsCap {
		return segmentPlan{}, fmt.Errorf("smpp: %d parts exceed the protocol limit %d", len(parts), smsparts.MaxPartsCap)
	}
	src, err := pdu.NewAddressWithTonNpiAddr(byte(b.cfg.SourceTON), byte(b.cfg.SourceNPI), sender)
	if err != nil {
		return segmentPlan{}, fmt.Errorf("smpp: source address: %w", err)
	}
	dst, err := pdu.NewAddressWithTonNpiAddr(byte(b.cfg.DestTON), byte(b.cfg.DestNPI), destAddress(dest, b.cfg.DestTON))
	if err != nil {
		return segmentPlan{}, fmt.Errorf("smpp: destination address: %w", err)
	}
	vp := relativeValidity(validity)
	multi := len(parts) > 1
	var ref uint16
	if multi {
		ref = b.nextRef()
	}
	wireEnc := data.GSM7BIT
	if enc == smsparts.UCS2 {
		wireEnc = data.UCS2
	}
	out := segmentPlan{Encoding: enc, PDUs: make([]*pdu.SubmitSM, 0, len(parts))}
	for i, part := range parts {
		payload, _, err := encodeBody(enc, part)
		if err != nil {
			return segmentPlan{}, err
		}
		sm := pdu.NewSubmitSM().(*pdu.SubmitSM)
		sm.SourceAddr = src
		sm.DestAddr = dst
		sm.RegisteredDelivery = registeredDelivery
		sm.ValidityPeriod = vp
		var msg pdu.ShortMessage
		switch {
		case b.cfg.ConcatMode == ConcatPayload:
			msg, err = pdu.NewBinaryShortMessageWithEncoding(nil, wireEnc)
			sm.RegisterOptionalParam(pdu.Field{Tag: pdu.TagMessagePayload, Data: payload})
		default:
			msg, err = pdu.NewBinaryShortMessageWithEncoding(payload, wireEnc)
		}
		if err != nil {
			return segmentPlan{}, fmt.Errorf("smpp: segment %d: %w", i+1, err)
		}
		if multi {
			total, seq := byte(len(parts)), byte(i+1)
			switch b.cfg.ConcatMode {
			case ConcatUDH8:
				msg.SetUDH(pdu.UDH{{ID: ieiConcat8, Data: []byte{byte(ref), total, seq}}})
				sm.EsmClass |= esmUDHI
			case ConcatUDH16:
				msg.SetUDH(pdu.UDH{{ID: ieiConcat16, Data: []byte{byte(ref >> 8), byte(ref), total, seq}}})
				sm.EsmClass |= esmUDHI
			case ConcatSAR:
				var r [2]byte
				binary.BigEndian.PutUint16(r[:], ref)
				sm.RegisterOptionalParam(pdu.Field{Tag: pdu.TagSarMsgRefNum, Data: r[:]})
				sm.RegisterOptionalParam(pdu.Field{Tag: pdu.TagSarTotalSegments, Data: []byte{total}})
				sm.RegisterOptionalParam(pdu.Field{Tag: pdu.TagSarSegmentSeqnum, Data: []byte{seq}})
			}
		}
		sm.Message = msg
		out.PDUs = append(out.PDUs, sm)
	}
	return out, nil
}

// destAddress renders a canonical mobile (989XXXXXXXXX) for dest_addr_ton:
// international (1) → "989…", national (2) → the national significant
// number "9…", anything else (unknown/as dialled) → "09…".
func destAddress(canonical string, ton int) string {
	switch ton {
	case 1:
		return canonical
	case 2:
		return msisdn.National(canonical)[1:]
	}
	return msisdn.National(canonical)
}

// relativeValidity formats d as an SMPP relative time "YYMMDDhhmmss000R"
// (whole seconds, at most 99 days; years and months are not used). Zero or
// negative d means the SMSC default (empty string).
func relativeValidity(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	s := int64(d.Round(time.Second) / time.Second)
	if s < 1 {
		s = 1
	}
	const maxDays = 99
	if s > maxDays*86400+23*3600+59*60+59 {
		s = maxDays*86400 + 23*3600 + 59*60 + 59
	}
	days := s / 86400
	s %= 86400
	return fmt.Sprintf("0000%02d%02d%02d%02d000R", days, s/3600, (s%3600)/60, s%60)
}
