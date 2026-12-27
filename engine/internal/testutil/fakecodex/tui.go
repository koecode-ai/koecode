// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil/fakecodex/script"
)

// tuiArgs reads `[-c key=value]… resume --remote URL
// [--remote-auth-token-env VAR] [--] THREAD`.
func tuiArgs(args []string) (url, tokenEnv, thread string, ok bool) {
	i := 0
	for i+1 < len(args) && args[i] == "-c" {
		i += 2
	}
	rest := args[i:]
	if len(rest) < 4 || rest[0] != "resume" || rest[1] != "--remote" {
		return "", "", "", false
	}
	url, rest = rest[2], rest[3:]
	if len(rest) >= 2 && rest[0] == "--remote-auth-token-env" {
		tokenEnv, rest = rest[1], rest[2:]
	}
	if len(rest) == 2 && rest[0] == "--" {
		rest = rest[1:]
	}
	if len(rest) != 1 {
		return "", "", "", false
	}
	return url, tokenEnv, rest[0], true
}

// runTUI is the fake TUI: it joins the server at url (ws://HOST:PORT)
// with the bearer token in the variable tokenEnv names, as the real one
// (only over the loopback), resumes thread, prints what it sees (the
// agent's replies, the approvals) and sends each line typed as a turn. It
// exits 1 when the resume fails or the server goes.
func runTUI(url, tokenEnv, thread string, args []string) {
	if !strings.HasPrefix(url, "ws://127.0.0.1:") {
		fmt.Fprintln(os.Stderr, "Error: only a loopback ws:// is supported")
		os.Exit(2)
	}
	opts := &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{Proxy: nil}}}
	if tokenEnv != "" {
		opts.HTTPHeader = http.Header{"Authorization": {"Bearer " + os.Getenv(tokenEnv)}}
	}
	ctx := context.Background()
	c, _, err := websocket.Dial(ctx, url, opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error: cannot connect to the app server:", err)
		os.Exit(1)
	}
	c.SetReadLimit(-1)
	fmt.Printf("fakecodex tui: %s\r\n", strings.Join(args, " "))
	var wmu sync.Mutex
	next := 0
	send := func(m map[string]any) int {
		wmu.Lock()
		defer wmu.Unlock()
		if m["method"] != "initialized" { // the one notification it sends
			next++
			m["id"] = next
		}
		b, _ := json.Marshal(m)
		_ = c.Write(ctx, websocket.MessageText, b)
		return next
	}
	send(map[string]any{"method": "initialize", "params": map[string]any{"clientInfo": map[string]any{"name": "codex-tui", "version": "0"}}})
	send(map[string]any{"method": "initialized"})
	resume := send(map[string]any{"method": "thread/resume", "params": map[string]any{"threadId": thread}})
	resumed := make(chan string, 1)
	go func() {
		for {
			_, b, err := c.Read(ctx)
			if err != nil {
				fmt.Print("fakecodex tui: the server went\r\n")
				os.Exit(1)
			}
			var m struct {
				ID     *int                      `json:"id"`
				Method string                    `json:"method"`
				Error  *struct{ Message string } `json:"error"`
				Params json.RawMessage           `json:"params"`
			}
			if json.Unmarshal(b, &m) != nil {
				continue
			}
			switch {
			case m.Method == "" && m.ID != nil && *m.ID == resume:
				if m.Error != nil {
					resumed <- m.Error.Message
				} else {
					resumed <- ""
				}
			case m.Method == "item/completed":
				var p struct {
					Item struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"item"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.Item.Type == "agentMessage" {
					fmt.Printf("agent: %s\r\n", p.Item.Text)
				}
			case strings.HasSuffix(m.Method, "/requestApproval"):
				fmt.Printf("approval: %s\r\n", m.Method)
			}
		}
	}()
	if msg := <-resumed; msg != "" {
		fmt.Fprintf(os.Stderr, "Error: thread/resume failed: %s\n", msg)
		os.Exit(1)
	}
	fmt.Printf("fakecodex tui: resumed %s\r\n", thread)
	if os.Getenv(script.EnvTUI) == script.TUICrash {
		os.Exit(3)
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		text := strings.TrimSpace(in.Text())
		if text == "" {
			continue
		}
		send(map[string]any{"method": "turn/start", "params": map[string]any{"threadId": thread,
			"input": []any{map[string]any{"type": "text", "text": text}}}})
	}
}
