// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// serve --embedded off macOS. The engine of the desktop app listens on TCP
// from the start, with its own identity, on --listen or DefaultListen, and
// never waits for a hand-over, which is only the Mac app's
// (--handover-listen fails).

// The package's tests run as on macOS on every system (the CI runs them on
// Linux too): the tests of the Mac app's hand-over (serve_handover_test.go,
// serve_tcp_test.go) keep testing it there. A test of another system asks
// for it with onSystem.
func init() { serveSystem = handoverSystem }

// onSystem makes serve behave as on system (a runtime.GOOS) until the test
// ends. The package's tests do not run in parallel.
func onSystem(t *testing.T, system string) {
	t.Helper()
	prev := serveSystem
	serveSystem = system
	t.Cleanup(func() { serveSystem = prev })
}

// TestEmbeddedOffMacTCPPlan: on Linux and Windows, --embedded opens TCP at
// once, on --listen or DefaultListen, or not at all with --listen none; on
// macOS it still waits for the hand-over. The plan follows the system the
// flags were read on.
func TestEmbeddedOffMacTCPPlan(t *testing.T) {
	cases := []struct {
		system string
		args   []string
		mode   tcpMode
		addr   string
	}{
		{"linux", []string{"--embedded"}, tcpImmediate, DefaultListen},
		{"linux", []string{"--embedded", "--listen", "127.0.0.1:0"}, tcpImmediate, "127.0.0.1:0"},
		{"linux", []string{"--embedded", "--listen", "none"}, tcpNone, ""},
		{"linux", nil, tcpImmediate, DefaultListen},
		{"windows", []string{"--embedded"}, tcpImmediate, DefaultListen},
		{"darwin", []string{"--embedded"}, tcpDeferred, DefaultListen},
		{"darwin", []string{"--embedded", "--listen", "127.0.0.1:0"}, tcpImmediate, "127.0.0.1:0"},
	}
	for _, c := range cases {
		onSystem(t, c.system)
		var errb bytes.Buffer
		o, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, c.args)
		if err != nil {
			t.Fatalf("%s %v: %v", c.system, c.args, err)
		}
		if mode, addr := o.tcpPlan(); mode != c.mode || addr != c.addr {
			t.Errorf("%s %v: plan %d %q, want %d %q", c.system, c.args, mode, addr, c.mode, c.addr)
		}
		// The system is the flags' own: tcpPlanOn gives the same plan.
		if mode, addr := o.tcpPlanOn(c.system); mode != c.mode || addr != c.addr {
			t.Errorf("%s %v: tcpPlanOn %d %q, want %d %q", c.system, c.args, mode, addr, c.mode, c.addr)
		}
	}

	// The same flags read on macOS, planned for Linux, do not defer.
	onSystem(t, "darwin")
	var errb bytes.Buffer
	o, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, []string{"--embedded"})
	if err != nil {
		t.Fatal(err)
	}
	if mode, addr := o.tcpPlanOn("linux"); mode != tcpImmediate || addr != DefaultListen {
		t.Errorf("--embedded planned for linux: %d %q, want immediate on %q", mode, addr, DefaultListen)
	}
}

// TestEmbeddedOffMacRejectsHandoverListen: off macOS, --handover-listen
// given by hand fails when the flags are read, with an error that says the
// hand-over is the Mac app's, also with its default value; on macOS it is
// still accepted.
func TestEmbeddedOffMacRejectsHandoverListen(t *testing.T) {
	for _, system := range []string{"linux", "windows"} {
		onSystem(t, system)
		for _, args := range [][]string{
			{"--embedded", "--handover-listen", "127.0.0.1:9"},
			{"--embedded", "--handover-listen", DefaultListen},
			{"--embedded", "--handover-listen", "none"},
			{"--handover-listen", "127.0.0.1:9"},
		} {
			var errb bytes.Buffer
			_, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, args)
			if err == nil || !strings.Contains(err.Error(), "only for the Mac app") {
				t.Errorf("%s %v: %v, want the hand-over is only for the Mac app", system, args, err)
			}
			if !strings.Contains(errb.String(), "only for the Mac app") {
				t.Errorf("%s %v: stderr %q does not say why", system, args, errb.String())
			}
		}
	}
	onSystem(t, "darwin")
	var errb bytes.Buffer
	if _, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, []string{"--embedded", "--handover-listen", "127.0.0.1:9"}); err != nil {
		t.Errorf("darwin --handover-listen: %v", err)
	}

	// serve itself ends at once with the error, before it opens anything.
	onSystem(t, "linux")
	var out bytes.Buffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &out}
	if code := dispatch(env, []string{"serve", "--data-dir", t.TempDir(), "--embedded", "--handover-listen", "127.0.0.1:9"}); code == 0 {
		t.Errorf("serve --embedded --handover-listen on linux ended with 0:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "only for the Mac app") {
		t.Errorf("serve --embedded --handover-listen on linux: %q does not say why", out.String())
	}
}

