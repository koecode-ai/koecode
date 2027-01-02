// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/termtest"
)

func fastTyping() Typing {
	return Typing{PieceBytes: 128, Interval: 2 * time.Millisecond, SubmitDelay: 30 * time.Millisecond,
		RawModeWait: 2 * time.Second, RawModePoll: 5 * time.Millisecond, ConfirmDelay: 20 * time.Millisecond, ClearGap: 10 * time.Millisecond,
		EscapeGap: 30 * time.Millisecond}
}

// keyEscape is a lone ESC, the Escape key of a terminal.
const keyEscape = "\x1b"

func TestTypingPieces(t *testing.T) {
	long := strings.Repeat("a", 300)
	got := TypingPieces(long, 128)
	if len(got) != 3 || len(got[0]) != 128 || len(got[2]) != 44 {
		t.Fatalf("ascii pieces = %d", len(got))
	}
	// Never inside a character: multi-byte runes, a ZWJ family, a flag, a
	// combining accent and a skin tone stay whole.
	text := strings.Repeat("ñandú 👨‍👩‍👧 🇪🇸 é 👍🏽 ", 40)
	for _, max := range []int{1, 7, 16, 128} {
		pieces := TypingPieces(text, max)
		if strings.Join(pieces, "") != text {
			t.Fatalf("max %d: pieces do not add up", max)
		}
		for _, p := range pieces {
			if !utf8.ValidString(p) {
				t.Fatalf("max %d: piece cuts a rune: %q", max, p)
			}
			if strings.HasPrefix(p, "\u200d") || strings.HasPrefix(p, "́") || strings.HasPrefix(p, "🏽") || strings.HasPrefix(p, "🇸") {
				t.Fatalf("max %d: piece starts inside a character: %q", max, p)
			}
			if len(p) > max && clusterLen(p) != len(p) {
				t.Fatalf("max %d: piece of %d bytes: %q", max, len(p), p)
			}
		}
	}
	if TypingPieces("", 128) != nil {
		t.Fatal("empty text has pieces")
	}
}

// TestTypePromptWaitsForRawMode: nothing of the prompt is written while
// the terminal is canonical (the REPL mounting); once it is raw, within
// RawModeWait, the prompt goes whole. The tty turns raw at its fourth
// read, and the wait is an hour: no clock decides it.
func TestTypePromptWaitsForRawMode(t *testing.T) {
	pty := &termtest.FakePTY{Mode: func(reads, _ int) bool { return reads <= 3 }}
	k := NewKeyboard(fastTyping(), nil)
	k.Typing.RawModeWait = time.Hour
	k.Attach(pty)
	prompt := strings.Repeat("y", 1500)
	if err := k.TypeText(context.Background(), prompt, false); err != nil {
		t.Fatal(err)
	}
	writes, _, canon := pty.Typed()
	if canon != 0 {
		t.Fatalf("%d writes in canonical mode", canon)
	}
	if strings.Join(writes, "") != prompt+KeyEnter {
		t.Fatal("the prompt was not typed whole once raw mode came")
	}

	// A cancelled context stops the wait: nothing is typed.
	pty2 := &termtest.FakePTY{CanonicalTTY: true}
	k2 := NewKeyboard(fastTyping(), nil)
	k2.Typing.RawModeWait = time.Hour
	k2.Attach(pty2)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := k2.TypeText(ctx, "hola", false); !errors.Is(err, context.Canceled) {
		t.Fatalf("TypeText on a cancelled context = %v", err)
	}
	if w, _, _ := pty2.Typed(); len(w) != 0 {
		t.Fatalf("typed %q", w)
	}
}

