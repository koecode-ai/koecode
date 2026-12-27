// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"context"
	"encoding/xml"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/platform"
)

// fakeTools plays systemctl, loginctl and launchctl: answer gives the
// output and error of each command line; calls records them.
type fakeTools struct {
	calls  []string
	answer func(line string) (string, error)
}

func (f *fakeTools) run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.Join(append([]string{name}, args...), " ")
	f.calls = append(f.calls, line)
	if f.answer != nil {
		return f.answer(line)
	}
	return "", nil
}

func (f *fakeTools) called(line string) bool { return slices.Contains(f.calls, line) }

var errExit = errors.New("exit status 1")

// unixPathsOnly skips a test of the paths of systemd or launchd, which run
// only on Linux and macOS, where the system's paths are Unix's.
func unixPathsOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("systemd and launchd run only on Linux and macOS: their paths are Unix paths")
	}
}

func testSystem(t *testing.T, f *fakeTools, env map[string]string) System {
	t.Helper()
	return System{
		Home:     t.TempDir(),
		Getenv:   func(k string) string { return env[k] },
		User:     "koe",
		UID:      501,
		Run:      f.run,
		LookPath: func(name string) (string, error) { return "/usr/bin/" + name, nil },
		Exists:   func(string) bool { return false },
		Wait:     func(time.Duration) {},
	}
}

var testSpec = Spec{
	Binary: "/home/koe/.local/bin/koecode",
	Args:   []string{"--listen", ":18765"},
	Env:    map[string]string{"HOME": "/home/koe", "XDG_STATE_HOME": "/srv/state", "LANG": "es_ES.UTF-8"},
	LogDir: "/home/koe/.local/state/koecode/logs",
}

