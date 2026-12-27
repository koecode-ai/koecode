// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"koecode.ai/engine/internal/platform"
)

// openAsAgent opens the pipe's write end as the agent does: a file opened
// for writing (Qwen Code's --json-file; node has no O_NONBLOCK here),
// which on a pipe's name connects to it.
func openAsAgent(t *testing.T, name string) *os.File {
	t.Helper()
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("the agent cannot open the stream: %v", err)
	}
	return f
}

// checkStreamFile checks the stream's file the agent is told: a pipe's
// name, with nothing at path.
func checkStreamFile(t *testing.T, told, path string) {
	t.Helper()
	if !platform.IsPipeName(told) {
		t.Errorf("the agent is told %s, want a pipe's name", told)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("something is at %s: %v", path, err)
	}
}

// envStreamWriter names the pipe TestStreamPipeWriter writes to.
const envStreamWriter = "KOECODE_TEST_STREAM_WRITER"

// The agent's process ending closes its end: the stream ends there, as
// when the agent closes it. The writer is a process of its own
// (TestStreamPipeWriter) that opens the pipe, writes the stream's start
// and exits without closing it.
func TestStreamPipeProcessEnd(t *testing.T) {
	p, err := OpenStreamPipe(filepath.Join(t.TempDir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	got := readPipe(p, StreamConfig{Running: func() bool { return false }})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run", "^TestStreamPipeWriter$")
	cmd.Env = append(os.Environ(), envStreamWriter+"="+p.Path())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the writer: %v\n%s", err, out)
	}
	g := waitStream(t, got)
	if len(g.starts) != 1 || !slices.Equal(g.ends, []StreamEnd{StreamExited}) {
		t.Fatalf("%d starts, ends %v", len(g.starts), g.ends)
	}
}

// TestStreamPipeWriter is TestStreamPipeProcessEnd's agent, in a process
// of its own.
func TestStreamPipeWriter(t *testing.T) {
	name := os.Getenv(envStreamWriter)
	if name == "" {
		t.Skip("the writer of TestStreamPipeProcessEnd")
	}
	f := openAsAgent(t, name)
	if _, err := f.WriteString(streamStartLine + "\n"); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}
