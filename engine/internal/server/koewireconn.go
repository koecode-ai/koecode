// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeWire (../protocol/schema/koewire/README.md §Connection), the engine's only
// protocol.
//
// Every connection starts with the engine's auth_status. The client's first
// frame must be a hello of a version the engine speaks, which gets welcome; anything else gets
// close {protocol_incompatible}. Before authentication KoeWire only lets through
// what x-auth allows the unauthenticated role (pairing.claim, engine.ping);
// anything else gets close {unauthorized}.

// KoeWireMaxFrameBytes is the largest frame either side may send in KoeWire
// (welcome.max_frame_bytes).
const KoeWireMaxFrameBytes = koewire.MaxFrameBytes

// koewireEnvelope is what the frame of an rpc_result takes besides its result
// and its id (type, keys, an error's code and message): the result budget
// of a KoeWire call is KoeWireMaxFrameBytes less it (rpc.Budgeter).
const koewireEnvelope = 4 << 10

// ErrFrameTooLarge is Send's error for a frame larger than KoeWireMaxFrameBytes:
// it is not sent (the client would close the connection).
var ErrFrameTooLarge = errors.New("server: frame larger than max_frame_bytes")

// koewireSide is a KoeWire connection's own state: its encoding, its chat filter, and
// the connection as the registry sees it (rpc.Conn and rpc.Answerer).
type koewireSide struct {
	c *Conn
	// binary: MessagePack (the kind of the client's hello) or JSON text.
	binary bool
	// authenticated is what welcome said.
	authenticated bool

	mu sync.Mutex
	// live is set, under the server's koewiremu, once welcome is queued: from
	// then on the connection gets the events.
	live bool
	// watch is the chat filter: the hello's, then the last chat.watch's or resync's.
	watch chatWatch

	// Under the server's koewiremu: replaying is set while a resync's replay
	// is being sent (resyncKoeWire), and the events published meanwhile wait in
	// held, in seq order, to follow it.
	replaying bool
	held      [][]byte
}

// chatWatch is a connection's chat filter (koewire.ChatWatch); no session until set.
type chatWatch struct {
	all      bool
	sessions map[string]bool
}

func (w chatWatch) has(sessionID string) bool {
	return w.all || w.sessions[strings.ToLower(sessionID)]
}

// setWatch makes the connection watch w's chats and no others; nil changes nothing.
func (p *koewireSide) setWatch(w *koewire.ChatWatch) {
	if w == nil {
		return
	}
	next := chatWatch{all: w.All != nil && *w.All, sessions: map[string]bool{}}
	for _, id := range w.SessionIDs {
		next.sessions[strings.ToLower(id)] = true
	}
	p.mu.Lock()
	p.watch = next
	p.mu.Unlock()
}

// Send writes one KoeWire frame to the client in its encoding (rpc.Conn),
// waiting for room on the connection (transport.Conn.SendWait) until it has
// it, the connection closes or ctx ends. A frame larger than
// KoeWireMaxFrameBytes is never sent: an rpc_result goes out as internal instead
// (the handler did not keep to its budget), anything else is dropped with
// ErrFrameTooLarge. Both are logged.
func (p *koewireSide) Send(ctx context.Context, msg koewire.Message) error {
	_, err := p.send(ctx, msg, nil)
	return err
}

// send is Send, and the message it wrote instead of msg: the internal
// error of a result too large for a frame. written, when set, gets the frame's written report from the transport
// (transport.Conn.SendWait); a frame that is not queued is reported not
// written.
func (p *koewireSide) send(ctx context.Context, msg koewire.Message, written func(ok bool)) (koewire.Message, error) {
	msg, data, err := p.encode(msg)
	if err != nil {
		if written != nil {
			written(false)
		}
		return msg, err
	}
	return msg, p.c.tc.SendWait(ctx, data, p.binary, written)
}