// Nothing is typed until EscapeGap after an Escape, the engine's or a
// client's: the CLI joins a lone ESC to text typed within 50 ms («[K» of
// «[KoeCode]» made ESC [ K). The engine's own Escape is CSI u, and a
// client's keys never land inside a prompt typed in pieces.
func TestEscapeGap(t *testing.T) {
	ctx := context.Background()
	gap := fastTyping().EscapeGap
	firstAfter := func(p *termtest.FakePTY, esc int) time.Duration {
		_, times, _ := p.Typed()
		return times[esc+1].Sub(times[esc])
	}

	p := &termtest.FakePTY{}
	k := NewKeyboard(fastTyping(), nil)
	k.Attach(p)
	if err := k.Press(ctx, keyEscape); err != nil {
		t.Fatal(err)
	}
	if err := k.TypeText(ctx, "[KoeCode] x", false); err != nil {
		t.Fatal(err)
	}
	if d := firstAfter(p, 0); d < gap {
		t.Fatalf("prompt typed %v after the Escape, want at least %v", d, gap)
	}

	// A client's Escape, through the typist.
	p = &termtest.FakePTY{}
	k = NewKeyboard(fastTyping(), nil)
	k.Attach(p)
	if err := k.ClientTyped([]byte("\x1b"), func(b []byte) error { return p.Write(b) }); err != nil {
		t.Fatal(err)
	}
	if err := k.TypeText(ctx, "[KoeCode] y", false); err != nil {
		t.Fatal(err)
	}
	if d := firstAfter(p, 0); d < gap {
		t.Fatalf("prompt typed %v after the client's Escape, want at least %v", d, gap)
	}

	// A client typing while a long prompt is typed waits for its Enter.
	p = &termtest.FakePTY{}
	k = NewKeyboard(fastTyping(), nil)
	k.Attach(p)
	long := strings.Repeat("palabra ", 100)
	done := make(chan error, 1)
	go func() { done <- k.TypeText(ctx, long, false) }()
	testutil.Eventually(t, "the prompt starts", 2*time.Second, func() bool {
		w, _, _ := p.Typed()
		return len(w) > 0
	})
	if err := k.ClientTyped([]byte("z"), func(b []byte) error { return p.Write(b) }); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	writes, _, _ := p.Typed()
	if got := strings.Join(writes, ""); got != long+"\rz" {
		t.Fatalf("typed %q", got)
	}
}

