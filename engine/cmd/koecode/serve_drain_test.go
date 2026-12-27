// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// The applier's draining state: between the final
// idle check and the exit, every turn opening is held by the turn gate, so
// an update or a restart once idle never cuts a turn that started after
// the check; and the verified download is kept across a busy spell.

// drainHold is an applier hook that holds the applier in its draining
// state: in gets a signal each time it drains, and it goes on once out is
// closed.
type drainHold struct {
	in  chan struct{}
	out chan struct{}
}

func newDrainHold() *drainHold {
	return &drainHold{in: make(chan struct{}, 1), out: make(chan struct{})}
}

func (h *drainHold) hook(u *updateHooks) {
	u.drained = func() {
		select {
		case h.in <- struct{}{}:
		default:
		}
		<-h.out
	}
}

// wait waits for the applier to be draining.
func (h *drainHold) wait(t *testing.T) {
	t.Helper()
	select {
	case <-h.in:
	case <-time.After(20 * time.Second):
		t.Fatal("the applier did not drain")
	}
}

// openIdleSession opens a session ready for prompts, with no turn.
func openIdleSession(t *testing.T, r *serveRun) (*client.Conn, koewire.Session) {
	t.Helper()
	ctx := testutil.Context(t, 30*time.Second)
	c, err := client.Dial(ctx, client.Options{Socket: r.sock, AppVersion: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	proj, err := c.CreateProject(ctx, "Proyecto", r.cwd)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.CreateSession(ctx, koewire.SessionCreateParams{ProjectID: proj.ID}, true)
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

// sendHeld sends a prompt while the applier drains and checks the turn
// gate holds it: not answered, no turn. Its outcome comes on the channel.
func sendHeld(t *testing.T, r *serveRun, c *client.Conn, s koewire.Session) <-chan error {
	t.Helper()
	sent := make(chan error, 1)
	go func() {
		_, err := c.SendPrompt(context.Background(), s, "Trabaja", false, nil)
		sent <- err
	}()
	testutil.Eventually(t, "the prompt held by the turn gate", 10*time.Second, func() bool { return r.engine.gate.Held() == 1 })
	select {
	case err := <-sent:
		t.Fatalf("session.send answered while the engine drains: %v", err)
	default:
	}
	if working(r, s.ID) {
		t.Fatal("a turn started while the engine drains")
	}
	return sent
}

// TestServeDrainHoldsAPrompt: an update (or a restart once idle) going
// ahead drains first; a prompt sent then is held, unanswered and not
// typed, update_status says the update is being applied, and the engine
// exits with the prompt never typed and never answered.
func TestServeDrainHoldsAPrompt(t *testing.T) {
	for _, update := range []bool{true, false} {
		name := "restart"
		if update {
			name = "update"
		}
		t.Run(name, func(t *testing.T) {
			site := newUpdateSite(t)
			h := newDrainHold()
			version := "0.4.0"
			if !update {
				version = "dev"
			}
			r, exe := startUpdateEngine(t, site, turnScript(10000), version, true, h.hook)
			c, s := openIdleSession(t, r)
			status := r.dialLocal(t, "en")
			if update {
				site.publish("stable", "0.5.0")
			} else if res := status.Call(koewire.MethodEngineRestartWhenIdle, &koewire.EngineRestartWhenIdleParams{}); res.Error != nil {
				t.Fatal(res.Error)
			}
			h.wait(t)
			sent := sendHeld(t, r, c, s)
			if st := updateStatus(t, status); st.Applying == nil || !*st.Applying {
				t.Errorf("update_status while draining: %+v", st)
			}

			close(h.out)
			if code := r.waitExit(t, 20*time.Second); code != exitRestart {
				t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
			}
			select {
			case err := <-sent:
				if err == nil {
					t.Fatal("the held prompt was answered as sent")
				}
			case <-time.After(10 * time.Second):
				t.Fatal("the held session.send did not end with its connection")
			}
			if working(r, s.ID) {
				t.Fatal("the held prompt started a turn")
			}
			if update && !isBinary(t, exe, "0.5.0") {
				t.Fatal("0.5.0 not installed")
			}
		})
	}
}

// TestServeDrainAbandonedLetsThePromptThrough: the install fails while the
// engine drains (its staged binary is gone from disk): the drain is
// abandoned and the held prompt goes through as if sent then. The failure
// is the install error, and the next attempt downloads again.
func TestServeDrainAbandonedLetsThePromptThrough(t *testing.T) {
	site := newUpdateSite(t)
	h := newDrainHold()
	// No periodic check, which would clear the error from the status: a
	// client asks for the update.
	r, exe := startUpdateEngine(t, site, turnScript(1500), "0.4.0", true, h.hook, func(u *updateHooks) {
		u.checkDelay, u.checkInterval = time.Hour, time.Hour
	})
	c, s := openIdleSession(t, r)
	status := r.dialLocal(t, "en")
	site.publish("stable", "0.5.0")
	if res, rerr := applyUpdate(t, status, false); rerr != nil || res.Outcome != koewire.EngineUpdateOutcomeScheduled {
		t.Fatalf("update_apply: %+v %+v", res, rerr)
	}
	h.wait(t)
	sent := sendHeld(t, r, c, s)
	staged := updater.LeftoverDownloads(exe)
	if len(staged) != 1 {
		t.Fatalf("staged downloads %v, want one", staged)
	}
	if err := os.Remove(staged[0]); err != nil {
		t.Fatal(err)
	}

	close(h.out)
	select {
	case err := <-sent:
		if err != nil {
			t.Fatalf("the held prompt after an abandoned drain: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the held prompt did not go through once the drain was abandoned")
	}
	if st := updateStatus(t, status); st.LastError == nil || st.LastError.Kind != koewire.EngineUpdateErrorKindInstall {
		t.Errorf("last error %+v, want the install error", st.LastError)
	}
	testutil.Eventually(t, "the held prompt's turn", 10*time.Second, func() bool { return working(r, s.ID) })
	if !isBinary(t, exe, "0.4.0") {
		t.Fatal("installed although the staged binary was gone")
	}

	// Once the turn ends, the next attempt (the version is still
	// available) downloads again and installs.
	if code := r.noRestartWhileBusy(t, exe, s.ID, 20*time.Second); code != exitRestart {
		t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
	}
	if !isBinary(t, exe, "0.5.0") {
		t.Fatal("0.5.0 not installed")
	}
	if n := site.binaryFetches(); n != 2 {
		t.Errorf("the binary was fetched %d times, want twice (the file was gone): %v", n, site.requested())
	}
}

// TestServeAdmissionInFlightCountsAsBusy: a turn opening admitted by the
// gate but not yet busy when the engine drains counts as busy at the final
// check: the drain is abandoned, the verified download is kept, and once
// the opening is over the engine installs it without downloading again.
// When the engine stops instead, the kept download is deleted.
func TestServeAdmissionInFlightCountsAsBusy(t *testing.T) {
	for _, stop := range []bool{false, true} {
		name := "then idle"
		if stop {
			name = "then stopped"
		}
		t.Run(name, func(t *testing.T) {
			site := newUpdateSite(t)
			var drains atomic.Int32
			r, exe := startUpdateEngine(t, site, turnScript(1500), "0.4.0", true, func(u *updateHooks) {
				u.drained = func() { drains.Add(1) }
			})
			release, err := r.engine.gate.Enter(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			site.publish("stable", "0.5.0")
			testutil.Eventually(t, "drains abandoned", 20*time.Second, func() bool { return drains.Load() >= 3 })
			select {
			case code := <-r.done:
				close(r.stop)
				t.Fatalf("the engine exited (%d) with a turn opening in flight", code)
			default:
			}
			if !isBinary(t, exe, "0.4.0") {
				t.Fatal("installed with a turn opening in flight")
			}
			if n := site.binaryFetches(); n != 1 {
				t.Fatalf("the binary was fetched %d times while busy, want once: %v", n, site.requested())
			}
			if left := updater.LeftoverDownloads(exe); len(left) != 1 {
				t.Fatalf("staged downloads %v, want the verified one kept", left)
			}

			if stop {
				close(r.stop)
				select {
				case <-r.done:
				case <-time.After(20 * time.Second):
					t.Fatal("the engine did not stop")
				}
				release()
				if left := updater.LeftoverDownloads(exe); len(left) != 0 {
					t.Errorf("staged downloads %v left after the stop", left)
				}
				if !isBinary(t, exe, "0.4.0") {
					t.Error("installed on the way out")
				}
				return
			}
			release()
			if code := r.waitExit(t, 20*time.Second); code != exitRestart {
				t.Fatalf("serve ended with %d:\n%s", code, r.stderr.String())
			}
			if !isBinary(t, exe, "0.5.0") {
				t.Fatal("0.5.0 not installed")
			}
			if n := site.binaryFetches(); n != 1 {
				t.Errorf("the binary was fetched %d times for a busy-then-idle update, want once: %v", n, site.requested())
			}
		})
	}
}
