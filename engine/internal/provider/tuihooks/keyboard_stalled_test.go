// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/term"
	fakecli "koecode.ai/engine/internal/testutil/fakecli/script"
)

// An agent that does not read its terminal for a moment finds the prompt's
// text and its Enter apart: read in one go, it takes the Enter for a line
// break of the text and the prompt stays in its input box (measured with
// Claude Code 2.1.349).
func TestTypePromptToAStalledAgent(t *testing.T) {
	for name, prompt := range map[string]string{
		"short":       "1. Arregla «Demo».\n2. Di qué hiciste.",
		"under a KiB": strings.Repeat("- Revisa la app «Demo».\n", 30) + "Fin.",
		"long":        strings.Repeat("- Revisa la app «Demo».\n", 90) + "Fin.",
	} {
		t.Run(name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "reads")
			child := fakecli.Write(t, filepath.Join(t.TempDir(), "child"), fakecli.Spec{ReadsTo: out, StallMS: 600, Stdout: "done\n", HoldMS: 30_000})
			tm, err := term.StartTerminal(term.SlotAgent, term.Spec{Path: child, Grace: 500 * time.Millisecond}, term.Options{})
			if err != nil {
				t.Fatal(err)
			}
			defer tm.Close()
			v, _, err := tm.Subscribe(term.SubscribeOptions{ID: "t"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			k := NewKeyboard(DefaultTyping, nil)
			k.Attach(tm)
			if err := k.TypeText(ctx, prompt, false); err != nil {
				t.Fatal(err)
			}
			for seen := ""; !strings.Contains(seen, "done"); {
				ev, err := v.Next(ctx)
				if err != nil {
					t.Fatalf("waiting for the child: %v (output %q)", err, seen)
				}
				seen += string(ev.Data)
			}
			data, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			var reads []string
			if err := json.Unmarshal(data, &reads); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(reads, ""); got != prompt+KeyEnter {
				t.Errorf("the agent read %q", got)
			}
			if last := reads[len(reads)-1]; last != KeyEnter {
				t.Errorf("the agent read the Enter with %d bytes of the text before it", len(last)-1)
			}
		})
	}
}