func TestUnitContent(t *testing.T) {
	u := Unit(testSpec)
	for _, want := range []string{
		"[Unit]\nDescription=KoeCode engine\nAfter=network-online.target\nStartLimitIntervalSec=0\n",
		"ExecStart=/home/koe/.local/bin/koecode serve --listen :18765\n",
		"Environment=\"HOME=/home/koe\"\n",
		"Environment=\"LANG=es_ES.UTF-8\"\n",
		"Environment=\"XDG_STATE_HOME=/srv/state\"\n",
		"Restart=always\nRestartSec=2\nKillMode=mixed\n",
		"[Install]\nWantedBy=default.target\n",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
}

// TestUnitContentApp: the app's unit runs `serve --embedded`, restarts
// only on a failure and keeps the rest of the headless unit.
func TestUnitContentApp(t *testing.T) {
	spec := testSpec
	spec.Mode = ModeApp
	u := Unit(spec)
	for _, want := range []string{
		"[Unit]\nDescription=KoeCode engine\nAfter=network-online.target\nStartLimitIntervalSec=0\n",
		"ExecStart=/home/koe/.local/bin/koecode serve --embedded --listen :18765\n",
		"Environment=\"HOME=/home/koe\"\n",
		"Environment=\"" + SupervisedEnv + "=" + Label + "\"\n",
		"Restart=on-failure\nRestartSec=2\nKillMode=mixed\n",
		"[Install]\nWantedBy=default.target\n",
	} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
	if strings.Contains(u, "Restart=always") {
		t.Errorf("the app's unit restarts always:\n%s", u)
	}
	// Only those two lines differ from the headless unit.
	headless := strings.Split(Unit(testSpec), "\n")
	app := strings.Split(u, "\n")
	if len(headless) != len(app) {
		t.Fatalf("%d lines, headless %d", len(app), len(headless))
	}
	var diff []string
	for i := range app {
		if app[i] != headless[i] {
			diff = append(diff, app[i])
		}
	}
	if len(diff) != 2 {
		t.Errorf("lines that differ from the headless unit: %q", diff)
	}
}

func TestIsAppCommand(t *testing.T) {
	for _, c := range []struct {
		words []string
		want  bool
	}{
		{[]string{"/opt/koecode", "serve", "--embedded", "--listen", ":1"}, true},
		{[]string{"/opt/koecode", "serve", "--data-dir", "/d", "--embedded"}, true},
		{[]string{"/opt/koecode", "serve", "--embedded=true"}, true},
		{[]string{"/opt/koecode", "serve", "-embedded"}, true},
		{[]string{"/opt/koecode", "serve", "--listen", ":1"}, false},
		{[]string{"/opt/koecode", "serve", "--embedded=false"}, false},
		{[]string{"/opt/koecode", "--embedded", "serve"}, false},
		{[]string{"serve", "--embedded"}, false},
		{nil, false},
		// The Windows task's supervisor.
		{[]string{`C:\k\koecode.exe`, "service", "run", "--embedded", "--listen", ":1"}, true},
		{[]string{`C:\k\koecode.exe`, "service", "run", "--listen", ":1", "--embedded=true"}, true},
		{[]string{`C:\k\koecode.exe`, "service", "run", "--listen", ":1"}, false},
		{[]string{`C:\k\koecode.exe`, "service", "run", "--", "--embedded"}, false},
		{[]string{`C:\k\koecode.exe`, "service", "--embedded", "run"}, false},
		{[]string{`C:\k\koecode.exe`, "service"}, false},
		{[]string{"service", "run", "--embedded"}, false},
	} {
		if got := IsAppCommand(c.words); got != c.want {
			t.Errorf("IsAppCommand(%q) = %v, want %v", c.words, got, c.want)
		}
	}
}

func TestSystemdWords(t *testing.T) {
	spec := Spec{Mode: ModeApp, Binary: "/home/a b/koecode", Args: []string{"--data-dir", `/d "x"`}}
	u := Unit(spec)
	_, line, _ := strings.Cut(u, "ExecStart=")
	line, _, _ = strings.Cut(line, "\n")
	got := systemdWords(line)
	want := []string{"/home/a b/koecode", "serve", "--embedded", "--data-dir", `/d "x"`}
	if !slices.Equal(got, want) {
		t.Errorf("words %q, want %q", got, want)
	}
}

func TestUnitQuoting(t *testing.T) {
	u := Unit(Spec{Binary: "/home/a b/100%/koecode", Env: map[string]string{"HOME": `/home/a "b"`}})
	if !strings.Contains(u, `ExecStart="/home/a b/100%%/koecode" serve`) {
		t.Errorf("binary not quoted:\n%s", u)
	}
	if !strings.Contains(u, `Environment="HOME=/home/a \"b\""`) {
		t.Errorf("environment not quoted:\n%s", u)
	}
	if got := systemdWord("$x"); got != `"$$x"` {
		t.Errorf("systemdWord($x) = %s", got)
	}
}

func TestSystemdPath(t *testing.T) {
	unixPathsOnly(t)
	f := &fakeTools{}
	sys := testSystem(t, f, nil)
	if got, want := NewSystemd(sys).Path(), filepath.Join(sys.Home, ".config/systemd/user/koecode.service"); got != want {
		t.Errorf("path %s, want %s", got, want)
	}
	sys.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return "/xdg"
		}
		return ""
	}
	if got := NewSystemd(sys).Path(); got != "/xdg/systemd/user/koecode.service" {
		t.Errorf("XDG path %s", got)
	}
	sys.Getenv = func(string) string { return "relative" }
	if got := NewSystemd(sys).Path(); !strings.HasPrefix(got, sys.Home) {
		t.Errorf("a relative XDG_CONFIG_HOME is ignored, got %s", got)
	}
}

