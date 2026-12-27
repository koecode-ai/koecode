// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/service"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// fakeManager is a service.Manager that installs nothing: the tests start
// the engine themselves when they need one on the socket.
type fakeManager struct {
	kind      string
	avail     error
	status    service.Status
	result    service.InstallResult
	installed []service.Spec
	removed   bool
	// unit is the installed unit's mode, when hasUnit.
	unit    service.Mode
	hasUnit bool
	// queryErr is Installed's error.
	queryErr error
}

func (f *fakeManager) Kind() string                          { return f.kind }
func (f *fakeManager) Path() string                          { return "/fake/" + f.kind }
func (f *fakeManager) Available(context.Context) error       { return f.avail }
func (f *fakeManager) Status(context.Context) service.Status { return f.status }

func (f *fakeManager) Install(_ context.Context, spec service.Spec) (service.InstallResult, error) {
	if f.avail != nil {
		return f.result, f.avail
	}
	f.installed = append(f.installed, spec)
	return f.result, nil
}

func (f *fakeManager) Installed() (service.Mode, bool, error) {
	return f.unit, f.hasUnit, f.queryErr
}

func (f *fakeManager) Uninstall(context.Context) (bool, error) {
	if f.avail != nil {
		return false, f.avail
	}
	was := f.removed
	f.removed = false
	return was, nil
}

// useFakeService makes `koecode service` use m, as a normal user, with a
// short wait for the engine.
func useFakeService(t *testing.T, m *fakeManager) {
	t.Helper()
	saved := testHooks.service
	machine := machineServiceHooks()
	testHooks.service = &machine
	home := t.TempDir()
	testHooks.service.goos = "linux"
	testHooks.service.system = func() service.System {
		return service.System{Home: home, UID: 501, User: "koe", Getenv: func(k string) string {
			return map[string]string{"SHELL": "/bin/zsh", "XDG_STATE_HOME": "/xdg/state", "XDG_CONFIG_HOME": "rel"}[k]
		}}
	}
	testHooks.service.manager = func(service.System) (service.Manager, error) { return m, nil }
	testHooks.service.binary = func() (string, error) { return "/opt/koe/koecode", nil }
	testHooks.service.elevated = func() bool { return false }
	testHooks.service.answerTimeout = 500 * time.Millisecond
	testHooks.service.poll = 50 * time.Millisecond
	t.Cleanup(func() { testHooks.service = saved })
}

func TestServiceUsage(t *testing.T) {
	useFakeService(t, &fakeManager{kind: "systemd"})
	if code, _, _ := runCLI("service"); code != 2 {
		t.Errorf("no subcommand: code %d", code)
	}
	if code, _, _ := runCLI("service", "start"); code != 2 {
		t.Errorf("unknown subcommand: code %d", code)
	}
	// The help names install, --embedded and --exe.
	if code, out, _ := runCLI("service", "--help"); code != 0 || !strings.Contains(out, "service install") || !strings.Contains(out, "--embedded") || !strings.Contains(out, "--exe") {
		t.Errorf("help: code %d, %q", code, out)
	}
}

func TestServiceRefusesRoot(t *testing.T) {
	m := &fakeManager{kind: "systemd"}
	useFakeService(t, m)
	testHooks.service.elevated = func() bool { return true }
	for _, sub := range []string{"install", "uninstall"} {
		code, _, errOut := runCLI("service", sub)
		if code == 0 || !strings.Contains(errOut, "not root") {
			t.Errorf("%s as root: code %d, %q", sub, code, errOut)
		}
	}
	if len(m.installed) != 0 {
		t.Error("installed as root")
	}
}

