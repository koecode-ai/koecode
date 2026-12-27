// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"sync"
	"testing"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// project.create and session.create with the id their client made, sent by
// two connections at once as after a cut: one of each is made and both
// answers name it. The id of another project's session is a conflict.
func TestKoeWireCreateRepeatedWithItsID(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	conns := [2]*testclient.KoeWire{
		testclient.ConnectKoeWire(t, f.dialLocal(t), true),
		testclient.ConnectKoeWire(t, f.dialLocal(t), true),
	}
	both := func(method string, params any) (out [2]*koewire.RPCResult) {
		var wg sync.WaitGroup
		for i, c := range conns {
			wg.Go(func() { out[i] = c.Call(method, params) })
		}
		wg.Wait()
		return out
	}

	project := ids.UUID()
	var mains []string
	for _, res := range both(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{ID: &project, Name: "Ejemplo", RootDirectory: f.cwd}) {
		made := rpctest.Decode[koewire.ProjectCreateResult](t, res)
		if made.Project.ID != project {
			t.Fatalf("project %s, want %s", made.Project.ID, project)
		}
		mains = append(mains, made.Session.ID)
	}
	if mains[0] == "" || mains[0] != mains[1] {
		t.Fatalf("main sessions %v, want one", mains)
	}

	id := ids.UUID()
	for _, res := range both(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ID: &id, ProjectID: project}) {
		if made := rpctest.Decode[koewire.SessionCreateResult](t, res); made.Session.ID != id {
			t.Fatalf("session %s, want %s", made.Session.ID, id)
		}
	}
	if n := len(f.m.Sessions()); n != 2 {
		t.Fatalf("%d sessions, want the main one and the new one", n)
	}

	other := koewireCreateProject(t, conns[0], t.TempDir())
	res := conns[0].Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ID: &id, ProjectID: other})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeConflict {
		t.Fatalf("another project: %+v, want conflict", res)
	}
}
