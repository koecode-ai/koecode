// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// LogsDir is the folder of the state directory with the logs of `koecode
// run`, one file per run.
const LogsDir = "logs"

// RunsDir is the folder of the state directory where each `koecode run`
// keeps the process groups it started (runs/<pid>/processes.json), apart
// from the engine's and from other runs, so that starting one never ends
// another's agent.
const RunsDir = "runs"

// stderrLineLimit cuts long log lines on stderr (the file keeps them whole).
const stderrLineLimit = 400

// runLog writes the event log of a run: to its file, and to stderr too
// with --verbose (lines cut to stderrLineLimit).
type runLog struct {
	mu     sync.Mutex
	file   *os.File
	stderr io.Writer // nil without --verbose
}

// openRunLog creates logs/run-<UTC time>-<pid>.log (0600) in the state
// directory.
func openRunLog(stateDir string, verbose bool, stderr io.Writer) (*runLog, string, error) {
	dir := filepath.Join(stateDir, LogsDir)
	if err := platform.EnsureDir(dir); err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("run-%s-%d.log", time.Now().UTC().Format("20060102-150405"), os.Getpid())
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, "", err
	}
	l := &runLog{file: f}
	if verbose {
		l.stderr = stderr
	}
	return l, path, nil
}

// line writes one entry stamped with t.
func (l *runLog) line(t time.Time, text string) {
	if t.IsZero() {
		t = time.Now()
	}
	stamp := t.UTC().Format("2006-01-02T15:04:05.000Z")
	l.mu.Lock()
	defer l.mu.Unlock()
	fmt.Fprintf(l.file, "%s %s\n", stamp, text)
	if l.stderr != nil {
		text = ids.ClipEllipsis(text, stderrLineLimit)
		fmt.Fprintf(l.stderr, "%s %s\n", stamp, text)
	}
}

// Printf writes a note of the run itself.
func (l *runLog) Printf(format string, args ...any) {
	l.line(time.Time{}, "run "+fmt.Sprintf(format, args...))
}

func (l *runLog) Close() error { return l.file.Close() }

// logEvents subscribes to src and returns the loop that writes every
// event until ctx ends, as `event <type> <JSON frame>` (KoeWire). A log cut off
// for being behind writes one line saying events were missed. The agent's
// hooks are not on the bus: logHook writes them.
func logEvents(ctx context.Context, src session.Subscriber, log *runLog) (run func()) {
	return session.Follow(ctx, src, session.SubscribeOptions{},
		func(ev session.Event) { log.line(ev.Time, formatEvent(ev)) },
		func() { log.Printf("events missed: the log fell behind") })
}

// logHook writes one hook of a session's agent as `hook <name> <body>`
// (session.Config.OnHook).
func (l *runLog) logHook(_, _, name string, raw json.RawMessage, t time.Time) {
	l.line(t, "hook "+name+" "+compactJSON(raw))
}

// formatEvent is the log text of one event.
func formatEvent(ev session.Event) string {
	if ev.Frame == nil {
		return "event ?"
	}
	body, err := koewire.EncodeJSON(koewire.NewFrame(ev.Frame))
	if err != nil {
		return fmt.Sprintf("event %s (%v)", ev.Frame.MessageType(), err)
	}
	return fmt.Sprintf("event %s %s", ev.Frame.MessageType(), body)
}

func compactJSON(raw []byte) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return string(bytes.ReplaceAll(raw, []byte("\n"), []byte(" ")))
	}
	return b.String()
}

// openRunTracker ends what earlier runs that died left running (their
// runs/<pid> folders whose process is gone) and opens this run's tracker.
// What their ending reports (groups still there after SIGKILL) goes to
// onError.
func openRunTracker(stateDir string, grace time.Duration, onError func(error)) (*host.Tracker, error) {
	root := filepath.Join(stateDir, RunsDir)
	if err := platform.EnsureDir(root); err != nil {
		return nil, err
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !e.IsDir() || pid == os.Getpid() || platform.ProcessExists(pid) {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if t, err := host.OpenTracker(dir); err == nil {
			if _, err := t.CleanupStale(grace); err != nil {
				onError(fmt.Errorf("run %d: %w", pid, err))
			}
		}
		_ = os.RemoveAll(dir)
	}
	own := filepath.Join(root, strconv.Itoa(os.Getpid()))
	if err := platform.EnsureDir(own); err != nil {
		return nil, err
	}
	return host.OpenTracker(own)
}

// releaseRunTracker ends whatever this run's tracker still lists (nothing,
// unless closing the session timed out) and removes its folder; what the
// ending reports goes to onError.
func releaseRunTracker(stateDir string, grace time.Duration, onError func(error)) {
	own := filepath.Join(stateDir, RunsDir, strconv.Itoa(os.Getpid()))
	if t, err := host.OpenTracker(own); err == nil {
		if _, err := t.CleanupStale(grace); err != nil {
			onError(err)
		}
	}
	_ = os.RemoveAll(own)
}
