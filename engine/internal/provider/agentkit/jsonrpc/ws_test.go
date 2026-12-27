// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package jsonrpc

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"koecode.ai/engine/internal/testutil"
)

// WSStream reads each frame as a line, however long (past the WebSocket
// library's own default limit), and writes each line as one frame.
func TestWSStream(t *testing.T) {
	big := strings.Repeat("x", 1<<20)
	got := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ctx := r.Context()
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"id":1}`))
		_ = c.Write(ctx, websocket.MessageText, []byte(`{"big":"`+big+`"}`))
		for range 2 {
			_, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			got <- string(b)
		}
		_ = c.Close(websocket.StatusNormalClosure, "")
	}))
	defer srv.Close()

	ctx := testutil.Context(t, 10*time.Second)
	c, _, err := websocket.Dial(ctx, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(-1)
	s := NewWSStream(ctx, c)
	br := bufio.NewReaderSize(s, 64<<10)
	for _, want := range []string{`{"id":1}`, `{"big":"` + big + `"}`} {
		line, err := br.ReadString('\n')
		if err != nil || line != want+"\n" {
			t.Fatalf("line of %d bytes (%v), want %d", len(line), err, len(want)+1)
		}
	}
	for _, m := range []string{`{"a":1}` + "\n", `{"b":2}` + "\n"} {
		if n, err := s.Write([]byte(m)); err != nil || n != len(m) {
			t.Fatalf("write %d %v", n, err)
		}
	}
	for _, want := range []string{`{"a":1}`, `{"b":2}`} {
		if g := <-got; g != want {
			t.Fatalf("frame %q, want %q (no line end)", g, want)
		}
	}
	if _, err := br.ReadString('\n'); !errors.Is(err, io.EOF) {
		t.Fatalf("after a normal close: %v, want EOF", err)
	}
}
