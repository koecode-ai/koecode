// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestKeysDuringATypedDelivery: a client typing into the agent's terminal
// while the engine delivers a long message from another session. The
// contract: each prompt reaches the CLI whole, never interleaved with the
// other, with its own provenance (the message is the other session's, with
// its note; the keys are the user's). Their order is whoever gets the
// terminal first: the keys may go before the message or after it.
func TestKeysDuringATypedDelivery(t *testing.T) {
	sc := script.Script{Turns: [][]script.Step{{script.Say("Hecho"), script.Stop()}}}
	h := newHarness(t, sc)
	c := connect(t, h.m)
	id := open(t, h, c)

	body := strings.Repeat("una línea larga del mensaje de otra sesión ", 150)
	want := session.NeutralizedPrompt(provenance.SessionMarked("emisora", body))
	type result struct {
		why session.NotNow
		err error
	}
	done := make(chan result, 1)
	go func() {
		why, err := h.m.DeliverMessage(context.Background(), id, session.Delivery{Text: body, Origin: provenance.Session("s-1", "emisora")})
		done <- result{why, err}
	}()
	waitFor(t, c, workStarted)

	// The user types while the message is being typed (as the server does:
	// TerminalInput, then the terminal).
	agent, err := h.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	keys := "zz\r"
	start := time.Now()
	h.m.TerminalInput(id, term.SlotAgent, provenance.Device("d-1", "Mac"), []byte(keys))
	if err := agent.Write([]byte(keys)); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(start); waited > 100*time.Millisecond {
		t.Fatalf("the client's keys waited %v for the engine's typing", waited)
	}
	if r := <-done; r.why != "" || r.err != nil {
		t.Fatalf("deliver = %q, %v", r.why, r.err)
	}

	// Both prompts were submitted once both chat items exist: the message
	// as the other session's (a peer item), the keys as the user's. The
	// message is never a prompt of the user's.
	var peer, user bool
	waitFor(t, c, func(e event) bool {
		it := e.item()
		switch {
		case it == nil:
		case it.User != nil && strings.Contains(it.User.Text, "una línea larga"):
			t.Fatalf("the message was taken for the user's: %q", it.User.Text)
		case it.User != nil && it.User.Text == "zz":
			user = true
		case it.Peer != nil && strings.Contains(it.Peer.Text, "una línea larga"):
			if it.Peer.PeerKind != koewire.ChatPeerKindSession || it.Peer.SessionName == nil || *it.Peer.SessionName != "emisora" {
				t.Fatalf("the message's item is %+v, want the session «emisora»'s", it.Peer)
			}
			peer = true
		}
		return peer && user
	})
	idle(t, c)

	// The CLI got exactly two prompts, each whole: the message and the
	// keys, in either order. Interleaved, their sizes would differ.
	log, _ := os.ReadFile(h.log)
	var sizes []int
	for _, line := range strings.Split(string(log), "\n") {
		var turn, n int
		if i := strings.Index(line, "prompt "); i >= 0 {
			if _, err := fmt.Sscanf(line[i:], "prompt %d (%d bytes)", &turn, &n); err == nil {
				sizes = append(sizes, n)
			}
		}
	}
	slices.Sort(sizes)
	if wantSizes := []int{len("zz"), len(want)}; !slices.Equal(sizes, wantSizes) {
		t.Fatalf("the CLI got prompts of %v bytes, want the keys and the message whole, %v:\n%s", sizes, wantSizes, log)
	}
	// The stored history says the same.
	items := history(t, c, id)
	for _, it := range items {
		if strings.HasPrefix(it, "user:") && strings.Contains(it, "una línea larga") {
			t.Fatalf("the message was taken for the user's: %q", items)
		}
	}
	if !slices.Contains(items, "user:zz") {
		t.Fatalf("the user's keys are not their own prompt: %q", items)
	}
}
