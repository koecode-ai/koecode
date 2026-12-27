// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// Exercise the actual terminal driver and its foreground interrupt without
// sending SIGINT to the test process or writing the window to the test log.
func TestPairCopyTerminal(t *testing.T) {
	r := startServeTCP(t, script.Script{}, nil)
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	file, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, poll, _ := pairTerminal(&cliEnv{stdin: slave, stdout: file}); poll != nil {
		t.Fatal("redirected output enabled copy")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "pair", "--data-dir", r.data, "--socket", r.sock)
	cmd.Env = append(os.Environ(), "LC_ALL=es_ES.UTF-8")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		reader := bufio.NewReader(master)
		var link string
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- err
				return
			}
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, cliES.link+": ") {
				link = strings.TrimPrefix(line, cliES.link+": ")
			}
			if line == cliES.copy {
				if link == "" {
					done <- errors.New("missing link")
					return
				}
				master.WriteString("c")
			}
			if strings.HasSuffix(line, cliES.sent) {
				if line != "\x1b]52;c;"+base64.StdEncoding.EncodeToString([]byte(link))+"\x07"+cliES.sent {
					done <- errors.New("wrong clipboard request")
					return
				}
				_, err = master.WriteString("\x03")
				done <- err
				// Keep reading, as a terminal does: macOS holds the exit of a
				// session leader, even a killed one, until its output is read.
				_, _ = io.Copy(io.Discard, reader)
				return
			}
		}
	}()
	err = cmd.Wait()
	// By the master: macOS revokes the slave when its session leader exits.
	canonical, modeErr := platform.TerminalCanonical(int(master.Fd()))
	if cmd.ProcessState.ExitCode() != 130 || !canonical || modeErr != nil {
		t.Fatalf("interrupt: %v, canonical: %v (%v)", err, canonical, modeErr)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
