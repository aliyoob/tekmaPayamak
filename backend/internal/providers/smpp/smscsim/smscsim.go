// Package smscsim is an SMSC simulator: an SMPP 3.4 server for local
// development, integration tests and load tests of the smpp adapter. It
// never connects anywhere and never delivers anything.
//
// It accepts transmitter, receiver and transceiver binds, answers
// submit_sm after a configurable latency (with throttling, queue-full and
// per-destination errors), sends delivery receipts (text and/or TLV form)
// with configurable delay, loss, intermediate ENROUTE notifications and
// out-of-order delivery, redelivers deliver_sm the ESME refuses, and
// injects MO messages (concatenated with an 8-bit UDH when long).
// Configuration can change at runtime (SetConfig). cmd/smscsim runs it as
// a process with an HTTP control endpoint.
package smscsim

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"
	"golang.org/x/time/rate"

	"tekmapayamak/internal/platform/smsparts"
)

// DLR formats.
const (
	DLRBoth = "both" // receipt text + receipted_message_id/message_state TLVs
	DLRText = "text" // SMPP 3.4 Appendix B text only
	DLRTLV  = "tlv"  // TLVs only (short_message empty)
)

// Config tunes the simulator. The zero value accepts every bind and
// answers every submit_sm at once with a DELIVRD receipt.
type Config struct {
	// Credentials maps system_id → password; empty accepts any.
	Credentials map[string]string
	// SubmitLatency (+ uniform jitter) delays every submit_sm_resp.
	SubmitLatency, SubmitJitter time.Duration
	// MaxTPS throttles each system_id above this many submit_sm per second
	// (ESME_RTHROTTLED); 0 = unlimited.
	MaxTPS int
	// ThrottleProb / QueueFullProb answer a random share of submit_sm with
	// ESME_RTHROTTLED / ESME_RMSGQFUL.
	ThrottleProb, QueueFullProb float64
	// NoResponseProb leaves a random share of submit_sm unanswered.
	NoResponseProb float64
	// SubmitStatus answers submit_sm to these destinations (dest_addr as
	// received) with an error status instead of accepting them.
	SubmitStatus map[string]data.CommandStatusType
	// SubmitFunc, when set, decides every submit_sm first: a status other
	// than ESME_ROK refuses it (tests: refuse one segment of a message).
	SubmitFunc func(Submit) data.CommandStatusType
	// DLRDelay (+ uniform jitter) delays each receipt; jitter alone
	// reorders receipts.
	DLRDelay, DLRJitter time.Duration
	// DLRLossProb never sends a random share of receipts.
	DLRLossProb float64
	// DLRIntermediate sends an ENROUTE receipt before the final one; with
	// DLROutOfOrder the final receipt goes first and the ENROUTE after it.
	DLRIntermediate, DLROutOfOrder bool
	// DLRFormat is DLRBoth (default), DLRText or DLRTLV.
	DLRFormat string
	// DLRTextDecimalID writes the receipt text id in decimal while
	// submit_sm_resp ids are hex (a known SMSC quirk); TLVs stay hex.
	DLRTextDecimalID bool
	// FinalStat maps a destination to its final receipt state (DELIVRD,
	// UNDELIV, EXPIRED, REJECTD, UNKNOWN); default DELIVRD.
	FinalStat map[string]string
	// RedeliverAfter is the wait before resending a deliver_sm the ESME
	// refused or left unanswered (default 500ms); ResponseTimeout is how
	// long it waits for deliver_sm_resp (default 5s).
	RedeliverAfter, ResponseTimeout time.Duration
	// WindowSize bounds unanswered deliver_sm per connection (default 50).
	WindowSize int
}

// Submit is one accepted submit_sm, recorded for tests.
type Submit struct {
	SystemID    string
	MessageID   string
	Source      string
	SourceTON   byte
	SourceNPI   byte
	Dest        string
	DestTON     byte
	DestNPI     byte
	EsmClass    byte
	DataCoding  byte
	UDH         []byte
	Data        []byte // user data without UDH (message_payload when short_message is empty)
	TLVs        map[pdu.Tag][]byte
	Validity    string
	RegDelivery byte
	At          time.Time
}

