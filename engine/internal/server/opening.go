// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"net"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/wire/koewire"
)

// A refused opening.
//
// The engine's auth_status, written as the connection opens, is the frame
// an older app reads to know it is too old: the apps of an older
// protocol compare its min_protocol_version with their own protocol
// and stop with their own «update the app».
// They may write a frame of their own before they have read it (a resync,
// a queued prompt), so the engine does not cut a connection whose first
// frame it refuses: it answers close {protocol_incompatible}, drops what
// comes after, and closes the connection once the client has hung up, or
// after OpeningGrace at the latest. Cut at once, an older app took the cut
// for a network failure and connected again every few seconds without
// telling the user anything.

// DefaultOpeningGrace is how long a refused opening waits for the client to
// hang up (Config.OpeningGrace).
const DefaultOpeningGrace = 10 * time.Second

// Refused openings are logged at warning level once per client and
// openingLogEvery (the device, or the address of a client that is not
// one), for at most openingLogMax devices and openingLogMax addresses at a
// time: an older app tries again whenever it comes back to the
// foreground, and strangers, whose node keys cost nothing, must not take
// the devices' places. The rest go to debug.
const (
	openingLogEvery = time.Hour
	openingLogMax   = 256
)

// openingEvent is the event attribute of a refused opening's log line.
const openingEvent = "refused_opening"

// refusal is why a first frame was refused, for the log.
type refusal string

const (
	refusalNotHello       refusal = "not_hello"       // another frame: an older app
	refusalMalformedHello refusal = "malformed_hello" // a hello that does not decode as KoeWire's
	refusalOlderProtocol  refusal = "older_protocol"  // a KoeWire hello of an older protocol
	refusalNewerProtocol  refusal = "newer_protocol"  // a client that needs a newer engine
)

// openingLog remembers the clients whose refused openings were logged.
type openingLog struct {
	mu      sync.Mutex
	devices map[string]time.Time
	addrs   map[string]time.Time
}

// first reports whether a refused opening of the device (device) or the
// address key at now is to be logged at warning level: the first of key in
// openingLogEvery, while fewer than openingLogMax of its kind are
// remembered.
func (l *openingLog) first(device bool, key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	seen := &l.addrs
	if device {
		seen = &l.devices
	}
	if at, ok := (*seen)[key]; ok && now.Sub(at) < openingLogEvery {
		return false
	}
	if len(*seen) >= openingLogMax {
		for k, at := range *seen {
			if now.Sub(at) >= openingLogEvery {
				delete(*seen, k)
			}
		}
		if len(*seen) >= openingLogMax {
			return false
		}
	}
	if *seen == nil {
		*seen = map[string]time.Time{}
	}
	(*seen)[key] = now
	return true
}

// refuseOpening answers a refused first frame with close {protocol_incompatible}
// (message in English, for logs), logs it, and closes the connection once
// the client hangs up or after the opening grace. Frames that come
// meanwhile are dropped: the connection never gets its KoeWire state.
func (c *Conn) refuseOpening(why refusal, message string, binary bool, attrs ...any) {
	s := c.srv
	data, err := koewireEncode(koewire.NewFrame(&koewire.Close{Code: koewire.CloseCodeProtocolIncompatible, Message: message}), binary)
	if err != nil || c.tc.Send(data, binary) != nil {
		// Nothing was told: it is closed, and only a debug line says so.
		s.log.Debug("refused opening not sent", "client", c.ID(), "reason", string(why))
		c.tc.Close()
		return
	}
	t := time.AfterFunc(s.cfg.OpeningGrace, c.tc.Close)
	context.AfterFunc(c.tc.Context(), func() { t.Stop() })

	peer := c.tc.Peer()
	key := remoteHost(peer.Remote)
	attrs = append(attrs, "event", openingEvent, "client", c.ID(), "reason", string(why), "via", string(peer.Kind))
	d := peer.Device
	if d != nil {
		key = d.ID
		attrs = append(attrs, "device_id", d.ID, "device", d.Name)
		if d.Kind != "" {
			attrs = append(attrs, "device_kind", d.Kind)
		}
	}
	switch {
	case !s.openings.first(d != nil, key, time.Now()):
		s.log.Debug("refused opening", attrs...)
	case why == refusalNewerProtocol:
		s.log.Warn("a client that needs a newer protocol than the engine speaks was refused: the engine must be updated", attrs...)
	default:
		s.log.Warn("a client that does not speak the engine's protocol was told to update; it is closed when it hangs up", attrs...)
	}
}

// remoteHost is the host of a remote address (the address itself when it
// has no port).
func remoteHost(remote string) string {
	if h, _, err := net.SplitHostPort(remote); err == nil {
		return h
	}
	return remote
}

// frameType is the type a refused first frame names, for the log: only a
// short name of lower-case letters, digits and underscores, which the
// older protocols' types are; "" for anything else.
func frameType(data []byte) string {
	f, _ := koewire.Decode(data)
	t := f.Type
	if t == "" || len(t) > 40 {
		return ""
	}
	for _, r := range t {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return ""
		}
	}
	return t
}

// logText is a client's text for the log, cut to 64 bytes on a character
// boundary.
func logText(t string) string {
	if len(t) <= 64 {
		return t
	}
	cut := 64
	for cut > 0 && !utf8.RuneStart(t[cut]) {
		cut--
	}
	return t[:cut]
}
