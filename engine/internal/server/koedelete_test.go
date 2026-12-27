// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// session.delete of Koe is refused with the localized code, and Koe stays;
// any other session is deleted.
func TestSessionDeleteRefusesKoe(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	koe, err := f.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), Name: session.KoeName, Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	other, err := f.m.Create(context.Background(), session.CreateRequest{Cwd: t.TempDir(), Name: "Worker", NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	res := c.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: koe.ID()})
	wantModeError(t, "Koe", res.Error, koewire.RPCErrorCodeInvalidParams, texts.CodeKoeNotDeletable)
	if _, ok := f.m.Session(koe.ID()); !ok {
		t.Error("Koe is gone")
	}
	if res := c.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: other.ID()}); res.Error != nil {
		t.Errorf("another session: %+v", res.Error)
	}
}
