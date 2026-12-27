// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"koecode.ai/engine/internal/platform"
)

// UnitName is the engine's systemd user unit.
const UnitName = "koecode.service"

// systemd is the Manager of a systemd user unit plus linger.
type systemd struct {
	sys System
}

// NewSystemd returns the systemd user manager of sys.
func NewSystemd(sys System) Manager { return &systemd{sys: sys} }

func (m *systemd) Kind() string { return "systemd" }

// Path is $XDG_CONFIG_HOME/systemd/user/koecode.service, by default under
// ~/.config.
func (m *systemd) Path() string {
	base := filepath.Join(m.sys.Home, ".config")
	if m.sys.Getenv != nil {
		if v := m.sys.Getenv("XDG_CONFIG_HOME"); v != "" && filepath.IsAbs(v) {
			base = v
		}
	}
	return filepath.Join(base, "systemd", "user", UnitName)
}

func (m *systemd) systemctl(ctx context.Context, args ...string) (string, error) {
	return m.sys.run(ctx, "systemctl", append([]string{"--user"}, args...)...)
}

func (m *systemd) Available(ctx context.Context) error {
	if _, err := m.sys.LookPath("systemctl"); err != nil {
		return &UnavailableError{Reason: NoSystemd, Detail: err.Error()}
	}
	// show-environment needs the user manager on its bus: it fails with
	// "Failed to connect to bus" without one (a container without systemd,
	// a shell entered with su).
	if out, err := m.systemctl(ctx, "show-environment"); err != nil {
		detail := platform.FirstLine(out)
		if detail == "" {
			detail = err.Error()
		}
		return &UnavailableError{Reason: NoSystemd, Detail: detail}
	}
	return nil
}

func (m *systemd) Install(ctx context.Context, spec Spec) (InstallResult, error) {
	var res InstallResult
	if err := m.Available(ctx); err != nil {
		return res, err
	}
	path := m.Path()
	existed := platform.FileExists(path)
	unit := []byte(Unit(spec))
	if spec.Mode == ModeApp && existed {
		// The app runs the same command on every start: the unit of the
		// same engine, running, is left alone, so the user's sessions go
		// on. Where the app was opened from this time (LaunchEnvVars) waits
		// for the engine's next start. enable only makes sure it starts
		// with the session.
		if old, err := os.ReadFile(path); err == nil && sameEngine(string(old), string(unit)) && m.Status(ctx).Active {
			if !bytes.Equal(old, unit) {
				if err := platform.WriteFileAtomic(path, unit); err != nil {
					return res, err
				}
				if _, err := m.systemctl(ctx, "daemon-reload"); err != nil {
					return res, err
				}
			}
			if _, err := m.systemctl(ctx, "enable", UnitName); err != nil {
				return res, err
			}
			res.Unchanged = true
			return res, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), platform.DirMode); err != nil {
		return res, err
	}
	if err := platform.WriteFileAtomic(path, unit); err != nil {
		return res, err
	}
	steps := [][]string{
		{"daemon-reload"},
		{"enable", UnitName},
		// restart starts a stopped unit, and makes a reinstall run the
		// binary and the unit just written.
		{"restart", UnitName},
	}
	for _, step := range steps {
		if _, err := m.systemctl(ctx, step...); err != nil {
			if !existed {
				// A first install that failed leaves no unit behind.
				_, _ = m.systemctl(ctx, "disable", UnitName)
				_ = os.Remove(path)
				_, _ = m.systemctl(ctx, "daemon-reload")
			}
			return res, err
		}
	}
	if spec.Mode == ModeApp {
		// The app's engine lives with the user's sessions: linger is not
		// touched, neither on nor off.
		return res, nil
	}
	res.Linger = m.enableLinger(ctx)
	if res.Linger == LingerFailed {
		res.LingerCommand = "sudo loginctl enable-linger " + m.user()
	}
	return res, nil
}

// sameEngine tells whether the units a and b run the same engine on the same
// data: they differ at most in LaunchEnvVars.
func sameEngine(a, b string) bool {
	engine := func(unit string) []string {
		return slices.DeleteFunc(strings.Split(unit, "\n"), func(line string) bool {
			return slices.ContainsFunc(LaunchEnvVars, func(k string) bool { return strings.HasPrefix(line, `Environment="`+k+"=") })
		})
	}
	return slices.Equal(engine(a), engine(b))
}

// Installed reads the installed unit's ExecStart.
func (m *systemd) Installed() (Mode, bool, error) {
	data, err := os.ReadFile(m.Path())
	if errors.Is(err, os.ErrNotExist) {
		return ModeHeadless, false, nil
	}
	if err != nil {
		return ModeHeadless, false, err
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "ExecStart="); ok && IsAppCommand(systemdWords(cmd)) {
			return ModeApp, true, nil
		}
	}
	return ModeHeadless, true, nil
}

