package smpp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linxGnu/gosmpp/data"
	"github.com/linxGnu/gosmpp/pdu"
)

// Session errors.
var (
	errSessionClosed = errors.New("smpp: bind closed")
	errNoResponse    = errors.New("smpp: no response in time")
	errPeerUnbind    = errors.New("smpp: smsc sent unbind")
)

// bindError is a bind_resp with a non-zero command_status.
type bindError struct{ Status data.CommandStatusType }

func (e *bindError) Error() string {
	return fmt.Sprintf("smpp: bind refused: %s (0x%08X)", e.Status, uint32(e.Status))
}

// authFailure reports whether the SMSC refused our credentials or account
// (as opposed to a transient bind failure).
func (e *bindError) authFailure() bool {
	switch e.Status {
	case data.ESME_RINVPASWD, data.ESME_RINVSYSID, data.ESME_RBINDFAIL, data.ESME_RINVSYSTYP:
		return true
	}
	return false
}

// role is what a bind can do.
type role uint8

const (
	roleTRX role = iota // transceiver
	roleTX              // transmitter
	roleRX              // receiver
)

func (r role) String() string {
	switch r {
	case roleTX:
		return "tx"
	case roleRX:
		return "rx"
	}
	return "trx"
}

func (r role) canTransmit() bool { return r != roleRX }

func (r role) bindingType() pdu.BindingType {
	switch r {
	case roleTX:
		return pdu.Transmitter
	case roleRX:
		return pdu.Receiver
	}
	return pdu.Transceiver
}

// sessionHooks is what a session reports to its adapter. Hooks run on the
// session's reader goroutine and must not block.
type sessionHooks interface {
	// onDeliver receives deliver_sm and data_sm frames; the adapter
	// answers them through session.respond.
	onDeliver(s *session, f frame)
	// onSubmitResp sees every submit_sm_resp before its waiter does, in
	// wire order (before any later deliver_sm of the same bind).
	onSubmitResp(f frame)
}

// sessionTimeouts bound one session's I/O.
type sessionTimeouts struct {
	response    time.Duration // submit_sm_resp / enquire_link_resp
	write       time.Duration
	enquireLink time.Duration // interval
}

// session is one bound SMPP connection. Requests are pipelined up to the
// window; responses are correlated by sequence number.
type session struct {
	conn  net.Conn
	br    *bufio.Reader
	role  role
	log   *slog.Logger
	hooks sessionHooks
	to    sessionTimeouts

	writeMu sync.Mutex
	seq     atomic.Int32
	window  chan struct{} // nil for receivers

	mu      sync.Mutex
	pending map[int32]chan frame

	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error

	stats *bindStats
}

func newSession(conn net.Conn, br *bufio.Reader, r role, windowSize int, to sessionTimeouts, hooks sessionHooks, stats *bindStats, log *slog.Logger) *session {
	s := &session{
		conn: conn, br: br, role: r, log: log, hooks: hooks, to: to,
		pending: map[int32]chan frame{},
		closed:  make(chan struct{}),
		stats:   stats,
	}
	s.seq.Store(1) // 1 was the bind request
	if r.canTransmit() {
		s.window = make(chan struct{}, windowSize)
	}
	return s
}

// start runs the reader and the enquire_link loop.
func (s *session) start() {
	go s.readLoop()
	go s.keepAlive()
}

func (s *session) nextSeq() int32 {
	for {
		v := s.seq.Add(1)
		if v > 0 {
			return v
		}
		// wrapped past 0x7FFFFFFF: restart at 1
		s.seq.CompareAndSwap(v, 1)
	}
}

func (s *session) isClosed() bool {
	select {
	case <-s.closed:
		return true
	default:
		return false
	}
}

// close tears the connection down once; waiters see s.closed.
func (s *session) close(err error) {
	s.closeOnce.Do(func() {
		s.closeErr = err
		close(s.closed)
		_ = s.conn.Close()
	})
}

// err returns why the session closed (nil while open).
func (s *session) err() error {
	if !s.isClosed() {
		return nil
	}
	return s.closeErr
}