// encode is msg as the client is sent it (or the internal error that
// replaces a result too large for a frame) and its frame.
func (p *koewireSide) encode(msg koewire.Message) (koewire.Message, []byte, error) {
	data, err := koewireEncode(koewire.NewFrame(msg), p.binary)
	if err != nil {
		return msg, nil, err
	}
	if len(data) > KoeWireMaxFrameBytes {
		res, isResult := msg.(*koewire.RPCResult)
		p.c.srv.log.Error("KoeWire frame larger than max_frame_bytes not sent", "client", p.c.ID(), "type", msg.MessageType(), "bytes", len(data))
		if !isResult {
			return msg, nil, ErrFrameTooLarge
		}
		msg = koewire.NewRPCError(res.ID, koewire.RPCErrorCodeInternal, "result too large for a frame")
		if data, err = koewireEncode(koewire.NewFrame(msg), p.binary); err != nil {
			return msg, nil, err
		}
		if len(data) > KoeWireMaxFrameBytes { // an id as large as a frame
			return msg, nil, ErrFrameTooLarge
		}
	}
	return msg, data, nil
}

// ResultBudget is what a call's result may take in a KoeWire frame
// (rpc.Budgeter).
func (p *koewireSide) ResultBudget() int { return KoeWireMaxFrameBytes - koewireEnvelope }

func (p *koewireSide) Close()                   { p.c.Close() }
func (p *koewireSide) Context() context.Context { return p.c.Context() }

// Answer sends an answer of the registry, waiting for room as Send does,
// and is the answer the client is sent, an internal error instead of a
// result too large for a frame, and its written report from the
// connection's writer (rpc.Answerer). The successful answer of the
// connection's device.unpair (unpairCall) does not wait: it goes ahead of
// what is queued, followed by close {revoked} (unpaired), and its written
// report covers the close.
func (p *koewireSide) Answer(ctx context.Context, res *koewire.RPCResult) (*koewire.RPCResult, <-chan bool, error) {
	written := make(chan bool, 1)
	report := func(ok bool) { written <- ok }
	if id := p.c.unpairCall.Load(); id != nil && *id == res.ID && res.Error == nil {
		sent, err := p.unpaired(res, report)
		return sent, written, err
	}
	sent, err := p.send(ctx, res, report)
	if r, ok := sent.(*koewire.RPCResult); ok {
		res = r
	}
	return res, written, err
}

// unpaired sends res, the answer of the device.unpair that took the
// connection's device away, and close {revoked} after it, ahead of what is
// queued (transport.Conn.SendFirstAndClose); written is their report. It is
// what the client is sent.
func (p *koewireSide) unpaired(res *koewire.RPCResult, written func(ok bool)) (*koewire.RPCResult, error) {
	sent, data, err := p.encode(res)
	if r, ok := sent.(*koewire.RPCResult); ok {
		res = r
	}
	if err != nil {
		written(false)
		p.c.tc.GoAway("")
		return res, err
	}
	closing, err := koewireEncode(koewire.NewFrame(&koewire.Close{Code: koewire.CloseCodeRevoked, Message: unpairedMessage}), p.binary)
	if err != nil {
		written(false)
		p.c.tc.GoAway("")
		return res, err
	}
	return res, p.c.tc.SendFirstAndClose(p.binary, written, data, closing)
}

// Halted reports whether the connection's client lost its trust: its
// device was revoked, or unpaired itself (rpc.Halter).
func (p *koewireSide) Halted() bool { return p.c.tc.Halted() }

// callConn is the connection call c came in on; a closed one is
// unavailable.
func callConn(c rpc.Call) (*Conn, error) {
	if p, ok := c.Conn.(*koewireSide); ok && p.c.State() != StateClosed {
		return p.c, nil
	}
	return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the connection is closed")
}

// afterSuccess runs fn once the answer to call c is written, or known not
// to be (the connection ended first), when it is not an error: the action
// it follows up must happen either way.
func afterSuccess(c rpc.Call, fn func()) {
	c.AfterAnswer(func(res *koewire.RPCResult, _ bool) {
		if res.Error == nil {
			fn()
		}
	})
}

// watchesChat reports whether the connection gets the chat of the session.
func (p *koewireSide) watchesChat(sessionID string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.watch.has(sessionID)
}

// gets reports whether the connection receives an event of topic t that
// needs capability c ("" for none): such an event goes only to the clients
// that announced it (x-capability).
func (p *koewireSide) gets(t session.Topic, c koewire.Capability) bool {
	if c != "" && !p.c.Principal().HasCapability(c) {
		return false
	}
	if t.Kind == session.TopicChat {
		return p.watchesChat(t.SessionID)
	}
	return true
}

func koewireEncode(f koewire.Frame, binary bool) ([]byte, error) {
	if binary {
		return koewire.Encode(f)
	}
	return koewire.EncodeJSON(f)
}