func TestSystemdInstall(t *testing.T) {
	f := &fakeTools{answer: func(line string) (string, error) {
		if line == "loginctl show-user koe -p Linger --value" {
			return "no\n", nil
		}
		return "", nil
	}}
	m := NewSystemd(testSystem(t, f, nil))
	res, err := m.Install(context.Background(), testSpec)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(m.Path())
	if err != nil || string(data) != Unit(testSpec) {
		t.Fatalf("unit file %q, %v", data, err)
	}
	for _, want := range []string{
		"systemctl --user show-environment",
		"systemctl --user daemon-reload",
		"systemctl --user enable koecode.service",
		"systemctl --user restart koecode.service",
		"loginctl enable-linger koe",
	} {
		if !f.called(want) {
			t.Errorf("%q not run; calls %v", want, f.calls)
		}
	}
	if res.Linger != LingerEnabled {
		t.Errorf("linger %v, want enabled", res.Linger)
	}

	// Again, with linger on: one unit, the new content, a restart, and
	// linger not touched.
	f.calls = nil
	f.answer = func(line string) (string, error) {
		if strings.HasPrefix(line, "loginctl show-user") {
			return "yes", nil
		}
		return "", nil
	}
	spec := testSpec
	spec.Args = nil
	if res, err = m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if res.Linger != LingerAlready || f.called("loginctl enable-linger koe") {
		t.Errorf("linger %v, calls %v", res.Linger, f.calls)
	}
	if !f.called("systemctl --user restart koecode.service") {
		t.Errorf("no restart on reinstall: %v", f.calls)
	}
	entries, _ := os.ReadDir(filepath.Dir(m.Path()))
	if len(entries) != 1 {
		t.Errorf("unit folder has %d files, want 1", len(entries))
	}
	data, _ = os.ReadFile(m.Path())
	if strings.Contains(string(data), "--listen") {
		t.Errorf("reinstall kept the old unit:\n%s", data)
	}
}

// activeTools plays systemctl with the unit running, and records linger.
func activeTools() *fakeTools {
	return &fakeTools{answer: func(line string) (string, error) {
		switch {
		case strings.HasPrefix(line, "systemctl --user show koecode.service"):
			return "ActiveState=active\nMainPID=4242\n", nil
		case strings.HasPrefix(line, "loginctl show-user"):
			return "no", nil
		}
		return "", nil
	}}
}

