// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
)

// recordedCommands are the names of the input file's commands of Qwen Code
// 0.29.9, whose recordings the tests compare with.
var recordedCommands = InputCommands{Submit: "submit", Answer: "confirmation_response"}

func newInputFile(t *testing.T) *InputFile {
	t.Helper()
	w, err := CreateInputFile(filepath.Join(t.TempDir(), "input.jsonl"), recordedCommands)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func fileLines(t *testing.T, path string) [][]byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 0 && data[len(data)-1] != '\n' {
		t.Fatalf("the file ends in the middle of a line: %q", data)
	}
	return bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
}

func sameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("%q: %v", got, err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("wrote %s, recorded %s", got, want)
	}
}

// The two commands are written as the agent read them in the recordings:
// a prompt (text) and the answers that allowed and refused a request
// (permission, permission_refused), one JSON line each, in order.
func TestInputFileCommands(t *testing.T) {
	submit := recordedLines(t, "text", "input")[0]
	allow := recordedLines(t, "permission", "input")[1]
	refuse := recordedLines(t, "permission_refused", "input")[1]
	var prompt struct{ Text string }
	var answer struct {
		RequestID string `json:"request_id"`
	}
	_ = json.Unmarshal(submit, &prompt)
	_ = json.Unmarshal(allow, &answer)

	w := newInputFile(t)
	for _, err := range []error{w.Submit(prompt.Text), w.Answer(answer.RequestID, true), w.Answer(answer.RequestID, false)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	lines := fileLines(t, w.Path())
	if len(lines) != 3 {
		t.Fatalf("lines %q", lines)
	}
	for i, want := range [][]byte{submit, allow, refuse} {
		sameJSON(t, lines[i], want)
	}
}

// The file is the session's own: new (a file or a link already there is
// refused, and left as it was), 0600, and only appended to: a write goes
// at the end of the file whatever was done to it, never where the last
// one ended.
func TestInputFileOwnAndAppended(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input.jsonl")
	if err := os.WriteFile(path, []byte("theirs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateInputFile(path, recordedCommands); err == nil {
		t.Fatal("a file already there was taken")
	}
	if data, _ := os.ReadFile(path); string(data) != "theirs\n" {
		t.Fatalf("the file there became %q", data)
	}
	link := filepath.Join(dir, "link.jsonl")
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), link); err == nil {
		if _, err := CreateInputFile(link, recordedCommands); err == nil {
			t.Error("a link was followed")
		}
		if _, err := os.Stat(filepath.Join(dir, "elsewhere")); !os.IsNotExist(err) {
			t.Errorf("the link's target was made: %v", err)
		}
	}

	w := newInputFile(t)
	if fi, err := os.Stat(w.Path()); err != nil || (fi.Mode().Perm() != 0o600 && runtime.GOOS != "windows") {
		t.Fatalf("mode %v, %v", fi.Mode(), err)
	}
	if err := w.Submit("first"); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(w.Path(), 0); err != nil {
		t.Fatal(err)
	}
	if err := w.Submit("second"); err != nil {
		t.Fatal(err)
	}
	lines := fileLines(t, w.Path())
	if len(lines) != 1 {
		t.Fatalf("lines %q: the write did not go at the end", lines)
	}
	sameJSON(t, lines[0], []byte(`{"type":"submit","text":"second"}`))
}

// Commands from many goroutines land as whole lines.
func TestInputFileWholeLines(t *testing.T) {
	w := newInputFile(t)
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			if err := w.Submit(fmt.Sprintf("prompt %d %s", i, bytes.Repeat([]byte("x"), 4096))); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	lines := fileLines(t, w.Path())
	if len(lines) != 50 {
		t.Fatalf("%d lines", len(lines))
	}
	for _, l := range lines {
		if !json.Valid(l) {
			t.Fatalf("a broken line: %.80q", l)
		}
	}
}

// Nothing is written once the file is closed, nor a command without its
// value, nor with commands not named.
func TestInputFileRefuses(t *testing.T) {
	if _, err := CreateInputFile(filepath.Join(t.TempDir(), "in"), InputCommands{Submit: "submit"}); err == nil {
		t.Error("commands not named were taken")
	}
	w := newInputFile(t)
	if err := w.Submit(""); err == nil {
		t.Error("an empty prompt was written")
	}
	if err := w.Answer("", true); err == nil {
		t.Error("an answer to no request was written")
	}
	for range 2 {
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Submit("late"); !errors.Is(err, ErrInputFileClosed) {
		t.Errorf("after close: %v", err)
	}
	if err := w.Answer("r", true); !errors.Is(err, ErrInputFileClosed) {
		t.Errorf("after close: %v", err)
	}
	if data, _ := os.ReadFile(w.Path()); len(data) != 0 {
		t.Errorf("the file holds %q", data)
	}
}