// koewire is the connection's KoeWire state, nil until its hello is welcomed.
func (c *Conn) koewire() *koewireSide { return c.koewireside.Load() }

// sendKoeWire writes msg to the connection, waiting for room with ctx (Send);
// before its hello is welcomed there is nothing to write to.
func (c *Conn) sendKoeWire(ctx context.Context, msg koewire.Message) error {
	p := c.koewire()
	if p == nil {
		return errors.New("server: the connection has not said hello")
	}
	return p.Send(ctx, msg)
}

// closeKoeWire sends close {code, message} and closes the connection after it,
// behind what is queued. message is in English, for logs.
func (c *Conn) closeKoeWire(code koewire.CloseCode, message string, binary bool) {
	data, err := koewireEncode(koewire.NewFrame(&koewire.Close{Code: code, Message: message}), binary)
	if err != nil {
		c.tc.Close()
		return
	}
	c.tc.SendAndClose(data, binary)
}

// closeKoeWireFirst is closeKoeWire ahead of what is queued, which is dropped
// (transport.Conn.SendFirstAndClose).
func (c *Conn) closeKoeWireFirst(code koewire.CloseCode, message string, binary bool) {
	data, err := koewireEncode(koewire.NewFrame(&koewire.Close{Code: code, Message: message}), binary)
	if err != nil {
		c.tc.GoAway("")
		return
	}
	_ = c.tc.SendFirstAndClose(binary, nil, data)
}

// koewireHello reads the client's first frame as a hello. ok is false when it is
// not one; a hello whose fields do not decode as KoeWire's comes back with herr
// set.
func koewireHello(data []byte) (h *koewire.Hello, herr error, ok bool) {
	f, err := koewire.Decode(data)
	if f.Msg == nil || f.Type != string(koewire.TypeHello) {
		return nil, nil, false
	}
	if hello, isHello := f.Msg.(*koewire.Hello); isHello {
		return hello, nil, true
	}
	if err == nil {
		err = errors.New("not a hello")
	}
	return nil, err, true
}

// first opens the connection with its first frame: a hello whose versions
// overlap the engine's gets welcome; anything else (another frame, a hello
// of an older protocol) gets close {protocol_incompatible} with an English
// message, and the connection is closed once the client hangs up
// (refuseOpening).
func (c *Conn) first(data []byte, binary bool) {
	h, herr, isHello := koewireHello(data)
	switch {
	case !isHello:
		c.refuseOpening(refusalNotHello, fmt.Sprintf("the engine speaks protocol %d only: the first frame must be hello", koewire.ProtocolVersion), binary,
			"frame", frameType(data))
	case herr != nil:
		// A hello of an older protocol does not decode as KoeWire's.
		c.refuseOpening(refusalMalformedHello, fmt.Sprintf("the engine speaks protocol %d only: malformed hello: %v", koewire.ProtocolVersion, herr), binary)
	case h.ProtocolVersion < koewire.MinProtocolVersion:
		c.refuseOpening(refusalOlderProtocol, fmt.Sprintf("the engine speaks protocol %d only; the client speaks %d", koewire.ProtocolVersion, h.ProtocolVersion), binary,
			"protocol", h.ProtocolVersion, "min_protocol", h.MinProtocolVersion, "app_version", logText(h.Client.AppVersion))
	case h.MinProtocolVersion > koewire.ProtocolVersion:
		c.refuseOpening(refusalNewerProtocol, fmt.Sprintf("the engine speaks protocol %d; the client needs a newer one", koewire.ProtocolVersion), binary,
			"protocol", h.ProtocolVersion, "min_protocol", h.MinProtocolVersion, "app_version", logText(h.Client.AppVersion))
	default:
		c.srv.helloKoeWire(c, h, binary)
	}
}

