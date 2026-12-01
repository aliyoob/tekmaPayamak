package smpp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash/fnv"
	"strconv"
	"time"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"

	"tekmapayamak/internal/platform/logx"
	"tekmapayamak/internal/platform/msisdn"
	"tekmapayamak/internal/providers"
)

// Acknowledgement policy for deliver_sm (and data_sm):
//
//   - ESME_ROK only after what the PDU carries is durable: the segment
//     status is stored and, when the recipient's aggregate changed, the
//     sink accepted it (providers.EventSink); an MO is acknowledged after
//     the sink accepted it (single part) or the part is stored (one part
//     of several).
//   - ESME_RX_T_APPN (temporary application error, the SMSC redelivers)
//     when the store or the sink failed, or when we are out of handler
//     capacity. Never ESME_ROK on a sink error.
//   - ESME_ROK for what we can never use: a receipt without a message id,
//     with an unknown state, or for a segment we have no mapping for after
//     waiting for in-flight submits to be stored (redelivery would not
//     help). Logged and counted (adapterMetrics.ReceiptsNoMatch).
//   - ESME_RX_P_APPN for a body we cannot parse.

// lockMessage serializes status reporting per message (striped).
func (a *Adapter) lockMessage(messageID string) func() {
	h := fnv.New32a()
	_, _ = h.Write([]byte(messageID))
	m := &a.msgLocks[h.Sum32()%uint32(len(a.msgLocks))]
	m.Lock()
	return m.Unlock
}

// moRefBucket is the time bucket of the MO dedupe key (see moRef).
const moRefBucket = 5 * time.Minute

// deliverTimeout bounds the handling of one deliver_sm.
const deliverTimeout = 60 * time.Second

// onDeliver implements sessionHooks: it hands the PDU to a handler
// goroutine (the reader must keep reading submit_sm_resp) and answers it
// when the handler is done.
func (a *Adapter) onDeliver(s *session, f frame) {
	select {
	case a.deliverSem <- struct{}{}:
	default:
		a.metrics.DeliverBusy.Add(1)
		s.respond(deliverResp(f, data.ESME_RX_T_APPN))
		return
	}
	go func() {
		defer func() { <-a.deliverSem }()
		st := a.handleDeliver(s, f)
		s.respond(deliverResp(f, st))
	}()
}

// deliverResp builds the response to a deliver_sm / data_sm.
func deliverResp(f frame, st data.CommandStatusType) pdu.PDU {
	var r pdu.PDU
	if f.Header.CommandID == data.DATA_SM {
		r = pdu.NewDataSMResp()
	} else {
		r = pdu.NewDeliverSMResp()
	}
	r.SetSequenceNumber(f.Header.SequenceNumber)
	setStatus(r, st)
	return r
}

func (a *Adapter) handleDeliver(s *session, f frame) data.CommandStatusType {
	if f.Header.CommandID == data.DATA_SM {
		// data_sm is not used by the SMSCs we target; refuse permanently
		// so the SMSC does not retry it forever.
		a.log.Warn("smpp: data_sm not supported; refused")
		return data.ESME_RX_P_APPN
	}
	d, err := parseDeliverSM(f.Raw)
	if err != nil {
		a.log.Warn("smpp: unparsable deliver_sm refused", "err", err)
		return data.ESME_RX_P_APPN
	}
	ctx, cancel := context.WithTimeout(a.ctx, deliverTimeout)
	defer cancel()
	if d.isReceipt() {
		s.stats.Receipts.Add(1)
		return a.handleReceipt(ctx, d)
	}
	s.stats.MO.Add(1)
	return a.handleMO(ctx, d)
}