func (m *systemd) user() string {
	if m.sys.User != "" {
		return m.sys.User
	}
	return "$USER"
}

// enableLinger turns the user's linger on when it is off, so the engine
// keeps running without a login session.
func (m *systemd) enableLinger(ctx context.Context) LingerResult {
	if m.sys.User == "" {
		return LingerFailed
	}
	if _, err := m.sys.LookPath("loginctl"); err != nil {
		return LingerFailed
	}
	// show-user fails for a user with no session and no linger: that is
	// linger off.
	if out, err := m.sys.run(ctx, "loginctl", "show-user", m.sys.User, "-p", "Linger", "--value"); err == nil {
		if strings.TrimPrefix(platform.FirstLine(out), "Linger=") == "yes" {
			return LingerAlready
		}
	}
	if _, err := m.sys.run(ctx, "loginctl", "enable-linger", m.sys.User); err != nil {
		return LingerFailed
	}
	return LingerEnabled
}

func (m *systemd) Uninstall(ctx context.Context) (bool, error) {
	path := m.Path()
	if !platform.FileExists(path) {
		return false, nil
	}
	if err := m.Available(ctx); err != nil {
		return false, err
	}
	if _, err := m.systemctl(ctx, "disable", "--now", UnitName); err != nil {
		return false, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if _, err := m.systemctl(ctx, "daemon-reload"); err != nil {
		return true, err
	}
	// A unit that failed before leaves its state behind until reset.
	_, _ = m.systemctl(ctx, "reset-failed", UnitName)
	return true, nil
}

func (m *systemd) Status(ctx context.Context) Status {
	st := Status{Installed: platform.FileExists(m.Path())}
	if _, err := m.sys.LookPath("systemctl"); err != nil {
		return st
	}
	out, err := m.systemctl(ctx, "show", UnitName, "-p", "ActiveState", "-p", "MainPID")
	if err != nil {
		return st
	}
	for line := range strings.SplitSeq(out, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch k {
		case "ActiveState":
			st.Active = v == "active"
		case "MainPID":
			st.PID, _ = strconv.Atoi(v)
		}
	}
	return st
}

// Unit is the systemd user unit of spec:
// StartLimitIntervalSec=0 keeps systemd's start limit from stopping the
// restarts the updater's rollback counts on. The app's unit (ModeApp)
// differs only in EmbeddedFlag and Restart=on-failure.
func Unit(spec Spec) string {
	var b strings.Builder
	b.WriteString("# Written by `koecode service install`; `koecode service uninstall` removes it.\n")
	b.WriteString("[Unit]\n")
	b.WriteString("Description=KoeCode engine\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("StartLimitIntervalSec=0\n")
	b.WriteString("\n[Service]\n")
	b.WriteString("Type=simple\n")
	words := []string{systemdWord(spec.Binary), "serve"}
	for _, a := range spec.Mode.args(spec.Args) {
		words = append(words, systemdWord(a))
	}
	b.WriteString("ExecStart=" + strings.Join(words, " ") + "\n")
	env := unitEnv(spec)
	for _, k := range envKeys(env) {
		b.WriteString("Environment=" + systemdQuote(k+"="+env[k]) + "\n")
	}
	// The app's engine stays stopped after engine.shutdown («Quit and stop
	// the sessions») and comes back after a crash; the headless engine
	// always comes back (the updater restarts it by exiting).
	if spec.Mode == ModeApp {
		b.WriteString("Restart=on-failure\n")
	} else {
		b.WriteString("Restart=always\n")
	}
	b.WriteString("RestartSec=2\n")
	b.WriteString("KillMode=mixed\n")
	b.WriteString("\n[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String()
}

// systemdWord is one word of ExecStart: as it is when it has only safe
// characters, else quoted. "$" is doubled because ExecStart expands
// variables.
func systemdWord(s string) string {
	safe := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._:,+=@-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return strings.ReplaceAll(systemdQuote(s), "$", "$$")
}

// systemdWords splits an ExecStart command line into its words, removing
// systemdWord's quotes ("$$" and "%%" stay doubled): enough to find the
// flags of the units Unit writes.
func systemdWords(s string) []string {
	var words []string
	var cur strings.Builder
	inWord, quoted, escaped := false, false, false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case quoted && r == '\\':
			escaped = true
		case r == '"':
			quoted = !quoted
			inWord = true
		case !quoted && (r == ' ' || r == '\t'):
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}

// systemdQuote quotes s for a unit file: in double quotes, with "\" and
// '"' escaped and "%" doubled (specifiers).
func systemdQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "\n", `\n`)
	return `"` + r.Replace(s) + `"`
}
