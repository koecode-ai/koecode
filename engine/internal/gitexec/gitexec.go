// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package gitexec runs git for the engine: a limit of processes at once, a
// deadline per process that ends its whole tree, an environment that never
// prompts, stdin from /dev/null and a bounded output. It is the only place
// the engine starts git from: the git area and the plans each own a Runner.
// It imports no area of internal/domain.
package gitexec

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/term"
)

// The limits of the git the engine runs: the defaults of Options.
const (
	// maxConcurrent is how many git processes one Runner may run at once;
	// the rest wait for a slot.
	maxConcurrent = 4
	// readTimeout and writeTimeout are how long a read (status, diff, show)
	// and a mutation (add, reset, checkout, clean, commit) may run, from
	// the start of the process.
	readTimeout  = 30 * time.Second
	writeTimeout = 300 * time.Second
	// killGrace is how long a process tree has between SIGTERM and
	// SIGKILL.
	killGrace = 2 * time.Second
	// stderrLimit bounds what is kept of stderr (the message of a git that
	// failed).
	stderrLimit = 16 << 10
)

// MaxOutput bounds the stdout of a run with no limit, so a huge diff never
// takes GiBs of memory.
const MaxOutput = 64 << 20

// ErrUnavailable is a git that is not installed, does not start, or runs
// past its deadline (or, for a read, whose call ended first).
var ErrUnavailable = errors.New("git is not available")

// Mode is what a git run does: a Read is cancelled with its call, a Write
// (a mutation) only by its deadline (a discard_all half done is worse than
// one whose client went away).
type Mode int

const (
	Read Mode = iota
	Write
)

// localEnv are the variables that point git at a repository or change how
// it reads one (git rev-parse --local-env-vars, and the pathspec and
// terminal ones the runner sets itself): an engine started from inside a
// hook must not hand them to the git it runs.
var localEnv = []string{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES",
	"GIT_CONFIG",
	"GIT_CONFIG_PARAMETERS",
	"GIT_CONFIG_COUNT",
	"GIT_OBJECT_DIRECTORY",
	"GIT_DIR",
	"GIT_WORK_TREE",
	"GIT_IMPLICIT_WORK_TREE",
	"GIT_GRAFT_FILE",
	"GIT_INDEX_FILE",
	"GIT_NO_REPLACE_OBJECTS",
	"GIT_REPLACE_REF_BASE",
	"GIT_PREFIX",
	"GIT_SHALLOW_FILE",
	"GIT_COMMON_DIR",
	"GIT_NAMESPACE",
	"GIT_EXTERNAL_DIFF",
	"GIT_TERMINAL_PROMPT",
	"GIT_OPTIONAL_LOCKS",
	"GIT_LITERAL_PATHSPECS",
	"GIT_GLOB_PATHSPECS",
	"GIT_NOGLOB_PATHSPECS",
	"GIT_ICASE_PATHSPECS",
	"LC_ALL",
}

// fixedEnv is what every git gets: it never prompts (no terminal, no
// credentials), reads take no optional lock (a status does not rewrite
// .git/index, which the watcher would see as a change), a pathspec is a
// path and never a pattern, and messages are in English.
var fixedEnv = []string{
	"GIT_TERMINAL_PROMPT=0",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_LITERAL_PATHSPECS=1",
	"LC_ALL=C",
}

