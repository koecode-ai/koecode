// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

// Stream follows an engine's KoeWire events over a connection that it opens
// again when it drops (`koecode client attach`). After each reconnection it
// asks for what it missed with resync {last_seq, boot_id} and hands on the
// replayed events, in seq order and without repeating any, then the
// resync_complete, then the live ones. A resync_complete with gap means the
// engine could not replay (it restarted, so its boot_id changed, or the
// events are beyond its buffer): it comes first, and the handler reloads
// what it shows.
//
// The first connection starts at its welcome's last_seq: what came before
// is in the engine's lists and chat.history.
//
// Frames are handed to the handler from Run's goroutine; the handler may
// call the engine on Conn (results do not go through the handler).
type Stream struct {
	dial func(ctx context.Context) (*Conn, error)

	// OnConnect, when set, runs after each reconnection, before the resync
	// (the connection's state, such as chat.watch or a terminal
	// subscription, is gone with the old connection, and chat.watch filters
	// the replay).
	OnConnect func(ctx context.Context, c *Conn) error
	// Log, when set, gets one line for each change of the connection: lost,
	// reconnected, and each resync with what it replayed.
	Log func(string)
	// MinBackoff and MaxBackoff bound the wait between reconnection
	// attempts (it doubles from the first to the second).
	MinBackoff, MaxBackoff time.Duration

	first *Conn

	mu         sync.Mutex
	conn       *Conn
	lastSeq    uint64
	bootID     string
	reconnects int
	lastResync *koewire.ResyncComplete
}

// NewStream makes a stream on the connection first; dial opens the next
// ones.
func NewStream(first *Conn, dial func(ctx context.Context) (*Conn, error)) *Stream {
	s := &Stream{dial: dial, conn: first, first: first, MinBackoff: 200 * time.Millisecond, MaxBackoff: 5 * time.Second}
	if first != nil {
		if first.Welcome != nil {
			s.lastSeq = uint64(max(first.Welcome.LastSeq, 0))
		}
		s.bootID = first.BootID()
	}
	return s
}

// ErrNotConnected is what Conn's callers get while the stream reconnects.
var ErrNotConnected = errors.New("not connected to the engine")

// Conn is the current connection (nil while reconnecting).
func (s *Stream) Conn() *Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

// Drop closes the current connection, as if it had been cut: the stream
// reconnects and resyncs (to test reconnection).
func (s *Stream) Drop() {
	s.mu.Lock()
	c := s.conn
	s.conn = nil
	s.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
}

func (s *Stream) logf(format string, args ...any) {
	if s.Log != nil {
		s.Log(fmt.Sprintf(format, args...))
	}
}