// Text decodes the user data (GSM 03.38 unpacked or UCS-2).
func (s Submit) Text() string { return decode(s.DataCoding, s.Data) }

// Segment returns the concatenation position of the submit (UDH 8/16-bit
// or SAR TLVs): seq and total, or 1, 1 for a single message.
func (s Submit) Segment() (seq, total int) {
	if len(s.UDH) >= 6 {
		switch s.UDH[1] {
		case 0x00:
			return int(s.UDH[5]), int(s.UDH[4])
		case 0x08:
			if len(s.UDH) >= 7 {
				return int(s.UDH[6]), int(s.UDH[5])
			}
		}
	}
	if sq, ok := s.TLVs[pdu.TagSarSegmentSeqnum]; ok && len(sq) == 1 {
		if tot, ok := s.TLVs[pdu.TagSarTotalSegments]; ok && len(tot) == 1 {
			return int(sq[0]), int(tot[0])
		}
	}
	return 1, 1
}

// Stats are cumulative counters.
type Stats struct {
	Binds, BindRefused                    int64
	Submits, Accepted, Throttled, Refused int64
	Unanswered                            int64
	ReceiptsQueued, ReceiptsSent          int64
	ReceiptsAcked, ReceiptsLost           int64
	Redeliveries                          int64
	MOQueued, MOAcked                     int64
	EnquireLinks                          int64
}

// Server is the simulator. Use New, then Start or Serve.
type Server struct {
	log *slog.Logger

	cfgMu sync.RWMutex
	cfg   Config

	mu       sync.Mutex
	ln       net.Listener
	conns    map[*conn]struct{}
	limiters map[string]*rate.Limiter
	submits  []Submit
	keep     bool // record submits

	outMu sync.Mutex
	outCv *sync.Cond
	out   []*delivery // ready to send
	stop  chan struct{}
	wg    sync.WaitGroup

	nextID atomic.Uint64
	stats  struct {
		binds, bindRefused, submits, accepted, throttled, refused, unanswered               atomic.Int64
		rcptQueued, rcptSent, rcptAcked, rcptLost, redeliveries, moQueued, moAcked, enquire atomic.Int64
	}
}

// delivery is one deliver_sm to hand to a receiver bind of systemID until
// it is acknowledged.
type delivery struct {
	systemID string
	build    func() *pdu.DeliverSM
	receipt  bool
	attempts int
}

// New returns a simulator with cfg. log may be nil.
func New(cfg Config, log *slog.Logger) *Server {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Server{log: log, cfg: cfg, conns: map[*conn]struct{}{}, limiters: map[string]*rate.Limiter{},
		stop: make(chan struct{}), keep: true}
	s.outCv = sync.NewCond(&s.outMu)
	s.nextID.Store(0x10000)
	return s
}

// SetConfig changes the configuration at runtime.
func (s *Server) SetConfig(f func(*Config)) {
	s.cfgMu.Lock()
	f(&s.cfg)
	s.cfgMu.Unlock()
	s.mu.Lock()
	s.limiters = map[string]*rate.Limiter{} // MaxTPS may have changed
	s.mu.Unlock()
}

func (s *Server) config() Config {
	s.cfgMu.RLock()
	defer s.cfgMu.RUnlock()
	return s.cfg
}

// RecordSubmits turns the per-submit record (Submits) on or off; load
// tests turn it off to save memory.
func (s *Server) RecordSubmits(on bool) {
	s.mu.Lock()
	s.keep = on
	s.mu.Unlock()
}

// Start listens on addr ("127.0.0.1:0" for a random port) and serves in
// the background.
func (s *Server) Start(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	go func() { _ = s.Serve(ln) }()
	return nil
}

