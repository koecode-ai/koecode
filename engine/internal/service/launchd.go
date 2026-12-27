// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
)

// Label is the standalone engine's LaunchAgent. The Mac app's agent is
// ai.koecode.engine; this one must not take its name.
const Label = "ai.koecode.standalone"

// AppBundles are where the KoeCode app is looked for, under / and the home.
var AppBundles = []string{"Applications/KoeCode.app"}

// LogName is the file, in the service's log folder, that gets the engine's
// stdout and stderr under launchd (its own log is engine.log).
const LogName = "service.log"

// bootoutWait bounds the wait for launchd to let go of the agent.
const bootoutWait = 15 * time.Second

// launchd is the Manager of a LaunchAgent in ~/Library/LaunchAgents, in the
// user's gui domain.
type launchd struct {
	sys System
}

// NewLaunchd returns the LaunchAgent manager of sys.
func NewLaunchd(sys System) Manager { return &launchd{sys: sys} }

func (m *launchd) Kind() string { return "launchd" }

func (m *launchd) Path() string {
	return filepath.Join(m.sys.Home, "Library", "LaunchAgents", Label+".plist")
}

func (m *launchd) domain() string  { return "gui/" + strconv.Itoa(m.sys.UID) }
func (m *launchd) service() string { return m.domain() + "/" + Label }

func (m *launchd) Available(ctx context.Context) error {
	// The gui domain exists only while the user has a graphical session
	// (logged in at the screen, or automatic login).
	if out, err := m.sys.run(ctx, "launchctl", "print", m.domain()); err != nil {
		detail := platform.FirstLine(out)
		if detail == "" {
			detail = err.Error()
		}
		return &UnavailableError{Reason: NoGUISession, Detail: detail}
	}
	return nil
}

func (m *launchd) loaded(ctx context.Context) (string, bool) {
	out, err := m.sys.run(ctx, "launchctl", "print", m.service())
	return out, err == nil
}

func (m *launchd) Install(ctx context.Context, spec Spec) (InstallResult, error) {
	res := InstallResult{AppInstalled: m.appInstalled()}
	if spec.Mode == ModeApp {
		// On macOS the Mac app starts its own engine.
		return res, ErrAppMode
	}
	if err := m.Available(ctx); err != nil {
		return res, err
	}
	path := m.Path()
	existed := platform.FileExists(path)
	if spec.LogDir != "" {
		if err := platform.EnsureDir(spec.LogDir); err != nil {
			return res, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: ~/Library/LaunchAgents, 0755 as macOS makes it; it holds no secret
		return res, err
	}
	// A loaded agent keeps the plist it was loaded with: it is unloaded
	// before the new one is written and loaded.
	if err := m.bootout(ctx); err != nil {
		return res, err
	}
	if err := platform.WriteFileAtomic(path, Plist(spec)); err != nil {
		return res, err
	}
	if _, err := m.sys.run(ctx, "launchctl", "bootstrap", m.domain(), path); err != nil {
		if !existed {
			_ = os.Remove(path)
		}
		return res, err
	}
	return res, nil
}

// Installed reports whether the plist is there: launchd only has the
// headless engine's agent.
func (m *launchd) Installed() (Mode, bool, error) {
	_, err := os.Lstat(m.Path())
	if errors.Is(err, os.ErrNotExist) {
		return ModeHeadless, false, nil
	}
	return ModeHeadless, err == nil, err
}

// bootout unloads the agent when it is loaded and waits until launchd has
// let it go (and its process ended).
func (m *launchd) bootout(ctx context.Context) error {
	if _, ok := m.loaded(ctx); !ok {
		return nil
	}
	_, err := m.sys.run(ctx, "launchctl", "bootout", m.service())
	for deadline := time.Now().Add(bootoutWait); ; {
		if _, ok := m.loaded(ctx); !ok {
			return nil
		}
		if time.Now().After(deadline) {
			if err == nil {
				err = errors.New("launchd still has " + m.service())
			}
			return err
		}
		m.sys.Wait(200 * time.Millisecond)
	}
}

func (m *launchd) appInstalled() bool {
	if m.sys.Exists == nil {
		return false
	}
	for _, rel := range AppBundles {
		if m.sys.Exists(filepath.Join("/", rel)) || m.sys.Exists(filepath.Join(m.sys.Home, rel)) {
			return true
		}
	}
	return false
}

func (m *launchd) Uninstall(ctx context.Context) (bool, error) {
	path := m.Path()
	_, loaded := m.loaded(ctx)
	if !platform.FileExists(path) && !loaded {
		return false, nil
	}
	if err := m.bootout(ctx); err != nil {
		return false, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	return true, nil
}

func (m *launchd) Status(ctx context.Context) Status {
	st := Status{Installed: platform.FileExists(m.Path())}
	out, ok := m.loaded(ctx)
	if !ok {
		return st
	}
	// The service's own state and pid come first; nested blocks (its
	// endpoints, its event sources) have "state" lines of their own.
	seen := map[string]bool{}
	for line := range strings.SplitSeq(out, "\n") {
		k, v, found := strings.Cut(strings.TrimSpace(line), " = ")
		if !found || seen[k] {
			continue
		}
		seen[k] = true
		switch k {
		case "state":
			st.Active = v == "running"
		case "pid":
			st.PID, _ = strconv.Atoi(v)
		}
	}
	return st
}

// Plist is the LaunchAgent of spec: launchd starts it at login
// and again whenever it ends (KeepAlive), at most every two seconds, as
// systemd's RestartSec, so the updater's rollback sees its restarts soon.
func Plist(spec Spec) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	key := func(k string) { b.WriteString("\t<key>" + k + "</key>\n") }
	str := func(indent, s string) {
		b.WriteString(indent + "<string>")
		_ = xml.EscapeText(&b, []byte(s))
		b.WriteString("</string>\n")
	}
	key("Label")
	str("\t", Label)
	key("ProgramArguments")
	b.WriteString("\t<array>\n")
	for _, a := range append([]string{spec.Binary, "serve"}, spec.Args...) {
		str("\t\t", a)
	}
	b.WriteString("\t</array>\n")
	env := unitEnv(spec)
	key("EnvironmentVariables")
	b.WriteString("\t<dict>\n")
	for _, k := range envKeys(env) {
		b.WriteString("\t\t<key>")
		_ = xml.EscapeText(&b, []byte(k))
		b.WriteString("</key>\n")
		str("\t\t", env[k])
	}
	b.WriteString("\t</dict>\n")
	key("RunAtLoad")
	b.WriteString("\t<true/>\n")
	key("KeepAlive")
	b.WriteString("\t<true/>\n")
	key("ThrottleInterval")
	b.WriteString("\t<integer>2</integer>\n")
	key("ProcessType")
	str("\t", "Interactive")
	if spec.LogDir != "" {
		log := filepath.Join(spec.LogDir, LogName)
		key("StandardOutPath")
		str("\t", log)
		key("StandardErrorPath")
		str("\t", log)
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}
