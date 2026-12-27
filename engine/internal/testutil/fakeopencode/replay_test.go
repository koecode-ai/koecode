// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeopencode/recordings"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

// fake is a running fakeopencode for a test.
type fake struct {
	t      *testing.T
	url    string
	dir    string
	log    string
	events chan recordings.Event
}

const password = "secret"

func startFake(t *testing.T, recording string) *fake {
	t.Helper()
	base := t.TempDir()
	f := &fake{t: t, dir: filepath.Join(base, "proj"), log: filepath.Join(base, "requests.jsonl"), events: make(chan recordings.Event, 1024)}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(script.Build(t), "serve", "--hostname", "127.0.0.1", "--port", "0")
	cmd.Env = append(os.Environ(),
		"OPENCODE_PASSWORD="+password,
		"XDG_DATA_HOME="+filepath.Join(base, "data"),
		script.EnvLog+"="+f.log,
		script.EnvRecording+"="+recording,
	)
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("no listening line: %v", err)
	}
	m := regexp.MustCompile(`listening on (http://\S+)`).FindStringSubmatch(line)
	if m == nil {
		t.Fatalf("listening line %q", line)
	}
	f.url = m[1]

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, f.url+"/api/event", nil)
	req.SetBasicAuth("opencode", password)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var ev recordings.Event
				if json.Unmarshal([]byte(data), &ev) == nil {
					f.events <- ev
				}
			}
		}
	}()
	if ev := f.next(); ev.Type != "server.connected" {
		t.Fatalf("first event %s", ev.Type)
	}
	return f
}

func (f *fake) next() recordings.Event {
	f.t.Helper()
	select {
	case ev := <-f.events:
		return ev
	case <-time.After(5 * time.Second):
		f.t.Fatal("no event")
	}
	return recordings.Event{}
}

// until reads events up to one of type typ and returns them all.
func (f *fake) until(typ string) []recordings.Event {
	f.t.Helper()
	var out []recordings.Event
	for {
		ev := f.next()
		out = append(out, ev)
		if ev.Type == typ {
			return out
		}
	}
}

func (f *fake) do(method, path string, body any) (int, []byte) {
	f.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, f.url+path, rd)
	req.SetBasicAuth("opencode", password)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (f *fake) create() string {
	f.t.Helper()
	_, b := f.do(http.MethodPost, "/api/session", map[string]any{"location": map[string]any{"directory": f.dir}})
	var s struct{ Data script.Session }
	if err := json.Unmarshal(b, &s); err != nil || s.Data.ID == "" {
		f.t.Fatalf("create: %s", b)
	}
	return s.Data.ID
}

func data(ev recordings.Event) map[string]any {
	var p map[string]any
	_ = json.Unmarshal(ev.Data, &p)
	return p
}