// Serve accepts connections on ln until Close.
func (s *Server) Serve(ln net.Listener) error {
	s.mu.Lock()
	s.ln = ln
	s.mu.Unlock()
	s.wg.Add(1)
	go s.dispatch()
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-s.stop:
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		cn := newConn(s, c)
		s.mu.Lock()
		s.conns[cn] = struct{}{}
		s.mu.Unlock()
		go cn.serve()
	}
}

// Addr returns the listening address ("" before Start/Serve).
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Close stops listening and drops every connection.
func (s *Server) Close() error {
	select {
	case <-s.stop:
		return nil
	default:
	}
	close(s.stop)
	s.outMu.Lock()
	s.outCv.Broadcast()
	s.outMu.Unlock()
	s.mu.Lock()
	ln := s.ln
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	var err error
	if ln != nil {
		err = ln.Close()
	}
	for _, c := range conns {
		c.close()
	}
	s.wg.Wait()
	return err
}

// DropConnections closes every bound connection abruptly (no unbind), as
// a network failure would. Unacknowledged deliveries are resent later.
func (s *Server) DropConnections() {
	s.mu.Lock()
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

// Binds returns the number of bound connections of systemID by role
// ("trx", "tx", "rx").
func (s *Server) Binds(systemID string) map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]int{}
	for c := range s.conns {
		if sys, role, ok := c.bound(); ok && sys == systemID {
			out[role]++
		}
	}
	return out
}

// Submits returns the recorded submit_sm.
func (s *Server) Submits() []Submit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Submit(nil), s.submits...)
}

// Stats returns the counters.
func (s *Server) Stats() Stats {
	st := &s.stats
	return Stats{
		Binds: st.binds.Load(), BindRefused: st.bindRefused.Load(),
		Submits: st.submits.Load(), Accepted: st.accepted.Load(), Throttled: st.throttled.Load(),
		Refused: st.refused.Load(), Unanswered: st.unanswered.Load(),
		ReceiptsQueued: st.rcptQueued.Load(), ReceiptsSent: st.rcptSent.Load(),
		ReceiptsAcked: st.rcptAcked.Load(), ReceiptsLost: st.rcptLost.Load(),
		Redeliveries: st.redeliveries.Load(), MOQueued: st.moQueued.Load(), MOAcked: st.moAcked.Load(),
		EnquireLinks: st.enquire.Load(),
	}
}

// InjectMO queues an MO message from → to for systemID's receiver binds.
// A text longer than one part is split (platform/smsparts) and sent as
// parts with an 8-bit concatenation UDH. Coding: GSM 03.38 when possible,
// else UCS-2.
func (s *Server) InjectMO(systemID, from, to, text string) {
	enc, parts := smsparts.Split(text)
	coding := byte(0)
	if enc == smsparts.UCS2 {
		coding = 8
	}
	ref := byte(rand.N(256))
	for i, part := range parts {
		var udh []byte
		if len(parts) > 1 {
			udh = []byte{5, 0, 3, ref, byte(len(parts)), byte(i + 1)}
		}
		body := encode(coding, part)
		s.enqueue(&delivery{systemID: systemID, build: func() *pdu.DeliverSM {
			d := pdu.NewDeliverSM().(*pdu.DeliverSM)
			d.SourceAddr, _ = pdu.NewAddressWithTonNpiAddr(1, 1, from)
			d.DestAddr, _ = pdu.NewAddressWithTonNpiAddr(0, 0, to)
			var enc data.Encoding = data.GSM7BIT
			if coding == 8 {
				enc = data.UCS2
			}
			msg, _ := pdu.NewBinaryShortMessageWithEncoding(body, enc)
			if udh != nil {
				var u pdu.UDH
				_, _ = u.UnmarshalBinary(udh)
				msg.SetUDH(u)
				d.EsmClass |= data.SM_UDH_GSM
			}
			d.Message = msg
			return d
		}})
		s.stats.moQueued.Add(1)
	}
}

