// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/idle"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestLongHistory: a conversation of more pages than one is read page
// after page, oldest first, each page a stream; the history keeps its last
// items. The server names a next page even after the last one, as
// OpenCode does: a page shorter than asked ends the reading.
func TestLongHistory(t *testing.T) {
	n := provider.HistoryItemLimit + 3*messagePage/2
	filler := strings.Repeat("x", 480)
	pages := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/session/ses_1/message" || q.Get("limit") != strconv.Itoa(messagePage) {
			t.Errorf("request %s", r.URL)
		}
		if q.Get("cursor") == "" && q.Get("order") != "asc" {
			t.Errorf("first page not oldest first: %s", r.URL)
		}
		from, _ := strconv.Atoi(q.Get("cursor"))
		pages++
		w.Header().Set("Content-Type", "application/json")
		bw := bufio.NewWriter(w)
		bw.WriteString(`{"data":[`)
		end := min(from+messagePage, n)
		for i := from; i < end; i++ {
			if i > from {
				bw.WriteString(",")
			}
			fmt.Fprintf(bw, `{"id":"msg_%07d","type":"assistant","time":{"created":%d},"content":[{"type":"text","text":"%d %s"}]}`, i, i, i, filler)
		}
		fmt.Fprintf(bw, `],"cursor":{"previous":null,"next":"%d"}}`, end)
		bw.Flush()
	}))
	t.Cleanup(ts.Close)
	c := &client{Base: ts.URL}
	items, err := readHistory(testutil.Context(t, 60*time.Second), c, "ses_1", "S", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A full last page is followed by an empty one.
	if want := n/messagePage + 1; pages != want {
		t.Errorf("%d pages read, want %d", pages, want)
	}
	first, last := replyKey(fmt.Sprintf("msg_%07d", n-provider.HistoryItemLimit), 0), replyKey(fmt.Sprintf("msg_%07d", n-1), 0)
	if len(items) != provider.HistoryItemLimit || items[len(items)-1].ID != last || items[0].ID != first {
		t.Fatalf("%d items, from %s to %s", len(items), items[0].ID, items[len(items)-1].ID)
	}
}

// TestSlowHistory: a page that keeps coming is read to its end however
// long it takes, here five times the client's limit; a page that stops
// coming fails once the server sent nothing for that limit (idle.ErrIdle),
// not later. The limit is the client's, short, so the test does not
// depend on how fast the machine reads.
func TestSlowHistory(t *testing.T) {
	const limit = 200 * time.Millisecond
	const chunks = 20 // one every limit/4: five limits in all
	for _, stall := range []bool{false, true} {
		t.Run(fmt.Sprintf("stall=%v", stall), func(t *testing.T) {
			release := make(chan struct{})
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				write := func(s string) {
					_, _ = io.WriteString(w, s)
					w.(http.Flusher).Flush()
				}
				write(`{"data":[`)
				for i := range chunks {
					if stall && i == chunks/2 {
						<-release
						return
					}
					time.Sleep(limit / 4)
					if i > 0 {
						write(",")
					}
					write(fmt.Sprintf(`{"id":"msg_%02d","type":"assistant","time":{"created":%d},"content":[{"type":"text","text":"%d"}]}`, i, i, i))
				}
				write(`],"cursor":{"previous":null,"next":null}}`)
			}))
			t.Cleanup(ts.Close)
			t.Cleanup(func() { close(release) })
			c := &client{Base: ts.URL, Timeout: limit}
			start := time.Now()
			items, err := readHistory(testutil.Context(t, 10*time.Second), c, "ses_1", "S", nil)
			took := time.Since(start)
			if !stall {
				if err != nil {
					t.Fatalf("after %v: %v", took, err)
				}
				if len(items) != chunks || took < chunks*limit/4 {
					t.Fatalf("%d items in %v", len(items), took)
				}
				return
			}
			if !errors.Is(err, idle.ErrIdle) {
				t.Fatalf("stalled page: %v", err)
			}
			// It stalled after half the chunks: it fails one limit later,
			// give or take the machine's slowness.
			if took > chunks/2*limit/4+5*limit {
				t.Fatalf("stalled page failed after %v", took)
			}
		})
	}
}

