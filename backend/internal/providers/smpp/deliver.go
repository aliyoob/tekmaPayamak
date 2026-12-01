package smpp

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"

	"github.com/linxGnu/gosmpp/pdu"

	"tekmapayamak/internal/providers"
)

// deliverSM is a decoded deliver_sm (or data_sm) body. Text fields are as
// sent; Data is the user data without its UDH (short_message, or
// message_payload when short_message is empty).
type deliverSM struct {
	ServiceType string
	SourceTON   byte
	SourceNPI   byte
	Source      string
	DestTON     byte
	DestNPI     byte
	Dest        string
	EsmClass    byte
	DataCoding  byte
	UDH         []byte // complete UDH including the UDHL octet, nil if none
	Data        []byte
	TLVs        map[pdu.Tag][]byte
}

// Message types in esm_class bits 2..5.
const (
	esmTypeMask         = 0x3C
	esmTypeDefault      = 0x00 // MO short message
	esmTypeSMSCReceipt  = 0x04 // SMSC delivery receipt
	esmTypeIntermediate = 0x20 // intermediate delivery notification
)

var errShortPDU = errors.New("smpp: deliver_sm body too short")

// parseDeliverSM decodes the raw bytes of a deliver_sm PDU (header
// included). It keeps the raw data_coding and tolerates a malformed UDH
// (then UDH is nil and Data holds the whole short_message).
func parseDeliverSM(raw []byte) (deliverSM, error) {
	if len(raw) < 16 {
		return deliverSM{}, errShortPDU
	}
	r := &reader{b: raw[16:]}
	var d deliverSM
	d.ServiceType = r.cstring()
	d.SourceTON, d.SourceNPI = r.byte(), r.byte()
	d.Source = r.cstring()
	d.DestTON, d.DestNPI = r.byte(), r.byte()
	d.Dest = r.cstring()
	d.EsmClass = r.byte()
	_ = r.byte()    // protocol_id
	_ = r.byte()    // priority_flag
	_ = r.cstring() // schedule_delivery_time
	_ = r.cstring() // validity_period
	_ = r.byte()    // registered_delivery
	_ = r.byte()    // replace_if_present_flag
	d.DataCoding = r.byte()
	_ = r.byte() // sm_default_msg_id
	n := int(r.byte())
	sm := r.bytes(n)
	if r.err != nil {
		return deliverSM{}, r.err
	}
	d.TLVs = map[pdu.Tag][]byte{}
	for len(r.b) >= 4 {
		tag := pdu.Tag(binary.BigEndian.Uint16(r.b))
		l := int(binary.BigEndian.Uint16(r.b[2:]))
		r.b = r.b[4:]
		if l > len(r.b) {
			break // truncated TLV: keep what we have
		}
		d.TLVs[tag] = r.b[:l]
		r.b = r.b[l:]
	}
	d.Data = sm
	if d.EsmClass&esmUDHI != 0 && len(sm) > 0 {
		udhl := int(sm[0])
		if udhl > 0 && udhl+1 <= len(sm) {
			d.UDH, d.Data = sm[:udhl+1], sm[udhl+1:]
		}
	}
	if len(d.Data) == 0 {
		if p, ok := d.TLVs[pdu.TagMessagePayload]; ok {
			d.Data = p
		}
	}
	return d, nil
}

// reader is a minimal cursor over PDU bytes; the first error sticks.
type reader struct {
	b   []byte
	err error
}

func (r *reader) byte() byte {
	if r.err != nil || len(r.b) < 1 {
		r.err = errShortPDU
		return 0
	}
	c := r.b[0]
	r.b = r.b[1:]
	return c
}