func (s *Server) enqueue(d *delivery) {
	s.outMu.Lock()
	s.out = append(s.out, d)
	s.outCv.Signal()
	s.outMu.Unlock()
}

func (s *Server) enqueueAfter(d *delivery, after time.Duration) {
	if after <= 0 {
		s.enqueue(d)
		return
	}
	time.AfterFunc(after, func() {
		select {
		case <-s.stop:
		default:
			s.enqueue(d)
		}
	})
}

// dispatch hands queued deliveries to receiver binds.
func (s *Server) dispatch() {
	defer s.wg.Done()
	for {
		s.outMu.Lock()
		for len(s.out) == 0 {
			select {
			case <-s.stop:
				s.outMu.Unlock()
				return
			default:
			}
			s.outCv.Wait()
		}
		batch := s.out
		s.out = nil
		s.outMu.Unlock()
		var later []*delivery
		for _, d := range batch {
			c := s.receiver(d.systemID)
			if c == nil || !c.send(d) {
				later = append(later, d)
			}
		}
		if len(later) > 0 {
			// No receiver (or window full): try again shortly.
			select {
			case <-s.stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
			s.outMu.Lock()
			s.out = append(later, s.out...)
			s.outMu.Unlock()
		}
	}
}

// receiver picks a receive-capable bound connection of systemID with free
// window, at random.
func (s *Server) receiver(systemID string) *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cands []*conn
	for c := range s.conns {
		if sys, role, ok := c.bound(); ok && sys == systemID && role != "tx" {
			cands = append(cands, c)
		}
	}
	if len(cands) == 0 {
		return nil
	}
	return cands[rand.N(len(cands))]
}

func (s *Server) limiter(systemID string, tps int) *rate.Limiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.limiters[systemID]
	if l == nil {
		l = rate.NewLimiter(rate.Limit(tps), max(1, tps/10))
		s.limiters[systemID] = l
	}
	return l
}

func (s *Server) remove(c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

// conn is one ESME connection.
type conn struct {
	s  *Server
	nc net.Conn

	writeMu sync.Mutex
	seq     atomic.Int32

	mu       sync.Mutex
	systemID string
	role     string
	isBound  bool
	pending  map[int32]*inflight
	closed   bool
}

type inflight struct {
	d     *delivery
	timer *time.Timer
}

func newConn(s *Server, nc net.Conn) *conn {
	return &conn{s: s, nc: nc, pending: map[int32]*inflight{}}
}

func (c *conn) bound() (string, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.systemID, c.role, c.isBound && !c.closed
}

func (c *conn) close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	pend := c.pending
	c.pending = map[int32]*inflight{}
	c.mu.Unlock()
	_ = c.nc.Close()
	c.s.remove(c)
	// Whatever was not acknowledged is redelivered on another bind.
	for _, p := range pend {
		p.timer.Stop()
		c.s.stats.redeliveries.Add(1)
		c.s.enqueueAfter(p.d, c.s.config().redeliverAfter())
	}
}

func (cfg Config) redeliverAfter() time.Duration {
	if cfg.RedeliverAfter > 0 {
		return cfg.RedeliverAfter
	}
	return 500 * time.Millisecond
}

func (cfg Config) responseTimeout() time.Duration {
	if cfg.ResponseTimeout > 0 {
		return cfg.ResponseTimeout
	}
	return 5 * time.Second
}

func (cfg Config) window() int {
	if cfg.WindowSize > 0 {
		return cfg.WindowSize
	}
	return 50
}

func (c *conn) write(p pdu.PDU) {
	b := pdu.NewBuffer(nil)
	p.Marshal(b)
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.nc.Write(b.Bytes()); err != nil {
		go c.close()
	}
}

func (c *conn) nextSeq() int32 {
	v := c.seq.Add(1)
	if v <= 0 {
		c.seq.Store(1)
		v = 1
	}
	return v
}