// helloKoeWire makes c a KoeWire connection and answers its hello with welcome.
func (s *Server) helloKoeWire(c *Conn, h *koewire.Hello, binary bool) {
	admitted := c.Principal()
	role := admitted.Role
	authenticated := role != "" && role != rpc.RoleUnauthenticated
	if c.State() == StatePending && role != rpc.RoleSession {
		// Rejected at admission (no certificate): it only waits for its close.
		return
	}
	c.welcomed(h)

	p := &koewireSide{c: c, binary: binary, authenticated: authenticated}
	p.setWatch(h.Watch)
	c.koewireside.Store(p)
	c.tc.SetSlowConsumerNotice(slowConsumerNotice(binary), binary)

	w := &koewire.Welcome{
		ProtocolVersion: koewire.ProtocolVersion,
		Authenticated:   authenticated,
		Engine:          s.koewireEngineInfo(),
		ClientID:        c.ID(),
		Capabilities:    s.KoeWireCapabilities(),
		MaxFrameBytes:   KoeWireMaxFrameBytes,
	}
	boot := s.bootID
	w.BootID = &boot
	if authenticated && admitted.DeviceID != "" {
		dev := admitted.DeviceID
		w.DeviceID = &dev
	}
	if authenticated {
		terminalDevice := terminalIdentity(c)
		w.TerminalDevice = &terminalDevice
	}

	state := StateAuthenticated
	if !authenticated {
		state = StatePairing
	}
	s.koewiremu.Lock()
	w.LastSeq = int64(s.koewirering.last) //nolint:gosec // a sequence number, far below 2^63
	// The welcome is queued and the state set in one step (Conn.open): a
	// client that reads it is already counted, and nothing that picks
	// authenticated connections (device rpcs) gets ahead of it.
	data, err := koewireEncode(koewire.NewFrame(w), binary)
	opened := err == nil && c.open(state, data, binary)
	if opened && authenticated && role != rpc.RoleSession {
		// A session's process (koecode mcp) only calls: it gets no events.
		p.mu.Lock()
		p.live = true
		p.mu.Unlock()
	}
	s.koewiremu.Unlock()
	if !opened {
		return
	}
	if authenticated {
		s.countTunnelConn(c)
	}
	s.log.Info("KoeWire client hello", "client", c.ID(), "role", role, "kind", h.Client.Kind, "app_version", h.Client.AppVersion,
		"protocol", h.ProtocolVersion, "capabilities", h.Capabilities, "authenticated", authenticated)
}

// frameKoeWire handles one frame of a KoeWire connection.
func (c *Conn) frameKoeWire(data []byte, binary bool) {
	p := c.koewire()
	if p == nil {
		// A rejected hello: the connection is being closed.
		return
	}
	s := c.srv
	f, err := koewire.Decode(data)
	if f.Msg == nil {
		s.log.Debug("unreadable KoeWire frame", "client", c.ID(), "err", err)
		if !p.authenticated {
			c.closeKoeWire(koewire.CloseCodeUnauthorized, "authenticate first", p.binary)
		}
		return
	}
	if !p.authenticated {
		c.unauthenticatedKoeWire(p, f, err)
		return
	}
	if err != nil {
		c.malformedKoeWire(p, f, err)
		return
	}
	if c.Principal().Role == rpc.RoleSession {
		// x-auth is checked on calls only: a session's process may call
		// (mcp.call) and answer, nothing else (no terminal.in, resync or
		// voice.handoff into other sessions).
		switch f.Msg.(type) {
		case *koewire.RPC, *koewire.RPCResult, *koewire.Hello:
		default:
			s.log.Info("session process sent a frame it may not", "client", c.ID(), "session", c.Principal().Session, "type", f.Type)
			c.closeKoeWire(koewire.CloseCodeUnauthorized, f.Type+" is not allowed to a session's process", p.binary)
			return
		}
	}
	switch m := f.Msg.(type) {
	case *koewire.RPC:
		s.reg.Dispatch(p, c.Principal(), m)
	case *koewire.RPCResult:
		if !s.reg.Resolve(p, m) {
			s.log.Debug("rpc_result for no call", "client", c.ID(), "id", m.ID)
		}
	case *koewire.Resync:
		s.resyncKoeWire(c, p, m)
	case *koewire.Hello:
		s.log.Debug("second hello ignored", "client", c.ID())
	default:
		s.cfg.Handler.Message(c, f)
	}
}