// TestServiceInstallsElevatedOnWindows: on Windows an elevated process
// (a window opened as administrator, an administrator's SSH session, any
// with UAC off) is the user itself, not root: it installs the service and
// talks to its engine, which admits it, and removes it.
func TestServiceInstallsElevatedOnWindows(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	m := &fakeManager{kind: "schtasks", status: service.Status{Installed: true, Active: true, PID: os.Getpid()}}
	useFakeService(t, m)
	testHooks.service.goos = "windows"
	testHooks.service.elevated = func() bool { return true }
	code, out, errOut := r.cli(t, "service", "install", "--embedded", "--exe", testExe(t))
	if code != 0 || len(m.installed) != 1 || !strings.Contains(out, "Service installed") {
		t.Fatalf("install elevated: code %d, installed %d\n%s%s", code, len(m.installed), out, errOut)
	}
	m.removed = true
	if code, out, _ := runCLI("service", "uninstall"); code != 0 || !strings.Contains(out, "Service removed") {
		t.Errorf("uninstall elevated: code %d, %q", code, out)
	}
}

func TestServiceNoManager(t *testing.T) {
	m := &fakeManager{kind: "systemd", avail: &service.UnavailableError{Reason: service.NoSystemd, Detail: "Failed to connect to bus"}}
	useFakeService(t, m)
	// A short data folder: the engine's socket goes in it, and its path
	// must fit in the system's limit.
	code, _, errOut := runCLI("service", "install", "--data-dir", testutil.SocketDir(t))
	if code == 0 || !strings.Contains(errOut, "Failed to connect to bus") || !strings.Contains(errOut, "koecode serve") {
		t.Errorf("code %d, %q", code, errOut)
	}
	m.kind, m.avail = "launchd", &service.UnavailableError{Reason: service.NoGUISession, Detail: "Could not find domain"}
	code, _, errOut = runCLI("service", "install", "--data-dir", testutil.SocketDir(t))
	if code == 0 || !strings.Contains(errOut, "automatic login") {
		t.Errorf("launchd: code %d, %q", code, errOut)
	}
}

// TestServiceManualEngine: an engine started by hand on the same data is
// found, and nothing is installed.
func TestServiceManualEngine(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	m := &fakeManager{kind: "systemd"}
	useFakeService(t, m)
	code, _, errOut := r.cli(t, "service", "install")
	if code == 0 || !strings.Contains(errOut, "already running outside the service") {
		t.Errorf("code %d, %q", code, errOut)
	}
	if len(m.installed) != 0 {
		t.Error("installed next to a manual engine")
	}
	// The service runs another process than the one on the socket.
	m.status = service.Status{Installed: true, Active: true, PID: os.Getpid() + 1}
	if code, _, _ := r.cli(t, "service", "install"); code == 0 || len(m.installed) != 0 {
		t.Errorf("another process: code %d", code)
	}
}

// TestServiceReinstall: the engine on the socket is the service's, so a
// reinstall goes on and returns once it answers.
func TestServiceReinstall(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	m := &fakeManager{
		kind:   "systemd",
		status: service.Status{Installed: true, Active: true, PID: os.Getpid()},
		result: service.InstallResult{Linger: service.LingerFailed, LingerCommand: "sudo loginctl enable-linger koe"},
	}
	useFakeService(t, m)
	code, out, errOut := r.cli(t, "service", "install", "--listen", ":18765")
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "running as a service") || !strings.Contains(errOut, "sudo loginctl enable-linger koe") {
		t.Errorf("stdout %q\nstderr %q", out, errOut)
	}
	if len(m.installed) != 1 {
		t.Fatalf("installs %d", len(m.installed))
	}
	spec := m.installed[0]
	data, _ := filepath.Abs(r.data)
	sock, err := platform.LocalAddress(r.sock, "") // a pipe's name on Windows
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"--listen", ":18765"}, {"--data-dir", data}, {"--socket", sock}} {
		i := slices.Index(spec.Args, a[0])
		if i < 0 || i+1 >= len(spec.Args) || spec.Args[i+1] != a[1] {
			t.Errorf("args %v lack %v", spec.Args, a)
		}
	}
	if spec.Binary != "/opt/koe/koecode" || spec.LogDir != filepath.Join(data, LogsDir) {
		t.Errorf("spec %+v", spec)
	}
	env := spec.Env
	// "/xdg/state" is not absolute on Windows, which has no XDG folders.
	if env["HOME"] == "" || env["SHELL"] != "/bin/zsh" || runtime.GOOS != "windows" && env["XDG_STATE_HOME"] != "/xdg/state" {
		t.Errorf("env %v", env)
	}
	if _, ok := env["XDG_CONFIG_HOME"]; ok {
		t.Errorf("a relative XDG_CONFIG_HOME is passed: %v", env)
	}
}