// send writes a deliver_sm for d; false when the connection cannot take it.
func (c *conn) send(d *delivery) bool {
	cfg := c.s.config()
	c.mu.Lock()
	if c.closed || len(c.pending) >= cfg.window() {
		c.mu.Unlock()
		return false
	}
	seq := c.nextSeq()
	in := &inflight{d: d}
	in.timer = time.AfterFunc(cfg.responseTimeout(), func() { c.expire(seq) })
	c.pending[seq] = in
	c.mu.Unlock()
	p := d.build()
	p.SetSequenceNumber(seq)
	d.attempts++
	if d.receipt {
		c.s.stats.rcptSent.Add(1)
	}
	c.write(p)
	return true
}

// expire handles a deliver_sm left unanswered: resend it later.
func (c *conn) expire(seq int32) {
	c.mu.Lock()
	in, ok := c.pending[seq]
	delete(c.pending, seq)
	c.mu.Unlock()
	if ok {
		c.s.stats.redeliveries.Add(1)
		c.s.enqueueAfter(in.d, c.s.config().redeliverAfter())
	}
}

func (c *conn) onDeliverResp(h pdu.Header) {
	c.mu.Lock()
	in, ok := c.pending[h.SequenceNumber]
	delete(c.pending, h.SequenceNumber)
	c.mu.Unlock()
	if !ok {
		return
	}
	in.timer.Stop()
	if h.CommandStatus != data.ESME_ROK {
		c.s.stats.redeliveries.Add(1)
		c.s.enqueueAfter(in.d, c.s.config().redeliverAfter())
		return
	}
	if in.d.receipt {
		c.s.stats.rcptAcked.Add(1)
	} else {
		c.s.stats.moAcked.Add(1)
	}
}

func (c *conn) serve() {
	defer c.close()
	br := bufio.NewReaderSize(c.nc, 64<<10)
	for {
		_ = c.nc.SetReadDeadline(time.Now().Add(5 * time.Minute))
		var hdr [16]byte
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			return
		}
		h := pdu.ParseHeader(hdr)
		if h.CommandLength < 16 || h.CommandLength > 64<<10 {
			return
		}
		buf := make([]byte, h.CommandLength)
		copy(buf, hdr[:])
		if _, err := io.ReadFull(br, buf[16:]); err != nil {
			return
		}
		p, err := pdu.CreatePDUFromCmdID(h.CommandID)
		if err == nil {
			err = p.Unmarshal(pdu.NewBuffer(buf))
		}
		if err != nil {
			n := pdu.NewGenericNack().(*pdu.GenericNack)
			n.SequenceNumber, n.CommandStatus = h.SequenceNumber, data.ESME_RINVCMDID
			c.write(n)
			continue
		}
		if !c.handle(h, p, buf) {
			return
		}
	}
}

// handle processes one PDU; false closes the connection.
func (c *conn) handle(h pdu.Header, p pdu.PDU, raw []byte) bool {
	switch v := p.(type) {
	case *pdu.BindRequest:
		return c.onBind(v)
	case *pdu.EnquireLink:
		c.s.stats.enquire.Add(1)
		r := pdu.NewEnquireLinkResp()
		r.SetSequenceNumber(h.SequenceNumber)
		c.write(r)
	case *pdu.Unbind:
		r := pdu.NewUnbindResp()
		r.SetSequenceNumber(h.SequenceNumber)
		c.write(r)
		return false
	case *pdu.SubmitSM:
		c.onSubmit(h, v, raw)
	case *pdu.DeliverSMResp, *pdu.GenericNack:
		c.onDeliverResp(h)
	case *pdu.EnquireLinkResp, *pdu.UnbindResp:
	default:
		n := pdu.NewGenericNack().(*pdu.GenericNack)
		n.SequenceNumber, n.CommandStatus = h.SequenceNumber, data.ESME_RINVCMDID
		c.write(n)
	}
	return true
}