func (a *Adapter) handleReceipt(ctx context.Context, d deliverSM) data.CommandStatusType {
	r, ok := parseReceipt(d)
	if !ok {
		a.metrics.ReceiptsNoMatch.Add(1)
		a.log.Warn("smpp: receipt without message id ignored")
		return data.ESME_ROK
	}
	if !r.Known {
		a.metrics.ReceiptsUnknown.Add(1)
		a.log.Warn("smpp: receipt with unknown state ignored", "smsc_id", r.ID, "stat", r.Stat)
		return data.ESME_ROK
	}
	ids := idCandidates(r.ID)
	now := a.clock.Now()
	res, err := a.store.ApplyReceipt(ctx, a.accountID, ids, r.Status, r.RawCode(), now)
	if errors.Is(err, ErrSegmentNotFound) {
		// The mapping may still be on its way: wait for the submit that
		// accepted this id (same bind) or, failing that, a short grace
		// (the receipt may have overtaken submit_sm_resp on another bind).
		if !a.waitPersisted(ctx, ids) {
			if !sleepCtx(ctx, a.opts.UnmatchedGrace) {
				return data.ESME_RX_T_APPN
			}
			a.waitPersisted(ctx, ids)
		}
		res, err = a.store.ApplyReceipt(ctx, a.accountID, ids, r.Status, r.RawCode(), now)
	}
	switch {
	case errors.Is(err, ErrSegmentNotFound):
		a.metrics.ReceiptsNoMatch.Add(1)
		a.log.Warn("smpp: receipt for unknown segment acknowledged and dropped", "smsc_id", r.ID, "stat", r.Stat)
		return data.ESME_ROK
	case err != nil:
		a.metrics.StoreErrors.Add(1)
		a.log.Error("smpp: storing receipt failed; asking smsc to redeliver", "err", err)
		return data.ESME_RX_T_APPN
	}
	a.metrics.ReceiptsApplied.Add(1)
	if !res.Report {
		return data.ESME_ROK
	}
	// Receipts of one message's segments are handled concurrently: report
	// each aggregate change once per process. Under the message's lock,
	// re-read what was reported; another handler may have just done it.
	unlock := a.lockMessage(res.MessageID)
	defer unlock()
	reported, err := a.store.ReportedStatus(ctx, a.accountID, res.MessageID)
	if err != nil && !errors.Is(err, ErrSegmentNotFound) {
		a.metrics.StoreErrors.Add(1)
		return data.ESME_RX_T_APPN
	}
	if err == nil {
		if reported == res.Status || !reported.Supersedes(res.Status) {
			return data.ESME_ROK
		}
		res.Reported = reported
	}
	u := providers.StatusUpdate{
		MessageID:   res.MessageID,
		ProviderRef: res.ProviderRef,
		MSISDN:      res.MSISDN,
		Status:      res.Status,
		RawCode:     res.RawCode,
		OccurredAt:  now,
	}
	if err := a.sink.HandleStatus(ctx, a.accountID, u); err != nil {
		a.metrics.SinkErrors.Add(1)
		a.log.Warn("smpp: sink refused status; asking smsc to redeliver", "message", res.MessageID, "err", err)
		return data.ESME_RX_T_APPN
	}
	a.metrics.StatusReported.Add(1)
	if err := a.store.MarkReported(ctx, a.accountID, res.MessageID, res.Reported, res.Status); err != nil {
		// The sink has it; a later receipt may report it again (the sink
		// is idempotent).
		a.metrics.StoreErrors.Add(1)
		a.log.Warn("smpp: recording reported status failed", "message", res.MessageID, "err", err)
	}
	return data.ESME_ROK
}

