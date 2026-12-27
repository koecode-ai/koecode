// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/testguard"
	"koecode.ai/engine/internal/testutil/fakeclaude/recordings"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/fakekit"
)

// A replay plays a recording of the real CLI (package recordings) in its
// order: what the CLI sent (hooks, status lines, transcript lines, its
// reports to the terminal) goes out as it was recorded, with this run's
// values in the placeholders, and each thing the engine typed is waited
// for and must be what the recording typed. The screens are a reference
// and are not drawn. Once the recording ends, the fake stays at rest
// until it is signalled.

// errReplay is a replay that cannot go on: the engine typed something else
// than the recording.
const errReplay = 3

// replay plays rec, a recording of the TUI, and returns the exit code.
func (f *fake) replay(rec *recordings.Recording) int {
	if rec.Meta.Mode != recordings.ModeTUI {
		fakekit.Exit(2, "fakeclaude: recording", rec.Meta.Name, "is not of the TUI")
	}
	f.logf("replay %s --session-id %s pid %d", rec.Meta.Name, f.sessionID, os.Getpid())
	defer f.start()()
	home, _ := os.UserHomeDir()
	v := replayValues(f.sessionID, f.cwd, home)
	v.HookURL = f.hookURL()
	pace, last := fakekit.Pace(script.EnvReplayPace), ""
	for _, l := range rec.Lines {
		if l.Kind == recordings.KindScreen {
			continue
		}
		if pace > 0 && paced(last) && last != l.Kind {
			time.Sleep(pace)
		}
		last = l.Kind
		switch l.Kind {
		case recordings.KindInput:
			if code, done := f.replayInput(rec.Meta.Name, l); done {
				return code
			}
		case recordings.KindHook:
			f.hookMu.Lock()
			f.fire(l.Hook, v.Expand(l.Body))
			f.hookMu.Unlock()
			if l.Hook == "SessionStart" {
				// The REPL: the recordings keep no screen, and the CLI
				// draws its input box once it takes input.
				drawBox("")
			}
		case recordings.KindStatus:
			f.statusLineData(v.Expand(l.Body))
		case recordings.KindTranscript:
			path := filepath.Join(v.Projects, filepath.FromSlash(string(v.Expand([]byte(l.File)))))
			testguard.Write(path)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				f.logf("transcript dir: %v", err)
			}
			if err := fakekit.AppendJSON(path, json.RawMessage(v.Expand(l.Data))); err != nil {
				f.logf("transcript: %v", err)
			}
		case recordings.KindReport:
			fakekit.Report(string(v.Expand([]byte(l.Report))))
		}
	}
	if pace > 0 && paced(last) {
		time.Sleep(pace)
	}
	f.logf("replay done")
	for {
		prompt, ok := f.readPrompt()
		if !ok {
			f.logf("stdin closed")
			return 0
		}
		f.logf("prompt after the recording (%d bytes)", len(prompt))
	}
}

// paced reports whether a line of kind is one the engine follows on its
// own, which the replay waits after (script.EnvReplayPace): a hook waits for the
// engine's answer and an input for the engine, the others do not.
func paced(kind string) bool {
	return kind == recordings.KindTranscript || kind == recordings.KindStatus || kind == recordings.KindReport
}

// replayInput waits for what the engine typed at l: a prompt up to its
// Enter, or the keys of an answer or a cancel. done when the fake must
// end: stdin closed (code 0) or other keys (errReplay).
func (f *fake) replayInput(name string, l recordings.Line) (code int, done bool) {
	if l.Action == recordings.ActionPrompt {
		prompt, ok := f.readPrompt()
		if !ok {
			return 0, true
		}
		f.logf("prompt (%d bytes)", len(prompt))
		if prompt != l.Text {
			return f.replayMismatch(name, prompt, l.Text), true
		}
		return 0, false
	}
	// readKeys gives the Escape key's CSI u sequence as one ESC.
	want := strings.ReplaceAll(l.Keys, "\x1b[27u", "\x1b")
	var got []byte
	for len(got) < len(want) {
		b, ok := <-f.keys
		if !ok {
			return 0, true
		}
		got = append(got, b)
	}
	f.logf("%s keys %q", l.Action, got)
	if !bytes.Equal(got, []byte(want)) {
		return f.replayMismatch(name, string(got), want), true
	}
	if bytes.Contains(got, []byte{0x1b}) {
		f.drainEscape()
	}
	return 0, false
}

// replayMismatch says, on stderr and in the log, that the engine typed got
// where the recording typed want.
func (f *fake) replayMismatch(name, got, want string) int {
	msg := fmt.Sprintf("replay of %s: the engine typed %q, the recording %q", name, got, want)
	f.logf("%s", msg)
	fmt.Fprintln(os.Stderr, "fakeclaude:", msg)
	return errReplay
}

// hookURL is the URL of the HTTP hooks the settings define.
func (f *fake) hookURL() string {
	for _, h := range f.hooks["Stop"] {
		if h.Type == "http" {
			return h.URL
		}
	}
	return ""
}

// replayValues are what a replay puts in a recording's placeholders: the
// engine's conversation and folders, a new id for each recorded one, the
// time of each line.
func replayValues(session, cwd, home string) recordings.Values {
	idsOf := map[int]string{}
	tmp := os.TempDir()
	return recordings.Values{
		Session:  session,
		Dir:      cwd,
		Home:     home,
		Projects: claudecode.ProjectFolder(home, cwd),
		Root:     tmp,
		Tmp:      filepath.Join(tmp, "fakeclaude"),
		Socket:   filepath.Join(tmp, "fakeclaude.sock"),
		Slug:     "replayed-scripted-session",
		Now:      func() string { return time.Now().UTC().Format(time.RFC3339Nano) },
		ID: func(n int) string {
			if idsOf[n] == "" {
				idsOf[n] = ids.UUID()
			}
			return idsOf[n]
		},
	}
}

// replayPrint plays rec, a recording of `claude -p`: its stdout lines, then
// its exit code.
func replayPrint(rec *recordings.Recording) int {
	if rec.Meta.Mode != recordings.ModePrint {
		fakekit.Exit(2, "fakeclaude: recording", rec.Meta.Name, "is not of claude -p")
	}
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	v := replayValues(ids.UUID(), cwd, home)
	for _, l := range rec.Lines {
		switch l.Kind {
		case recordings.KindStdout:
			os.Stdout.Write(append(v.Expand(l.Stdout), '\n'))
		case recordings.KindExit:
			return *l.Code
		}
	}
	return 0
}
