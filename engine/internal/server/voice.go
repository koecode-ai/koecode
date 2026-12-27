// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"log/slog"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// VoiceExchangeTimeout is how long an `active: true` of session.voice_exchange
// lasts without a renewal: the client repeats it every minute while its
// voice machine is out of idle listening.
const VoiceExchangeTimeout = 2 * time.Minute

// VoiceExchangeCap is the longest a client's exchange holds, renewed or
// not: a voice machine stuck out of idle listening that renews it for good
// would keep Koe's digests and the engine's own prompts waiting for ever
// (one was seen holding them for 26 minutes). Past it the exchange no
// longer counts until the client ends it.
const VoiceExchangeCap = 10 * time.Minute

// voiceExchanges are the clients in a voice exchange with a session: by
// session, the connections that said so, since when and until when it
// holds. The session manager's input gate asks it (session.CanTakeInput),
// and hears from it each time an exchange may have begun or ended
// (changed): a call, a connection's close, and the two deadlines of a hold
// (its expiry without a renewal and VoiceExchangeCap), each a timer.
type voiceExchanges struct {
	mu   sync.Mutex
	by   map[string]map[string]*voiceHold // session → client
	now  func() time.Time
	life time.Duration
	cap  time.Duration
	log  *slog.Logger
	// changed hears the session whose exchanges may have changed, called
	// with mu not held.
	changed func(sessionID string)
	// afterFunc arms a hold's deadlines (time.AfterFunc); tests replace it.
	afterFunc func(d time.Duration, f func()) voiceTimer
}

// voiceTimer is a deadline of a hold that can be stopped.
type voiceTimer interface{ Stop() bool }

// voiceHold is one client's exchange with a session.
type voiceHold struct {
	since, until time.Time
	capped       bool // past VoiceExchangeCap, logged
	// expiry and capAt are the timers of its two deadlines.
	expiry, capAt voiceTimer
}

// stop stops the hold's deadlines.
func (h *voiceHold) stop() {
	h.expiry.Stop()
	h.capAt.Stop()
}

func newVoiceExchanges(now func() time.Time, log *slog.Logger, changed func(sessionID string)) *voiceExchanges {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if changed == nil {
		changed = func(string) {}
	}
	return &voiceExchanges{by: map[string]map[string]*voiceHold{}, now: now, life: VoiceExchangeTimeout, cap: VoiceExchangeCap, log: log,
		changed:   changed,
		afterFunc: func(d time.Duration, f func()) voiceTimer { return time.AfterFunc(d, f) }}
}

// set records the client's exchange with the session as active (until it
// expires) or ended.
func (v *voiceExchanges) set(sessionID, client string, active bool) {
	sessionID = strings.ToLower(sessionID)
	v.mu.Lock()
	if !active {
		h := v.by[sessionID][client]
		if h != nil {
			v.log.Info("voice exchange ended", "session", sessionID, "client", client, "lasted", v.now().Sub(h.since).Round(time.Second).String())
		}
		v.dropLocked(sessionID, client)
		v.mu.Unlock()
		if h != nil {
			v.changed(sessionID)
		}
		return
	}
	clients := v.by[sessionID]
	if clients == nil {
		clients = map[string]*voiceHold{}
		v.by[sessionID] = clients
	}
	now := v.now()
	h := clients[client]
	began := h == nil
	if began {
		h = &voiceHold{since: now}
		clients[client] = h
		v.log.Info("voice exchange started", "session", sessionID, "client", client)
		h.capAt = v.afterFunc(v.cap, func() { v.changed(sessionID) })
	} else {
		h.expiry.Stop()
	}
	h.until = now.Add(v.life)
	h.expiry = v.afterFunc(v.life, func() { v.changed(sessionID) })
	v.mu.Unlock()
	if began {
		v.changed(sessionID)
	}
}

// dropClient ends every exchange of a connection that closed.
func (v *voiceExchanges) dropClient(client string) {
	v.mu.Lock()
	var ended []string
	for id, clients := range v.by {
		if clients[client] != nil {
			ended = append(ended, id)
		}
		v.dropLocked(id, client)
	}
	v.mu.Unlock()
	for _, id := range ended {
		v.changed(id)
	}
}

func (v *voiceExchanges) dropLocked(sessionID, client string) {
	clients := v.by[sessionID]
	if h := clients[client]; h != nil {
		h.stop()
	}
	delete(clients, client)
	if len(clients) == 0 {
		delete(v.by, sessionID)
	}
}

// active reports whether some client is in a voice exchange with the
// session; expired ones are dropped, and one held past the cap no longer
// counts (logged once).
func (v *voiceExchanges) active(sessionID string) bool {
	sessionID = strings.ToLower(sessionID)
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	holds := false
	for client, h := range v.by[sessionID] {
		switch {
		case !h.until.After(now):
			v.log.Info("voice exchange expired without a renewal", "session", sessionID, "client", client)
			v.dropLocked(sessionID, client)
		case now.Sub(h.since) >= v.cap:
			if !h.capped {
				h.capped = true
				v.log.Warn("voice exchange held too long; no longer holding the session", "session", sessionID, "client", client,
					"since", h.since.Format(time.RFC3339))
			}
		default:
			holds = true
		}
	}
	return holds
}

// VoiceActive reports whether a client is in a voice exchange with the
// session (session.voice_exchange): the engine sends the session nothing
// on its own meanwhile (session.CanTakeInput).
func (d *Dispatcher) VoiceActive(sessionID string) bool { return d.voice.active(sessionID) }

// voiceExchange is session.voice_exchange: the calling connection is, or is
// no longer, talking with the session.
func (d *Dispatcher) voiceExchange(c rpc.Call, p *koewire.SessionVoiceExchangeParams) (*koewire.SessionVoiceExchangeResult, error) {
	if _, ok := d.mgr.Session(p.SessionID); !ok {
		return nil, session.ErrNotFound
	}
	d.voice.set(p.SessionID, c.Principal.ClientID, p.Active)
	return &koewire.SessionVoiceExchangeResult{}, nil
}