// TestEmbeddedOffMacListensAtStart: on Linux, serve --embedded --listen
// 127.0.0.1:<port> on a temporary --data-dir listens on TCP from the start
// with its own identity (the engine_id of its certificate), without
// identity.import, and engine.tcp_status says so.
func TestEmbeddedOffMacListensAtStart(t *testing.T) {
	onSystem(t, "linux")
	addr := freeTCPAddr(t)
	wantLoopback(t, addr)
	r := startHandover(t, t.TempDir(), []string{"--embedded", "--listen", addr})
	if r.engine.tcpAddr != addr {
		t.Fatalf("linux --embedded --listen %s: TCP on %q", addr, r.engine.tcpAddr)
	}
	wantTCP(t, "linux --embedded --listen", r.tcpStatus(t), koewire.TcpStateListening, addr)
	if !bytes.Equal(peerDER(t, addr), r.engine.id.CertificateDER()) {
		t.Error("linux --embedded --listen: not the engine's own certificate")
	}
	if r.engine.handover.Imported() {
		t.Error("linux --embedded --listen: the engine holds an imported identity")
	}
	r.stopServe(t)
	log, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(log), "waiting for the Mac app's identity") {
		t.Errorf("linux --embedded waits for the hand-over:\n%s", log)
	}
}

// TestEmbeddedOffMacUpdaterOff: on Linux, the engine of the desktop app
// (serve --embedded, a binary outside any .app) leaves its updates to the
// app: engine.update_status says disabled managed_by_app, as on the Mac,
// and engine.log says the desktop app updates it, not the Mac app.
func TestEmbeddedOffMacUpdaterOff(t *testing.T) {
	onSystem(t, "linux")
	exe := filepath.Join(t.TempDir(), "koecode")
	if err := os.WriteFile(exe, []byte("binary 1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.update = &updateHooks{exe: exe, version: "1.0.0", deadline: time.Hour, exit: func(int) { t.Error("exit called") }}
	}, []string{"--embedded"})
	if k := updater.KindOf(r.engine.updateOff); k != updater.ErrManagedByApp {
		t.Errorf("updateOff = %v (%v), want managed_by_app", r.engine.updateOff, k)
	}
	st := updateStatus(t, r.dialLocal(t, ""))
	if st.Disabled == nil || *st.Disabled != koewire.EngineUpdateDisabledManagedByApp {
		t.Errorf("engine.update_status: %s, want disabled managed_by_app", mustJSON(t, st))
	}
	r.stopServe(t)
	log, err := os.ReadFile(r.engine.logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "update: disabled, the desktop app updates this engine") || strings.Contains(string(log), "Mac app updates") {
		t.Errorf("engine.log does not say the desktop app updates the engine:\n%s", log)
	}
}

// TestScanServeFlags: the scan of serve's flags before they are parsed
// skips the values of the flags that take one, so that --embedded turns
// the updater off wherever it comes (the unit of the desktop app may put
// it after --data-dir or --listen).
func TestScanServeFlags(t *testing.T) {
	for _, c := range []struct {
		args     []string
		embedded bool
		dataDir  string
	}{
		{[]string{"--embedded", "--listen", "127.0.0.1:9"}, true, ""},
		{[]string{"--data-dir", "/d", "--embedded"}, true, "/d"},
		{[]string{"--listen", "127.0.0.1:9", "--debug", "--data-dir=/d", "--embedded"}, true, "/d"},
		{[]string{"-socket", "/s", "-embedded=true", "-data-dir", "/d"}, true, "/d"},
		{[]string{"--embedded=false", "--data-dir", "/d"}, false, "/d"},
		{[]string{"--name", "--embedded"}, false, ""},
		{[]string{"--data-dir", "/d", "extra", "--embedded"}, false, "/d"},
		{[]string{"--", "--embedded"}, false, ""},
	} {
		if got := scanBoolFlag(c.args, "embedded"); got != c.embedded {
			t.Errorf("%v: embedded %v, want %v", c.args, got, c.embedded)
		}
		if got := scanFlag(c.args, "data-dir"); got != c.dataDir {
			t.Errorf("%v: data-dir %q, want %q", c.args, got, c.dataDir)
		}
		// The scan reads what the flag package reads.
		var errb bytes.Buffer
		if o, err := parseServeFlags(&cliEnv{hooks: testHooks, stderr: &errb}, c.args); err == nil && (o.embedded != c.embedded || o.dataDir != c.dataDir) {
			t.Errorf("%v: parsed embedded %v data-dir %q, scanned %v %q", c.args, o.embedded, o.dataDir, c.embedded, c.dataDir)
		}
	}
}