// unauthenticatedKoeWire lets through only the calls x-auth allows the
// unauthenticated role; anything else closes the connection.
func (c *Conn) unauthenticatedKoeWire(p *koewireSide, f koewire.Frame, derr error) {
	r, isRPC := f.Msg.(*koewire.RPC)
	if derr != nil || !isRPC {
		c.srv.log.Info("unauthenticated KoeWire client sent a frame it may not", "client", c.ID(), "type", f.Type)
		c.closeKoeWire(koewire.CloseCodeUnauthorized, "only pairing and engine.ping are allowed before authentication", p.binary)
		return
	}
	info, known := koewire.Methods[r.Method]
	if !known || !info.Allows(rpc.RoleUnauthenticated) {
		c.srv.log.Info("unauthenticated KoeWire client called a method it may not", "client", c.ID(), "method", r.Method)
		c.closeKoeWire(koewire.CloseCodeUnauthorized, r.Method+" is not allowed before authentication", p.binary)
		return
	}
	c.srv.reg.Dispatch(p, c.Principal(), r)
}

// malformedKoeWire answers a frame of a known type that does not match it: an
// rpc whose id can be read gets invalid_params; anything else is dropped.
func (c *Conn) malformedKoeWire(p *koewireSide, f koewire.Frame, derr error) {
	c.srv.log.Debug("KoeWire frame does not match its type", "client", c.ID(), "type", f.Type, "err", derr)
	if f.Type != string(koewire.TypeRPC) {
		return
	}
	u, _ := f.Msg.(*koewire.Unknown)
	if u == nil {
		return
	}
	id, _ := u.Raw["id"].(string)
	if id == "" {
		return
	}
	if err := p.Send(c.Context(), koewire.NewRPCError(id, koewire.RPCErrorCodeInvalidParams, "malformed rpc: "+derr.Error())); err != nil {
		c.srv.log.Debug("rpc_result not sent", "client", c.ID(), "err", err)
	}
}

// koewireEvent is a KoeWire event kept for resync: its frame (with its seq), its topic
// and its encodings, made when first needed.
type koewireEvent struct {
	topic session.Topic
	// capability is what a client needs to get it (x-capability), "" for
	// none.
	capability koewire.Capability
	frame      koewire.Frame
	bin        []byte
	text       []byte
}

// encoded is the event in the given kind, or ErrFrameTooLarge when no client
// may be sent it. koewiremu is held.
func (e *koewireEvent) encoded(binary bool) ([]byte, error) {
	kept := &e.text
	if binary {
		kept = &e.bin
	}
	if *kept == nil {
		data, err := koewireEncode(e.frame, binary)
		if err != nil {
			return nil, err
		}
		*kept = data
	}
	if len(*kept) > KoeWireMaxFrameBytes {
		return nil, ErrFrameTooLarge
	}
	return *kept, nil
}

// koewireConnsLocked are the KoeWire connections that get events. s.koewiremu
// is held.
func (s *Server) koewireConnsLocked() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		if p := c.koewire(); p != nil && !c.Closing() {
			p.mu.Lock()
			live := p.live
			p.mu.Unlock()
			if live {
				out = append(out, c)
			}
		}
	}
	return out
}

// CurrentKoeWireSeq is the seq of the last KoeWire event (0 before any).
func (s *Server) CurrentKoeWireSeq() uint64 {
	s.koewiremu.Lock()
	defer s.koewiremu.Unlock()
	return s.koewirering.last
}

// BootID is this run's id (welcome.boot_id).
func (s *Server) BootID() string { return s.bootID }

// Publish sends a KoeWire frame to every KoeWire connection whose filter takes its
// topic. A frame of x-kind event gets the next seq and enters the resync
// ring; any other (a relayed voice.handoff) goes as it is.
func (s *Server) Publish(topic session.Topic, msg koewire.Message) error {
	return s.publishExcept(topic, msg, nil)
}

// Every connection gets the same frame: the texts in it for a person are
// Texts its client translates, whatever its language.
func (s *Server) publishExcept(topic session.Topic, msg koewire.Message, except *Conn) error {
	if up, ok := msg.(*koewire.ChatUpsert); ok {
		msg = &koewire.ChatUpsert{Item: listedItem(up.Item, KoeWireMaxFrameBytes-itemOverhead)}
	}
	info, known := koewire.LookupMessage(msg.MessageType())
	event := !known || info.Kind == koewire.KindEvent
	ev := &koewireEvent{topic: topic, capability: info.Capability, frame: koewire.NewFrame(msg)}

	s.koewiremu.Lock()
	defer s.koewiremu.Unlock()
	if event {
		ev.frame = ev.frame.WithSeq(s.koewirering.next())
	}
	if _, err := ev.encoded(true); err != nil {
		if event {
			s.koewirering.last--
		}
		return err
	}
	if event {
		s.koewirering.store(*ev.frame.Seq, ev)
	}
	for _, c := range s.koewireConnsLocked() {
		p := c.koewire()
		if c == except || !p.gets(topic, ev.capability) {
			continue
		}
		data, err := ev.encoded(p.binary)
		if err != nil {
			s.log.Error("KoeWire event not sent", "client", c.ID(), "type", msg.MessageType(), "err", err)
			continue
		}
		if p.replaying {
			p.hold(data)
			continue
		}
		_ = c.tc.Send(data, p.binary) // a failed send has closed the connection
	}
	return nil
}

