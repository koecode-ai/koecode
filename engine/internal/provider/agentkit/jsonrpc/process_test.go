// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"koecode.ai/engine/internal/term"
)

// envPeer makes the test binary the program of TestOverAPipedProcess
// (pipedPeer), a program of every system.
const envPeer = "KOECODE_JSONRPC_TEST_PEER"

func TestMain(m *testing.M) {
	if os.Getenv(envPeer) != "" {
		os.Exit(pipedPeer())
	}
	os.Exit(m.Run())
}

// pipedPeer reads one request on stdin, writes a line on stderr, answers the
// request on stdout, waits for stdin to end and exits 3.
func pipedPeer() int {
	in := bufio.NewReader(os.Stdin)
	line, err := in.ReadBytes('\n')
	if err != nil {
		return 2
	}
	fmt.Fprintln(os.Stderr, "stderr: not JSON-RPC")
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(line, &req) != nil {
		return 2
	}
	fmt.Printf(`{"id":%s,"result":{"ok":true}}`+"\n", req.ID)
	_, _ = io.Copy(io.Discard, in)
	return 3
}

// The channel over a real process without a terminal (term.StartPiped with a
// stdin pipe): the call and its answer cross the pipes, what the program
// writes on stderr is logged apart and never reaches the channel, and the
// connection ends when the program exits.
func TestOverAPipedProcess(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := term.StartPiped(term.Spec{Path: exe, Env: append(os.Environ(), envPeer+"=1"), Stdin: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var log logBuffer
	go LogLines(p.Stderr(), log.logger(), "agent stderr", nil)
	c := New(p.Stdout(), p.Stdin(), Options{Logger: log.logger()})
	var res struct {
		OK bool `json:"ok"`
	}
	if err := c.Call(context.Background(), "initialize", map[string]any{"clientInfo": map[string]string{"name": "koecode"}}, &res); err != nil || !res.OK {
		t.Fatalf("%v %+v", err, res)
	}
	_ = p.Stdin().Close()
	<-c.Done()
	<-p.Done()
	if p.ExitCode() != 3 {
		t.Fatalf("exit %d", p.ExitCode())
	}
	waitFor(t, "the stderr line", func() bool { return strings.Contains(log.String(), "stderr: not JSON-RPC") })
	if strings.Contains(log.String(), "not JSON-RPC ignored") {
		t.Fatalf("stderr reached the channel:\n%s", log.String())
	}
}