func (r *reader) bytes(n int) []byte {
	if r.err != nil || len(r.b) < n {
		r.err = errShortPDU
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) cstring() string {
	if r.err != nil {
		return ""
	}
	i := bytes.IndexByte(r.b, 0)
	if i < 0 {
		r.err = errShortPDU
		return ""
	}
	s := string(r.b[:i])
	r.b = r.b[i+1:]
	return s
}

// isReceipt reports whether d is a delivery receipt (or another report
// about a message we sent) rather than an MO message.
func (d deliverSM) isReceipt() bool {
	if _, ok := d.TLVs[pdu.TagReceiptedMessageID]; ok {
		return true
	}
	return d.EsmClass&esmTypeMask != esmTypeDefault
}

// receipt is a parsed delivery receipt for one segment.
type receipt struct {
	ID     string           // the segment's SMSC message id
	Stat   string           // raw state: text stat or message_state number
	Err    string           // raw err / network_error_code, may be empty
	Status providers.Status // mapped status; "" when Known is false
	Known  bool
}

// RawCode is the provider-native code stored for audit.
func (r receipt) RawCode() string {
	if r.Err != "" {
		return r.Stat + " err:" + r.Err
	}
	return r.Stat
}

// parseReceipt extracts the receipt of a deliver_sm. The receipted_message_id
// and message_state TLVs win over the SMPP 3.4 Appendix B text
// ("id:… sub:… dlvrd:… submit date:… done date:… stat:… err:… text:…").
// ok is false when no message id can be found.
func parseReceipt(d deliverSM) (receipt, bool) {
	var r receipt
	if v, ok := d.TLVs[pdu.TagReceiptedMessageID]; ok {
		r.ID = strings.TrimRight(string(v), "\x00")
	}
	if v, ok := d.TLVs[pdu.TagMessageStateOption]; ok && len(v) == 1 {
		r.Stat = strconv.Itoa(int(v[0]))
	}
	if v, ok := d.TLVs[pdu.TagNetworkErrorCode]; ok && len(v) == 3 {
		r.Err = strconv.Itoa(int(binary.BigEndian.Uint16(v[1:])))
	}
	text := receiptText(d)
	if r.ID == "" {
		r.ID = receiptField(text, "id")
	}
	if r.Stat == "" {
		r.Stat = strings.ToUpper(receiptField(text, "stat"))
	}
	if r.Err == "" {
		r.Err = receiptField(text, "err")
	}
	if r.ID == "" {
		return receipt{}, false
	}
	r.Status, r.Known = receiptStatus(r.Stat)
	return r, true
}

// receiptText decodes a receipt's text. SMSCs write it in ASCII whatever
// data_coding 0 means for MO, so only UCS-2 is decoded as such.
func receiptText(d deliverSM) string {
	if d.DataCoding == codingUCS2 {
		return decodeUCS2(d.Data)
	}
	return latin1(d.Data)
}

// receiptField returns the value of "key:" in a receipt text: the token
// after the colon up to the next space. Keys match case-insensitively and
// only at the start or after a space.
func receiptField(text, key string) string {
	lower := strings.ToLower(text)
	k := key + ":"
	for i := 0; ; {
		j := strings.Index(lower[i:], k)
		if j < 0 {
			return ""
		}
		j += i
		if j == 0 || lower[j-1] == ' ' {
			v := text[j+len(k):]
			if end := strings.IndexByte(v, ' '); end >= 0 {
				v = v[:end]
			}
			return v
		}
		i = j + len(k)
	}
}

// idCandidates lists the forms an SMSC may use for the same message id in
// a receipt: as received, without leading zeros, and the decimal↔hex
// conversion some SMSCs apply between submit_sm_resp and the receipt text.
func idCandidates(id string) []string {
	out := []string{id}
	add := func(s string) {
		for _, o := range out {
			if o == s {
				return
			}
		}
		out = append(out, s)
	}
	if t := strings.TrimLeft(id, "0"); t != "" {
		add(t)
	}
	if len(id) <= 16 {
		if n, err := strconv.ParseUint(id, 10, 64); err == nil {
			add(strconv.FormatUint(n, 16))
			add(strings.ToUpper(strconv.FormatUint(n, 16)))
		}
		if n, err := strconv.ParseUint(id, 16, 64); err == nil {
			add(strconv.FormatUint(n, 10))
		}
	}
	return out
}

// concatInfo is the concatenation header of an MO part.
type concatInfo struct {
	Ref   int
	Total int
	Seq   int
}

// moConcat returns the concatenation info of an MO deliver_sm (UDH IEI
// 0x00/0x08 or SAR TLVs); ok is false for a single-part message.
func (d deliverSM) moConcat() (concatInfo, bool) {
	if len(d.UDH) > 1 {
		ies := d.UDH[1:]
		for len(ies) >= 2 {
			id, l := ies[0], int(ies[1])
			if 2+l > len(ies) {
				break
			}
			v := ies[2 : 2+l]
			switch {
			case id == ieiConcat8 && l == 3 && v[1] > 1:
				return concatInfo{Ref: int(v[0]), Total: int(v[1]), Seq: int(v[2])}, true
			case id == ieiConcat16 && l == 4 && v[2] > 1:
				return concatInfo{Ref: int(binary.BigEndian.Uint16(v)), Total: int(v[2]), Seq: int(v[3])}, true
			}
			ies = ies[2+l:]
		}
	}
	ref, ok1 := d.TLVs[pdu.TagSarMsgRefNum]
	tot, ok2 := d.TLVs[pdu.TagSarTotalSegments]
	seq, ok3 := d.TLVs[pdu.TagSarSegmentSeqnum]
	if ok1 && ok2 && ok3 && len(ref) == 2 && len(tot) == 1 && len(seq) == 1 && tot[0] > 1 {
		return concatInfo{Ref: int(binary.BigEndian.Uint16(ref)), Total: int(tot[0]), Seq: int(seq[0])}, true
	}
	return concatInfo{}, false
}
