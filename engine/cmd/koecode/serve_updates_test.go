// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// dialLocal connects a local KoeWire client (role cli) whose hello says locale
// ("" says none).
func (r *serveRun) dialLocal(t *testing.T, locale string) *testclient.KoeWire {
	t.Helper()
	raw, err := testclient.Dial(testutil.Context(t, 10*time.Second), testclient.Options{Socket: r.sock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.NewKoeWire(t, raw, true)
	if _, _, err := c.Frame(testutil.Context(t, 5*time.Second)); err != nil { // auth_status
		t.Fatal(err)
	}
	info := koewire.ClientInfo{Kind: koewire.ClientKindCLI, DeviceName: "terminal " + locale, AppVersion: "1.0"}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion, Client: info})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	return c
}

func updateStatus(t *testing.T, c *testclient.KoeWire) koewire.EngineUpdateStatusResult {
	t.Helper()
	res := c.Call(koewire.MethodEngineUpdateStatus, &koewire.EngineUpdateStatusParams{})
	if res.Error != nil {
		t.Fatalf("engine.update_status: %+v", res.Error)
	}
	st, err := koewire.RPCEngineUpdateStatus.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	return *st
}

// waitStatus polls engine.update_status until ok accepts it.
func waitStatus(t *testing.T, c *testclient.KoeWire, what string, ok func(koewire.EngineUpdateStatusResult) bool) koewire.EngineUpdateStatusResult {
	t.Helper()
	var st koewire.EngineUpdateStatusResult
	testutil.Eventually(t, "engine.update_status showing "+what, 10*time.Second, func() bool {
		st = updateStatus(t, c)
		return ok(st)
	})
	return st
}

// TestServeUpdateCheck: the engine checks its channel soon after it starts
// and then periodically (intervals shortened); a failed check shows in the
// status and the engine goes on; when the channel announces a newer
// version the status says it and every KoeWire client gets the same
// engine.notice, update_available_notice with the version. Nothing is
// downloaded: without a service manager the engine only tells
// (TestServeUpdateAppliedWhenIdle has one).
func TestServeUpdateCheck(t *testing.T) {
	site := newUpdateSite(t)
	exe := filepath.Join(t.TempDir(), "koecode")
	if err := os.WriteFile(exe, fakecli.Engine(t, "0.4.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{
			exe: exe, version: "0.4.0", key: site.pub,
			getenv: func(k string) string {
				switch k {
				case updater.BaseEnv:
					return site.srv.URL
				}
				return ""
			},
			checkDelay: 50 * time.Millisecond, checkInterval: 100 * time.Millisecond,
		}
	})
	es := r.dialLocal(t, "es-ES")
	en := r.dialLocal(t, "en-GB")
	none := r.dialLocal(t, "") // the engine's language: LANG is en_US in these tests

	// No manifest yet: the checks fail, the engine answers on.
	st := waitStatus(t, es, "a failed check", func(st koewire.EngineUpdateStatusResult) bool { return st.LastError != nil })
	if st.Installed != "0.4.0" || st.Channel != "stable" || st.Available != nil || st.Disabled != nil ||
		st.LastError.Kind != koewire.EngineUpdateErrorKindFetch || st.LastError.Message == "" || st.LastCheckAt == nil || st.NextCheckAt == nil ||
		st.Supervised != nil {
		t.Fatalf("status after a 404: %+v", st)
	}

	site.publish("stable", "0.5.0")
	for _, c := range []struct {
		client *testclient.KoeWire
		want   string
	}{
		// The same Text for every client, whatever its device's language.
		{es, "Engine update available: 0.5.0"},
		{en, "Engine update available: 0.5.0"},
		{none, "Engine update available: 0.5.0"},
	} {
		n, f := testclient.ExpectKoeWire(t, c.client, func(n *koewire.EngineNotice) bool { return n.Level == koewire.EngineNoticeLevelInfo })
		if !reflect.DeepEqual(n.Message, texts.UpdateAvailableNotice("0.5.0")) || n.Message.Text != c.want || n.SessionID != nil || f.Seq == nil {
			t.Errorf("notice %+v (seq %v), want %q", n, f.Seq, c.want)
		}
	}
	st = waitStatus(t, en, "0.5.0", func(st koewire.EngineUpdateStatusResult) bool { return st.Available != nil && st.LastError == nil })
	if *st.Available != "0.5.0" || st.Held != nil || st.WaitingIdle != nil || st.Applying != nil {
		t.Fatalf("status with 0.5.0 out: %+v", st)
	}
	// Later checks find the same version: no second notice.
	time.Sleep(300 * time.Millisecond)
	if res, frames := es.CallKeep(koewire.MethodEnginePing, &koewire.EnginePingParams{}); res.Error != nil {
		t.Fatal(res.Error)
	} else if slices.ContainsFunc(frames, func(f koewire.Frame) bool { _, is := f.Msg.(*koewire.EngineNotice); return is }) {
		t.Error("a second notice for the same version")
	}
	if site.downloadedBinary() {
		t.Error("a check downloaded the binary")
	}
	if got, err := os.ReadFile(exe); err != nil || string(got) != string(fakecli.Engine(t, "0.4.0")) {
		t.Errorf("the installed binary changed: %v", err)
	}
}