// hold keeps an event published during the connection's resync replay, to
// send after it. The held events count against the connection's event
// limit as queued ones do: one past it closes the connection as a slow
// consumer. s.koewiremu is held.
func (p *koewireSide) hold(data []byte) {
	if len(p.held) >= transport.EventLimit {
		p.held = nil
		p.c.tc.SlowConsumer()
		return
	}
	p.held = append(p.held, data)
}

// resyncKoeWire answers resync {last_seq, boot_id}: the buffered events after
// last_seq that the connection would have received, with their original
// seq, then resync_complete. Another boot_id (or none), or a last_seq the
// ring no longer covers, is a gap: nothing is replayed and the client
// reloads.
//
// It runs on the connection's reader, so a connection has one resync at a
// time. The replay is taken from the ring under s.koewiremu and sent outside it,
// waiting for room on the connection, so that publishing to the other
// connections never waits on it. The events published to this connection
// meanwhile are held (koewireSide.hold) and sent after resync_complete, so they
// follow the replay in seq order with no hole and no duplicate.
func (s *Server) resyncKoeWire(c *Conn, p *koewireSide, m *koewire.Resync) {
	s.koewiremu.Lock()
	p.setWatch(m.Watch)
	done := &koewire.ResyncComplete{LastSeq: int64(s.koewirering.last)} //nolint:gosec // a sequence number, far below 2^63
	var entries []ringEntry[*koewireEvent]
	complete := false
	if m.BootID != nil && *m.BootID == s.bootID && m.LastSeq >= 0 {
		entries, complete = s.koewirering.after(uint64(m.LastSeq))
	}
	var replay [][]byte
	for _, e := range entries {
		if !p.gets(e.v.topic, e.v.capability) {
			continue
		}
		data, err := e.v.encoded(p.binary)
		if err != nil {
			continue
		}
		replay = append(replay, data)
	}
	done.Gap = !complete
	p.replaying = true
	s.koewiremu.Unlock()

	if hook := s.resyncHook.Load(); hook != nil {
		(*hook)()
	}
	ctx := c.Context()
	sent := true
	for _, data := range replay {
		if err := c.tc.SendWait(ctx, data, p.binary, nil); err != nil {
			sent = false
			break
		}
		done.Replayed++
	}
	if sent {
		if err := p.Send(ctx, done); err != nil {
			s.log.Debug("resync_complete not sent", "client", c.ID(), "err", err)
		}
	}

	s.koewiremu.Lock()
	held := p.held
	p.held, p.replaying = nil, false
	for _, data := range held {
		if c.tc.Send(data, p.binary) != nil {
			break // the connection is closing
		}
	}
	s.koewiremu.Unlock()
	s.log.Debug("KoeWire resync", "client", c.ID(), "last_seq", m.LastSeq, "replayed", done.Replayed, "gap", done.Gap, "held", len(held))
}

// chatWatch sets which sessions' chat.upsert the calling KoeWire connection gets:
// the listed ones, or all.
func (s *Server) chatWatch(c rpc.Call, p *koewire.ChatWatchParams) (*koewire.ChatWatchResult, error) {
	conn, err := callConn(c)
	if err != nil {
		return nil, err
	}
	side := conn.koewire()
	if side == nil {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the connection is closed")
	}
	watch := koewire.ChatWatch(*p)
	side.setWatch(&watch)
	return nil, nil
}

// WatchesChat reports whether the connection clientID gets the chat of the
// session (its chatWatch).
func (s *Server) WatchesChat(clientID, sessionID string) bool {
	c := s.connByID(clientID)
	if c == nil {
		return false
	}
	p := c.koewire()
	return p != nil && p.watchesChat(sessionID)
}