// Keys typed while a message is typed go after its Enter, in order, and
// the client does not wait for it; past maxHeldKeys they are refused.
func TestClientKeysHeldDuringAMessage(t *testing.T) {
	ctx := context.Background()
	p := &termtest.FakePTY{}
	k := NewKeyboard(fastTyping(), nil)
	k.Attach(p)
	long := strings.Repeat("palabra ", 200)
	done := make(chan error, 1)
	go func() { done <- k.TypeText(ctx, long, true) }()
	testutil.Eventually(t, "the message starts", 2*time.Second, func() bool {
		w, _, _ := p.Typed()
		return len(w) > 0
	})
	write := func(b []byte) error { return p.Write(b) }
	for _, key := range []string{"a", "b", "c"} {
		start := time.Now()
		if err := k.ClientTyped([]byte(key), write); err != nil {
			t.Fatal(err)
		}
		if waited := time.Since(start); waited > 20*time.Millisecond {
			t.Fatalf("the client waited %v", waited)
		}
	}
	if err := k.ClientTyped(make([]byte, maxHeldKeys), write); !errors.Is(err, term.ErrInputFull) {
		t.Fatalf("too many held keys = %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	writes, _, _ := p.Typed()
	if got := strings.Join(writes, ""); got != long+"\rabc" {
		t.Fatalf("typed %q", got)
	}
	// Once the message is in, keys go straight away.
	if err := k.ClientTyped([]byte("d"), write); err != nil {
		t.Fatal(err)
	}
	if writes, _, _ := p.Typed(); writes[len(writes)-1] != "d" {
		t.Fatal("a key after the message did not go")
	}
}

func TestKeyboardReports(t *testing.T) {
	for _, held := range []bool{false, true} {
		k := NewKeyboard(fastTyping(), nil)
		var got strings.Builder
		write := func(b []byte) error { got.Write(b); return nil }
		if held {
			k.holdClients()
		}
		const reports = "\x1b[<35;119;21M\x1b[<0;139;27M\x1b[?1;2c\x1b[I\x1b[O"
		for _, part := range []string{reports[:6], reports[6:]} {
			if err := k.ClientTyped([]byte(part), write); err != nil {
				t.Fatal(err)
			}
		}
		if held {
			k.mu.Lock()
			k.releaseClients()
			k.mu.Unlock()
		}
		if got.String() != reports || k.ClientInput() || k.SinceClientKey() != time.Duration(1<<63-1) {
			t.Errorf("held=%v: report lost or counted as typing", held)
		}
		if err := k.ClientTyped([]byte("x"), write); err != nil {
			t.Fatal(err)
		}
		if err := k.ClientTyped([]byte(reports), write); err != nil || !k.ClientInput() {
			t.Fatal("lost real input", err)
		}
	}
}

func TestPasteEditorIgnoresMouseReports(t *testing.T) {
	typing := fastTyping()
	typing.BracketedPaste = true
	k := NewKeyboard(typing, nil)
	p := &termtest.FakePTY{}
	k.Attach(p)
	const mouse = "\x1b[<35;119;21M"
	client := func(data string) {
		t.Helper()
		if err := k.ClientTyped([]byte(data), p.Write); err != nil {
			t.Fatal(err)
		}
	}
	client(mouse)
	if err := k.TypeText(t.Context(), "voice", false); err != nil {
		t.Fatal(err)
	}
	const sent = mouse + "\x1b[200~voice\x1b[201~\r"
	client("draft")
	client(mouse)
	if err := k.TypeText(t.Context(), "peer", true); !errors.Is(err, provider.ErrInputInUse) {
		t.Fatalf("paste over draft = %v", err)
	}
	if keys, _, _ := p.Typed(); strings.Join(keys, "") != sent+"draft"+mouse {
		t.Fatalf("keys = %q", keys)
	}
}

// A draft binding associates an acknowledgement with a chat item.
// Whether a prompt can submit a draft depends only on who sent it.
func TestDraftSubmission(t *testing.T) {
	for _, paste := range []bool{false, true} {
		typing := fastTyping()
		typing.BracketedPaste = paste
		typing.DraftEnd = "\x05"
		k := NewKeyboard(typing, nil)
		p := &termtest.FakePTY{}
		k.Attach(p)
		if err := k.ClientTyped([]byte("draft"), p.Write); err != nil {
			t.Fatal(err)
		}
		if err := k.TypeText(t.Context(), "peer", true); !errors.Is(err, provider.ErrInputInUse) {
			t.Errorf("paste=%v: background send = %v", paste, err)
		}
		if err := k.TypeText(t.Context(), "chat", false); err != nil {
			t.Errorf("paste=%v: direct send = %v", paste, err)
		}
		want := " chat"
		if paste {
			want = "\x1b[200~" + want + "\x1b[201~"
		}
		if keys, _, _ := p.Typed(); strings.Join(keys, "") != "draft\x05"+want+"\r" {
			t.Errorf("paste=%v: keys = %q", paste, keys)
		}
	}
}

type recordingBox struct {
	Box
	observed bool
	keys     strings.Builder
}

func (b *recordingBox) ClientKeys(keys []byte) { b.observed = true; b.keys.Write(keys) }

func TestKeyboardEscapeBeforeReport(t *testing.T) {
	for _, held := range []bool{false, true} {
		box := &recordingBox{}
		k := NewKeyboard(fastTyping(), box)
		var got strings.Builder
		write := func(b []byte) error { got.Write(b); return nil }
		client := func(data string) {
			t.Helper()
			if held {
				k.holdClients()
			}
			if err := k.ClientTyped([]byte(data), write); err != nil {
				t.Fatal(err)
			}
			if held {
				k.mu.Lock()
				k.releaseClients()
				k.mu.Unlock()
			}
		}
		client(keyEscape)
		if !box.observed {
			t.Errorf("held=%v: box missed Escape at write", held)
		}
		const mouse = "\x1b[<35;7;10M"
		client(mouse)
		if got.String() != keyEscape+mouse || box.keys.String() != keyEscape || !k.ClientInput() {
			t.Errorf("held=%v: PTY %q, box %q, client input %v", held, got.String(), box.keys.String(), k.ClientInput())
		}
	}
}