// TestServeUpdateStatusDisabled: a development build checks nothing and its
// status says why.
func TestServeUpdateStatusDisabled(t *testing.T) {
	site := newUpdateSite(t)
	exe := filepath.Join(t.TempDir(), "koecode")
	if err := os.WriteFile(exe, fakecli.Engine(t, "dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := startServeHooks(t, script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{
			exe: exe, version: "dev", key: site.pub,
			getenv: func(k string) string {
				if k == updater.BaseEnv {
					return site.srv.URL
				}
				return ""
			},
			checkDelay: 10 * time.Millisecond, checkInterval: 10 * time.Millisecond,
		}
	})
	c := r.dialLocal(t, "es")
	time.Sleep(100 * time.Millisecond)
	st := updateStatus(t, c)
	if st.Disabled == nil || *st.Disabled != koewire.EngineUpdateDisabledDevBuild || st.Installed != "dev" || st.LastCheckAt != nil || st.NextCheckAt != nil {
		t.Fatalf("status of a development build: %+v", st)
	}
	if len(site.requested()) != 0 {
		t.Errorf("a development build asked for %v", site.requested())
	}
}

// TestBusy: what keeps the engine from being idle: the sessions the
// session layer's busy rule reports (session.Manager.Busy: in a turn, or
// with a permission or question open), a plan running, a plan agent
// working. A plan needing attention, merged or drafting does not; the
// sessions' own cases are the session layer's (session.TestBusyRule).
func TestBusy(t *testing.T) {
	plan := func(id string, status koewire.PlanStatus) plans.Record {
		return plans.Record{Plan: koewire.Plan{ID: id, Status: status}}
	}
	for _, c := range []struct {
		name     string
		sessions session.Busy
		plans    []plans.Record
		agents   int
		idle     bool
		running  []string
	}{
		{name: "nothing", idle: true},
		{name: "plans that do not run", idle: true,
			plans: []plans.Record{plan("p1", koewire.PlanStatusMerged), plan("p2", koewire.PlanStatusNeedsAttention), plan("p3", koewire.PlanStatusDrafting)}},
		{name: "a turn", sessions: session.Busy{Turns: []string{"a"}}},
		{name: "a question or permission open", sessions: session.Busy{Requests: []string{"q"}}},
		{name: "plans running, sorted", running: []string{"p1", "p2"},
			plans: []plans.Record{plan("p2", koewire.PlanStatusRunning), plan("p1", koewire.PlanStatusRunning)}},
		{name: "a plan agent", agents: 1},
	} {
		b := busyFrom(c.sessions, c.plans, c.agents)
		if b.Idle() != c.idle || !slices.Equal(b.Turns, c.sessions.Turns) || !slices.Equal(b.Requests, c.sessions.Requests) ||
			!slices.Equal(b.Plans, c.running) || b.PlanAgents != c.agents {
			t.Errorf("%s: %+v (idle %v), want idle %v", c.name, b, b.Idle(), c.idle)
		}
	}
}
