// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"net"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/doctor"
	"koecode.ai/engine/internal/service"
)

// useFakeDoctor makes `koecode doctor` see a machine with git and claude
// logged in, everything else fine; adjust changes it.
func useFakeDoctor(t *testing.T, m *fakeManager, adjust func(*doctor.Config)) *doctor.Config {
	t.Helper()
	useFakeService(t, m)
	saved := testHooks.doctor
	machineDoc := machineDoctorHooks()
	testHooks.doctor = &machineDoc
	t.Cleanup(func() { testHooks.doctor = saved })
	var seen doctor.Config
	testHooks.doctor.config = func(cfg doctor.Config) doctor.Config {
		cfg.LookPath = func(_ context.Context, name string, _ []string) string {
			if name == "git" || name == "claude" {
				return "/usr/bin/" + name
			}
			return ""
		}
		cfg.Run = func(context.Context, []string, string, ...string) (string, int, error) {
			return `{"loggedIn": true}`, 0, nil
		}
		cfg.Version = func(_ context.Context, _ []string, exe string) (string, error) {
			if strings.HasSuffix(exe, "git") {
				return "git version 2.43.0", nil
			}
			return "", errors.New("exit status 1")
		}
		cfg.LoginEnv = func(context.Context, []string) ([]string, error) { return nil, nil }
		now := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)
		cfg.Now = func() time.Time { return now }
		cfg.ReferenceTime = func(context.Context) (time.Time, error) { return now, nil }
		cfg.FreeSpace = func(string) (uint64, error) { return 20 << 30, nil }
		cfg.Listen = func(string, string) (net.Listener, error) { return nil, errors.New("unused") }
		cfg.ListenAddr = "none"
		cfg.ProbeEngine = func(context.Context, string) (string, error) { return "", errors.New("unused") }
		if adjust != nil {
			adjust(&cfg)
		}
		seen = cfg
		return cfg
	}
	return &seen
}

func TestDoctorHealthy(t *testing.T) {
	m := &fakeManager{kind: "systemd", status: service.Status{Installed: true, Active: true, PID: 42}}
	seen := useFakeDoctor(t, m, nil)
	data := t.TempDir()
	code, out, errOut := runCLI("doctor", "--data-dir", data, "--listen", "127.0.0.1:18765")
	if code != 0 {
		t.Fatalf("code %d, out %q, err %q", code, out, errOut)
	}
	for _, want := range []string{
		"[ok]     user: not running as root (koe)",
		"[ok]     git: git version 2.43.0 (/usr/bin/git)",
		"[ok]     claude: /usr/bin/claude, logged in",
		"[info]   opencode: not installed",
		"[ok]     clock:",
		"[ok]     disk: 20.0 GiB free",
		"[info]   service: installed and running (/fake/systemd)",
		"Everything the engine needs is there.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(seen.DataDir, data) {
		t.Errorf("config: data %q", seen.DataDir)
	}
	// The service's environment is what `service install` would give it
	// ("/xdg/state" is not absolute on Windows, which has no XDG folders).
	if !slices.Contains(seen.ServiceEnv, "SHELL=/bin/zsh") || runtime.GOOS != "windows" && !slices.Contains(seen.ServiceEnv, "XDG_STATE_HOME=/xdg/state") || containsPrefix(seen.ServiceEnv, "XDG_CONFIG_HOME=") {
		t.Errorf("service env %v", seen.ServiceEnv)
	}
}

func TestDoctorPassesListen(t *testing.T) {
	var got string
	useFakeDoctor(t, &fakeManager{kind: "systemd"}, nil)
	inner := testHooks.doctor.config
	testHooks.doctor.config = func(cfg doctor.Config) doctor.Config { got = cfg.ListenAddr; return inner(cfg) }
	runCLI("doctor", "--data-dir", t.TempDir(), "--listen", "127.0.0.1:18765")
	if got != "127.0.0.1:18765" {
		t.Errorf("listen %q", got)
	}
	runCLI("doctor", "--data-dir", t.TempDir())
	if got != DefaultListen {
		t.Errorf("default listen %q", got)
	}
}

func TestDoctorFailureExitCode(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "launchd"}, func(cfg *doctor.Config) {
		look := cfg.LookPath
		cfg.LookPath = func(ctx context.Context, name string, env []string) string {
			if name == "git" {
				return ""
			}
			return look(ctx, name, env)
		}
		cfg.FreeSpace = func(string) (uint64, error) { return 500 << 20, nil }
	})
	code, out, _ := runCLI("doctor", "--data-dir", t.TempDir())
	if code != 1 {
		t.Fatalf("code %d, out:\n%s", code, out)
	}
	for _, want := range []string{
		"[FAIL]   git: not installed",
		"         what to do: install git",
		"[warn]   disk: only 500 MiB",
		"[info]   service: not installed",
		"Failures: 1.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// TestDoctorWarningsExitZero: warnings do not count.
func TestDoctorWarningsExitZero(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "systemd", status: service.Status{Installed: true}}, func(cfg *doctor.Config) {
		cfg.ReferenceTime = func(context.Context) (time.Time, error) { return time.Time{}, errors.New("no network") }
	})
	code, out, _ := runCLI("doctor", "--data-dir", t.TempDir())
	if code != 0 || !strings.Contains(out, "[warn]   clock: could not be checked (no network)") ||
		!strings.Contains(out, "installed but stopped") || !strings.Contains(out, "No failures (warnings: 1).") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
}

// TestDoctorServiceUnavailable: no service manager is information only.
func TestDoctorServiceUnavailable(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "systemd"}, nil)
	testHooks.service.manager = func(service.System) (service.Manager, error) { return nil, service.ErrUnsupported }
	code, out, _ := runCLI("doctor", "--data-dir", t.TempDir())
	if code != 0 || !strings.Contains(out, "[info]   service: not available") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
}

func TestDoctorElevated(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "systemd"}, nil)
	testHooks.service.elevated = func() bool { return true }
	code, out, _ := runCLI("doctor", "--data-dir", t.TempDir())
	// The machine's config is the test's, of no system: Unix words
	// (doctor's own tests check Windows').
	if code != 1 || !strings.Contains(out, "[FAIL]   user: running as root") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
}

// TestDoctorBounded: checks that hang end within the command's bound.
func TestDoctorBounded(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "systemd"}, func(cfg *doctor.Config) {
		cfg.ReferenceTime = func(ctx context.Context) (time.Time, error) { <-ctx.Done(); return time.Time{}, ctx.Err() }
		cfg.LookPath = func(ctx context.Context, _ string, _ []string) string { <-ctx.Done(); return "" }
	})
	testHooks.doctor.timeout = 300 * time.Millisecond
	start := time.Now()
	code, out, _ := runCLI("doctor", "--data-dir", t.TempDir())
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("took %v", d)
	}
	if code != 1 || !strings.Contains(out, "[warn]   clock") {
		t.Errorf("code %d, out:\n%s", code, out)
	}
}

func TestDoctorUsage(t *testing.T) {
	useFakeDoctor(t, &fakeManager{kind: "systemd"}, nil)
	if code, _, _ := runCLI("doctor", "extra"); code != 2 {
		t.Errorf("extra argument: code %d", code)
	}
	if code, _, _ := runCLI("doctor", "--nope"); code != 2 {
		t.Errorf("unknown flag: code %d", code)
	}
}

func containsPrefix(list []string, p string) bool {
	for _, v := range list {
		if strings.HasPrefix(v, p) {
			return true
		}
	}
	return false
}
