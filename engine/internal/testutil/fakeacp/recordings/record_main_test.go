// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build acp_record

package recordings

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"koecode.ai/engine/internal/testutil/stdiomcp"
)

// The test binary has two other lives besides running the tests, chosen
// by a variable of its environment:
const (
	// envMCP: the engine's MCP server the recorder's sessions get
	// (stdiomcp.KoeCodeTest).
	envMCP = "FAKEACP_RECORD_MCP"
	// envTap: the agent's command, for the engine. It runs the real agent
	// (the variable's value) with its arguments and passes every line
	// between the two, sending each JSON-RPC message, with who sent it, to
	// the recorder at envTapAddr.
	envTap     = "FAKEACP_RECORD_TAP"
	envTapAddr = "FAKEACP_RECORD_TAP_ADDR"
)

func TestMain(m *testing.M) {
	switch {
	case os.Getenv(envMCP) != "":
		stdiomcp.KoeCodeTest.Serve(os.Stdin, os.Stdout)
	case os.Getenv(envTap) != "":
		os.Exit(tap(os.Getenv(envTap), os.Args[1:], os.Getenv(envTapAddr)))
	default:
		os.Exit(m.Run())
	}
}

// tap runs agent with args between this process's stdin and stdout, and
// sends each line that crosses, as a recfile.RPCLine, to addr. Its exit
// code is the agent's.
func tap(agent string, args []string, addr string) int {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tap:", err)
		return 1
	}
	defer conn.Close()
	var mu sync.Mutex
	enc := json.NewEncoder(conn)
	record := func(kind string, line []byte) {
		if !json.Valid(line) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(struct {
			Kind    string          `json:"kind"`
			Message json.RawMessage `json:"message"`
		}{kind, line})
	}

	cmd := exec.Command(agent, args...)
	cmd.Env = withoutTap(os.Environ())
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return 1
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return 1
	}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "tap:", err)
		return 1
	}
	// Each line is recorded before it is passed on: what answers it comes
	// after it.
	go func() {
		pass(os.Stdin, in, func(l []byte) { record(KindClient, l) })
		in.Close()
	}()
	pass(out, os.Stdout, func(l []byte) { record(KindAgent, l) })
	err = cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	if err != nil {
		return 1
	}
	return 0
}

// pass copies r to w line by line, handing each line to seen first.
func pass(r io.Reader, w io.Writer, seen func([]byte)) {
	br := bufio.NewReaderSize(r, 1<<20)
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			seen([]byte(strings.TrimSpace(string(line))))
			if _, werr := w.Write(line); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// withoutTap is env without the tap's variables.
func withoutTap(env []string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, envTap+"=") && !strings.HasPrefix(kv, envTapAddr+"=") {
			out = append(out, kv)
		}
	}
	return out
}
