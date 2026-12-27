// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agentkit

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// VersionGate is the one check of an agent's CLI version for the
// providers that run a server of their own (Codex, OpenCode): the version
// the CLI declares with `--version`, never a text of what it does, against
// the oldest one the provider was measured with. An older CLI, or one whose
// version cannot be read, is not offered: a line in the log names the
// version found and the minimum, Describe says why, and opening a session
// with it fails with a localized error that names both and the command
// that installs a good one (StartError).
type VersionGate struct {
	// Agent is the agent's name as the user sees it.
	Agent string
	// Min is the oldest version the provider runs.
	Min Version
	// Install is the command that installs or updates to a version the
	// provider runs.
	Install string
	Log     *slog.Logger

	p  *ServerProvider
	mu sync.Mutex
	// checked is the CLI whose version passed, with its file's time and
	// that version: a CLI replaced by another is checked again.
	checked        string
	checkedTime    time.Time
	checkedVersion Version
	// warned is the old version already logged.
	warned string
}

// NewVersionGate is the version check of p's CLI.
func NewVersionGate(p *ServerProvider, agent string, min Version, install string, log *slog.Logger) *VersionGate {
	if log == nil {
		log = slog.Default()
	}
	return &VersionGate{Agent: agent, Min: min, Install: install, Log: log, p: p}
}

// VersionError is a CLI older than the gate's minimum, or one whose
// version cannot be read.
type VersionError struct {
	Agent string
	// Found is the version the CLI reported, "" when it could not be read.
	Found Version
	Min   Version
	Err   error
}

func (e *VersionError) Error() string {
	if e.Found == "" {
		return fmt.Sprintf("%s: cannot read the version (minimum %s): %v", e.Agent, e.Min, e.Err)
	}
	return fmt.Sprintf("%s: version %s is older than %s", e.Agent, e.Found, e.Min)
}

func (e *VersionError) Unwrap() error { return e.Err }

