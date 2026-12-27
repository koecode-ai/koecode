// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
)

// runOptions are the flags of `koecode run`.
type runOptions struct {
	cwd            string
	resume         string
	permissionMode string
	dataDir        string
	verbose        bool
}

// runHooks lets tests replace what `koecode run` would take from the
// machine: the providers (fakeclaude instead of claude) and the grace
// period when closing.
type runHooks struct {
	providers func() []provider.Provider
	grace     time.Duration
}

// runViewerID names the terminal's viewer in the engine (terminal_driver).
const runViewerID = "koecode-run"

// shutdownTimeout bounds closing the session when the run ends.
const shutdownTimeout = 15 * time.Second

func parseRunFlags(env *cliEnv, args []string) (runOptions, error) {
	var o runOptions
	fs := newFlagSet(env, "run")
	fs.StringVar(&o.cwd, "cwd", ".", "working directory of the session")
	fs.StringVar(&o.resume, "resume", "", "Claude Code session id to resume")
	fs.StringVar(&o.permissionMode, "permission-mode", "", "permission mode (default, acceptEdits, plan, bypassPermissions)")
	fs.StringVar(&o.dataDir, "data-dir", "", engineFlagUsage.dataDir)
	fs.BoolVar(&o.verbose, "verbose", false, "also write the event log to stderr")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if !noArgs(env, fs) {
		return o, errors.New("unexpected arguments")
	}
	switch koewire.PermissionMode(o.permissionMode) {
	case "", koewire.PermissionModeDefault, koewire.PermissionModeAcceptEdits, koewire.PermissionModePlan, koewire.PermissionModeBypassPermissions:
	default:
		err := fmt.Errorf("invalid permission mode: %s (default, acceptEdits, plan, bypassPermissions)", o.permissionMode)
		fmt.Fprintln(env.stderr, err)
		return o, err
	}
	return o, nil
}

// runCommand is `koecode run --cwd <dir>`: one session of the agent
// with the current terminal in raw mode connected to its PTY, its hook and
// session events written to a log file (and to stderr with --verbose). It
// ends when the agent's CLI ends, with the terminal as it was, and returns
// the CLI's exit code.
func runCommand(env *cliEnv, args []string) int {
	o, err := parseRunFlags(env, args)
	if err != nil {
		return 2
	}
	cwd, err := filepath.Abs(o.cwd)
	if err == nil {
		var st os.FileInfo
		if st, err = os.Stat(cwd); err == nil && !st.IsDir() {
			err = syscall.ENOTDIR
		}
	}
	if err != nil {
		fmt.Fprintf(env.stderr, "invalid working directory %s: %v\n", o.cwd, err)
		return 2
	}
	dirs, err := dataDirs(o.dataDir, true)
	if err != nil {
		fmt.Fprintln(env.stderr, err)
		return 1
	}
	hooks := env.runHooks()

	// The terminal, when there is one: its size is the PTY's, and it goes
	// raw while the session runs.
	in, _ := env.stdin.(*os.File)
	tty := in != nil && platform.IsTerminal(int(in.Fd()))
	var cols, rows uint16
	if tty {
		cols, rows, _ = platform.TerminalSize(int(in.Fd()))
	}
	var raw atomic.Bool
	errOut := &crlfWriter{w: env.stderr, raw: &raw}

	log, logPath, err := openRunLog(dirs.State, o.verbose, errOut)
	if err != nil {
		fmt.Fprintf(env.stderr, "cannot create the event log: %v\n", err)
		return 1
	}
	defer log.Close()
	fmt.Fprintf(env.stderr, "event log: %s\n", logPath)

	trackerError := func(err error) { log.Printf("process tracker: %v", err) }
	tracker, err := openRunTracker(dirs.State, hooks.grace, trackerError)
	if err != nil {
		fmt.Fprintf(env.stderr, "error: %v\n", err)
		return 1
	}
	tracker.OnError(trackerError)
	agents, err := engineAgents(hooks.providers, nil, dirs.State, nil, nil)
	if err != nil {
		fmt.Fprintf(env.stderr, "error: %v\n", err)
		return 1
	}
	m, err := session.NewManager(session.Config{
		StateDir:  dirs.State,
		Providers: agents.Providers,
		Agents:    agents.Catalog,
		Host:      host.New(host.Config{Tracker: tracker, Grace: hooks.grace}),
		Grace:     hooks.grace,
		Cols:      cols,
		Rows:      rows,
		OnError: func(id string, err error) {
			log.Printf("session %s: %v", id, err)
		},
		OnHook: log.logHook,
	})
	if err != nil {
		fmt.Fprintf(env.stderr, "error: %v\n", err)
		return 1
	}
	if p := m.Recovered(); p != "" {
		log.Printf("registry corrupt, moved to %s", p)
	}
	logCtx, stopLog := context.WithCancel(context.Background())
	logRun := logEvents(logCtx, m, log)
	logged := make(chan struct{})
	go func() {
		defer close(logged)
		logRun()
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := m.Shutdown(ctx); err != nil {
			var late *session.StopTimeoutError
			if errors.As(err, &late) {
				log.Printf("sessions did not stop before the deadline: %s", strings.Join(late.Sessions, ", "))
			} else {
				log.Printf("shutdown: %v", err)
			}
		}
		stopLog()
		<-logged
		releaseRunTracker(dirs.State, hooks.grace, trackerError)
	}()

	ctx := context.Background()
	id, err := startRunSession(ctx, m, o, cwd)
	if err != nil {
		log.Printf("start failed: %v", err)
		fmt.Fprintf(env.stderr, "Could not start the session: %v\n", err)
		return 1
	}
	log.Printf("session %s started in %s", id, cwd)
	agent, err := m.Terminal(id, term.SlotAgent)
	if err != nil {
		// The agent ended before we could attach to it.
		_ = m.Wait(ctx, id)
		fmt.Fprintf(env.stderr, "Session %s is not running\n", id)
		return 1
	}

	if tty {
		restore, err := platform.MakeRaw(int(in.Fd()))
		if err == nil {
			raw.Store(true)
			defer func() {
				_ = restore()
				raw.Store(false)
			}()
		}
	}
	code := attach(ctx, env, agent, in, tty, cols, rows, func() { _ = m.Close(context.Background(), id) })
	_ = m.Wait(ctx, id)
	log.Printf("session %s ended, exit code %d", id, code)
	return code
}