// Run hands every frame from the engine to handle until ctx ends (nil
// error then) or the engine refuses to take the client back (a
// *RejectedError: it was revoked). The connection is closed on return.
func (s *Stream) Run(ctx context.Context, handle func(koewire.Frame)) error {
	conn := s.first
	if conn == nil {
		return ErrNotConnected
	}
	var err error
	for {
		if err == nil {
			err = s.follow(ctx, conn, handle)
		}
		s.mu.Lock()
		s.conn = nil
		s.mu.Unlock()
		_ = conn.Close()
		if ctx.Err() != nil {
			return nil
		}
		s.logf("connection to the engine lost (%v); reconnecting…", err)
		conn, err = s.redial(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		s.mu.Lock()
		s.conn = conn
		s.reconnects++
		last := s.lastSeq
		s.mu.Unlock()
		where := "the local socket"
		if conn.Addr != "" {
			where = conn.Addr
		}
		s.logf("reconnected to the engine over %s; resync from seq %d", where, last)
		if s.OnConnect != nil {
			err = s.OnConnect(ctx, conn)
		}
		if err == nil {
			err = s.resync(ctx, conn, handle)
		}
	}
}

// redial connects again, waiting longer after each failure. A refusal by
// the engine ends the attempts.
func (s *Stream) redial(ctx context.Context) (*Conn, error) {
	wait := s.MinBackoff
	failures := 0
	for {
		c, err := s.dial(ctx)
		if err == nil {
			return c, nil
		}
		var re *RejectedError
		if errors.As(err, &re) || ctx.Err() != nil {
			return nil, err
		}
		failures++
		if failures == 1 || failures%10 == 0 {
			s.logf("cannot reconnect yet (%v); retrying", err)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
		wait = min(wait*2, s.MaxBackoff)
	}
}

// follow reads the connection until it fails.
func (s *Stream) follow(ctx context.Context, conn *Conn, handle func(koewire.Frame)) error {
	for {
		f, err := conn.Next(ctx)
		if err != nil {
			return err
		}
		s.event(f, handle)
	}
}

// event hands on a frame: one outside the sequence (a stream, an answer to
// this connection) at once, an event only if it is new.
func (s *Stream) event(f koewire.Frame, handle func(koewire.Frame)) {
	if f.Seq != nil {
		s.mu.Lock()
		dup := *f.Seq <= s.lastSeq
		if !dup {
			s.lastSeq = *f.Seq
		}
		s.mu.Unlock()
		if dup {
			return
		}
	}
	handle(f)
}

// resync asks the new connection for what the stream missed and hands it
// on: the replayed events that are new, in seq order and once each, and
// the resync_complete (first when it has a gap).
func (s *Stream) resync(ctx context.Context, conn *Conn, handle func(koewire.Frame)) error {
	s.mu.Lock()
	last, boot := s.lastSeq, s.bootID
	s.mu.Unlock()
	done, frames, err := conn.Resync(ctx, int64(last), boot) //nolint:gosec // a sequence number, far below 2^63
	if err != nil {
		return err
	}
	var events []koewire.Frame
	for _, f := range frames {
		if f.Seq == nil {
			handle(f)
			continue
		}
		events = append(events, f)
	}
	sort.SliceStable(events, func(i, j int) bool { return *events[i].Seq < *events[j].Seq })
	s.mu.Lock()
	if done.Gap {
		// Nothing was replayed: the events from the new connection's start
		// are the ones still to come.
		s.lastSeq = 0
		if conn.Welcome != nil {
			s.lastSeq = uint64(max(conn.Welcome.LastSeq, 0))
		}
		s.bootID = conn.BootID()
	}
	s.lastResync = done
	s.mu.Unlock()
	if done.Gap {
		s.logf("resync complete: the engine cannot replay what was missed (it restarted, or it was beyond its buffer); reloading")
	} else {
		s.logf("resync complete: %d events replayed", done.Replayed)
	}
	if done.Gap {
		// The handler reloads first; the live events read meanwhile follow.
		handle(koewire.NewFrame(done))
	}
	for _, f := range events {
		s.event(f, handle)
	}
	if !done.Gap {
		handle(koewire.NewFrame(done))
	}
	// Events filtered out for this connection (chat.watch) are not
	// replayed: the engine's seq is where the stream is now.
	s.mu.Lock()
	if engineLast := uint64(max(done.LastSeq, 0)); engineLast > s.lastSeq {
		s.lastSeq = engineLast
	}
	s.mu.Unlock()
	return nil
}

// SessionOf is the session a KoeWire message is about ("" when none).
func SessionOf(m koewire.Message) string {
	switch m := m.(type) {
	case *koewire.ChatUpsert:
		return m.Item.SessionID
	case *koewire.SessionUpsert:
		return m.Session.ID
	case *koewire.SessionPatch:
		return m.SessionID
	case *koewire.SessionRemoved:
		return m.SessionID
	case *koewire.TerminalOut:
		return m.SessionID
	case *koewire.TerminalDriver:
		return m.SessionID
	case *koewire.TerminalClosed:
		return m.SessionID
	}
	return ""
}
