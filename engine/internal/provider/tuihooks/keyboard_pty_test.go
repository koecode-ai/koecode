// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
	"koecode.ai/engine/internal/testutil/testbin"
)

// TestMain removes the test doubles the tests built (testbin).
func TestMain(m *testing.M) { testbin.Main(m) }

// TestTypePromptThroughPTY types a 3,000-character prompt of many lines into
// a real PTY whose child is canonical for a moment (as an agent's interface
// mounting) and then reads raw bytes: every byte arrives, in order, with
// one Enter at the end.
func TestTypePromptThroughPTY(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < 3000; i++ {
		fmt.Fprintf(&b, "Línea %d: ñandú, «comillas» y $(no) `ejecutar` '%s'\n", i, strings.Repeat("·", i%30))
	}
	prompt := strings.TrimSuffix(b.String(), "\n")
	want := prompt + KeyEnter
	out := filepath.Join(t.TempDir(), "typed")
	child := fakecli.Write(t, filepath.Join(t.TempDir(), "child"), fakecli.Spec{
		SleepMS: 300, RawTo: out, RawBytes: len(want), Stdout: "done\n", HoldMS: 30_000,
	})
	tm, err := term.StartTerminal(term.SlotAgent, term.Spec{Path: child, Grace: 500 * time.Millisecond}, term.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tm.Close()
	v, _, err := tm.Subscribe(term.SubscribeOptions{ID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	typing := DefaultTyping
	typing.Interval = 2 * time.Millisecond
	k := NewKeyboard(typing, nil)
	k.Attach(tm)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := k.TypeText(ctx, prompt, false); err != nil {
		t.Fatal(err)
	}
	var seen strings.Builder
	for !strings.Contains(seen.String(), "done") {
		ev, err := v.Next(ctx)
		if err != nil {
			t.Fatalf("waiting for the child: %v (output %q)", err, seen.String())
		}
		seen.Write(ev.Data)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("child read %d bytes, want %d", len(got), len(want))
	}
}
