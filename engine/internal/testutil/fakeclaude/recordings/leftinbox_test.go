// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build claude_record

package recordings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/tuihooks"
	"koecode.ai/engine/internal/testutil"
)

// lostEnterPTY loses the first Enter typed: the CLI never submits that
// prompt, which stays in its input box.
type lostEnterPTY struct {
	typedPTY
	once sync.Once
}

func (p *lostEnterPTY) WriteWait(ctx context.Context, b []byte) error {
	lost := false
	if string(b) == tuihooks.KeyEnter {
		p.once.Do(func() { lost = true })
	}
	if lost {
		return nil
	}
	return p.typedPTY.WriteWait(ctx, b)
}

// TestPromptAfterOneLeftInTheBox leaves a prompt of the engine's, whole or
// cut, in the real CLI's input box, also one so long that the CLI scrolls
// the box, and types the next one: the CLI takes that one alone.
func TestPromptAfterOneLeftInTheBox(t *testing.T) {
	bin, err := testutil.ClaudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("claude %s", cliVersion(t, bin))
	for _, c := range []struct {
		name string
		// from is where the CLI stops reading, for longer than the engine
		// waits; 0: it reads, and the Enter is lost.
		from int
	}{
		{"cut short", 600},
		{"cut long", 1500},
		{"whole", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			promptAfterOneLeft(t, bin, c.from, "[text] El segundo mensaje.", true)
		})
	}
}

// TestLongPromptAfterOneLeftInTheBox is TestPromptAfterOneLeftInTheBox
// with a cut prompt and a second one of 2 KB, guarded or not
// (provider.Prompt.NewTurn): one glued to the text left would show in the
// CLI's prompt as the old text and the second together.
func TestLongPromptAfterOneLeftInTheBox(t *testing.T) {
	bin, err := testutil.ClaudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("claude %s", cliVersion(t, bin))
	second := "[text] El segundo mensaje, largo:\n"
	for i := 1; len(second) < 2048; i++ {
		second += fmt.Sprintf("- Punto %d del segundo mensaje: comprueba que llega solo.\n", i)
	}
	second += "Fin del segundo mensaje."
	for _, from := range []int{600, 1500} {
		for _, newTurn := range []bool{true, false} {
			t.Run(fmt.Sprintf("cut at %d, guarded %v", from, newTurn), func(t *testing.T) {
				promptAfterOneLeft(t, bin, from, second, newTurn)
			})
		}
	}
}

// promptAfterOneLeft leaves a long prompt of the engine's in the real
// CLI's input box, cut where the CLI stops reading (from) or whole with
// its Enter lost (from 0), discards it and sends second: the CLI takes
// second alone, compared with the spaces left out when it has several
// lines (the screen and the hook may break them otherwise).
func promptAfterOneLeft(t *testing.T, bin string, from int, second string, newTurn bool) {
	r := newRecorder(t, bin, Meta{Name: "left", Mode: ModeTUI})
	r.openTUI(acceptEdits)
	r.drv.Next(provider.EvStarted)
	typed := typedPTY{r.agent, r}
	if from == 0 {
		r.session.Attach(&lostEnterPTY{typedPTY: typed})
	} else {
		out, _ := exec.Command("pgrep", "-f", r.conversation).Output()
		pids := strings.Fields(string(out))
		if len(pids) == 0 {
			t.Fatal("no process of the CLI")
		}
		// The shell that started it, if it stays, comes first.
		pid, _ := strconv.Atoi(pids[len(pids)-1])
		t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGCONT) })
		r.session.Attach(&stallPTY{typedPTY: typed, pid: pid, from: from, hold: claudecode.DefaultTyping.RawModeWait + 3*time.Second})
	}
	send := func(text string, newTurn bool) error {
		return r.session.SendPrompt(testutil.Context(t, waitTimeout), provider.Prompt{Text: text, NewTurn: newTurn})
	}
	err := send(longPrompt(2200), true)
	if _, left := errors.AsType[*provider.PromptLeftError](err); left != (from > 0) || !left && err != nil {
		t.Fatalf("the first prompt = %v", err)
	}
	if from == 0 {
		r.settle()
		r.screen("left")
		screen := r.lines[len(r.lines)-1].Rows
		if !strings.Contains(strings.Join(screen, "\n"), "─── ↑ ") {
			t.Fatalf("the box is not scrolled; the screen:\n%s", strings.Join(screen, "\n"))
		}
	}
	r.session.(provider.InputDiscarder).DiscardInput()
	if err := send(second, newTurn); err != nil {
		t.Fatal(err)
	}
	r.waitHook("UserPromptSubmit", nil)
	r.settle()
	r.mu.Lock()
	defer r.mu.Unlock()
	var took []string
	for _, l := range r.lines {
		if l.Kind == KindHook && l.Hook == "UserPromptSubmit" {
			var b struct{ Prompt string }
			_ = json.Unmarshal(l.Body, &b)
			took = append(took, b.Prompt)
		}
	}
	words := func(s string) string { return strings.Join(strings.Fields(s), "") }
	same := len(took) == 1 && (took[0] == second || strings.Contains(second, "\n") && words(took[0]) == words(second))
	if !same {
		t.Errorf("the CLI took %q, want the second prompt alone", took)
	}
}
