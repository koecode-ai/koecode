// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package script puts fakecli where a test wants a CLI and says what it
// does there (Write).
//
// A package whose tests call Write has
//
//	func TestMain(m *testing.M) { testbin.Main(m) }
package script

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/testbin"
)

// SpecExt is what a copy of fakecli adds to its own path to name its Spec.
const SpecExt = ".fake.json"

// SpecMark starts the Spec that Binary appends to fakecli's own bytes.
const SpecMark = "\n#koecode-fakecli-spec "

// Spec is what a copy of fakecli does on each run, in this order.
type Spec struct {
	// Node: it stands for node. Its first argument is a script, and it does
	// what the script's own Spec says (the script's path with SpecExt),
	// with the arguments after it.
	Node bool `json:"node,omitempty"`
	// IgnoreStop: it ignores SIGHUP, SIGTERM and SIGINT from its start
	// (Ctrl+C on Windows, which has no other), as a program that will not
	// be asked to stop.
	IgnoreStop bool `json:"ignore_stop,omitempty"`
	// Cases, when one's Prefix starts the arguments (and its Exists, when
	// set, exists), are done instead: the first that matches, with nothing
	// of this Spec.
	Cases []Case `json:"cases,omitempty"`
	// Runs, when set, is a file each run appends a line to: Mark, or
	// "run".
	Runs string `json:"runs,omitempty"`
	Mark string `json:"mark,omitempty"`
	// Args, Cwd and Files, when set, are files it writes its arguments to
	// (one per line), its working folder, and the names in that folder
	// (one per line).
	Args  string `json:"args,omitempty"`
	Cwd   string `json:"cwd,omitempty"`
	Files string `json:"files,omitempty"`
	// Priority, when set, is a file it writes "low" or "normal" to: whether
	// it runs below the normal priority (a niceness of 10 or more on Unix,
	// a priority class below normal on Windows).
	Priority string `json:"priority,omitempty"`
	// Env, when set, is a file it writes its environment to, a variable
	// per line.
	Env string `json:"env,omitempty"`
	// Pid, when set, is a file it writes its pid to, then a newline.
	Pid string `json:"pid,omitempty"`
	// Spawn, when set, is a program it starts and leaves running, with its
	// arguments, as a CLI starts a child of its own; ChildPid, when set, is
	// a file it writes the child's pid to, then a newline.
	Spawn    []string `json:"spawn,omitempty"`
	ChildPid string   `json:"child_pid,omitempty"`
	// Exec, when set, is the program it then runs instead of what follows,
	// as a wrapper script's exec: with Exec's arguments and then its own,
	// its stdin, stdout and stderr, and its environment with ExecEnv
	// (NAME=value) set; its exit status is the run's.
	Exec    []string `json:"exec,omitempty"`
	ExecEnv []string `json:"exec_env,omitempty"`
	// SleepMS is how long it waits before it reads or writes.
	SleepMS int `json:"sleep_ms,omitempty"`
	// RawTo, when set, is a file it copies the first RawBytes bytes of its
	// stdin to, read with its terminal in raw mode (platform.MakeRaw), as
	// a CLI's REPL reads keys.
	RawTo    string `json:"raw_to,omitempty"`
	RawBytes int    `json:"raw_bytes,omitempty"`
	// ReadsTo, when set, is a file it writes what each read of its terminal
	// gave (a JSON list), read in raw mode until one ends in an Enter, with
	// nothing read for StallMS once the first byte is there: a CLI whose
	// event loop is busy.
	ReadsTo string `json:"reads_to,omitempty"`
	StallMS int    `json:"stall_ms,omitempty"`
	// Line, when set, is a file it writes the first line of its stdin to;
	// Stdin, when set, one it copies the whole of its stdin to.
	Line  string `json:"line,omitempty"`
	Stdin string `json:"stdin,omitempty"`
	// Stdout and Stderr are written as they are.
	Stdout string `json:"stdout,omitempty"`
	Stderr string `json:"stderr,omitempty"`
	// Endless: it writes Stdout again and again until its stdout is
	// closed, as yes does.
	Endless bool `json:"endless,omitempty"`
	// HoldMS is how long it waits after it writes, before it exits.
	HoldMS int `json:"hold_ms,omitempty"`
	// WaitEOF: then it reads its stdin until it ends, as a CLI that waits
	// for more input.
	WaitEOF bool `json:"wait_eof,omitempty"`
	// Exit is its exit status.
	Exit int `json:"exit,omitempty"`
}

// Case is a Spec for the runs whose arguments start with Prefix, while
// the file Exists names exists when it is set.
type Case struct {
	Prefix []string `json:"prefix"`
	Exists string   `json:"exists,omitempty"`
	Spec   Spec     `json:"spec"`
}

