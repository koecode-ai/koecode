// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// A restart races with whoever else starts or stops the session: the
// engine reopening its open sessions at start (one every ReopenGap), or
// another client. The fake engine answers the list with one state and
// changes it right after, as that other starter would: the start or the
// close that follows finds the session the other way and answers
// conflict. The restart still ends with a new agent ready; it failed with
// «session: already running» when the reopen won the start.
func TestRestartSessionRacingAnotherStart(t *testing.T) {
	const id = "6f1c1a8e-3c1b-4a43-9d39-2d2f7e8a1b10"
	for _, tc := range []struct {
		name string
		// listed is what the first session.list shows; after it the
		// session is running and idle (another start won).
		listed koewire.SessionStatus
		// closeErr is what session.close answers.
		closeErr error
	}{
		// Stopped when listed, started before the restart's session.start.
		{"started after the list", koewire.SessionStatusStopped, nil},
		// Running when listed, stopped before the restart's close by
		// someone else, and started again before its session.start.
		{"stopped and started after the list", koewire.SessionStatusRunning, session.ErrNotRunning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, sock := testclient.LocalServer(t)
			var mu sync.Mutex
			status, lists, starts := tc.listed, 0, 0
			reg := srv.Registry()
			rpc.Handle(reg, koewire.RPCSessionList, func(rpc.Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) {
				mu.Lock()
				defer mu.Unlock()
				s := koewire.Session{ID: id, Status: status, Activity: koewire.SessionActivityIdle}
				if lists++; lists == 1 {
					status = koewire.SessionStatusRunning // the other start, right after the read
				}
				return &koewire.SessionListResult{Sessions: []koewire.Session{s}}, nil
			})
			rpc.Handle(reg, koewire.RPCSessionClose, func(rpc.Call, *koewire.SessionCloseParams) (*koewire.SessionCloseResult, error) {
				return nil, tc.closeErr
			})
			rpc.Handle(reg, koewire.RPCSessionStart, func(rpc.Call, *koewire.SessionStartParams) (*koewire.SessionStartResult, error) {
				mu.Lock()
				defer mu.Unlock()
				starts++
				return nil, session.ErrRunning // as the manager: it runs already
			})

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			c, err := client.Dial(ctx, client.Options{Socket: sock, AppVersion: "test"})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.RestartSession(ctx, id); err != nil {
				t.Fatalf("restart while another start won: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if starts != 1 {
				t.Fatalf("session.start called %d times, want 1 (no retry)", starts)
			}
		})
	}
}

// A conflict is the only answer a restart takes for the race: any other
// error of session.start is the restart's.
func TestRestartSessionReportsOtherStartErrors(t *testing.T) {
	const id = "6f1c1a8e-3c1b-4a43-9d39-2d2f7e8a1b10"
	srv, sock := testclient.LocalServer(t)
	reg := srv.Registry()
	rpc.Handle(reg, koewire.RPCSessionList, func(rpc.Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) {
		return &koewire.SessionListResult{Sessions: []koewire.Session{{ID: id, Status: koewire.SessionStatusStopped}}}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionStart, func(rpc.Call, *koewire.SessionStartParams) (*koewire.SessionStartResult, error) {
		return nil, session.ErrNoProvider
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, client.Options{Socket: sock, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.RestartSession(ctx, id); err == nil {
		t.Fatal("a start that failed for another reason was taken as the race")
	}
}
