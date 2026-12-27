// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// The views of `koecode client` keep each session's highest revision
// (client.ApplySessionEvent): a stale session.upsert queued behind a newer
// state is not taken as the session ending or as a new prompt.
func TestClientViewsKeepTheHighestRev(t *testing.T) {
	const id = "6a1f0c3e-2b4d-4c8e-9f10-112233445566"
	running := koewire.Session{ID: id, Rev: 5, Name: "s", Status: koewire.SessionStatusRunning, Activity: koewire.SessionActivityIdle}
	pending := &koewire.PendingPermission{Tool: "Bash", Message: koewire.Text{Text: "run the stale command?"}}
	stale := koewire.Session{ID: id, Rev: 3, Name: "s", Status: koewire.SessionStatusStopped, Activity: koewire.SessionActivityIdle, PendingPermission: pending}
	working := koewire.SessionActivityWorking

	var out bytes.Buffer
	quit := false
	v := &attachView{out: &out, errOut: &out, sizeFd: -1, session: id, quit: func() { quit = true },
		names: map[string]string{}, sessions: map[string]*koewire.Session{}, items: map[string]koewire.ChatItem{}, sent: map[string]bool{}}
	v.known(running)
	v.frame(koewire.Frame{Msg: &koewire.SessionUpsert{Session: stale}})
	if quit || strings.Contains(out.String(), "ended") || v.sessions[id].Rev != 5 {
		t.Fatalf("attach took a stale upsert: quit %v, rev %d, out %q", quit, v.sessions[id].Rev, out.String())
	}
	v.frame(koewire.Frame{Msg: &koewire.SessionPatch{SessionID: id, Rev: 4, Changes: koewire.SessionChanges{Activity: &working}}})
	v.frame(koewire.Frame{Msg: &koewire.SessionPatch{SessionID: id, Rev: 6, Changes: koewire.SessionChanges{Activity: &working}}})
	if !strings.Contains(out.String(), "working") || v.sessions[id].Rev != 6 {
		t.Fatalf("attach: rev %d, out %q", v.sessions[id].Rev, out.String())
	}

	out.Reset()
	p := &turnPrinter{w: &out, sessionID: id, tools: map[string]koewire.ChatToolState{}, session: running}
	p.event(koewire.Frame{Msg: &koewire.SessionUpsert{Session: stale}})
	if out.Len() != 0 || p.session.Rev != 5 {
		t.Fatalf("send took a stale upsert: rev %d, out %q", p.session.Rev, out.String())
	}
	p.event(koewire.Frame{Msg: &koewire.SessionPatch{SessionID: id, Rev: 6, Changes: koewire.SessionChanges{Activity: &working}}})
	if p.session.Name != "s" || p.session.Activity != working || p.session.Rev != 6 {
		t.Fatalf("send: a patch lost the session it applies to: %+v", p.session)
	}
}