// The history of a session the server does not know (404, as
// OpenCode answers it) is empty; any other answer outside 2xx (500) is
// History's error.
func TestHistoryStatus(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusNotFound, `{"_tag":"SessionNotFoundError","sessionID":"ses_1","message":"Session not found: ses_1"}`},
		{http.StatusInternalServerError, `{"type":"session.unknown","message":"boom"}`},
	} {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/session/ses_1/message" {
					t.Errorf("path %s", r.URL.Path)
				}
				http.Error(w, tc.body, tc.status)
			}))
			t.Cleanup(ts.Close)
			s := &session{ServerSession: agentkit.NewServerSession(provider.SessionConfig{SessionID: "S"}, nil, &agentkit.PromptIDs{}), srv: &server{client: &client{Base: ts.URL}}}
			s.SetAgentSessionID("ses_1")
			items, err := s.History(testutil.Context(t, 10*time.Second))
			switch tc.status {
			case http.StatusNotFound:
				if err != nil || items != nil {
					t.Fatalf("history %+v, err %v", items, err)
				}
			default:
				if !isStatus(err, tc.status) || items != nil {
					t.Fatalf("history %+v, err %v", items, err)
				}
			}
		})
	}
}

// TestHistoryItems: a user message is its prompt, an assistant message's
// texts and tools are its replies (by message and place) and its tool
// calls (by message and call) in the state they ended in; reasoning is
// not shown.
func TestHistoryItems(t *testing.T) {
	msgs := []string{
		`{"id":"msg_u","type":"user","time":{"created":1},"text":"Do it."}`,
		`{"id":"msg_a","type":"assistant","time":{"created":2},"content":[` +
			`{"type":"reasoning","text":"thinking"},` +
			`{"type":"text","text":"On it."},` +
			`{"type":"tool","id":"call_1","name":"shell","state":{"status":"completed","input":{"command":"ls"},"content":[{"type":"text","text":"a.txt"}]}},` +
			`{"type":"tool","id":"call_2","name":"read","state":{"status":"error","input":{"path":"b"},"error":{"type":"tool.execution","message":"no such file"}}}]}`,
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"data":[%s],"cursor":{"next":null}}`, strings.Join(msgs, ","))
	}))
	t.Cleanup(ts.Close)
	items, err := readHistory(testutil.Context(t, 10*time.Second), &client{Base: ts.URL}, "ses_1", "S", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, it := range items {
		b, _ := json.Marshal(it.Kind)
		got = append(got, it.ID+" "+string(b))
	}
	want := []string{`msg_u "user"`, `msg_a#1 "assistant"`, `msg_a/call_1 "tool"`, `msg_a/call_2 "tool"`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("items:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if items[0].User.Text != "Do it." || items[1].Assistant.Text != "On it." {
		t.Errorf("texts %+v %+v", items[0].User, items[1].Assistant)
	}
	if items[2].Tool.State != koewire.ChatToolStateSucceeded || items[3].Tool.State != koewire.ChatToolStateFailed {
		t.Errorf("tool states %q %q", items[2].Tool.State, items[3].Tool.State)
	}
}

// TestMessageBound: one message beyond the bound is an error, not a
// read of everything; what is not a page is an error.
func TestMessageBound(t *testing.T) {
	var got []string
	_, err := decodePage(strings.NewReader(`{"data":["a","bb",`+`"`+strings.Repeat("c", 100)+`"]}`), 20, func(s string) { got = append(got, s) })
	if !errors.Is(err, errMessageTooLarge) || len(got) != 2 {
		t.Fatalf("decoded %q, error %v", got, err)
	}
	if _, err := decodePage(strings.NewReader(`[]`), 20, func(string) {}); err == nil {
		t.Fatal("an array decoded as a page")
	}
	next, err := decodePage(strings.NewReader(`{"data":[],"cursor":{"previous":"p","next":"n"}}`), 64, func(string) {})
	if err != nil || next != "n" {
		t.Fatalf("next %q, %v", next, err)
	}
}