// gitEnv is the environment of a git: the engine's, less localEnv, plus
// fixedEnv.
func gitEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+len(fixedEnv))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, l := range localEnv {
			if name == l {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return append(out, fixedEnv...)
}

// Output is what a git run gave.
type Output struct {
	// Stdout is what it wrote, at most the run's limit; Stderr is the
	// start of what it wrote to stderr.
	Stdout, Stderr []byte
	// Code is its exit status (-1 when it was killed for overflowing).
	Code int
	// Overflow is true when it wrote more than the limit: the process was
	// killed, and Stdout is the start of what it wrote.
	Overflow bool
}

// OK reports whether git succeeded (exit status 0, output complete or cut
// by the limit).
func (o Output) OK() bool { return o.Code == 0 || o.Overflow }

// Message is git's error message: the first lines of stderr, trimmed, or
// of stdout when stderr is empty (a commit with nothing staged says why on
// stdout).
func (o Output) Message() string {
	text := o.Stderr
	if len(bytes.TrimSpace(text)) == 0 {
		text = o.Stdout[:min(len(o.Stdout), stderrLimit)]
	}
	msg := strings.TrimSpace(strings.ToValidUTF8(string(text), "�"))
	if msg == "" {
		return fmt.Sprintf("git exited with status %d", o.Code)
	}
	return msg
}

// Options are a Runner's limits; a zero field is the default.
type Options struct {
	// MaxConcurrent is how many git may run at once (4).
	MaxConcurrent int
	// ReadTimeout and WriteTimeout are how long a Read and a Write may run
	// (30 s and 300 s).
	ReadTimeout, WriteTimeout time.Duration
	// Grace is how long a tree has between SIGTERM and SIGKILL (2 s).
	Grace time.Duration
	// LookPath finds git: by default as the doctor and the agents' CLIs are
	// found (term.LookPath: the user's PATH, then the engine's, and on
	// Windows only a program, never a batch file). It is called on every
	// run, so installing git does not need a restart.
	LookPath func() (string, error)
}

// Runner runs git within its Options.
type Runner struct {
	sem          chan struct{}
	lookPath     func() (string, error)
	readTimeout  time.Duration
	writeTimeout time.Duration
	grace        time.Duration

	// started counts the processes started; active and peak are those
	// running now and the most at once.
	started atomic.Int64
	active  atomic.Int64
	peak    atomic.Int64
}

// New is a Runner with o's limits.
func New(o Options) *Runner {
	r := &Runner{
		sem:          make(chan struct{}, cmp.Or(o.MaxConcurrent, maxConcurrent)),
		lookPath:     o.LookPath,
		readTimeout:  cmp.Or(o.ReadTimeout, readTimeout),
		writeTimeout: cmp.Or(o.WriteTimeout, writeTimeout),
		grace:        cmp.Or(o.Grace, killGrace),
	}
	return r
}

// find is git's path: Options.LookPath's, else the one search of the
// engine's programs (term.LookPath, the shell the user's).
func (r *Runner) find(ctx context.Context) (string, error) {
	if r.lookPath != nil {
		return r.lookPath()
	}
	if exe, _ := term.LookPath(ctx, "", "git", nil); exe != "" {
		return exe, nil
	}
	return "", exec.ErrNotFound
}

// Started is how many git processes r has started (tests: no git while
// idle).
func (r *Runner) Started() int64 { return r.started.Load() }

// Peak is the most git processes r has run at once.
func (r *Runner) Peak() int64 { return r.peak.Load() }

// Run runs git with args in dir, env added to its environment (after the
// runner's, so it may set a variable the runner drops, such as
// GIT_INDEX_FILE). limit bounds stdout (0 is MaxOutput); past it the
// process is killed and the output marked Overflow.
//
// It fails with ErrUnavailable when git is not installed, does not start,
// runs past its deadline (its tree is killed), or, for a Read, when ctx
// ends first (waiting for a slot also ends with ctx). A Write ignores ctx's
// end: it waits for its slot and runs until its deadline even when the
// connection has closed. A git that exits with an error is not a failure
// of Run: the caller reads Output.Code.
func (r *Runner) Run(ctx context.Context, m Mode, dir string, limit int, env []string, args ...string) (Output, error) {
	if m == Write {
		// Not cancelled with its call: with a free slot and a closed
		// connection, the select below would otherwise skip it half of the
		// time (one step of a discard_all run, the next not).
		ctx = context.WithoutCancel(ctx)
	}
	path, err := r.find(ctx)
	if err != nil {
		return Output{}, fmt.Errorf("%w: git not found: %v", ErrUnavailable, err)
	}
	select {
	case r.sem <- struct{}{}:
	case <-ctx.Done():
		return Output{}, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
	}
	defer func() { <-r.sem }()
	if m == Read && ctx.Err() != nil {
		return Output{}, fmt.Errorf("%w: %v", ErrUnavailable, ctx.Err())
	}

	if limit <= 0 || limit > MaxOutput {
		limit = MaxOutput
	}
	stdout := &capWriter{limit: limit, full: make(chan struct{})}
	stderr := &capWriter{limit: stderrLimit}
	// Started as the engine starts every program it found (term.Spec.Cmd:
	// on Windows a batch file is refused, never run by cmd.exe, which
	// would parse a message's or a path's &, % and quotes again).
	cmd, err := term.Spec{Path: path, Args: append(slices.Clone(platformArgs), args...), Dir: dir, Env: append(gitEnv(), env...)}.Cmd()
	if err != nil {
		return Output{}, fmt.Errorf("%w: git did not start: %w", ErrUnavailable, err)
	}
	cmd.Stdin = nil // /dev/null
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	// A process of the tree that outlives git (a hook) keeps the pipes
	// open: Wait gives up on them after this.
	cmd.WaitDelay = r.grace

	tree, err := platform.StartTree(cmd, platform.TreeSpec{}, nil)
	if err != nil {
		return Output{}, fmt.Errorf("%w: git did not start: %v", ErrUnavailable, err)
	}
	r.started.Add(1)
	for n, p := r.active.Add(1), r.peak.Load(); n > p && !r.peak.CompareAndSwap(p, n); p = r.peak.Load() {
	}
	defer r.active.Add(-1)

	timeout := r.readTimeout
	var cancelled <-chan struct{}
	if m == Write {
		timeout = r.writeTimeout
	} else {
		cancelled = ctx.Done()
	}

	exited := make(chan struct{})
	var reason atomic.Value // why the tree was ended
	var endErr error        // what ending it reported, once killer is done
	var killer sync.WaitGroup
	killer.Go(func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-exited:
			return
		case <-timer.C:
			reason.Store(fmt.Sprintf("git ran for more than %s", timeout))
		case <-cancelled:
			reason.Store(ctx.Err().Error())
		case <-stdout.full:
			reason.Store("overflow")
		}
		// The whole tree, also what git left behind it (a hook that
		// ignores SIGTERM).
		endErr = platform.EndTrees([]*platform.ProcTree{tree}, time.Now().Add(r.grace))
	})

	werr := cmd.Wait()
	close(exited)
	killer.Wait()

	out := Output{Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes(), Overflow: stdout.over}
	if endErr != nil {
		why, _ := reason.Load().(string)
		return out, fmt.Errorf("%w: %s: %v", ErrUnavailable, why, endErr)
	}
	if why, _ := reason.Load().(string); why != "" && !out.Overflow {
		return out, fmt.Errorf("%w: %s", ErrUnavailable, why)
	}
	switch e := werr.(type) {
	case nil:
	case *exec.ExitError:
		out.Code = e.ExitCode()
	default:
		if !errors.Is(werr, exec.ErrWaitDelay) && !out.Overflow {
			return out, fmt.Errorf("%w: git: %v", ErrUnavailable, werr)
		}
	}
	if out.Overflow {
		out.Code = -1
	}
	return out, nil
}

// capWriter keeps the first limit bytes written to it and drops the rest;
// it never fails, so the process is not cut by a broken pipe before it is
// killed. full (when not nil) is closed the first time it overflows.
type capWriter struct {
	limit int
	buf   bytes.Buffer
	over  bool
	full  chan struct{}
}

func (w *capWriter) Write(p []byte) (int, error) {
	room := w.limit - w.buf.Len()
	if room >= len(p) {
		w.buf.Write(p)
		return len(p), nil
	}
	if room > 0 {
		w.buf.Write(p[:room])
	}
	if !w.over {
		w.over = true
		if w.full != nil {
			close(w.full)
		}
	}
	return len(p), nil
}
