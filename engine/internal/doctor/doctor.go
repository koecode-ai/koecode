// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package doctor checks what the engine needs from the machine (`koecode
// doctor`): git, an agent CLI with its session, the engine's
// TCP port, the clock, the free disk and that it does not run as root.
//
// Every check takes what it needs from a Config whose hooks the tests
// replace (the PATH as the login shell sees it, the commands, the time of
// reference, the free space, the port), so no test touches the machine.
// The checks run at the same time and each one is bounded, so the whole
// doctor ends within the context the caller gives it.
package doctor

import (
	"context"
	"net"
	"sync"
	"time"
)

// Status is how a check went.
type Status int

const (
	// OK: what the engine needs is there.
	OK Status = iota
	// Info: nothing to do (an optional CLI that is not installed).
	Info
	// Warn: worth a look, but the engine works.
	Warn
	// Fail: the engine will not work until it is fixed.
	Fail
)

// Result is one line of doctor: the check's name, its status, what it
// found and, for warnings and failures, what to do.
type Result struct {
	Name   string
	Status Status
	Detail string
	Fix    string
}

// Failed reports whether any result is a failure (warnings do not count).
func Failed(results []Result) bool {
	for _, r := range results {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

// Config is what the checks take from the machine.
type Config struct {
	// ListenAddr is the engine's TCP address (":8765", the --listen value),
	// or "none" when the engine listens on no port.
	ListenAddr string
	// DataDir is the engine's data folder, for the free space (it may not
	// exist yet: its nearest existing parent is measured).
	DataDir string
	// EngineID is this machine's engine id, "" when it has none yet: a
	// port held by the engine with this id is the engine's own.
	EngineID string
	// Elevated reports whether doctor runs as root, or on Windows
	// elevated (platform.Elevated): a failure on Unix, a fact on Windows.
	Elevated bool
	// User is the login name, for the user line.
	User string

	// Environ is doctor's own environment: the user's terminal.
	Environ []string
	// ServiceEnv is the environment the service starts the engine with
	// (HOME, SHELL, PATH, the language, XDG_*): the engine looks for the
	// CLIs with it, and the sessions see what a login shell adds to it.
	ServiceEnv []string

	// LookPath finds a command as the engine does (term.LookPath in the
	// login shell, with env); "" is not found.
	LookPath func(ctx context.Context, name string, env []string) string
	// Run runs exe with env and returns what it printed (stdout and stderr)
	// and its exit code; err is set when it could not run or did not end.
	Run func(ctx context.Context, env []string, exe string, args ...string) (out string, code int, err error)
	// Version is what exe, run with env, says of its version (term.Version):
	// err is set when it could not run, failed or did not end.
	Version func(ctx context.Context, env []string, exe string) (string, error)
	// LoginEnv is the environment a login shell started with env has (the
	// one the service's sessions see).
	LoginEnv func(ctx context.Context, env []string) ([]string, error)
	// Now is the machine's clock.
	Now func() time.Time
	// ReferenceTime is the time of reference (the Date of an HTTPS answer
	// of get.koecode.ai).
	ReferenceTime func(ctx context.Context) (time.Time, error)
	// FreeSpace is the free space of the file system holding a path.
	FreeSpace func(path string) (uint64, error)
	// Listen opens a TCP listener (net.Listen), to see whether the port is
	// free.
	Listen func(network, addr string) (net.Listener, error)
	// ProbeEngine returns the engine id of the KoeCode engine answering on
	// addr, or an error when what answers is not one.
	ProbeEngine func(ctx context.Context, addr string) (string, error)
	// LongPaths reports whether the system lets programs use paths past
	// 260 characters (platform.LongPathsEnabled); nil where there is no
	// such limit, and no line is shown.
	LongPaths func() (bool, error)
	// Windows makes the fixes Windows's (git for Windows).
	Windows bool
}

// Timeouts of each check. The caller's context bounds them all.
const (
	lookPathTimeout = 3 * time.Second
	commandTimeout  = 4 * time.Second
	clockTimeout    = 4 * time.Second
	probeTimeout    = 2 * time.Second
)

// Run runs every check at the same time and returns their results in a
// fixed order: the user, git, long paths (Windows), the agent CLIs, the port,
// the clock and the disk.
func Run(ctx context.Context, cfg Config) []Result {
	checks := []func(context.Context, Config) []Result{
		one(checkUser),
		one(checkGit),
		checkLongPaths,
		checkAgents,
		one(checkPort),
		one(checkClock),
		one(checkDisk),
	}
	out := make([][]Result, len(checks))
	var wg sync.WaitGroup
	for i, check := range checks {
		wg.Go(func() { out[i] = check(ctx, cfg) })
	}
	wg.Wait()
	var results []Result
	for _, r := range out {
		results = append(results, r...)
	}
	return results
}

func one(check func(context.Context, Config) Result) func(context.Context, Config) []Result {
	return func(ctx context.Context, cfg Config) []Result { return []Result{check(ctx, cfg)} }
}
