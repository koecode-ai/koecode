// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command fakecli stands in for an agent's CLI in the tests that only need
// a program that answers: what it does, whatever its arguments, is read
// from the file beside it, its own path with script.SpecExt
// (script.Spec), which the test that put it there wrote (script.Write),
// or, without one, from the end of its own bytes (script.Binary).
// It runs the same on every system, where a shell script does not run on
// Windows.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/fakecli/script"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		fail(err)
	}
	s, err := specOf(exe)
	if err != nil {
		fail(err)
	}
	if s.Node {
		// node <script> args...: the script's Spec, with the arguments
		// after it.
		if len(os.Args) < 2 {
			fail(fmt.Errorf("node: no script"))
		}
		data, err := os.ReadFile(os.Args[1] + script.SpecExt)
		if err != nil {
			fail(err)
		}
		s = script.Spec{}
		if err := json.Unmarshal(data, &s); err != nil {
			fail(err)
		}
		os.Args = append(os.Args[:1:1], os.Args[2:]...)
	}
	if s.IgnoreStop {
		signal.Ignore(syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	}
	for _, c := range s.Cases {
		if len(os.Args)-1 >= len(c.Prefix) && slices.Equal(os.Args[1:1+len(c.Prefix)], c.Prefix) && exists(c.Exists) {
			s = c.Spec
			break
		}
	}
	if s.Runs != "" {
		f, err := os.OpenFile(s.Runs, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			fail(err)
		}
		mark := s.Mark
		if mark == "" {
			mark = "run"
		}
		_, err = f.WriteString(mark + "\n")
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			fail(err)
		}
	}
	if s.Env != "" {
		if err := os.WriteFile(s.Env, []byte(strings.Join(os.Environ(), "\n")+"\n"), 0o600); err != nil {
			fail(err)
		}
	}
	if s.Pid != "" {
		if err := os.WriteFile(s.Pid, []byte(strconv.Itoa(os.Getpid())+"\n"), 0o600); err != nil {
			fail(err)
		}
	}
	if len(s.Spawn) > 0 {
		child := exec.Command(s.Spawn[0], s.Spawn[1:]...)
		if err := child.Start(); err != nil {
			fail(err)
		}
		if s.ChildPid != "" {
			write(s.ChildPid, strconv.Itoa(child.Process.Pid)+"\n")
		}
	}
	if s.Args != "" {
		write(s.Args, lines(os.Args[1:]))
	}
	if s.Cwd != "" || s.Files != "" {
		wd, err := os.Getwd()
		if err != nil {
			fail(err)
		}
		if s.Cwd != "" {
			write(s.Cwd, wd+"\n")
		}
		if s.Files != "" {
			entries, err := os.ReadDir(wd)
			if err != nil {
				fail(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			write(s.Files, lines(names))
		}
	}
	if s.Priority != "" {
		low, err := lowPriority()
		if err != nil {
			fail(err)
		}
		p := "normal\n"
		if low {
			p = "low\n"
		}
		write(s.Priority, p)
	}
	if len(s.Exec) > 0 {
		os.Exit(execute(s.Exec, s.ExecEnv))
	}
	time.Sleep(time.Duration(s.SleepMS) * time.Millisecond)
	if s.RawTo != "" {
		if _, err := platform.MakeRaw(int(os.Stdin.Fd())); err != nil {
			fail(err)
		}
		keys := make([]byte, s.RawBytes)
		if _, err := io.ReadFull(os.Stdin, keys); err != nil {
			fail(err)
		}
		if err := os.WriteFile(s.RawTo, keys, 0o600); err != nil {
			fail(err)
		}
	}
	if s.ReadsTo != "" {
		if _, err := platform.MakeRaw(int(os.Stdin.Fd())); err != nil {
			fail(err)
		}
		var reads []string
		buf := make([]byte, 64<<10)
		n, err := os.Stdin.Read(buf[:1])
		for first := true; err == nil; first = false {
			if first {
				time.Sleep(time.Duration(s.StallMS) * time.Millisecond)
				var m int
				m, err = os.Stdin.Read(buf[1:])
				n += m
			}
			reads = append(reads, string(buf[:n]))
			if strings.HasSuffix(reads[len(reads)-1], "\r") {
				break
			}
			n, err = os.Stdin.Read(buf)
		}
		if err != nil {
			fail(err)
		}
		data, _ := json.Marshal(reads)
		if err := os.WriteFile(s.ReadsTo, data, 0o600); err != nil {
			fail(err)
		}
	}
	stdin := bufio.NewReader(os.Stdin)
	if s.Line != "" {
		line, err := stdin.ReadString('\n')
		if err != nil && line == "" {
			fail(err)
		}
		write(s.Line, strings.TrimRight(line, "\r\n")+"\n")
	}
	if s.Stdin != "" {
		all, err := io.ReadAll(stdin)
		if err != nil {
			fail(err)
		}
		write(s.Stdin, string(all))
	}
	_, _ = os.Stdout.WriteString(s.Stdout)
	_, _ = os.Stderr.WriteString(s.Stderr)
	if s.Endless && s.Stdout != "" {
		chunk := []byte(strings.Repeat(s.Stdout, 64<<10/len(s.Stdout)+1))
		for {
			if _, err := os.Stdout.Write(chunk); err != nil {
				os.Exit(s.Exit)
			}
		}
	}
	time.Sleep(time.Duration(s.HoldMS) * time.Millisecond)
	if s.WaitEOF {
		_, _ = io.Copy(io.Discard, stdin)
	}
	os.Exit(s.Exit)
}

// specOf is the Spec of the program at exe: the file beside it, or the
// one inside it.
func specOf(exe string) (script.Spec, error) {
	var s script.Spec
	data, err := os.ReadFile(exe + script.SpecExt)
	if errors.Is(err, fs.ErrNotExist) {
		self, err := os.ReadFile(exe)
		if err != nil {
			return s, err
		}
		if s, ok := script.SpecOf(self); ok {
			return s, nil
		}
		return s, fmt.Errorf("%s: no spec beside it nor inside it", exe)
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}

// exists reports whether the file at path exists; an empty path does.
func exists(path string) bool {
	if path == "" {
		return true
	}
	_, err := os.Stat(path)
	return err == nil
}

// execute runs argv with this run's arguments after its own, stdio and
// environment plus env, and returns its exit status.
func execute(argv, env []string) int {
	cmd := exec.Command(argv[0], append(argv[1:len(argv):len(argv)], os.Args[1:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), env...)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		fail(err)
	}
	return 0
}

// lines is each of words on a line of its own.
func lines(words []string) string {
	var b strings.Builder
	for _, w := range words {
		b.WriteString(w + "\n")
	}
	return b.String()
}

func write(path, data string) {
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "fakecli:", err)
	os.Exit(2)
}