// versionLine finds a version in a `--version` output ("codex-cli
// 0.175.0", "opencode v2.5.1").
var versionLine = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?`)

// Version is a version of an agent's CLI as it names it: three numbers
// and, for a pre-release, its label ("0.168.0-alpha.1"), which is older
// than its release. One that names no version ("" among them) is unknown.
// It is the one type of a CLI's version: the gate's minimum (VersionGate),
// the version a hook needs (tuihooks.HookSpec) and Claude Code's.
type Version string

// NewVersion is the release major.minor.patch.
func NewVersion(major, minor, patch int) Version {
	return Version(fmt.Sprintf("%d.%d.%d", major, minor, patch))
}

// ParseVersion is the version a `--version` output names.
func ParseVersion(out string) (Version, bool) {
	m := versionLine.FindString(out)
	return Version(m), m != ""
}

// String is the version as the CLI names it.
func (v Version) String() string { return string(v) }

// parts are v's numbers and pre-release label; ok is false for an unknown
// version.
func (v Version) parts() (n [3]int, pre string, ok bool) {
	m := versionLine.FindStringSubmatch(string(v))
	if m == nil {
		return n, "", false
	}
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return n, m[4], true
}

// Known reports that v names a version.
func (v Version) Known() bool {
	_, _, ok := v.parts()
	return ok
}

// Numbers are v's major, minor and patch, zero when unknown.
func (v Version) Numbers() [3]int {
	n, _, _ := v.parts()
	return n
}

// Compare is -1, 0 or 1 as v is older than, the same as or newer than w:
// the three numbers are compared in order, and a pre-release is older than
// its release. An unknown version compares as 0.0.0.
func (v Version) Compare(w Version) int {
	a, apre, _ := v.parts()
	b, bpre, _ := w.parts()
	for i := range a {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre != "" && bpre == "":
		return -1
	case apre == "" && bpre != "":
		return 1
	}
	return 0
}

// AtLeast reports whether v is min or newer, both known.
func (v Version) AtLeast(min Version) bool {
	return v.Known() && min.Known() && v.Compare(min) >= 0
}

// Check finds the CLI and checks its version: its path, or the
// provider's not-found error, or a *VersionError. A version that passed is
// kept while the file stays the same.
func (g *VersionGate) Check(ctx context.Context) (string, error) {
	exe, _, err := g.check(ctx)
	return exe, err
}

// check is Check with the version that passed.
func (g *VersionGate) check(ctx context.Context) (string, Version, error) {
	exe, err := g.p.Executable(ctx)
	if err != nil {
		return "", "", err
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return "", "", g.p.cli.NotFound
	}
	g.mu.Lock()
	ok, known := g.checked == exe && g.checkedTime.Equal(fi.ModTime()), g.checkedVersion
	g.mu.Unlock()
	if ok {
		return exe, known, nil
	}
	env := g.env(ctx, exe)
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	out, err := term.Version(ctx, exe, env)
	if err != nil {
		return "", "", &VersionError{Agent: g.Agent, Min: g.Min, Err: err}
	}
	v, found := ParseVersion(out)
	if !found {
		return "", "", &VersionError{Agent: g.Agent, Min: g.Min, Err: fmt.Errorf("no version in %q", strings.TrimSpace(out))}
	}
	if !v.AtLeast(g.Min) {
		g.mu.Lock()
		if g.warned != v.String() {
			g.warned = v.String()
			g.Log.Warn("the agent's CLI is too old: the provider is not offered", "agent", g.Agent, "found", v, "minimum", g.Min, "path", exe)
		}
		g.mu.Unlock()
		return "", "", &VersionError{Agent: g.Agent, Found: v, Min: g.Min}
	}
	g.mu.Lock()
	g.checked, g.checkedTime, g.checkedVersion = exe, fi.ModTime(), v
	g.mu.Unlock()
	return exe, v, nil
}

// env is the environment the CLI at exe tells its version in, as its
// server gets it (ServerEnv): the one rule of a CLI the engine runs itself
// (term.CLIEnv), the login shell started with the engine's environment and
// the provider's Env. The shell has a limit of its own, apart from the
// version's.
func (g *VersionGate) env(ctx context.Context, exe string) []string {
	ctx, cancel := context.WithTimeout(ctx, LookupTimeout)
	defer cancel()
	return term.CLIEnv(ctx, g.p.Opts.Shell, exe, platform.ReplaceEnv(os.Environ(), g.p.Opts.Env...))
}

// Describe completes info with the check: available with a CLI of Min or
// newer; else not installed or too old, with the text StartError gives.
// Either way with the version read, if any.
func (g *VersionGate) Describe(ctx context.Context, info *provider.AgentInfo) {
	_, v, err := g.check(ctx)
	info.Version = v.String()
	switch {
	case err == nil:
		info.Available = true
		return
	case errors.Is(err, g.p.cli.NotFound):
		info.Unavailable = provider.AgentNotInstalled
	default:
		info.Unavailable = provider.AgentTooOld
	}
	if verr, ok := errors.AsType[*VersionError](err); ok {
		info.Version = verr.Found.String()
	}
	var se *provider.StartError
	if errors.As(g.StartError(err), &se) {
		info.UnavailableText = se.Message
	}
}

// StartError is the localized error of a CLI that cannot be used: not
// found, too old (with the version found), of unknown version, or any
// other failure of the check.
func (g *VersionGate) StartError(err error) error {
	var verr *VersionError
	switch {
	case errors.Is(err, g.p.cli.NotFound):
		return provider.AgentNotFoundStartError(g.Agent, g.p.Opts.Executable, err)
	case errors.As(err, &verr) && verr.Found != "":
		return &provider.StartError{Message: texts.AgentVersionTooOld(g.Agent, verr.Found.String(), g.Min.String(), g.Install), Err: err}
	case errors.As(err, &verr):
		return &provider.StartError{Message: texts.AgentVersionUnknown(g.Agent, g.Min.String(), g.Install), Err: err}
	}
	return &provider.StartError{Message: texts.AgentStartFailed(g.Agent, err.Error()), Err: err}
}