// TestServiceNoAnswer: the service's engine never answers; install fails
// in time and says where to look.
func TestServiceNoAnswer(t *testing.T) {
	sock := filepath.Join(testutil.SocketDir(t), "engine.sock")
	for _, tc := range []struct{ kind, hint string }{
		{"systemd", "journalctl --user -u koecode"},
		{"launchd", "launchctl print gui/501/ai.koecode.standalone"},
	} {
		m := &fakeManager{kind: tc.kind, result: service.InstallResult{AppInstalled: tc.kind == "launchd"}}
		useFakeService(t, m)
		start := time.Now()
		code, _, errOut := runCLI("service", "install", "--data-dir", t.TempDir(), "--socket", sock)
		if code == 0 || !strings.Contains(errOut, tc.hint) || !strings.Contains(errOut, "does not answer") {
			t.Errorf("%s: code %d, %q", tc.kind, code, errOut)
		}
		if tc.kind == "launchd" && !strings.Contains(errOut, "KoeCode app is installed") {
			t.Errorf("no warning about the app: %q", errOut)
		}
		if d := time.Since(start); d > 10*time.Second {
			t.Errorf("waited %v", d)
		}
	}
}

func TestServiceUninstall(t *testing.T) {
	m := &fakeManager{kind: "systemd"}
	useFakeService(t, m)
	code, out, _ := runCLI("service", "uninstall")
	if code != 0 || !strings.Contains(out, "nothing to remove") {
		t.Errorf("nothing installed: code %d, %q", code, out)
	}
	m.removed = true
	code, out, _ = runCLI("service", "uninstall")
	if code != 0 || !strings.Contains(out, "Service removed") {
		t.Errorf("code %d, %q", code, out)
	}
	m.avail = errors.New("boom")
	if code, _, _ := runCLI("service", "uninstall"); code == 0 {
		t.Error("a failed uninstall returned 0")
	}
}

// TestServiceStatus: status says what doctor says and exits 0 only while
// the service runs (3 otherwise, as systemctl does).
func TestServiceStatus(t *testing.T) {
	m := &fakeManager{kind: "systemd"}
	useFakeService(t, m)
	for _, tc := range []struct {
		st   service.Status
		code int
		want string
	}{
		{service.Status{}, exitServiceStopped, "not installed"},
		{service.Status{Installed: true}, exitServiceStopped, "installed but stopped (/fake/systemd)"},
		{service.Status{Installed: true, Active: true}, 0, "installed and running (/fake/systemd)"},
		{service.Status{Err: errors.New("Access is denied.")}, exitServiceUnknown, "unknown: whether it is installed could not be read (/fake/systemd): Access is denied."},
		{service.Status{Active: true, Err: errors.New("Access is denied.")}, 0, "installed and running (/fake/systemd)"},
	} {
		m.status = tc.st
		code, out, _ := runCLI("service", "status")
		if code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%+v: code %d, %q; want %d, %q", tc.st, code, out, tc.code, tc.want)
		}
	}
	if code, _, _ := runCLI("service", "status", "extra"); code != 2 {
		t.Errorf("an extra argument: code %d", code)
	}
}

