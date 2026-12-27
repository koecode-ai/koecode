// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package updater

import (
	"context"
	"crypto/ed25519"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// serviceFor is a Service for the binary exe of version against s, with
// the checks' base from the environment (KOECODE_UPDATE_BASE).
func (s *site) serviceFor(t *testing.T, exe, state, version string, mod ...func(*ServiceConfig)) (*Service, string) {
	t.Helper()
	config := t.TempDir()
	cfg := ServiceConfig{
		Updater:   Config{Keys: []ed25519.PublicKey{s.pub}, Version: version, Exe: exe, StateDir: state},
		ConfigDir: config,
		Getenv: func(k string) string {
			if k == BaseEnv {
				return s.srv.URL
			}
			return ""
		},
	}
	for _, f := range mod {
		f(&cfg)
	}
	return NewService(cfg), config
}

// TestServiceCheck: a check that finds a newer version says so in the
// status and tells OnAvailable once per version; it downloads nothing.
func TestServiceCheck(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "1.0.0")
	var mu sync.Mutex
	var told []string
	svc, _ := s.serviceFor(t, exe, state, "1.0.0", func(c *ServiceConfig) {
		c.Supervised = true
		c.OnAvailable = func(c *Check) {
			mu.Lock()
			told = append(told, c.Available)
			mu.Unlock()
		}
	})
	st := svc.Status()
	if st.Installed != "1.0.0" || st.Available != "" || !st.LastCheck.IsZero() || st.Disabled != 0 || !st.Supervised {
		t.Fatalf("status before any check: %+v", st)
	}

	s.publish("stable", "1.0.0", publishOpts{})
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := svc.Status(); st.Available != "" || st.LastCheck.IsZero() || st.LastError != nil {
		t.Fatalf("status with the same version: %+v", st)
	}

	s.publish("stable", "1.1.0", publishOpts{})
	for range 2 {
		if _, err := svc.Check(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if st := svc.Status(); st.Available != "1.1.0" || st.Held {
		t.Fatalf("status with 1.1.0 out: %+v", st)
	}
	s.publish("stable", "1.2.0", publishOpts{})
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	got := strings.Join(told, ",")
	mu.Unlock()
	if got != "1.1.0,1.2.0" {
		t.Errorf("OnAvailable told %q, want each new version once", got)
	}
	if s.downloadedBinary() {
		t.Error("a check downloaded a binary")
	}
	for _, ua := range s.ua {
		if !strings.HasPrefix(ua, "koecode/1.0.0 (") {
			t.Errorf("User-Agent %q says more than the version, system and architecture", ua)
		}
	}
}

// TestServiceCheckFails: a failed check keeps its error in the status
// (kind, detail, when) and the next good check clears it.
func TestServiceCheckFails(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "1.0.0")
	svc, _ := s.serviceFor(t, exe, state, "1.0.0")

	if _, err := svc.Check(context.Background()); KindOf(err) != ErrFetch { // 404
		t.Fatalf("check without a manifest: %v", err)
	}
	st := svc.Status()
	if st.LastError == nil || st.LastError.Kind != ErrFetch || st.LastError.Message == "" || st.LastError.At.IsZero() || st.LastCheck.IsZero() {
		t.Fatalf("status after a 404: %+v", st)
	}

	other := newSite(t)
	s.publish("stable", "1.1.0", publishOpts{signer: other.priv})
	if _, err := svc.Check(context.Background()); KindOf(err) != ErrBadSignature {
		t.Fatalf("check of a manifest signed with another key: %v", err)
	}
	if st := svc.Status(); st.LastError == nil || st.LastError.Kind != ErrBadSignature || st.Available != "" {
		t.Fatalf("status after a bad signature: %+v", st)
	}

	s.publish("stable", "1.1.0", publishOpts{platform: "plan9-mips"})
	if _, err := svc.Check(context.Background()); KindOf(err) != ErrNoPlatform {
		t.Fatalf("check of a manifest without this system: %v", err)
	}
	if st := svc.Status(); st.LastError == nil || st.LastError.Kind != ErrNoPlatform {
		t.Fatalf("status without this system: %+v", st)
	}

	s.publish("stable", "1.1.0", publishOpts{})
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := svc.Status(); st.LastError != nil || st.Available != "1.1.0" {
		t.Fatalf("status after a good check: %+v", st)
	}
}

// TestServiceHeld: the version rolled back last is available but held,
// and nobody is told about it; the status shows the
// rollback.
func TestServiceHeld(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "1.0.0")
	// An hour ago: the hold lasts a cooldown from the rollback, so a fixed
	// date would stop being held once the cooldown had passed.
	at := time.Now().Add(-time.Hour).Truncate(time.Second).UTC()
	if err := WriteRollback(state, &Rollback{Version: "1.1.0", RestoredTo: "1.0.0", Reason: ReasonCrashLoop, Attempts: 4, At: at}); err != nil {
		t.Fatal(err)
	}
	told := 0
	svc, _ := s.serviceFor(t, exe, state, "1.0.0", func(c *ServiceConfig) {
		c.OnAvailable = func(*Check) { told++ }
	})
	s.publish("stable", "1.1.0", publishOpts{})
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := svc.Status()
	if st.Available != "1.1.0" || !st.Held || told != 0 {
		t.Fatalf("held version: status %+v, told %d", st, told)
	}
	if r := st.LastRollback; r == nil || r.Version != "1.1.0" || r.RestoredTo != "1.0.0" || r.Reason != ReasonCrashLoop || r.Attempts != 4 || !r.At.Equal(at) {
		t.Fatalf("last rollback: %+v", st.LastRollback)
	}
	s.publish("stable", "1.1.1", publishOpts{})
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := svc.Status(); st.Available != "1.1.1" || st.Held || told != 1 {
		t.Fatalf("a newer fix: status %+v, told %d", st, told)
	}
}