// TestSystemdInstallApp: the app's unit does not touch linger, and
// installing it twice with the same content and the engine running writes
// nothing and restarts nothing.
func TestSystemdInstallApp(t *testing.T) {
	f := activeTools()
	m := NewSystemd(testSystem(t, f, nil))
	spec := testSpec
	spec.Mode = ModeApp
	res, err := m.Install(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(m.Path()); err != nil || string(data) != Unit(spec) {
		t.Fatalf("unit file %q, %v", data, err)
	}
	if res.Unchanged || res.Linger != LingerNotApplicable || res.LingerCommand != "" {
		t.Errorf("first install: %+v", res)
	}
	for _, want := range []string{"systemctl --user daemon-reload", "systemctl --user enable koecode.service", "systemctl --user restart koecode.service"} {
		if !f.called(want) {
			t.Errorf("%q not run; calls %v", want, f.calls)
		}
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "loginctl") {
			t.Errorf("the app's unit touched linger: %s", c)
		}
	}
	if mode, ok, err := m.Installed(); err != nil || !ok || mode != ModeApp {
		t.Errorf("installed %v %v, want the app's", mode, ok)
	}

	// Again, the same unit and the engine running: no write, no restart.
	info, _ := os.Stat(m.Path())
	f.calls = nil
	if res, err = m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !res.Unchanged {
		t.Errorf("second install: %+v", res)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "restart") || strings.Contains(c, "stop") || strings.HasPrefix(c, "loginctl") {
			t.Errorf("the second install ran %q; calls %v", c, f.calls)
		}
	}
	if after, _ := os.Stat(m.Path()); !after.ModTime().Equal(info.ModTime()) || !os.SameFile(info, after) {
		t.Error("the second install rewrote the unit")
	}

	// Opened from another place (a terminal with its own PATH and language):
	// the engine and its sessions go on, and its next start has them.
	moved := spec
	moved.Env = maps.Clone(spec.Env)
	moved.Env["PATH"], moved.Env["LANG"], moved.Env["SHELL"] = "/venv/bin:/usr/bin", "en_US.UTF-8", "/bin/zsh"
	f.calls = nil
	if res, err = m.Install(context.Background(), moved); err != nil || !res.Unchanged {
		t.Fatalf("another PATH: %+v, %v", res, err)
	}
	if f.called("systemctl --user restart koecode.service") || !f.called("systemctl --user daemon-reload") {
		t.Errorf("another PATH: calls %v, want a reload and no restart", f.calls)
	}
	if data, _ := os.ReadFile(m.Path()); string(data) != Unit(moved) {
		t.Errorf("the next start does not get the new PATH:\n%s", data)
	}
	// Another data folder is another engine's.
	moved.Env["XDG_STATE_HOME"] = "/data"
	f.calls = nil
	if res, err = m.Install(context.Background(), moved); err != nil || res.Unchanged || !f.called("systemctl --user restart koecode.service") {
		t.Fatalf("another data folder: %+v, %v; calls %v", res, err, f.calls)
	}
	if _, err = m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}

	// The same unit but the engine stopped: it is started.
	f.answer = func(line string) (string, error) {
		if strings.HasPrefix(line, "systemctl --user show koecode.service") {
			return "ActiveState=inactive\nMainPID=0\n", nil
		}
		return "", nil
	}
	f.calls = nil
	if res, err = m.Install(context.Background(), spec); err != nil || res.Unchanged {
		t.Fatalf("stopped: %+v, %v", res, err)
	}
	if !f.called("systemctl --user restart koecode.service") {
		t.Errorf("a stopped engine not started: %v", f.calls)
	}

	// Another content: rewritten and restarted.
	f.answer = activeTools().answer
	f.calls = nil
	spec.Args = []string{"--listen", ":18766"}
	if res, err = m.Install(context.Background(), spec); err != nil || res.Unchanged {
		t.Fatalf("changed: %+v, %v", res, err)
	}
	if !f.called("systemctl --user restart koecode.service") {
		t.Errorf("a changed unit not restarted: %v", f.calls)
	}
	if data, _ := os.ReadFile(m.Path()); !strings.Contains(string(data), ":18766") {
		t.Errorf("changed unit not written:\n%s", data)
	}
}

// TestSystemdInstalledMode: the unit's kind is read from its ExecStart, so
// a headless unit written before the app's existed is recognised too.
func TestSystemdInstalledMode(t *testing.T) {
	f := activeTools()
	m := NewSystemd(testSystem(t, f, nil))
	if _, ok, err := m.Installed(); ok || err != nil {
		t.Error("installed before any install")
	}
	if _, err := m.Install(context.Background(), testSpec); err != nil {
		t.Fatal(err)
	}
	if mode, ok, err := m.Installed(); err != nil || !ok || mode != ModeHeadless {
		t.Errorf("installed %v %v, want headless", mode, ok)
	}
	// Headless reinstalled always restarts, even unchanged.
	f.calls = nil
	if res, err := m.Install(context.Background(), testSpec); err != nil || res.Unchanged || !f.called("systemctl --user restart koecode.service") {
		t.Errorf("headless reinstall: %+v, %v, calls %v", res, err, f.calls)
	}
	// From headless to the app's: rewritten and restarted.
	spec := testSpec
	spec.Mode = ModeApp
	f.calls = nil
	if res, err := m.Install(context.Background(), spec); err != nil || res.Unchanged || !f.called("systemctl --user restart koecode.service") {
		t.Errorf("to the app's: %+v, %v, calls %v", res, err, f.calls)
	}
	if mode, _, _ := m.Installed(); mode != ModeApp {
		t.Errorf("mode %v after the app's install", mode)
	}
	// A unit with --embedded somewhere after serve, written by hand.
	unit := "[Service]\nExecStart=\"/opt/a b/koecode\" serve --data-dir /d --embedded\n"
	if err := os.WriteFile(m.Path(), []byte(unit), 0o600); err != nil {
		t.Fatal(err)
	}
	if mode, _, _ := m.Installed(); mode != ModeApp {
		t.Errorf("hand-written app unit: mode %v", mode)
	}
	// Uninstall removes the app's unit like the headless one.
	if removed, err := m.Uninstall(context.Background()); err != nil || !removed {
		t.Fatalf("uninstall: %v, %v", removed, err)
	}
	if _, ok, err := m.Installed(); ok || err != nil {
		t.Error("installed after uninstall")
	}
}