func (c *conn) onBind(b *pdu.BindRequest) bool {
	cfg := c.s.config()
	resp := pdu.NewBindResp(*b)
	resp.SystemID = "smscsim"
	if len(cfg.Credentials) > 0 {
		pw, ok := cfg.Credentials[b.SystemID]
		switch {
		case !ok:
			resp.CommandStatus = data.ESME_RINVSYSID
		case pw != b.Password:
			resp.CommandStatus = data.ESME_RINVPASWD
		}
	}
	c.mu.Lock()
	if c.isBound {
		resp.CommandStatus = data.ESME_RALYBND
	}
	c.mu.Unlock()
	c.write(resp)
	if resp.CommandStatus != data.ESME_ROK {
		c.s.stats.bindRefused.Add(1)
		return resp.CommandStatus == data.ESME_RALYBND
	}
	role := "trx"
	switch b.BindingType {
	case pdu.Transmitter:
		role = "tx"
	case pdu.Receiver:
		role = "rx"
	}
	c.mu.Lock()
	c.systemID, c.role, c.isBound = b.SystemID, role, true
	c.mu.Unlock()
	c.s.stats.binds.Add(1)
	return true
}

func (c *conn) onSubmit(h pdu.Header, sm *pdu.SubmitSM, raw []byte) {
	sys, role, ok := c.bound()
	if !ok || role == "rx" {
		r := sm.GetResponse()
		r.(*pdu.SubmitSMResp).CommandStatus = data.ESME_RINVBNDSTS
		c.write(r)
		return
	}
	cfg := c.s.config()
	c.s.stats.submits.Add(1)
	status := data.ESME_ROK
	dest := sm.DestAddr.Address()
	rec := decodeSubmit(sys, "", raw)
	if cfg.SubmitFunc != nil {
		status = cfg.SubmitFunc(rec)
	}
	switch {
	case status != data.ESME_ROK:
	case cfg.MaxTPS > 0 && !c.s.limiter(sys, cfg.MaxTPS).Allow():
		status = data.ESME_RTHROTTLED
	case cfg.ThrottleProb > 0 && rand.Float64() < cfg.ThrottleProb:
		status = data.ESME_RTHROTTLED
	case cfg.QueueFullProb > 0 && rand.Float64() < cfg.QueueFullProb:
		status = data.ESME_RMSGQFUL
	default:
		if st, ok := cfg.SubmitStatus[dest]; ok {
			status = st
		}
	}
	if cfg.NoResponseProb > 0 && rand.Float64() < cfg.NoResponseProb {
		c.s.stats.unanswered.Add(1)
		return
	}
	resp := sm.GetResponse().(*pdu.SubmitSMResp)
	resp.SequenceNumber = h.SequenceNumber
	resp.CommandStatus = status
	if status == data.ESME_ROK {
		id := strconv.FormatUint(c.s.nextID.Add(1), 16)
		resp.MessageID = id
		rec.MessageID = id
		c.s.stats.accepted.Add(1)
		c.s.mu.Lock()
		if c.s.keep {
			c.s.submits = append(c.s.submits, rec)
		}
		c.s.mu.Unlock()
	} else {
		if isThrottle(status) {
			c.s.stats.throttled.Add(1)
		} else {
			c.s.stats.refused.Add(1)
		}
	}
	delay := cfg.SubmitLatency
	if cfg.SubmitJitter > 0 {
		delay += rand.N(cfg.SubmitJitter)
	}
	respond := func() {
		c.write(resp)
		if status == data.ESME_ROK && sm.RegisteredDelivery&1 != 0 {
			c.s.scheduleReceipts(cfg, rec)
		}
	}
	if delay <= 0 {
		respond()
		return
	}
	time.AfterFunc(delay, respond)
}

func isThrottle(s data.CommandStatusType) bool {
	return s == data.ESME_RTHROTTLED || s == data.ESME_RMSGQFUL
}