// useRecordingSystemd makes `koecode service` use the real systemd manager
// in a temporary home, with a systemctl that answers nothing and records
// its calls.
func useRecordingSystemd(t *testing.T) (service.Manager, *[]string) {
	t.Helper()
	useFakeService(t, &fakeManager{kind: "systemd"})
	calls := new([]string)
	sys := service.System{
		Home: t.TempDir(), User: "koe", UID: 501,
		Getenv:   func(string) string { return "" },
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			*calls = append(*calls, name+" "+strings.Join(args, " "))
			return "", nil
		},
		Exists: func(string) bool { return false },
		Wait:   func(time.Duration) {},
	}
	m := service.NewSystemd(sys)
	testHooks.service.system = func() service.System { return sys }
	testHooks.service.manager = func(service.System) (service.Manager, error) { return m, nil }
	return m, calls
}

// testExe is an executable file standing for the app's koecode binary.
func testExe(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), testbin.ExeName("koecode"))
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// appServiceSystems are the systems with a service for the app's engine:
// the system `koecode service` behaves as, and its manager's kind.
var appServiceSystems = []struct{ goos, kind string }{{"linux", "systemd"}, {"windows", "schtasks"}}

// TestServiceInstallEmbedded: the app's unit or task runs the binary of
// --exe as the app's engine, with --listen only when given (the engine's
// default address otherwise), and the command waits for the engine on the
// socket.
func TestServiceInstallEmbedded(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	for _, sys := range appServiceSystems {
		t.Run(sys.goos, func(t *testing.T) { testServiceInstallEmbedded(t, r, sys.goos, sys.kind) })
	}
}

func testServiceInstallEmbedded(t *testing.T, r *serveRun, goos, kind string) {
	m := &fakeManager{
		kind:   kind,
		status: service.Status{Installed: true, Active: true, PID: os.Getpid()},
		// Never shown with --embedded.
		result: service.InstallResult{AppInstalled: true},
	}
	useFakeService(t, m)
	testHooks.service.goos = goos
	exe := testExe(t)
	code, out, errOut := r.cli(t, "service", "install", "--embedded", "--exe", exe)
	if code != 0 {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out, "Service installed") || !strings.Contains(out, "running as a service") || strings.Contains(out, "Replacing") {
		t.Errorf("stdout %q", out)
	}
	if strings.Contains(errOut, "KoeCode app is installed") || strings.Contains(errOut, "linger") {
		t.Errorf("stderr %q", errOut)
	}
	if len(m.installed) != 1 {
		t.Fatalf("installs %d", len(m.installed))
	}
	spec := m.installed[0]
	if spec.Mode != service.ModeApp || spec.Binary != exe {
		t.Errorf("spec %+v", spec)
	}
	data, _ := filepath.Abs(r.data)
	sock, err := platform.LocalAddress(r.sock, "") // a pipe's name on Windows
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"--data-dir", data}, {"--socket", sock}} {
		i := slices.Index(spec.Args, a[0])
		if i < 0 || i+1 >= len(spec.Args) || spec.Args[i+1] != a[1] {
			t.Errorf("args %v lack %v", spec.Args, a)
		}
	}
	// No address of the app's: the engine's default, opened only with the
	// user's setting of connections from the local network on.
	if slices.Contains(spec.Args, "--listen") {
		t.Errorf("args %v give an address", spec.Args)
	}

	// An explicit --listen is kept.
	if code, _, _ := r.cli(t, "service", "install", "--embedded", "--exe", exe, "--listen", "127.0.0.1:18799"); code != 0 {
		t.Fatalf("code %d", code)
	}
	if args := m.installed[1].Args; !slices.Contains(args, "127.0.0.1:18799") || slices.Contains(args, DefaultListen) {
		t.Errorf("args %v", args)
	}

	// The same unit, already running: it says so.
	m.result = service.InstallResult{Unchanged: true}
	if code, out, _ := r.cli(t, "service", "install", "--embedded", "--exe", exe); code != 0 || !strings.Contains(out, "unchanged") {
		t.Errorf("unchanged: code %d, %q", code, out)
	}
}