// startRunSession creates the session, or resumes the one --resume names:
// a KoeCode session id or the agent's own session id. An agent session the
// registry does not know becomes a new KoeCode session that continues it.
func startRunSession(ctx context.Context, m *session.Manager, o runOptions, cwd string) (string, error) {
	mode := koewire.PermissionMode(o.permissionMode)
	if o.resume == "" {
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: cwd, PermissionMode: mode})
		return rec.ID(), err
	}
	var id, agentID string
	for _, r := range m.Store().Sessions() {
		if strings.EqualFold(r.ID(), o.resume) || strings.EqualFold(r.AgentSessionID, o.resume) {
			id = r.ID()
			break
		}
	}
	if id == "" {
		rec, err := m.Create(ctx, session.CreateRequest{Cwd: cwd, PermissionMode: mode, NoStart: true})
		if err != nil {
			return "", err
		}
		id, agentID = rec.ID(), o.resume
	}
	// Only the fields --resume and --permission-mode set are written, on
	// the record as it is now.
	if _, err := m.UpdateSaved(id, func(r *session.Record) bool {
		changed := false
		if agentID != "" && r.AgentSessionID != agentID {
			r.AgentSessionID, changed = agentID, true
		}
		if mode != "" && r.PermissionMode != mode {
			r.PermissionMode, changed = mode, true
		}
		return changed
	}); err != nil {
		return "", err
	}
	return id, m.Resume(ctx, id)
}

// attach connects the terminal to the agent's PTY until the agent ends:
// output to stdout, stdin to the PTY, the window size to the PTY. A
// termination signal closes the session (stop). It returns the agent's
// exit code.
func attach(ctx context.Context, env *cliEnv, agent *term.Terminal, in *os.File, tty bool, cols, rows uint16, stop func()) int {
	viewer, snapshot, err := agent.Subscribe(term.SubscribeOptions{ID: runViewerID, Cols: cols, Rows: rows, Drive: true})
	if err != nil {
		_, _ = env.stdout.Write(agent.Dump())
		<-agent.Done()
		return agent.ExitCode()
	}
	defer viewer.Close()
	_, _ = env.stdout.Write(snapshot)

	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := env.stdin.Read(buf)
			if n > 0 {
				if viewer.Input(append([]byte(nil), buf[:n]...)) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, resizeSignal, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT)
	defer signal.Stop(sigs)
	go func() {
		for {
			select {
			case s := <-sigs:
				if s == resizeSignal {
					if tty {
						if c, r, err := platform.TerminalSize(int(in.Fd())); err == nil {
							_, _ = viewer.Resize(c, r)
						}
					}
					continue
				}
				stop()
			case <-agent.Done():
				return
			}
		}
	}()

	for {
		ev, err := viewer.Next(ctx)
		if err != nil {
			break
		}
		switch ev.Kind {
		case term.EventOutput:
			_, _ = env.stdout.Write(ev.Data)
		case term.EventResync:
			// Output was dropped: repaint from the dump.
			_, _ = io.WriteString(env.stdout, "\x1b[H\x1b[2J")
			_, _ = env.stdout.Write(ev.Data)
		case term.EventExit:
			return ev.ExitCode
		}
	}
	<-agent.Done()
	return agent.ExitCode()
}

// crlfWriter writes to w, turning "\n" into "\r\n" while the terminal is
// raw (no output processing), so log lines on stderr start at column 0.
type crlfWriter struct {
	w   io.Writer
	raw *atomic.Bool
}

func (c *crlfWriter) Write(p []byte) (int, error) {
	if !c.raw.Load() {
		return c.w.Write(p)
	}
	_, err := c.w.Write([]byte(strings.ReplaceAll(string(p), "\n", "\r\n")))
	return len(p), err
}
