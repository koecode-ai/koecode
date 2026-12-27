// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// runAttach is the double of `opencode --server <url> [--session id]
// [dir]`, OpenCode 2's terminal client joined to a running server: it
// checks the server answers with the password of OPENCODE_PASSWORD (as the
// real one, it never takes it in its arguments), logs its start to
// $FAKEOPENCODE_ATTACH_LOG (script.AttachStart), prints what it shows and
// posts every line typed into it as a prompt of the session, as the real
// client does. "/new" leaves the session for a new conversation, which the
// next line creates (POST /api/session in dir) before it is posted there,
// as the real client's /new and «+» do. With $FAKEOPENCODE_ATTACH_CRASH=n
// its first n starts (counted in the log) crash: they exit 3 at once.
func runAttach(args []string) {
	fs := flag.NewFlagSet("opencode", flag.ExitOnError)
	server := fs.String("server", "", "")
	session := fs.String("session", "", "")
	_ = fs.Parse(args)
	url := strings.TrimRight(*server, "/")
	if url == "" {
		fakekit.Exit(2, "fakeopencode: --server needs the server's url")
	}
	dir := fs.Arg(0)

	password := os.Getenv("OPENCODE_PASSWORD")
	starts := logAttach(script.AttachStart{PID: os.Getpid(), URL: url, Dir: dir, Session: *session, Password: password != ""})
	crash := 0
	_, _ = fmt.Sscan(os.Getenv(script.EnvAttachCrash), &crash)
	if crash > 0 && starts <= crash {
		fmt.Println("fakeopencode: crashed")
		os.Exit(3)
	}

	client := &http.Client{Timeout: 5 * time.Second}
	call := func(method, path string, body, out any) (int, error) {
		var b []byte
		if body != nil {
			b, _ = json.Marshal(body)
		}
		req, err := http.NewRequest(method, url+path, bytes.NewReader(b))
		if err != nil {
			return 0, err
		}
		req.SetBasicAuth(user, password)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		if out != nil {
			_ = json.NewDecoder(resp.Body).Decode(out)
		}
		// Read to the end, so the next call reuses the connection.
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp.StatusCode, nil
	}
	if status, err := call(http.MethodGet, "/api/info", nil, nil); err != nil || status != http.StatusOK {
		fmt.Printf("fakeopencode: the server refused it (%d %v)\n", status, err)
		os.Exit(4)
	}
	fmt.Printf("fakeopencode: session %s in %s\n", *session, dir)
	fmt.Print("> ")
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	fresh := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "/new" {
			*session, fresh = "", true
			fmt.Print("new conversation\n> ")
			continue
		}
		if line != "" && fresh {
			var created struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			status, err := call(http.MethodPost, "/api/session", map[string]any{"location": map[string]string{"directory": dir}}, &created)
			fmt.Printf("created %s (%d %v)\n", created.Data.ID, status, err)
			*session, fresh = created.Data.ID, false
		}
		if line == "" || *session == "" {
			fmt.Print("> ")
			continue
		}
		status, err := call(http.MethodPost, "/api/session/"+*session+"/prompt", map[string]any{"text": line}, nil)
		fmt.Printf("sent (%d %v)\n> ", status, err)
	}
}

// logAttach appends the start to $FAKEOPENCODE_ATTACH_LOG and returns how
// many starts the log holds with it (0 without a log).
func logAttach(a script.AttachStart) int {
	path := os.Getenv(script.EnvAttachLog)
	if path == "" {
		return 0
	}
	if fakekit.AppendJSON(path, a) != nil {
		return 0
	}
	data, _ := os.ReadFile(path)
	return bytes.Count(data, []byte("\n"))
}

// echoPrompt answers a prompt nobody recorded (POST
// /api/session/:id/prompt) with its user message, and, when
// $FAKEOPENCODE_ECHO_PROMPTS is set, plays OpenCode's events for it: the
// message queued and delivered in an execution that succeeds. Without it
// the prompt plays nothing.
func (s *server) echoPrompt(session string, body []byte) map[string]any {
	var req struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	_ = json.Unmarshal(body, &req)
	s.mu.Lock()
	n := s.nextID
	s.nextID++
	s.mu.Unlock()
	msg := req.ID
	if msg == "" {
		msg = fmt.Sprintf("msg_fakeecho%08d", n)
	}
	item := map[string]any{"type": "user", "payload": map[string]any{"text": req.Text}, "delivery": "steer"}
	answer := map[string]any{"id": msg, "sessionID": session, "type": "user", "payload": item["payload"], "delivery": "steer"}
	cases := os.Getenv(fakekit.EnvTurnCases) != ""
	if os.Getenv(script.EnvEchoPrompts) == "" && !cases {
		return answer
	}
	events := []map[string]any{
		{"type": "session.inbox.enqueued", "data": map[string]any{"sessionID": session, "inboxID": msg, "item": item}},
		{"type": "session.execution.started", "data": map[string]any{"sessionID": session}},
		{"type": "session.inbox.delivered", "data": map[string]any{"sessionID": session, "inboxID": msg}},
		{"type": "session.execution.succeeded", "data": map[string]any{"sessionID": session}},
	}
	publish := func(from, to int) {
		for i := from; i < to; i++ {
			ev := events[i]
			ev["id"] = fmt.Sprintf("evt_fakeecho%08d%02d", n, i)
			b, _ := json.Marshal(ev)
			s.bus.publish(b)
		}
	}
	if !cases {
		publish(0, len(events))
		return answer
	}
	// A plan agent's case plays while the session runs, after the
	// prompt's answer (the prompt does not wait for the turn).
	publish(0, 3)
	go func() {
		fakekit.PlayTurn("fakeopencode", req.Text, s.directoryOf(session), s.mcpServers())
		publish(3, len(events))
	}()
	return answer
}
