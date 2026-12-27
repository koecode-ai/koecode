// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// run starts the script through StartTree, held (with an Admit) or not,
// and returns its output and the pid Admit was told.
func runScript(t *testing.T, held bool, env []string, dir string) (out string, admitted int) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", `echo "argv0=$0 argv1=$1 dir=$(pwd -P)"; env | sort; ls /dev/fd`, "zero", "one")
	cmd.Env, cmd.Dir = env, dir
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	spec := TreeSpec{}
	if held {
		spec.Admit = func(pid int) func() {
			admitted = pid
			return func() { t.Error("undo after a start that worked") }
		}
	}
	tree, err := StartTree(cmd, spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if held && admitted != tree.Pid() {
		t.Fatalf("Admit told %d, the root is %d", admitted, tree.Pid())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("%v: %s", err, buf.String())
	}
	if cmd.Path != "/bin/sh" {
		t.Errorf("cmd.Path after the start = %q", cmd.Path)
	}
	return buf.String(), admitted
}

// A held start runs the program as a direct start would: the same
// arguments, environment (heldEnv gone, PWD as os/exec sets it), working
// directory and open files (the hold and status pipes gone).
func TestHeldStartRunsTheProgramAsCmdSaysIt(t *testing.T) {
	dir := t.TempDir()
	for _, env := range [][]string{nil, {"A=1", "PATH=/usr/bin:/bin"}} {
		direct, _ := runScript(t, false, env, dir)
		held, _ := runScript(t, true, env, dir)
		if direct != held {
			t.Errorf("env %v: held start's program saw\n%s\nthe direct one\n%s", env, held, direct)
		}
		if strings.Contains(held, heldEnv) {
			t.Errorf("the program saw %s:\n%s", heldEnv, held)
		}
	}
}

// A program that cannot be executed fails the held start with exec's
// error, after Admit, and Admit's undo runs once the trampoline is reaped.
func TestHeldStartOfAProgramThatCannotRun(t *testing.T) {
	notExec := t.TempDir() + "/prog"
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want error
	}{
		{t.TempDir() + "/missing", fs.ErrNotExist},
		{notExec, fs.ErrPermission},
	} {
		var admitted, undone int
		cmd := exec.Command(tc.path)
		_, err := StartTree(cmd, TreeSpec{Admit: func(pid int) func() {
			admitted = pid
			return func() { undone = pid }
		}}, nil)
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: err = %v, want %v", tc.path, err, tc.want)
		}
		if pe, ok := errors.AsType[*fs.PathError](err); !ok || pe.Path != tc.path {
			t.Errorf("%s: err = %#v, want a PathError naming the program", tc.path, err)
		}
		if admitted == 0 || undone != admitted {
			t.Errorf("%s: admitted %d, undone %d", tc.path, admitted, undone)
		}
		if cmd.ProcessState == nil {
			t.Errorf("%s: the trampoline was not reaped", tc.path)
		}
	}
}

// A program that cannot be looked up fails before anything starts or is
// admitted, as cmd.Start does.
func TestHeldStartOfAProgramNotInPath(t *testing.T) {
	cmd := exec.Command("koecode-no-such-program")
	_, err := StartTree(cmd, TreeSpec{Admit: func(int) func() {
		t.Error("Admit for a program that was not found")
		return nil
	}}, nil)
	if !errors.Is(err, exec.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
}