func TestLaunchdRefusesApp(t *testing.T) {
	f, loaded := launchdTools(true)
	sys := testSystem(t, f, nil)
	m := NewLaunchd(sys)
	spec := launchdSpec(sys)
	spec.Mode = ModeApp
	if _, err := m.Install(context.Background(), spec); !errors.Is(err, ErrAppMode) {
		t.Fatalf("err %v", err)
	}
	if *loaded || platform.FileExists(m.Path()) {
		t.Error("launchd installed the app's engine")
	}
	if _, ok, err := m.Installed(); ok || err != nil {
		t.Error("installed")
	}
}

func TestSystemdLingerRefused(t *testing.T) {
	f := &fakeTools{answer: func(line string) (string, error) {
		switch {
		case strings.HasPrefix(line, "loginctl show-user"):
			return "Failed to get user: User ID 1000 is not logged in or lingering", errExit
		case strings.HasPrefix(line, "loginctl enable-linger"):
			return "Could not enable linger: Access denied", errExit
		}
		return "", nil
	}}
	m := NewSystemd(testSystem(t, f, nil))
	res, err := m.Install(context.Background(), testSpec)
	if err != nil {
		t.Fatal(err)
	}
	if res.Linger != LingerFailed || res.LingerCommand != "sudo loginctl enable-linger koe" {
		t.Errorf("result %+v", res)
	}
	if _, err := os.Stat(m.Path()); err != nil {
		t.Errorf("the unit stays installed without linger: %v", err)
	}
}

func TestSystemdUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		look   func(string) (string, error)
		answer func(string) (string, error)
	}{
		{"no systemctl", func(string) (string, error) { return "", errors.New("not found") }, nil},
		{"no bus", nil, func(line string) (string, error) {
			return "Failed to connect to bus: No medium found\n", errExit
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTools{answer: tc.answer}
			sys := testSystem(t, f, nil)
			if tc.look != nil {
				sys.LookPath = tc.look
			}
			m := NewSystemd(sys)
			_, err := m.Install(context.Background(), testSpec)
			ue, ok := errors.AsType[*UnavailableError](err)
			if !ok || ue.Reason != NoSystemd {
				t.Fatalf("err %v", err)
			}
			if tc.answer != nil && ue.Detail != "Failed to connect to bus: No medium found" {
				t.Errorf("detail %q", ue.Detail)
			}
			if _, err := os.Stat(filepath.Dir(m.Path())); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unit folder written without a manager: %v", err)
			}
		})
	}
}

func TestSystemdFirstInstallFailsCleanly(t *testing.T) {
	f := &fakeTools{answer: func(line string) (string, error) {
		if line == "systemctl --user enable koecode.service" {
			return "Failed to enable unit", errExit
		}
		return "", nil
	}}
	m := NewSystemd(testSystem(t, f, nil))
	if _, err := m.Install(context.Background(), testSpec); err == nil {
		t.Fatal("install succeeded")
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failed first install left the unit: %v", err)
	}
}

func TestSystemdUninstall(t *testing.T) {
	f := &fakeTools{}
	m := NewSystemd(testSystem(t, f, nil))
	removed, err := m.Uninstall(context.Background())
	if err != nil || removed {
		t.Fatalf("nothing installed: removed %v, %v", removed, err)
	}
	if len(f.calls) != 0 {
		t.Errorf("uninstall without a unit ran %v", f.calls)
	}
	if _, err := m.Install(context.Background(), testSpec); err != nil {
		t.Fatal(err)
	}
	f.calls = nil
	removed, err = m.Uninstall(context.Background())
	if err != nil || !removed {
		t.Fatalf("removed %v, %v", removed, err)
	}
	if !f.called("systemctl --user disable --now koecode.service") || !f.called("systemctl --user daemon-reload") {
		t.Errorf("calls %v", f.calls)
	}
	for _, c := range f.calls {
		if strings.Contains(c, "linger") {
			t.Errorf("uninstall touched linger: %s", c)
		}
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("unit still there: %v", err)
	}
}

