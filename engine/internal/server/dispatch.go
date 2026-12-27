// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// DispatcherConfig configures a Dispatcher.
type DispatcherConfig struct {
	// Sessions is the session API.
	Sessions *session.Manager
	// Logger (discarded when nil).
	Logger *slog.Logger
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// EventLimit is how many session events the dispatcher may fall behind
	// by before its subscription is cut and it publishes the whole state
	// again (session.DefaultSubscriptionLimit when zero).
	EventLimit int
}

// Dispatcher is the Handler that turns the protocol into calls of the
// session API, and publishes the engine's events.
//
// The client's requests are KoeWire methods (methods.go) on the server's
// registry, which runs them as the schema says (x-concurrency): the ones
// that may block (typing a prompt, starting or closing a session, reading a
// history) in order on the connection's queue, so it keeps reading; answers
// to a pending prompt (cancel, permission, question) at once on their own
// goroutine. The handlers use the dispatcher's context: a prompt being
// typed is finished, and the calls queued after it still run, even when
// its client goes away.
type Dispatcher struct {
	cfg DispatcherConfig
	mgr *session.Manager
	log *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// noDumpLimit sends terminal dumps whole, whatever their size (tests
	// of an answer that does not fit in a frame; set before serving).
	noDumpLimit bool

	mu    sync.Mutex
	srv   *Server
	terms map[*Conn]*connTerms
	// termDevices is what each device that subscribed to a terminal is
	// (terminalDevice → its hello's client), to say where a terminal is
	// open while that device is away; termClients is the same by
	// connection (client id), for where it is open on a connection.
	termDevices map[string]koewire.ClientInfo
	termClients map[string]koewire.ClientInfo
	routes      map[term.Slot]*terminalRoute
	closed      bool
	// queue reads a session's queue (session.queue); nil until
	// SetQueueReader: every queue is empty.
	queue func(sessionID string) []koewire.QueueEntry

	// voice are the clients in a voice exchange with a session.
	voice *voiceExchanges

	// ended are told when a session ends (OnSessionEnded).
	ended []func(sessionID string, removed bool)
}

// OnSessionEnded calls f, on the events' goroutine, when a session's agent
// stops (removed false) and when the session is deleted (removed true),
// whoever did it (a client, Koe's tools, the agent's own end): what the
// engine keeps in memory for a session while it runs or exists, such as a
// local page it serves, goes with it. f must not block.
func (d *Dispatcher) OnSessionEnded(f func(sessionID string, removed bool)) {
	d.mu.Lock()
	d.ended = append(d.ended, f)
	d.mu.Unlock()
}

// sessionEnded tells the OnSessionEnded functions that a session ended.
func (d *Dispatcher) sessionEnded(sessionID string, removed bool) {
	d.mu.Lock()
	ended := slices.Clone(d.ended)
	d.mu.Unlock()
	for _, f := range ended {
		f(sessionID, removed)
	}
}

// SetQueueReader sets what session.queue reads: the messages waiting for a
// session, in delivery order (the messages service). Before serving.
func (d *Dispatcher) SetQueueReader(q func(sessionID string) []koewire.QueueEntry) {
	d.mu.Lock()
	d.queue = q
	d.mu.Unlock()
}

// sessionQueue is session.queue: the session's waiting messages, empty for
// an unknown session or without a queue reader.
func (d *Dispatcher) sessionQueue(_ rpc.Call, p *koewire.SessionQueueParams) (*koewire.SessionQueueResult, error) {
	d.mu.Lock()
	q := d.queue
	d.mu.Unlock()
	entries := []koewire.QueueEntry{}
	if q != nil {
		if es := q(ids.Norm(p.SessionID)); es != nil {
			entries = es
		}
	}
	return &koewire.SessionQueueResult{Entries: entries}, nil
}

// NewDispatcher makes a Dispatcher; pass it as Config.Handler and call
// Start with the server before serving.
func NewDispatcher(cfg DispatcherConfig) *Dispatcher {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Dispatcher{
		cfg:    cfg,
		mgr:    cfg.Sessions,
		log:    log,
		ctx:    ctx,
		cancel: cancel,
		terms:  map[*Conn]*connTerms{},
		voice:  newVoiceExchanges(cfg.Now, log, cfg.Sessions.VoiceChanged),
	}
}

// Start subscribes to the session events and publishes them on srv until
// Close.
func (d *Dispatcher) Start(srv *Server) {
	d.mu.Lock()
	d.srv = srv
	d.mu.Unlock()
	d.register(srv.reg)
	pump := session.Follow(d.ctx, d.mgr, session.SubscribeOptions{Limit: d.cfg.EventLimit, Keep: session.IsTurnEnded}, d.event, d.resync)
	d.wg.Go(pump)
}

// Close stops the event pump and waits for the calls in flight.
func (d *Dispatcher) Close() {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	d.cancel()
	d.wg.Wait()
}

func (d *Dispatcher) server() *Server {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.srv
}

// resync follows a subscription cut off for being slow (session.Follow):
// the clients get the whole state again, then every turn's end the cut one
// kept (SubscribeOptions.Keep), in order, so a client waiting for its turn
// learns how it ended even when it ended in the gap.
func (d *Dispatcher) resync() {
	d.log.Warn("session events fell behind; resubscribed")
	d.republish()
}