// scheduleReceipts queues the receipt(s) of an accepted submit.
func (s *Server) scheduleReceipts(cfg Config, rec Submit) {
	if cfg.DLRLossProb > 0 && rand.Float64() < cfg.DLRLossProb {
		s.stats.rcptLost.Add(1)
		return
	}
	final := "DELIVRD"
	if st, ok := cfg.FinalStat[rec.Dest]; ok {
		final = st
	}
	delay := cfg.DLRDelay
	if cfg.DLRJitter > 0 {
		delay += rand.N(cfg.DLRJitter)
	}
	mk := func(stat string) *delivery {
		return &delivery{systemID: rec.SystemID, receipt: true, build: func() *pdu.DeliverSM {
			return receiptPDU(cfg, rec, stat)
		}}
	}
	finalDelay, interDelay := delay, delay/2
	if cfg.DLROutOfOrder {
		finalDelay, interDelay = delay/2, delay+10*time.Millisecond
	}
	if cfg.DLRIntermediate {
		s.stats.rcptQueued.Add(1)
		s.enqueueAfter(mk("ENROUTE"), interDelay)
	}
	s.stats.rcptQueued.Add(1)
	s.enqueueAfter(mk(final), finalDelay)
}

var messageState = map[string]byte{
	"ENROUTE": 1, "DELIVRD": 2, "EXPIRED": 3, "DELETED": 4, "UNDELIV": 5, "ACCEPTD": 6, "UNKNOWN": 7, "REJECTD": 8,
}

// receiptPDU builds a delivery receipt for rec in cfg's format.
func receiptPDU(cfg Config, rec Submit, stat string) *pdu.DeliverSM {
	d := pdu.NewDeliverSM().(*pdu.DeliverSM)
	d.SourceAddr, _ = pdu.NewAddressWithTonNpiAddr(rec.DestTON, rec.DestNPI, rec.Dest)
	d.DestAddr, _ = pdu.NewAddressWithTonNpiAddr(rec.SourceTON, rec.SourceNPI, rec.Source)
	d.EsmClass = 0x04
	if stat == "ENROUTE" {
		d.EsmClass = 0x20
	}
	format := cfg.DLRFormat
	if format == "" {
		format = DLRBoth
	}
	var text string
	if format != DLRTLV {
		id := rec.MessageID
		if cfg.DLRTextDecimalID {
			if n, err := strconv.ParseUint(id, 16, 64); err == nil {
				id = strconv.FormatUint(n, 10)
			}
		}
		now := time.Now().UTC().Format("0601021504")
		dlvrd := "000"
		if stat == "DELIVRD" {
			dlvrd = "001"
		}
		errCode := "000"
		if stat != "DELIVRD" && stat != "ENROUTE" {
			errCode = "001"
		}
		snippet := rec.Text()
		if r := []rune(snippet); len(r) > 20 {
			snippet = string(r[:20])
		}
		if !isASCII(snippet) {
			snippet = ""
		}
		text = fmt.Sprintf("id:%s sub:001 dlvrd:%s submit date:%s done date:%s stat:%s err:%s text:%s",
			id, dlvrd, rec.At.UTC().Format("0601021504"), now, stat, errCode, snippet)
	}
	msg, _ := pdu.NewBinaryShortMessageWithEncoding([]byte(text), data.GSM7BIT)
	d.Message = msg
	if format != DLRText {
		d.RegisterOptionalParam(pdu.Field{Tag: pdu.TagReceiptedMessageID, Data: append([]byte(rec.MessageID), 0)})
		d.RegisterOptionalParam(pdu.Field{Tag: pdu.TagMessageStateOption, Data: []byte{messageState[stat]}})
	}
	return d
}

func isASCII(s string) bool {
	for _, r := range s {
		if r > 0x7e || r < 0x20 {
			return false
		}
	}
	return true
}