// inFlight is the number of window slots in use.
func (s *session) inFlight() int {
	if s.window == nil {
		return 0
	}
	return len(s.window)
}

// writeRaw writes one encoded PDU. On error the session is closed; n > 0
// means part of the PDU may have reached the peer.
func (s *session) writeRaw(b []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.isClosed() {
		return 0, errSessionClosed
	}
	_ = s.conn.SetWriteDeadline(time.Now().Add(s.to.write))
	n, err := s.conn.Write(b)
	if err != nil {
		s.close(fmt.Errorf("write: %w", err))
	}
	return n, err
}

// respond writes a response PDU (no window, no waiting).
func (s *session) respond(p pdu.PDU) {
	if _, err := s.writeRaw(marshal(p)); err != nil {
		s.log.Debug("smpp: write response", "err", err)
	}
}

// request sends p and waits for its response. useWindow takes a window
// slot first (submit_sm); keep-alives bypass the window so a full window
// never kills a healthy bind. sent reports whether any byte of p may have
// reached the peer: when false the PDU was certainly not sent.
//
// ctx bounds only the wait for a window slot: once p is written the call
// waits for the response up to the response timeout whatever ctx does, so
// a cancelled caller never turns an accepted PDU into an unknown one.
func (s *session) request(ctx context.Context, p pdu.PDU, useWindow bool) (f frame, sent bool, err error) {
	if useWindow && s.window != nil {
		select {
		case s.window <- struct{}{}:
		case <-ctx.Done():
			return frame{}, false, ctx.Err()
		case <-s.closed:
			return frame{}, false, errSessionClosed
		}
		defer func() { <-s.window }()
	}
	seq := s.nextSeq()
	p.SetSequenceNumber(seq)
	ch := make(chan frame, 1)
	s.mu.Lock()
	if s.isClosed() {
		s.mu.Unlock()
		return frame{}, false, errSessionClosed
	}
	s.pending[seq] = ch
	s.mu.Unlock()

	n, err := s.writeRaw(marshal(p))
	if err != nil {
		if s.drop(seq) {
			return frame{}, n > 0, err
		}
		return <-ch, true, nil // answered before the write error surfaced
	}
	t := time.NewTimer(s.to.response)
	defer t.Stop()
	select {
	case f := <-ch:
		return f, true, nil
	case <-t.C:
		err = errNoResponse
	case <-s.closed:
		err = errSessionClosed
	}
	if !s.drop(seq) {
		// The reader already took the waiter: the response is on its way.
		return <-ch, true, nil
	}
	return frame{}, true, err
}

// drop removes the waiter for seq; false means the reader already
// delivered (or is delivering) its response.
func (s *session) drop(seq int32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.pending[seq]; !ok {
		return false
	}
	delete(s.pending, seq)
	return true
}

// complete hands a response frame to its waiter.
func (s *session) complete(f frame) {
	seq := f.Header.SequenceNumber
	s.mu.Lock()
	ch, ok := s.pending[seq]
	delete(s.pending, seq)
	s.mu.Unlock()
	if !ok {
		s.log.Debug("smpp: response without waiter", "command", f.Header.CommandID, "seq", seq)
		return
	}
	if f.Header.CommandID == data.SUBMIT_SM_RESP {
		s.hooks.onSubmitResp(f)
	}
	ch <- f
}