func TestSystemdStatus(t *testing.T) {
	f := &fakeTools{answer: func(line string) (string, error) {
		if strings.HasPrefix(line, "systemctl --user show koecode.service") {
			return "ActiveState=active\nMainPID=4242\n", nil
		}
		return "", nil
	}}
	m := NewSystemd(testSystem(t, f, nil))
	if st := m.Status(context.Background()); st.Installed || !st.Active || st.PID != 4242 {
		t.Errorf("status %+v", st)
	}
}

func TestPlistContent(t *testing.T) {
	unixPathsOnly(t)
	spec := testSpec
	spec.Env = map[string]string{"HOME": "/home/a&b"}
	p := Plist(spec)
	// It is well-formed XML.
	d := xml.NewDecoder(strings.NewReader(string(p)))
	for {
		if _, err := d.Token(); err != nil {
			if err.Error() != "EOF" {
				t.Fatalf("plist is not XML: %v\n%s", err, p)
			}
			break
		}
	}
	for _, want := range []string{
		"<key>Label</key>\n\t<string>ai.koecode.standalone</string>",
		"<string>/home/koe/.local/bin/koecode</string>\n\t\t<string>serve</string>\n\t\t<string>--listen</string>\n\t\t<string>:18765</string>",
		"<key>HOME</key>\n\t\t<string>/home/a&amp;b</string>",
		"<key>RunAtLoad</key>\n\t<true/>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>ThrottleInterval</key>\n\t<integer>2</integer>",
		"<string>/home/koe/.local/state/koecode/logs/service.log</string>",
	} {
		if !strings.Contains(string(p), want) {
			t.Errorf("plist lacks %q:\n%s", want, p)
		}
	}
	if Label == "ai.koecode.engine" {
		t.Error("the standalone agent takes the app's label")
	}
}

// launchdTools plays launchctl with a loaded flag.
func launchdTools(gui bool) (*fakeTools, *bool) {
	loaded := new(bool)
	f := &fakeTools{}
	f.answer = func(line string) (string, error) {
		switch {
		case line == "launchctl print gui/501":
			if !gui {
				return "Could not find domain for port identifier", errExit
			}
			return "gui/501 = {", nil
		case line == "launchctl print gui/501/ai.koecode.standalone":
			if !*loaded {
				return "Could not find service", errExit
			}
			return "gui/501/ai.koecode.standalone = {\n\tstate = running\n\tpid = 777\n\tendpoints = {\n\t\tstate = active\n\t}\n}", nil
		case strings.HasPrefix(line, "launchctl bootstrap gui/501 "):
			*loaded = true
		case line == "launchctl bootout gui/501/ai.koecode.standalone":
			*loaded = false
		}
		return "", nil
	}
	return f, loaded
}

// launchdSpec is testSpec with its log folder in the test's home.
func launchdSpec(sys System) Spec {
	spec := testSpec
	spec.LogDir = filepath.Join(sys.Home, "logs")
	return spec
}