// event publishes one engine event to the clients.
func (d *Dispatcher) event(ev session.Event) {
	srv := d.server()
	if srv == nil || ev.Frame == nil {
		return
	}
	switch m := ev.Frame.(type) {
	case *koewire.SessionRemoved:
		// Deleted by any caller (session.delete, Koe's tools).
		srv.forgetPrompts(m.SessionID)
		d.sessionEnded(m.SessionID, true)
	case *koewire.SessionPatch:
		if st := m.Changes.Status; st != nil && *st == koewire.SessionStatusStopped {
			d.sessionEnded(m.SessionID, false)
		}
	}
	if err := srv.Publish(ev.Topic, ev.Frame); err != nil {
		d.log.Error("event not published", "type", ev.Frame.MessageType(), "session", ev.Topic.SessionID, "err", err)
	}
}

// republish sends the KoeWire clients the whole state again, after the pump lost
// events: every project and session as an upsert.
func (d *Dispatcher) republish() {
	srv := d.server()
	if srv == nil {
		return
	}
	for _, p := range d.mgr.Projects() {
		if err := srv.Publish(session.Topic{Kind: session.TopicProject, ProjectID: p.ID}, &koewire.ProjectUpsert{Project: p}); err != nil {
			d.log.Error("project not republished", "project", p.ID, "err", err)
		}
	}
	for _, s := range d.mgr.Sessions() {
		t := session.Topic{Kind: session.TopicSession, SessionID: s.ID}
		if s.ProjectID != nil {
			t.ProjectID = *s.ProjectID
		}
		if err := srv.Publish(t, &koewire.SessionUpsert{Session: s}); err != nil {
			d.log.Error("session not republished", "session", s.ID, "err", err)
		}
	}
}

// Closed drops the client's terminal subscriptions and voice exchanges
// (what its queue holds still runs: the registry's).
func (d *Dispatcher) Closed(c *Conn) {
	d.dropTerminals(c)
	d.voice.dropClient(c.ID())
}

// DeviceRevoked forgets a device that was revoked (Handler): a terminal
// open on it is open on no device, now when it was away, or once its
// connection goes. The terminals reached are those someone watches; one
// nobody does is checked when it is subscribed (forgetRevoked).
func (d *Dispatcher) DeviceRevoked(id string) {
	d.mu.Lock()
	delete(d.termDevices, id)
	terms := map[*term.Terminal]struct{}{}
	for _, ct := range d.terms {
		for _, s := range ct.subs {
			terms[s.v.Terminal()] = struct{}{}
		}
	}
	d.mu.Unlock()
	for t := range terms {
		t.Forget(id)
	}
}

// Message takes the frames that are not calls (Handler): what a client
// types in a terminal, and voice.handoff, relayed to the other clients.
func (d *Dispatcher) Message(c *Conn, f koewire.Frame) {
	switch m := f.Msg.(type) {
	case *koewire.TerminalIn:
		err := d.typeInto(c, m.SessionID, m.Slot, m.Data)
		if errors.Is(err, errInputFull) {
			d.noticeInputFull(c, m)
		} else if err != nil {
			d.log.Debug("terminal input not written", "client", c.ID(), "session", m.SessionID, "slot", m.Slot, "err", err)
		}
	case *koewire.VoiceHandoff:
		if err := c.srv.publishExcept(session.Topic{Kind: session.TopicEngine}, m, c); err != nil {
			d.log.Debug("voice.handoff not relayed", "err", err)
		}
	default:
		d.log.Debug("KoeWire frame ignored", "client", c.ID(), "type", f.Type)
	}
}

// noticeInputFull tells a KoeWire client that what it typed was dropped: the
// process is not reading its input (errInputFull). The notice names the
// session only for a session's own terminal; a routed slot's id is not one.
func (d *Dispatcher) noticeInputFull(c *Conn, m *koewire.TerminalIn) {
	p := c.koewire()
	if p == nil {
		return
	}
	n := &koewire.EngineNotice{Level: koewire.EngineNoticeLevelError, Message: texts.TerminalInputFull()}
	if d.route(term.Slot(m.Slot)) == nil {
		sid := strings.ToLower(m.SessionID)
		n.SessionID = &sid
	}
	if err := p.Send(c.Context(), n); err != nil {
		d.log.Debug("engine.notice not sent", "client", c.ID(), "err", err)
	}
}

// origin is who typed what this client sends: a paired device over TLS by
// its identity, the Mac app (by
// its code signature) by its connection, and the desktop app (desktop_app)
// by its connection when the engine runs with delegated cgroups
// (rpc.Principal.UserOrigin); any other local client (role cli, and
// desktop_app without delegated cgroups) is local, by its connection: it
// may be a session's process that left its ancestry, so it never speaks as
// the user to Koe.
func (d *Dispatcher) origin(c *Conn) provenance.Origin {
	if dev, ok := c.Device(); ok {
		return provenance.Device(dev.ID, dev.Name)
	}
	name := c.Client().DeviceName
	if name == "" {
		name = string(c.Transport())
	}
	return localOrigin(c.Principal(), c.ID(), name)
}

// localOrigin is the origin of a client that is not a paired device: the
// Mac app's is a device's, and the desktop app's when the admission marked
// it as the user's (UserOrigin); anyone else's local.
func localOrigin(p *rpc.Principal, clientID, name string) provenance.Origin {
	if p.Role == rpc.RoleMacApp || (p.Role == rpc.RoleDesktopApp && p.UserOrigin) {
		return provenance.Device(clientID, name)
	}
	return provenance.Local(clientID, name)
}