// readLoop reads frames until the connection fails.
func (s *session) readLoop() {
	readTimeout := s.to.enquireLink + s.to.response + 5*time.Second
	for {
		_ = s.conn.SetReadDeadline(time.Now().Add(readTimeout))
		f, err := readFrame(s.br)
		if err != nil {
			s.close(fmt.Errorf("read: %w", err))
			return
		}
		h := f.Header
		switch h.CommandID {
		case data.SUBMIT_SM_RESP, data.ENQUIRE_LINK_RESP, data.UNBIND_RESP, data.GENERIC_NACK,
			data.DATA_SM_RESP, data.QUERY_SM_RESP, data.CANCEL_SM_RESP, data.REPLACE_SM_RESP,
			data.SUBMIT_MULTI_RESP:
			s.complete(f)
		case data.DELIVER_SM, data.DATA_SM:
			s.hooks.onDeliver(s, f)
		case data.ENQUIRE_LINK:
			r := pdu.NewEnquireLinkResp()
			r.SetSequenceNumber(h.SequenceNumber)
			s.respond(r)
		case data.UNBIND:
			r := pdu.NewUnbindResp()
			r.SetSequenceNumber(h.SequenceNumber)
			s.respond(r)
			s.close(errPeerUnbind)
			return
		case data.ALERT_NOTIFICATION:
			// no response defined
		default:
			s.respond(genericNack(h.SequenceNumber, data.ESME_RINVCMDID))
		}
	}
}

// keepAlive sends enquire_link every interval and closes the session when
// one is not answered.
func (s *session) keepAlive() {
	t := time.NewTicker(s.to.enquireLink)
	defer t.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-t.C:
		}
		if _, _, err := s.request(context.Background(), pdu.NewEnquireLink(), false); err != nil {
			s.close(fmt.Errorf("enquire_link: %w", err))
			return
		}
	}
}

// unbind sends unbind and waits briefly for unbind_resp, then closes.
func (s *session) unbind(timeout time.Duration) {
	if s.isClosed() {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = s.request(context.Background(), pdu.NewUnbind(), false)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
	s.close(errors.New("smpp: unbound"))
}

// dialBind opens a TCP connection and binds with role r. It returns a
// session ready to start, or a *bindError when the SMSC refused the bind.
func dialBind(ctx context.Context, cfg Config, secret string, r role, timeout time.Duration) (net.Conn, *bufio.Reader, string, error) {
	dctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := net.Dialer{KeepAlive: 30 * time.Second}
	conn, err := d.DialContext(dctx, "tcp", cfg.Addr())
	if err != nil {
		return nil, nil, "", fmt.Errorf("smpp: dial: %w", err)
	}
	// The bind exchange below uses conn deadlines; closing the connection
	// when ctx ends (adapter Close) aborts it at once.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	req := pdu.NewBindRequest(r.bindingType())
	req.SystemID = cfg.SystemID
	req.Password = secret
	req.SystemType = cfg.SystemType
	req.InterfaceVersion = data.SMPP_V34
	req.SetSequenceNumber(1)
	deadline := time.Now().Add(timeout)
	if dl, ok := dctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write(marshal(req)); err != nil {
		_ = conn.Close()
		return nil, nil, "", fmt.Errorf("smpp: write bind: %w", err)
	}
	br := bufio.NewReaderSize(conn, 64<<10)
	f, err := readFrame(br)
	if err != nil {
		_ = conn.Close()
		return nil, nil, "", fmt.Errorf("smpp: read bind_resp: %w", err)
	}
	if f.Header.CommandID != bindRespID(r) && f.Header.CommandID != data.GENERIC_NACK {
		_ = conn.Close()
		return nil, nil, "", fmt.Errorf("smpp: unexpected %s before bind_resp", f.Header.CommandID)
	}
	if st := f.Header.CommandStatus; st != data.ESME_ROK {
		_ = conn.Close()
		return nil, nil, "", &bindError{Status: st}
	}
	if f.Header.CommandID == data.GENERIC_NACK {
		_ = conn.Close()
		return nil, nil, "", &bindError{Status: data.ESME_RBINDFAIL}
	}
	_ = conn.SetDeadline(time.Time{})
	smscID := ""
	if resp, ok := f.P.(*pdu.BindResp); ok {
		smscID = resp.SystemID
	}
	return conn, br, smscID, nil
}

// bindRespID is the bind_*_resp command id answering a bind of role r.
func bindRespID(r role) data.CommandIDType {
	switch r {
	case roleTX:
		return data.BIND_TRANSMITTER_RESP
	case roleRX:
		return data.BIND_RECEIVER_RESP
	}
	return data.BIND_TRANSCEIVER_RESP
}
