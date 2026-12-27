// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// How `koecode client attach` shows what comes from the engine: the chat's
// items, the session's state and prompts as lines, and every event as a
// JSON line with --json.

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/wire/koewire"
)

// write sends text to the screen, with \r\n line ends in raw mode.
func (v *attachView) write(s string) {
	if v.raw {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	_, _ = io.WriteString(v.out, s)
}

// printLocked shows chat lines: queued while the terminal is on screen,
// else above the line being typed.
func (v *attachView) printLocked(lines ...string) {
	if len(lines) == 0 || v.json {
		return
	}
	if v.terminal {
		v.queued = append(v.queued, lines...)
		return
	}
	if v.tty {
		v.write("\r\x1b[K")
	}
	v.write(strings.Join(lines, "\n") + "\n")
	v.redrawLocked()
}

// redrawLocked shows the line being typed.
func (v *attachView) redrawLocked() {
	if v.tty && !v.terminal && !v.json {
		v.write("\r\x1b[K> " + string(v.line))
	}
}

// notice shows a line about the connection (the stream's log): in the chat
// for people, on stderr with --json.
func (v *attachView) notice(s string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.noticeLocked(s)
}

func (v *attachView) noticeLocked(s string) {
	if v.json {
		fmt.Fprintln(v.errOut, s)
		return
	}
	if v.watch {
		s = time.Now().Format(time.TimeOnly) + " " + s
	}
	v.printLocked("· " + s)
}

// frame shows one frame from the engine.
func (v *attachView) frame(f koewire.Frame) {
	v.mu.Lock()
	defer v.mu.Unlock()
	sid := client.SessionOf(f.Msg)
	if v.session != "" && sid != "" && !v.attached(sid) {
		return
	}
	if v.session != "" && sid == "" && !isEngineWide(f.Msg) {
		return
	}
	if v.json {
		v.jsonLine(f)
	}
	switch m := f.Msg.(type) {
	case *koewire.ChatUpsert:
		v.item(m.Item, true)
	case *koewire.SessionUpsert:
		v.sessionEvent(f, m.Session.ID)
	case *koewire.SessionPatch:
		v.sessionEvent(f, m.SessionID)
	case *koewire.SessionRemoved:
		delete(v.sessions, key(m.SessionID))
		v.line2(f, sid, "■ the session was deleted")
		if v.attached(m.SessionID) && !v.watch {
			v.ended = true
		}
	case *koewire.TerminalOut:
		if v.terminal && m.Slot == agentSlot && !v.watch && !v.json {
			_, _ = v.out.Write(m.Data)
		}
	case *koewire.TerminalDriver:
		if m.Slot == agentSlot {
			v.driver = client.Deref(m.DriverClientID)
		}
		if v.watch {
			v.line2(f, sid, fmt.Sprintf("terminal %s driven by %s at %dx%d", m.Slot, client.Deref(m.DriverClientID), m.Cols, m.Rows))
		}
	case *koewire.TerminalClosed:
		if m.Slot == agentSlot && v.terminal && !v.watch {
			v.leaveTerminalLocked("the agent's terminal closed (" + string(m.Reason) + ")")
		}
	case *koewire.ResyncComplete:
		if m.Gap && v.session != "" && !v.watch {
			v.reload()
		}
		if v.watch {
			v.line2(f, "", fmt.Sprintf("resync complete (last_seq %d, replayed %d, gap %t)", m.LastSeq, m.Replayed, m.Gap))
		}
	case *koewire.EngineNotice:
		v.line2(f, "", "notice: "+m.Message.Text)
	}
	if v.ended {
		v.quit()
	}
}

// isEngineWide says whether a frame without a session is still worth
// showing when attached to one session.
func isEngineWide(m koewire.Message) bool {
	switch m.(type) {
	case *koewire.ResyncComplete, *koewire.EngineNotice, *koewire.Close:
		return true
	}
	return false
}

// eventLine is a frame as attach --json prints it, one per line.
type eventLine struct {
	Type    string          `json:"type"`
	Seq     *uint64         `json:"seq,omitempty"`
	Message koewire.Message `json:"message"`
}

func (v *attachView) jsonLine(f koewire.Frame) {
	data, err := json.Marshal(eventLine{Type: f.Type, Seq: f.Seq, Message: f.Msg})
	if err != nil {
		fmt.Fprintln(v.errOut, "cannot encode", f.Type, err)
		return
	}
	_, _ = v.out.Write(append(data, '\n'))
}

// line2 shows a line about a frame: in the chat as it is, in --watch with
// its time, session and seq.
func (v *attachView) line2(f koewire.Frame, sid string, lines ...string) {
	if len(lines) == 0 {
		return
	}
	if !v.watch {
		v.printLocked(lines...)
		return
	}
	prefix := time.Now().Format(time.TimeOnly)
	if sid != "" {
		name := v.names[key(sid)]
		if name == "" {
			name = sid[:min(8, len(sid))]
		}
		prefix += " «" + name + "»"
	}
	if f.Seq != nil {
		prefix += fmt.Sprintf(" #%d", *f.Seq)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		if i == 0 {
			out[i] = prefix + " " + l
		} else {
			out[i] = strings.Repeat(" ", 4) + l
		}
	}
	v.printLocked(out...)
}

// sessionEvent applies a session.upsert or session.patch of session id,
// keeping its highest revision (client.ApplySessionEvent).
func (v *attachView) sessionEvent(f koewire.Frame, id string) {
	v.sessionChanged(f, id, func(prev *koewire.Session) *koewire.Session {
		s := koewire.Session{ID: id}
		if prev != nil {
			s = *prev
		}
		if !client.ApplySessionEvent(&s, f) {
			return prev
		}
		return &s
	})
}

// sessionChanged applies a session event and shows what changed: the turn
// starting and ending, a new prompt, the end of the session; --watch shows
// each change of state.
func (v *attachView) sessionChanged(f koewire.Frame, id string, apply func(*koewire.Session) *koewire.Session) {
	prev := v.sessions[key(id)]
	s := apply(prev)
	if s == prev {
		return
	}
	v.sessions[key(id)] = s
	if s.Name != "" {
		v.names[key(id)] = s.Name
	}
	if v.watch {
		if v.states == nil {
			v.states = map[string]string{}
		}
		if st := sessionStateText(*s); v.states[key(id)] != st {
			v.states[key(id)] = st
			v.line2(f, id, "state: "+st)
		}
		v.promptLocked(s)
		return
	}
	if !v.attached(id) {
		return
	}
	wasBusy := prev != nil && attachBusy(prev)
	busy := attachBusy(s)
	switch {
	case !wasBusy && busy:
		v.printLocked("… working")
	case wasBusy && !busy && s.Status == koewire.SessionStatusRunning:
		v.printLocked("— done")
	}
	v.promptLocked(s)
	if prev != nil && prev.Status != koewire.SessionStatusStopped && s.Status == koewire.SessionStatusStopped {
		if v.terminal {
			v.leaveTerminalLocked("")
		}
		v.printLocked("■ the session ended")
		v.ended = true
	}
}

// attachBusy says whether a running session is not ready for a prompt: on a
// turn, compacting or waiting for the user. client.Ready reads the engine's
// state, or an older engine's activity.
func attachBusy(s *koewire.Session) bool {
	return s.Status == koewire.SessionStatusRunning && !client.Ready(s)
}

// promptLocked shows the session's open prompt when it is a new one.
func (v *attachView) promptLocked(s *koewire.Session) {
	if v.prompts == nil {
		v.prompts = map[string]string{}
	}
	pp := s.PendingPermission
	id := ""
	if pp != nil {
		id = pp.RequestID
		if q := pp.Question; q != nil {
			id += fmt.Sprintf("\x00%d", q.CurrentIndex)
		}
	}
	if v.prompts[key(s.ID)] == id {
		return
	}
	v.prompts[key(s.ID)] = id
	if pp == nil {
		return
	}
	lines := promptLines(*pp)
	if !v.watch {
		lines = append(lines, pendingHelp(*pp)...)
	}
	v.line2(koewire.Frame{}, s.ID, lines...)
}

// pending is the attached session's open prompt (nil when none).
func (v *attachView) pending() *koewire.PendingPermission {
	if s := v.sessions[key(v.session)]; s != nil {
		return s.PendingPermission
	}
	return nil
}

// promptLines is a permission prompt or a question in lines.
func promptLines(p koewire.PendingPermission) []string {
	if q := p.Question; q != nil && int(q.CurrentIndex) < len(q.Questions) {
		item := q.Questions[q.CurrentIndex]
		lines := []string{"? " + item.Question}
		for i, o := range item.Options {
			lines = append(lines, fmt.Sprintf("  [%d] %s", i, o.Label))
		}
		return lines
	}
	// Whole: it is what the user approves.
	return strings.Split("! Permission for "+p.Tool+": "+p.Message.Text, "\n")
}

// pendingHelp says how to answer the open prompt.
func pendingHelp(p koewire.PendingPermission) []string {
	if q := p.Question; q != nil && int(q.CurrentIndex) < len(q.Questions) {
		return []string{"  press the number of an option"}
	}
	if p.AllowAlways {
		return []string{"  [y] allow  [a] allow always  [n] deny"}
	}
	return []string{"  [y] allow  [n] deny"}
}

// item shows a chat item, or what changed in it since its last revision
// shown; live says it came as an event (not from chat.history).
func (v *attachView) item(it koewire.ChatItem, live bool) {
	prev, seen := v.items[key(it.ID)]
	if seen && it.Rev <= prev.Rev {
		return
	}
	v.items[key(it.ID)] = it
	var lines []string
	switch {
	case it.User != nil:
		if seen {
			return
		}
		mine := v.sent[key(it.ID)]
		switch {
		case mine && !v.watch:
			return // printed when it was typed
		case live && !v.watch:
			lines = []string{"› " + it.User.Text + "  (from another client)"}
		default:
			lines = []string{"› " + it.User.Text}
		}
	case it.Assistant != nil:
		text := it.Assistant.Text
		if seen && prev.Assistant != nil {
			if !strings.HasPrefix(text, prev.Assistant.Text) {
				lines = strings.Split(text, "\n")
				break
			}
			text = strings.TrimPrefix(strings.TrimPrefix(text, prev.Assistant.Text), "\n")
		}
		if text != "" {
			lines = strings.Split(text, "\n")
		}
	case it.Tool != nil:
		t := it.Tool
		if seen && prev.Tool != nil && prev.Tool.State == t.State {
			return
		}
		if !seen || prev.Tool == nil {
			lines = append(lines, "→ "+t.Name+toolInput(t.Input))
		}
		switch t.State {
		case koewire.ChatToolStateRunning:
		case koewire.ChatToolStateSucceeded:
			lines = append(lines, "✓ "+t.Name)
		default:
			lines = append(lines, "✗ "+t.Name+" ("+string(t.State)+")")
		}
	case it.Permission != nil:
		o := it.Permission.Outcome
		if o == nil || (seen && prev.Permission != nil && prev.Permission.Outcome != nil) {
			return
		}
		switch *o {
		case koewire.ChatPermissionOutcomeAllowedAlways:
			lines = []string{"✓ permission granted (always)"}
		case koewire.ChatPermissionOutcomeAllowed:
			lines = []string{"✓ permission granted"}
		default:
			lines = []string{"✗ permission " + string(*o)}
		}
	case it.Status != nil:
		switch it.Status.Code {
		case koewire.ChatStatusCodeCancelled:
			lines = []string{"(the turn was interrupted)"}
		case koewire.ChatStatusCodeSessionStarted:
			lines = []string{"▶ the session started"}
		case koewire.ChatStatusCodeSessionEnded:
			lines = []string{"■ the session ended"}
		case koewire.ChatStatusCodeContextCleared:
			lines = []string{"↺ the context was cleared"}
		default:
			text := string(it.Status.Code)
			if t := client.Deref(it.Status.Text); t != "" {
				text = t
			}
			lines = []string{"[" + text + "]"}
		}
	case it.Error != nil:
		lines = []string{"error: " + abbreviate(it.Error.Message.Text, 200)}
	default:
		if !v.watch || seen {
			return
		}
		lines = []string{"[" + string(it.Kind) + "]"}
	}
	f := koewire.Frame{}
	v.line2(f, it.SessionID, lines...)
}