// Build compiles fakecli once per test binary and returns its path.
func Build(t testing.TB) string {
	t.Helper()
	return testbin.Build(t, "fakecli", "fakecli", "koecode.ai/engine/internal/testutil/fakecli")
}

// Write puts fakecli at path, with .exe on Windows when path has no such
// extension (testbin.ExeName), to do s, and returns where it is. It is a
// link to the one build where the system allows one, else a copy: an
// antivirus that scans a new program before its first run (Windows
// Defender) scans it once, not once per test. One already there is
// replaced.
func Write(t testing.TB, path string, s Spec) string {
	t.Helper()
	exe := path
	if !strings.EqualFold(filepath.Ext(path), ".exe") {
		exe = filepath.Join(filepath.Dir(path), testbin.ExeName(filepath.Base(path)))
	}
	spec, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe+SpecExt, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	build := Build(t)
	_ = os.Remove(exe)
	if err := os.Link(build, exe); err != nil {
		if err := copyFile(build, exe); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

// Binary is fakecli's program with s inside it, after SpecMark: it does s
// wherever it is put, with no file beside it, as a program a test serves
// for download does. Each Spec is a binary of its own bytes.
func Binary(t testing.TB, s Spec) []byte {
	t.Helper()
	b, err := os.ReadFile(Build(t))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return append(append(b, SpecMark...), append(spec, '\n')...)
}

// Engine is a Binary that answers `version` as the engine does, saying
// version, and exits with 3 for anything else: the binary an update
// downloads, checks and installs in the tests.
func Engine(t testing.TB, version string) []byte {
	t.Helper()
	return Binary(t, Spec{
		Cases: []Case{{Prefix: []string{"version"}, Spec: Spec{Stdout: "koecode " + version + " (test, protocol 5 (min 5))\n"}}},
		Exit:  3,
	})
}

// SpecOf is the Spec inside b, a program Binary made.
func SpecOf(b []byte) (Spec, bool) {
	var s Spec
	i := bytes.LastIndex(b, []byte(SpecMark))
	if i < 0 || json.Unmarshal(b[i+len(SpecMark):], &s) != nil {
		return s, false
	}
	return s, true
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// NPMShimMark is the file beside an npm shim WriteNPM made that the shim
// appends a line to whenever cmd.exe runs it: the engine never does.
func NPMShimMark(shim string) string { return shim + ".ran" }

// WriteNode puts a node in dir that runs the scripts WriteNPMScript writes
// (Spec.Node), and returns its path.
func WriteNode(t testing.TB, dir string) string {
	t.Helper()
	return Write(t, filepath.Join(dir, "node"), Spec{Node: true})
}

// WriteNPM puts fakecli, doing s, where `npm install -g` puts a CLI called
// name in the folder prefix (npm's global prefix on Windows): the bin of a
// package in prefix\node_modules, a program, as its package.json declares
// it, and name.cmd beside it, npm's shim. The shim, if cmd.exe ever runs
// it, appends a line to NPMShimMark before it runs the bin. It returns the
// shim's path. On Windows only: elsewhere npm writes no .cmd.
func WriteNPM(t testing.TB, prefix, name string, s Spec) string {
	t.Helper()
	return writeNPM(t, prefix, name, name+".exe", s)
}

// WriteNPMScript is WriteNPM with the bin a JavaScript file that does s, as
// Claude Code's and Codex's are: node runs it (WriteNode), the node of the
// PATH of whoever runs the shim.
func WriteNPMScript(t testing.TB, prefix, name string, s Spec) string {
	t.Helper()
	return writeNPM(t, prefix, name, name+".js", s)
}

// writeNPM is WriteNPM with the bin file named bin: a program, or a script
// that node runs.
func writeNPM(t testing.TB, prefix, name, bin string, s Spec) string {
	t.Helper()
	pkg := filepath.Join(prefix, "node_modules", "@koecode-test", name)
	if err := os.MkdirAll(filepath.Join(pkg, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal(map[string]any{
		"name": "@koecode-test/" + name,
		"bin":  map[string]string{name: "bin/" + bin},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(pkg, "bin", bin)
	run := `"%~dp0node_modules\@koecode-test\` + name + `\bin\` + bin + `" %*`
	if strings.EqualFold(filepath.Ext(bin), ".exe") {
		Write(t, binPath, s)
	} else {
		writeScript(t, binPath, s)
		run = "node " + run
	}
	shim := filepath.Join(prefix, name+".cmd")
	body := "@ECHO off\r\n" +
		"ECHO ran>>\"%~f0.ran\"\r\n" +
		run + "\r\n"
	if err := os.WriteFile(shim, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return shim
}

// writeScript writes a script at path that a node of WriteNode runs to do
// s: s is beside it, at its path with SpecExt.
func writeScript(t testing.TB, path string, s Spec) {
	t.Helper()
	spec, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+SpecExt, spec, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("// what this script does is "+filepath.Base(path)+SpecExt+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
