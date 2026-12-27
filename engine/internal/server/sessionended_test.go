// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"slices"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// What lives for a session in memory hears when it ends, whoever ended it:
// its agent stopping (removed false) and the session deleted (true).
func TestOnSessionEnded(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	type end struct {
		id      string
		removed bool
	}
	var mu sync.Mutex
	var ends []end
	f.d.OnSessionEnded(func(id string, removed bool) {
		mu.Lock()
		ends = append(ends, end{id, removed})
		mu.Unlock()
	})
	heard := func(e end) bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Contains(ends, e)
	}
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	waitSessionRunning(t, c, id)

	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.close %+v", res.Error)
	}
	testutil.Eventually(t, "the stop heard", 10*time.Second, func() bool { return heard(end{id, false}) })
	if heard(end{id, true}) {
		t.Fatal("a stop heard as a removal")
	}

	if res := c.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.delete %+v", res.Error)
	}
	testutil.Eventually(t, "the removal heard", 10*time.Second, func() bool { return heard(end{id, true}) })
}