// TestReplayPermissionWithOurIDs: the recording plays for the session
// created, with its id and folder, and the prompt's message id the client
// gave; a request that is not the next step plays nothing.
func TestReplayPermissionWithOurIDs(t *testing.T) {
	f := startFake(t, "permission")
	sid := f.create()
	evs := f.until("session.created")
	created := data(evs[len(evs)-1])
	if created["sessionID"] != sid {
		t.Fatalf("session.created %v, want %s", created, sid)
	}

	if status, _ := f.do(http.MethodPost, "/api/session/"+sid+"/prompt", map[string]any{"id": "msg_client0001", "text": "hi"}); status/100 != 2 {
		t.Fatalf("prompt %d", status)
	}
	evs = f.until("permission.asked")
	var userMsg bool
	for _, ev := range evs {
		if strings.Contains(string(ev.Data), recordings.Session) || strings.Contains(string(ev.Data), recordings.Dir) {
			t.Fatalf("placeholder left in %s", ev.Data)
		}
		if s, _ := data(ev)["sessionID"].(string); s != "" && s != sid {
			t.Fatalf("%s for session %s, want %s", ev.Type, s, sid)
		}
		if ev.Type == "session.inbox.enqueued" && data(ev)["inboxID"] == "msg_client0001" {
			userMsg = true
		}
	}
	if !userMsg {
		t.Fatal("the user message does not have the client's id")
	}
	reqID := data(evs[len(evs)-1])["id"].(string)

	// A request that is not the next step plays nothing.
	if status, _ := f.do(http.MethodPost, "/api/session/"+sid+"/interrupt", nil); status != http.StatusOK {
		t.Fatalf("interrupt %d", status)
	}
	status, b := f.do(http.MethodPost, "/api/session/"+sid+"/permission/"+reqID+"/reply", map[string]any{"decision": "once"})
	if status/100 != 2 {
		t.Fatalf("reply %d %s", status, b)
	}
	evs = f.until("session.execution.succeeded")
	if evs[0].Type != "permission.replied" {
		t.Fatalf("after the reply %s, want permission.replied", evs[0].Type)
	}

	var got []string
	for _, r := range script.ReadLog(t, f.log) {
		if r.Method != http.MethodGet || r.Path == "/api/event" {
			got = append(got, r.Method+" "+r.Path)
		}
	}
	wantLog := []string{"GET /api/event", "POST /api/session", "POST /api/session/" + sid + "/prompt",
		"POST /api/session/" + sid + "/interrupt", "POST /api/session/" + sid + "/permission/" + reqID + "/reply"}
	if strings.Join(got, "\n") != strings.Join(wantLog, "\n") {
		t.Fatalf("log\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(wantLog, "\n"))
	}
}

// A resumed session (no creation) takes the recording from its first
// prompt, with its own id; its history is the recorded one, with its id.
func TestReplayResumedSession(t *testing.T) {
	f := startFake(t, "question")
	sid := "ses_resumed0001"
	f.do(http.MethodPost, "/api/session/"+sid+"/prompt", map[string]any{"text": "hi"})
	evs := f.until("form.created")
	form := data(evs[len(evs)-1])["form"].(map[string]any)
	if form["sessionID"] != sid {
		t.Fatalf("form for %v, want %s", form["sessionID"], sid)
	}
	id := form["id"].(string)
	f.do(http.MethodPost, "/api/session/"+sid+"/form/"+id+"/reply", map[string]any{"answer": map[string]any{"q0": "Red"}})
	evs = f.until("session.execution.succeeded")
	if evs[0].Type != "form.replied" {
		t.Fatalf("after the reply %s", evs[0].Type)
	}
	_, b := f.do(http.MethodGet, "/api/session/"+sid+"/message?order=asc&limit=200", nil)
	if !strings.Contains(string(b), "Which color") || strings.Contains(string(b), recordings.Session) {
		t.Fatalf("history %.300s", b)
	}
}

// Without a recording, the control routes answer as a server with nothing
// to say, and a prompt is taken.
func TestWithoutRecordingControlRoutesAnswerEmpty(t *testing.T) {
	f := startFake(t, "")
	sid := f.create()
	if status, _ := f.do(http.MethodPost, "/api/session/"+sid+"/prompt", map[string]any{"text": "hi"}); status/100 != 2 {
		t.Fatalf("prompt %d", status)
	}
	for _, p := range []string{"/permission", "/form", "/message"} {
		if _, b := f.do(http.MethodGet, "/api/session/"+sid+p, nil); !strings.Contains(string(b), `"data":[]`) {
			t.Errorf("GET %s %s", p, b)
		}
	}
	if status, _ := f.do(http.MethodGet, "/api/session/ses_unknown", nil); status != http.StatusNotFound {
		t.Errorf("unknown session %d", status)
	}
}

// TestInfoReportsTheRecordedVersion: the fake says it is the OpenCode its
// recordings come from, in its info and its --version.
func TestInfoReportsTheRecordedVersion(t *testing.T) {
	for _, recording := range []string{"", "text"} {
		f := startFake(t, recording)
		_, b := f.do(http.MethodGet, "/api/info", nil)
		var h struct {
			Data struct {
				Version string `json:"version"`
			} `json:"data"`
		}
		if err := json.Unmarshal(b, &h); err != nil || h.Data.Version == "" || h.Data.Version != recordings.Version() {
			t.Errorf("recording %q: info %s, want version %s", recording, b, recordings.Version())
		}
	}
	out, err := exec.Command(script.Build(t), "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != "opencode v"+recordings.Version() {
		t.Errorf("--version %q %v", out, err)
	}
}