// TestServiceRun: Run checks after the delay and then every interval,
// and a failure does not stop it.
func TestServiceRun(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "1.0.0")
	found := make(chan string, 4)
	svc, _ := s.serviceFor(t, exe, state, "1.0.0", func(c *ServiceConfig) {
		c.Delay, c.Interval = 20*time.Millisecond, 50*time.Millisecond
		c.OnAvailable = func(c *Check) { found <- c.Available }
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		svc.Run(ctx)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	// No manifest yet: the first checks fail.
	deadline := time.Now().Add(5 * time.Second)
	for svc.Status().LastError == nil {
		if time.Now().After(deadline) {
			t.Fatal("no check failed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st := svc.Status(); st.NextCheck.IsZero() {
		t.Fatalf("no next check in the status: %+v", st)
	}
	s.publish("stable", "1.1.0", publishOpts{})
	select {
	case v := <-found:
		if v != "1.1.0" {
			t.Fatalf("found %s", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the periodic check did not find 1.1.0")
	}
	if st := svc.Status(); st.LastError != nil {
		t.Fatalf("the error stayed after a good check: %+v", st.LastError)
	}
}

// TestServiceDisabled: an engine whose updater is off checks nothing and
// says why.
func TestServiceDisabled(t *testing.T) {
	s := newSite(t)
	exe, state := install(t, "1.0.0")
	svc, _ := s.serviceFor(t, exe, state, "1.0.0", func(c *ServiceConfig) {
		c.Disabled = &Error{Kind: ErrManagedByApp, Err: errors.New("app")}
		c.Delay = time.Millisecond
	})
	done := make(chan struct{})
	go func() {
		svc.Run(context.Background())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return with the updater off")
	}
	if _, err := svc.Check(context.Background()); KindOf(err) != ErrManagedByApp {
		t.Fatalf("check with the updater off: %v", err)
	}
	if st := svc.Status(); st.Disabled != ErrManagedByApp || !st.NextCheck.IsZero() || st.LastError != nil {
		t.Fatalf("status with the updater off: %+v", st)
	}
	if len(s.requests()) != 0 {
		t.Fatalf("requests with the updater off: %v", s.requests())
	}
}
