// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package platform

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// A held start (TreeSpec.Admit or TreeSpec.LowPriority) runs this binary first as the
// trampoline: platform's init finds heldEnv, waits on its hold pipe until
// the engine has applied the requested priority and admission checks, and only then execs the program cmd
// named, with cmd's arguments and environment (heldEnv removed). exec keeps
// the pid, the session, the controlling terminal, the cgroup and the
// parent-death signal the trampoline started with, so the program is the
// root StartTree's caller recorded. When the engine lets go of the hold
// pipe without a byte (it failed, or died), the trampoline exits without
// running the program. When exec fails, the trampoline writes its errno to
// the status pipe, which is close-on-exec otherwise: the engine reads EOF
// there once the program runs, as os/exec does for its own start.
//
// The protocol is the value "<hold fd>,<status fd>,<program path>" and one
// byte: the engine that starts a program and the binary it re-executes are
// the same file (on Linux, /proc/self/exe even after an update replaced
// it). It must stay as it is while an older engine can re-execute a newer
// binary (macOS, an update in place while the engine runs).
const heldEnv = "KOECODE_HELD_START"

// heldAbandoned is the trampoline's exit status when the engine let go of
// it without admitting it.
const heldAbandoned = 125

func init() {
	if v, ok := syscall.Getenv(heldEnv); ok {
		runHeld(v)
	}
}

// runHeld is the trampoline: it never returns.
func runHeld(v string) {
	parts := strings.SplitN(v, ",", 3)
	if len(parts) != 3 {
		fmt.Fprintf(os.Stderr, "koecode: bad %s\n", heldEnv)
		os.Exit(heldAbandoned)
	}
	hold, err1 := strconv.Atoi(parts[0])
	status, err2 := strconv.Atoi(parts[1])
	path := parts[2]
	if err1 != nil || err2 != nil || path == "" {
		fmt.Fprintf(os.Stderr, "koecode: bad %s\n", heldEnv)
		os.Exit(heldAbandoned)
	}
	var b [1]byte
	n, err := readRetry(hold, b[:])
	if n != 1 || err != nil {
		os.Exit(heldAbandoned)
	}
	_ = syscall.Close(hold)
	syscall.CloseOnExec(status)
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, heldEnv+"=") {
			env = append(env, kv)
		}
	}
	for {
		err = syscall.Exec(path, os.Args, env) //nolint:gosec // G702: path and argv are the program StartTree was asked to run, handed over by the engine that started this trampoline; whoever sets this environment could run the program itself
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	errno, ok := errors.AsType[syscall.Errno](err)
	if !ok {
		errno = syscall.EINVAL
	}
	var out [4]byte
	binary.BigEndian.PutUint32(out[:], uint32(errno))
	_, _ = syscall.Write(status, out[:])
	os.Exit(127)
}

func readRetry(fd int, b []byte) (int, error) {
	for {
		n, err := syscall.Read(fd, b)
		if !errors.Is(err, syscall.EINTR) {
			return n, err
		}
	}
}

// startHeld runs start(cmd) with cmd turned into the trampoline for its
// own program, tells admit the pid, lets the trampoline exec the program
// and returns once it runs. When the program cannot be started, the
// trampoline is reaped, undo (admit's result, when not nil) runs and the
// error is exec's, as cmd.Start would have returned it.
func startHeld(cmd *exec.Cmd, start func(*exec.Cmd) error, admit func(pid int) (undo func())) error {
	if cmd.Err != nil {
		return cmd.Err
	}
	self, err := selfExe()
	if err != nil {
		return fmt.Errorf("platform: held start: %w", err)
	}
	holdR, holdW, err := os.Pipe()
	if err != nil {
		return err
	}
	statR, statW, err := os.Pipe()
	if err != nil {
		holdR.Close()
		holdW.Close()
		return err
	}
	defer statR.Close()
	program := cmd.Path
	first := 3 + len(cmd.ExtraFiles)
	cmd.Env = append(cmd.Environ(), fmt.Sprintf("%s=%d,%d,%s", heldEnv, first, first+1, program))
	cmd.ExtraFiles = append(cmd.ExtraFiles, holdR, statW)
	cmd.Path = self
	err = start(cmd)
	holdR.Close()
	statW.Close()
	if err != nil {
		holdW.Close()
		return err
	}
	var undo func()
	if admit != nil {
		undo = admit(cmd.Process.Pid)
	}
	_, werr := holdW.Write([]byte{1})
	holdW.Close()
	var code [4]byte
	n, rerr := io.ReadFull(statR, code[:])
	if werr == nil && n == 0 && errors.Is(rerr, io.EOF) {
		cmd.Path = program
		return nil // exec closed the status pipe: the program runs
	}
	_ = cmd.Wait()
	if undo != nil {
		undo()
	}
	cmd.Path = program
	switch {
	case werr != nil:
		return fmt.Errorf("platform: held start of %s: %w", program, werr)
	case n == len(code):
		return &fs.PathError{Op: "fork/exec", Path: program, Err: syscall.Errno(binary.BigEndian.Uint32(code[:]))}
	default:
		return fmt.Errorf("platform: held start of %s: the trampoline ended before running it", program)
	}
}