func (a *Adapter) handleMO(ctx context.Context, d deliverSM) data.CommandStatusType {
	from := d.Source
	if c, err := msisdn.Normalize(d.Source); err == nil {
		from = c
	}
	ci, multi := d.moConcat()
	if !multi {
		now := a.clock.Now()
		m := providers.InboundMessage{
			AccountID:   a.accountID,
			Line:        d.Dest,
			From:        from,
			Text:        decodeText(d.DataCoding, d.Data),
			ReceivedAt:  now,
			ProviderRef: moRef(a.accountID, d.Dest, from, "", d.DataCoding, d.Data, now),
		}
		return a.deliverMO(ctx, m)
	}
	part := MOPart{
		Line: d.Dest, Source: d.Source, Ref: ci.Ref, Total: ci.Total, Seq: ci.Seq,
		Coding: d.DataCoding, Data: d.Data, ReceivedAt: a.clock.Now(),
	}
	parts, complete, err := a.store.AddMOPart(ctx, a.accountID, part)
	if err != nil {
		a.metrics.StoreErrors.Add(1)
		a.log.Error("smpp: storing MO part failed; asking smsc to redeliver", "err", err)
		return data.ESME_RX_T_APPN
	}
	if !complete {
		return data.ESME_ROK
	}
	text, raw, coding := assembleMO(parts)
	first := parts[0].ReceivedAt
	for _, p := range parts {
		if p.ReceivedAt.Before(first) {
			first = p.ReceivedAt
		}
	}
	m := providers.InboundMessage{
		AccountID:  a.accountID,
		Line:       d.Dest,
		From:       from,
		Text:       text,
		ReceivedAt: first,
		ProviderRef: moRef(a.accountID, d.Dest, from,
			strconv.Itoa(ci.Ref)+"/"+strconv.Itoa(ci.Total), coding, raw, first),
	}
	if st := a.deliverMO(ctx, m); st != data.ESME_ROK {
		return st // parts stay stored; the redelivered part completes it again
	}
	if err := a.store.DeleteMOParts(ctx, a.accountID, part); err != nil {
		a.log.Warn("smpp: deleting assembled MO parts failed", "err", err)
	}
	return data.ESME_ROK
}

func (a *Adapter) deliverMO(ctx context.Context, m providers.InboundMessage) data.CommandStatusType {
	if err := a.sink.HandleInbound(ctx, m); err != nil {
		a.metrics.SinkErrors.Add(1)
		a.log.Warn("smpp: sink refused MO; asking smsc to redeliver", logx.MSISDN("from", m.From), "err", err)
		return data.ESME_RX_T_APPN
	}
	a.metrics.InboundReported.Add(1)
	return data.ESME_ROK
}

// assembleMO joins the parts of a concatenated MO. Parts that share one
// coding are joined as bytes before decoding (a UCS-2 surrogate pair may
// straddle two parts); mixed codings are decoded part by part.
func assembleMO(parts []MOPart) (text string, raw []byte, coding byte) {
	same := true
	for _, p := range parts[1:] {
		if p.Coding != parts[0].Coding {
			same = false
			break
		}
	}
	var buf bytes.Buffer
	for _, p := range parts {
		buf.Write(p.Data)
	}
	raw, coding = buf.Bytes(), parts[0].Coding
	if same {
		return decodeText(coding, raw), raw, coding
	}
	var sb bytes.Buffer
	for _, p := range parts {
		sb.WriteString(decodeText(p.Coding, p.Data))
	}
	return sb.String(), raw, coding
}

// moRef is the deterministic dedupe key of an MO (providers.InboundMessage
// ProviderRef). SMPP gives an MO no message id, so it hashes the account,
// line, sender, concatenation reference, coding, the user data and the
// 5-minute bucket of its (first part's) arrival: a redelivery of the same
// PDU within the bucket — e.g. after our deliver_sm_resp was lost when a
// bind dropped — yields the same key, while the same text sent again later
// is a new message. Identical texts from one sender to one line inside one
// bucket are treated as one message.
func moRef(accountID, line, from, concat string, coding byte, payload []byte, at time.Time) string {
	h := sha256.New()
	for _, s := range []string{accountID, line, from, concat} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	h.Write([]byte{coding})
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(at.UTC().Truncate(moRefBucket).Unix()))
	h.Write(b[:])
	h.Write(payload)
	return "smpp-mo:" + hex.EncodeToString(h.Sum(nil)[:16])
}