// TestServiceInstallEmbeddedReplacesHeadless: the app's unit or task
// replaces the headless engine's and says so.
func TestServiceInstallEmbeddedReplacesHeadless(t *testing.T) {
	r := startServe(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}})
	for _, sys := range appServiceSystems {
		m := &fakeManager{
			kind:    sys.kind,
			status:  service.Status{Installed: true, Active: true, PID: os.Getpid()},
			unit:    service.ModeHeadless,
			hasUnit: true,
		}
		useFakeService(t, m)
		testHooks.service.goos = sys.goos
		code, out, errOut := r.cli(t, "service", "install", "--embedded", "--exe", testExe(t))
		if code != 0 || !strings.Contains(out, "Replacing the headless engine's service") {
			t.Fatalf("%s: code %d\n%s%s", sys.goos, code, out, errOut)
		}
		if len(m.installed) != 1 || m.installed[0].Mode != service.ModeApp {
			t.Errorf("%s: installed %+v", sys.goos, m.installed)
		}
	}
}

// TestServiceInstallOverAppUnit: the headless engine does not replace the
// app's unit or task, and names the command that removes it.
func TestServiceInstallOverAppUnit(t *testing.T) {
	for _, sys := range appServiceSystems {
		m := &fakeManager{kind: sys.kind, unit: service.ModeApp, hasUnit: true}
		useFakeService(t, m)
		testHooks.service.goos = sys.goos
		sock := filepath.Join(testutil.SocketDir(t), "engine.sock")
		code, _, errOut := runCLI("service", "install", "--data-dir", t.TempDir(), "--socket", sock)
		if code == 0 || !strings.Contains(errOut, "KoeCode desktop app") || !strings.Contains(errOut, "koecode service uninstall") {
			t.Errorf("%s: code %d, %q", sys.goos, code, errOut)
		}
		if len(m.installed) != 0 {
			t.Errorf("%s: the headless engine replaced the app's service", sys.goos)
		}
	}
}

