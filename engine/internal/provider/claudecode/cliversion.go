// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// MinVersion is the oldest Claude Code the provider runs: the first with
// the Interrupt hook, «Added an `Interrupt` hook event that fires when a
// turn is interrupted and says whether a person, another session or the
// system stopped it» (changelog, 2.1.335), the one end of an interrupted
// turn the session reads (interrupt.go). An older CLI, or one whose
// version cannot be read, is not offered, and no session of it starts
// (checkCLI).
var MinVersion = agentkit.Version("2.1.335")

// updateCommand updates the CLI, for the text of one too old.
const updateCommand = "claude update"

// versionProbeTimeout bounds `claude --version`; a variable so that a test
// can shorten it.
var versionProbeTimeout = 5 * time.Second

// errVersionUnknown: `claude --version` printed no version.
var errVersionUnknown = errors.New("claudecode: the CLI's version could not be read")

// errVersionTimeout: `claude --version` did not answer within
// versionProbeTimeout.
var errVersionTimeout = errors.New("claudecode: the CLI did not answer its version in time")

// errTooOld: the CLI is older than MinVersion.
var errTooOld = errors.New("claudecode: the CLI is older than the oldest the engine runs")

// versionKey names one install of the CLI: its resolved path and the
// modification time of the file, so an update is read again.
type versionKey struct {
	path  string
	mtime time.Time
}

// cliVersions is a record of the versions read, one run of `claude
// --version` per install. A version that could not be read is not kept: the
// next check reads it again. Checks that arrive while an install is being
// read share that one run (running), and mu is never held while the CLI
// runs.
type cliVersions struct {
	mu      sync.Mutex
	read    map[versionKey]agentkit.Version
	running map[versionKey]*versionRun
}

// installedVersions is the engine's one record of the versions read: the
// provider's check (cliVersion) and a plan agent's (PrintRunner.runnable)
// read an install once between them. What a file says at a modification
// time is the file's, whoever asks.
var installedVersions cliVersions

// versionRun is one run of `claude --version`, shared by the checks that
// arrived while it ran: v and err are set before done closes.
type versionRun struct {
	done chan struct{}
	v    agentkit.Version
	err  error
}

// checkCLI is the one decision on whether the provider runs the CLI: it is
// found, and of MinVersion or later. It gives the version, or the error a
// client shows (*provider.StartError: agent_not_found,
// agent_version_too_old, agent_version_unknown, agent_version_timeout).
// Describe offers the agent only without it, and Open starts no session
// with it, also the resume of a saved one.
func (p *Provider) checkCLI(ctx context.Context) (agentkit.Version, error) {
	name := cliExecutable(p.opts.Executable)
	v, found, err := p.cliVersion(ctx, name)
	switch {
	case !found:
		return v, provider.AgentNotFoundStartError(Name, name, fs.ErrNotExist)
	case errors.Is(err, errVersionTimeout):
		return v, &provider.StartError{Message: texts.AgentVersionTimeout(Name, versionProbeTimeout), Err: err}
	case !v.Known():
		return v, &provider.StartError{Message: texts.AgentVersionUnknown(Name, MinVersion.String(), updateCommand), Err: errVersionUnknown}
	case !v.AtLeast(MinVersion):
		return v, &provider.StartError{Message: texts.AgentVersionTooOld(Name, v.String(), MinVersion.String(), updateCommand), Err: errTooOld}
	}
	return v, nil
}

// cliVersion is the version of the CLI name, found as a plan agent's is
// (findCLI: the PATH of the user's environment as the engine keeps it, so
// one that is found starts no shell), read once per install
// (installedVersions). found is false when there is no such file. err says
// why a CLI that is found has no version (cliVersions.version).
func (p *Provider) cliVersion(ctx context.Context, name string) (v agentkit.Version, found bool, err error) {
	path := findCLI(p.opts.Shell, name, nil)
	if path == "" {
		return "", false, nil
	}
	v, err = installedVersions.version(ctx, p.opts.Shell, path, p.opts.Env, p.opts.Logger)
	return v, true, err
}

