// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/testbin"
)

// The test binary serves the engine's commands (the console probe), and is
// the late reader below when the variable names its report.
func TestMain(m *testing.M) {
	if report := os.Getenv(lateReaderEnv); report != "" {
		os.Exit(lateReader(report))
	}
	if asked := os.Getenv(silentProbeEnv); asked != "" {
		os.Exit(silentProbe(asked))
	}
	testbin.Main(m)
}

// silentProbeEnv names the file a silent probe creates once asked.
const silentProbeEnv = "KOECODE_TEST_SILENT_PROBE"

// silentProbe is a console probe that never answers, as one whose
// console hangs: it creates the file asked when the first question comes,
// then reads its input until it ends.
func silentProbe(asked string) int {
	b := make([]byte, 1)
	if _, err := os.Stdin.Read(b); err != nil {
		return 1
	}
	if err := os.WriteFile(asked, nil, 0o600); err != nil {
		return 1
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
	return 0
}

const lateReaderEnv = "KOECODE_TEST_LATE_READER"

// lateReader is a console program as Claude Code is at its start: its
// console in raw mode at once, but nothing read until it is told to (a
// line in the file go), long after. Then it reads its input and writes, to
// report, the size of each read, until it has read a full stop.
func lateReader(report string) int {
	in, err := windows.GetStdHandle(windows.STD_INPUT_HANDLE)
	if err != nil {
		return 1
	}
	var mode uint32
	if windows.GetConsoleMode(in, &mode) != nil {
		return 1
	}
	raw := mode &^ (windows.ENABLE_LINE_INPUT | windows.ENABLE_ECHO_INPUT | windows.ENABLE_PROCESSED_INPUT)
	if windows.SetConsoleMode(in, raw) != nil {
		return 1
	}
	os.Stdout.WriteString("raw\r\n")
	for {
		if _, err := os.Stat(report + ".go"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	var sizes []string
	var all bytes.Buffer
	buf := make([]byte, 64<<10)
	f := os.NewFile(uintptr(in), "conin")
	for !bytes.Contains(all.Bytes(), []byte(".")) {
		n, err := f.Read(buf)
		if n > 0 {
			sizes = append(sizes, strconv.Itoa(n))
			all.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
	text := strings.Join(sizes, " ") + "\n" + all.String()
	if os.WriteFile(report, []byte(text), 0o600) != nil {
		return 1
	}
	return 0
}

// A program in raw mode that does not read yet is canonical on Windows:
// what is typed waits in its console's queue. Typed as the engine types
// a prompt (each piece once the program is not canonical), each read of
// the program gets one piece at most, and nothing is lost.
func TestCanonicalUntilTheProgramReads(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(t.TempDir(), "reads")
	spec := term.Spec{Path: exe, Env: append(os.Environ(), lateReaderEnv+"="+report), Grace: time.Second}
	p, err := term.Start(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	out := make(chan string, 1)
	go func() {
		var b bytes.Buffer
		buf := make([]byte, 4096)
		for !strings.Contains(b.String(), "raw") {
			n, err := p.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		out <- b.String()
		_, _ = io.Copy(io.Discard, p)
	}()
	select {
	case <-out:
	case <-time.After(20 * time.Second):
		t.Fatal("the program did not start")
	}
	// Raw, but nothing read: not canonical yet, since nothing waits.
	if p.Canonical() {
		t.Fatal("canonical before anything was typed")
	}
	const piece = 128
	text := strings.Repeat("abcdefghijklmnopqrstuvwxyz0123456789 ", 200)[:5000] + "."
	waitNotCanonical := func(i int) {
		deadline := time.Now().Add(20 * time.Second)
		for p.Canonical() {
			if time.Now().After(deadline) {
				t.Fatalf("still canonical before piece %d", i)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	for i := 0; i*piece < len(text); i++ {
		waitNotCanonical(i)
		chunk := text[i*piece : min((i+1)*piece, len(text))]
		if _, err := p.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			// The write returned once the console took the piece: it
			// waits in the queue, canonical until the program reads,
			// which it does only now.
			if !p.Canonical() {
				t.Fatal("not canonical with a piece waiting in the queue")
			}
			if err := os.WriteFile(report+".go", nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	select {
	case <-p.Done():
	case <-time.After(30 * time.Second):
		t.Fatal("the program did not end")
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	sizes, got, _ := strings.Cut(string(data), "\n")
	if got != text {
		t.Fatalf("the program read %d bytes, not the %d typed", len(got), len(text))
	}
	for _, s := range strings.Fields(sizes) {
		if n, _ := strconv.Atoi(s); n > piece {
			t.Fatalf("a read of %d bytes, more than one piece (%s)", n, sizes)
		}
	}
}