// TestServiceInstallOverAppTask: with the real scheduled task manager, the
// app's task is told from its action, and the headless install refuses to
// replace it before it runs schtasks.
func TestServiceInstallOverAppTask(t *testing.T) {
	useFakeService(t, &fakeManager{kind: "schtasks"})
	testHooks.service.goos = "windows"
	var calls []string
	sys := service.System{
		User: `DEMO-PC\koe`, SID: "S-1-5-21-1-2-3-1001",
		Getenv:   func(string) string { return "" },
		LookPath: func(name string) (string, error) { return `C:\Windows\System32\` + name + ".exe", nil },
		Run: func(_ context.Context, name string, args ...string) (string, error) {
			calls = append(calls, name+" "+strings.Join(args, " "))
			return "", nil
		},
		ReadTask: func(path string) (platform.ScheduledTask, bool, error) {
			if path != `\KoeCode\Engine (koe)` {
				t.Errorf("ReadTask(%s)", path)
			}
			return platform.ScheduledTask{Command: `C:\Users\koe\AppData\Local\KoeCode\koecode.exe`, Arguments: `service run --embedded --listen :8765`}, true, nil
		},
		Wait: func(time.Duration) {},
	}
	testHooks.service.system = func() service.System { return sys }
	testHooks.service.manager = func(s service.System) (service.Manager, error) { return service.NewSchtasks(s), nil }
	sock := filepath.Join(testutil.SocketDir(t), "engine.sock")
	code, _, errOut := runCLI("service", "install", "--data-dir", t.TempDir(), "--socket", sock)
	if code == 0 || !strings.Contains(errOut, `the KoeCode desktop app (\KoeCode\Engine (koe))`) || !strings.Contains(errOut, "koecode service uninstall") {
		t.Errorf("code %d, %q", code, errOut)
	}
	if len(calls) != 0 {
		t.Errorf("ran %v", calls)
	}
}

// TestServiceInstallEmbeddedOnMac: on macOS the app starts its own engine.
func TestServiceInstallEmbeddedOnMac(t *testing.T) {
	m := &fakeManager{kind: "launchd"}
	useFakeService(t, m)
	testHooks.service.goos = "darwin"
	for _, args := range [][]string{
		{"service", "install", "--embedded"},
		{"service", "install", "--embedded", "--exe", testExe(t)},
	} {
		code, _, errOut := runCLI(append(args, "--data-dir", t.TempDir())...)
		if code == 0 || !strings.Contains(errOut, "on the Mac the KoeCode app starts its own engine") {
			t.Errorf("%v: code %d, %q", args, code, errOut)
		}
	}
	if len(m.installed) != 0 {
		t.Error("installed on macOS")
	}
}

// TestServiceRunFlags: `service run` takes the flags of the engine it
// supervises and --embedded, and nothing else.
func TestServiceRunFlags(t *testing.T) {
	useFakeService(t, &fakeManager{kind: "schtasks"})
	for _, args := range [][]string{{"--bogus"}, {"extra"}, {"--embedded=maybe"}, {"--embedded", "extra"}} {
		if code, _, _ := runCLI(append([]string{"service", "run"}, args...)...); code != 2 {
			t.Errorf("service run %v: code %d", args, code)
		}
	}
	_, out, errOut := runCLI("service", "run", "--help")
	for _, flag := range []string{"-embedded", "-listen", "-data-dir", "-socket"} {
		if !strings.Contains(out+errOut, flag) {
			t.Errorf("service run --help lacks %s:\n%s%s", flag, out, errOut)
		}
	}
}

// TestServiceInstallBadExe: a relative, missing, non-file or non-executable
// --exe fails before anything is run or written, with the real systemd
// manager and a systemctl that records its calls.
func TestServiceInstallBadExe(t *testing.T) {
	dir := t.TempDir()
	notExec := filepath.Join(dir, "koecode-plain")
	if err := os.WriteFile(notExec, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, calls := useRecordingSystemd(t)
	for _, tc := range []struct{ exe, want string }{
		{"koecode", "absolute path"},
		{"./bin/koecode", "absolute path"},
		{filepath.Join(dir, "missing"), "does not exist"},
		{dir, "is not a file"},
		{notExec, "is not executable"},
	} {
		code, _, errOut := runCLI("service", "install", "--embedded", "--exe", tc.exe, "--data-dir", t.TempDir())
		if code == 0 || !strings.Contains(errOut, tc.want) {
			t.Errorf("--exe %s: code %d, %q", tc.exe, code, errOut)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("a bad --exe ran %v", *calls)
	}
	if _, err := os.Stat(filepath.Dir(m.Path())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a bad --exe wrote the unit folder: %v", err)
	}
}

// TestServiceUninstallAppUnit: uninstall removes the app's unit as
// it removes the headless one, with the real systemd manager.
func TestServiceUninstallAppUnit(t *testing.T) {
	m, calls := useRecordingSystemd(t)
	if _, err := m.Install(context.Background(), service.Spec{Mode: service.ModeApp, Binary: "/opt/koecode"}); err != nil {
		t.Fatal(err)
	}
	if mode, ok, err := m.Installed(); !ok || err != nil || mode != service.ModeApp {
		t.Fatalf("installed %v %v", mode, ok)
	}
	code, out, errOut := runCLI("service", "uninstall")
	if code != 0 || !strings.Contains(out, "Service removed") {
		t.Fatalf("code %d\n%s%s", code, out, errOut)
	}
	if _, ok, err := m.Installed(); ok || err != nil || !slices.Contains(*calls, "systemctl --user disable --now koecode.service") {
		t.Errorf("app unit not removed; calls %v", *calls)
	}
}