// version is the version of the CLI at path, read once per install: its
// path with links resolved and the file's modification time, so an update
// (`claude update` installs a new file) is read again. err says why it has
// none: errVersionTimeout when it did not answer in time, errVersionUnknown
// otherwise, joined with a *term.NotStartedError when it did not start.
func (c *cliVersions) version(ctx context.Context, shell, path string, env []string, log *slog.Logger) (agentkit.Version, error) {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	key := versionKey{path: path}
	if fi, err := os.Stat(path); err == nil {
		key.mtime = fi.ModTime()
	}
	c.mu.Lock()
	if v, ok := c.read[key]; ok {
		c.mu.Unlock()
		return v, nil
	}
	run := c.running[key]
	if run == nil {
		run = &versionRun{done: make(chan struct{})}
		if c.running == nil {
			c.running = map[versionKey]*versionRun{}
		}
		c.running[key] = run
		// The run is not its first caller's: the others wait for it too,
		// so one that gives up does not end it (a context of the caller's
		// without its end). Its own limit does.
		go c.readVersion(context.WithoutCancel(ctx), shell, env, log, key, run)
	}
	c.mu.Unlock()
	select {
	case <-run.done:
		return run.v, run.err
	case <-ctx.Done():
		return "", errors.Join(errVersionUnknown, ctx.Err())
	}
}

// readVersion runs `claude --version` for the install key and gives the
// result to the checks that wait for run, keeping a version that was read.
// ctx is not a caller's to end: the run is every waiting check's.
func (c *cliVersions) readVersion(ctx context.Context, shell string, env []string, log *slog.Logger, key versionKey, run *versionRun) {
	v, err := probeCLIVersion(ctx, shell, key.path, env)
	switch {
	case err != nil:
		log.Warn("claudecode: the CLI's version could not be read", "executable", key.path, "error", err)
	case !v.AtLeast(MinVersion):
		log.Warn("claudecode: the CLI is too old: the provider is not offered", "found", v.String(), "minimum", MinVersion.String(), "executable", key.path)
	}
	c.mu.Lock()
	if err == nil {
		if c.read == nil {
			c.read = map[versionKey]agentkit.Version{}
		}
		c.read[key] = v
	}
	delete(c.running, key)
	c.mu.Unlock()
	run.v, run.err = v, err
	close(run.done)
}

// probeCLIVersion runs `claude --version` (term.Version: the CLI at path
// itself, as the engine's own child and with no shell, an npm shim as the
// program it stands for, in a tree of its own that is killed at the
// limit). A CLI that did not answer within the limit is errVersionTimeout
// (the check's own limit, not ctx's end); one that failed or printed no
// version, errVersionUnknown, joined with why (a *term.NotStartedError
// when it did not start).
func probeCLIVersion(parent context.Context, shell, path string, env []string) (agentkit.Version, error) {
	ctx, cancel := context.WithTimeout(parent, versionProbeTimeout)
	defer cancel()
	out, err := term.Version(ctx, path, cliEnviron(shell, path, env))
	switch {
	case parent.Err() != nil:
		return "", errors.Join(errVersionUnknown, parent.Err())
	case ctx.Err() != nil:
		return "", errVersionTimeout
	case err != nil:
		return "", errors.Join(errVersionUnknown, err)
	}
	v, ok := parseCLIVersion([]byte(out))
	if !ok {
		return "", errVersionUnknown
	}
	return v, nil
}

// cliEnviron is the environment of the CLI at exe run by the engine itself,
// with no shell: the one rule of such a CLI (term.CLIEnv: the user's
// environment as the engine keeps it, so a CLI that needs a program of the
// rc file's PATH, as an npm install needs node, starts) with env over it,
// without a parent session's markers. The shell has a limit of its own.
func cliEnviron(shell, exe string, env []string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), agentkit.LookupTimeout)
	defer cancel()
	return withoutParentMarkers(term.CLIEnv(ctx, shell, exe, nil, env...), nil)
}