// decodeSubmit records the fields of a submit_sm from its raw bytes (kept
// raw so data_coding and UDH are exactly what the ESME sent).
func decodeSubmit(systemID, id string, raw []byte) Submit {
	r := raw[16:]
	cstr := func() string {
		i := 0
		for i < len(r) && r[i] != 0 {
			i++
		}
		s := string(r[:i])
		if i < len(r) {
			r = r[i+1:]
		} else {
			r = nil
		}
		return s
	}
	b := func() byte {
		if len(r) == 0 {
			return 0
		}
		v := r[0]
		r = r[1:]
		return v
	}
	out := Submit{SystemID: systemID, MessageID: id, At: time.Now().UTC(), TLVs: map[pdu.Tag][]byte{}}
	_ = cstr() // service_type
	out.SourceTON, out.SourceNPI = b(), b()
	out.Source = cstr()
	out.DestTON, out.DestNPI = b(), b()
	out.Dest = cstr()
	out.EsmClass = b()
	_, _ = b(), b() // protocol_id, priority_flag
	_ = cstr()      // schedule_delivery_time
	out.Validity = cstr()
	out.RegDelivery = b()
	_ = b() // replace_if_present_flag
	out.DataCoding = b()
	_ = b() // sm_default_msg_id
	n := int(b())
	if n > len(r) {
		n = len(r)
	}
	sm := r[:n]
	r = r[n:]
	for len(r) >= 4 {
		tag := pdu.Tag(binary.BigEndian.Uint16(r))
		l := int(binary.BigEndian.Uint16(r[2:]))
		if 4+l > len(r) {
			break
		}
		out.TLVs[tag] = append([]byte(nil), r[4:4+l]...)
		r = r[4+l:]
	}
	out.Data = append([]byte(nil), sm...)
	if out.EsmClass&0x40 != 0 && len(sm) > 0 && int(sm[0])+1 <= len(sm) {
		out.UDH = append([]byte(nil), sm[:int(sm[0])+1]...)
		out.Data = append([]byte(nil), sm[int(sm[0])+1:]...)
	}
	if len(out.Data) == 0 {
		if p, ok := out.TLVs[pdu.TagMessagePayload]; ok {
			out.Data = p
		}
	}
	return out
}

// gsm is the GSM 03.38 default alphabet in code order (0x1B = escape).
const gsm = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞ\x1bÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?" +
	"¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"

var gsmExt = map[rune]byte{'\f': 0x0A, '^': 0x14, '{': 0x28, '}': 0x29, '\\': 0x2F, '[': 0x3C, '~': 0x3D, ']': 0x3E, '|': 0x40, '€': 0x65}

var (
	gsmEnc = map[rune]byte{}
	gsmDec [128]rune
	extDec = map[byte]rune{}
)

func init() {
	i := 0
	for _, r := range gsm {
		gsmDec[i] = r
		gsmEnc[r] = byte(i)
		i++
	}
	for r, b := range gsmExt {
		extDec[b] = r
	}
}

func encode(coding byte, s string) []byte {
	if coding == 8 {
		u := utf16.Encode([]rune(s))
		out := make([]byte, 2*len(u))
		for i, v := range u {
			out[2*i], out[2*i+1] = byte(v>>8), byte(v)
		}
		return out
	}
	var out []byte
	for _, r := range s {
		if b, ok := gsmEnc[r]; ok {
			out = append(out, b)
		} else if b, ok := gsmExt[r]; ok {
			out = append(out, 0x1b, b)
		} else {
			out = append(out, '?')
		}
	}
	return out
}

func decode(coding byte, b []byte) string {
	if coding == 8 {
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = uint16(b[2*i])<<8 | uint16(b[2*i+1])
		}
		return string(utf16.Decode(u))
	}
	var sb strings.Builder
	for i := 0; i < len(b); i++ {
		if b[i] == 0x1b && i+1 < len(b) {
			i++
			if r, ok := extDec[b[i]]; ok {
				sb.WriteRune(r)
				continue
			}
		}
		sb.WriteRune(gsmDec[b[i]&0x7f])
	}
	return sb.String()
}

// WaitFor polls cond every 10ms until it holds or ctx ends (tests).
func WaitFor(ctx context.Context, cond func() bool) bool {
	for {
		if cond() {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(10 * time.Millisecond):
		}
	}
}