func TestLaunchdInstallUninstall(t *testing.T) {
	f, loaded := launchdTools(true)
	sys := testSystem(t, f, nil)
	m := NewLaunchd(sys)
	spec := launchdSpec(sys)
	res, err := m.Install(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if res.AppInstalled || res.Linger != LingerNotApplicable {
		t.Errorf("result %+v", res)
	}
	if want := filepath.Join(sys.Home, "Library/LaunchAgents/ai.koecode.standalone.plist"); m.Path() != want {
		t.Errorf("path %s", m.Path())
	}
	if data, err := os.ReadFile(m.Path()); err != nil || string(data) != string(Plist(spec)) {
		t.Fatalf("plist %q, %v", data, err)
	}
	if !*loaded || !f.called("launchctl bootstrap gui/501 "+m.Path()) {
		t.Fatalf("not bootstrapped: %v", f.calls)
	}
	if st := m.Status(context.Background()); !st.Installed || !st.Active || st.PID != 777 {
		t.Errorf("status %+v", st)
	}

	// Again: unloaded, rewritten and loaded.
	f.calls = nil
	if _, err := m.Install(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if !f.called("launchctl bootout gui/501/ai.koecode.standalone") || !*loaded {
		t.Errorf("reinstall calls %v", f.calls)
	}

	removed, err := m.Uninstall(context.Background())
	if err != nil || !removed || *loaded {
		t.Fatalf("uninstall: removed %v loaded %v, %v", removed, *loaded, err)
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("plist still there: %v", err)
	}
	if removed, err := m.Uninstall(context.Background()); removed || err != nil {
		t.Errorf("second uninstall: removed %v, %v", removed, err)
	}
}

func TestLaunchdNoGUISession(t *testing.T) {
	f, _ := launchdTools(false)
	m := NewLaunchd(testSystem(t, f, nil))
	_, err := m.Install(context.Background(), testSpec)
	if ue, ok := errors.AsType[*UnavailableError](err); !ok || ue.Reason != NoGUISession {
		t.Fatalf("err %v", err)
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("plist written without a session: %v", err)
	}
}

func TestLaunchdBootstrapFails(t *testing.T) {
	f, _ := launchdTools(true)
	inner := f.answer
	f.answer = func(line string) (string, error) {
		if strings.HasPrefix(line, "launchctl bootstrap") {
			return "Bootstrap failed: 5: Input/output error", errExit
		}
		return inner(line)
	}
	sys := testSystem(t, f, nil)
	m := NewLaunchd(sys)
	if _, err := m.Install(context.Background(), launchdSpec(sys)); err == nil || !strings.Contains(err.Error(), "Bootstrap failed") {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(m.Path()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failed first install left the plist: %v", err)
	}
}

func TestLaunchdAppInstalled(t *testing.T) {
	unixPathsOnly(t)
	f, _ := launchdTools(true)
	sys := testSystem(t, f, nil)
	sys.Exists = func(p string) bool { return p == "/Applications/KoeCode.app" }
	res, err := NewLaunchd(sys).Install(context.Background(), launchdSpec(sys))
	if err != nil || !res.AppInstalled {
		t.Errorf("app installed %v, %v", res.AppInstalled, err)
	}
}

// Supervised takes only the variable of its own units: a process that
// merely runs under some systemd service or launchd job is not supervised.
func TestSupervised(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	for _, c := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{}, false},
		{map[string]string{SupervisedEnv: Label}, true},
		{map[string]string{SupervisedEnv: "1"}, false},
		{map[string]string{"INVOCATION_ID": "abc"}, false},
		{map[string]string{"XPC_SERVICE_NAME": Label}, false},
	} {
		if got := Supervised(env(c.env)); got != c.want {
			t.Errorf("Supervised(%v) = %v, want %v", c.env, got, c.want)
		}
	}
}

// Both units set the variable, also without other environment.
func TestUnitsSetSupervised(t *testing.T) {
	spec := Spec{Binary: "/opt/koecode", Args: []string{"--listen", "none"}}
	if u := Unit(spec); !strings.Contains(u, "Environment=\""+SupervisedEnv+"="+Label+"\"\n") {
		t.Fatalf("unit without %s:\n%s", SupervisedEnv, u)
	}
	if p := string(Plist(spec)); !strings.Contains(p, "<key>"+SupervisedEnv+"</key>") || !strings.Contains(p, "<string>"+Label+"</string>") {
		t.Fatalf("plist without %s:\n%s", SupervisedEnv, p)
	}
}
