// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"context"
	"slices"
	"sync"
	"testing"
)

// ScreenText reads the screen as plain rows; faint text (a placeholder,
// a hint) reads as spaces.
func TestScreenText(t *testing.T) {
	s := newScreen(40, 5, DefaultScrollback, nil)
	s.write([]byte("────\r\n❯ \x1b[2mTry \"fix it\"\x1b[0m\r\n────\r\n❯ hola \x1b[1mcaja\x1b[0m"))
	got := s.text()
	want := []string{"────", "❯", "────", "❯ hola caja", ""}
	if !slices.Equal(got, want) {
		t.Fatalf("text %q, want %q", got, want)
	}
}

// What clients type (Write, Viewer.Input) goes through the typist;
// WriteWait, the provider's own keys, does not.
func TestTypist(t *testing.T) {
	needsSh(t)
	term := startTerm(t, "cat >/dev/null")
	var (
		mu  sync.Mutex
		got []string
	)
	term.SetTypist(func(data []byte, write func([]byte) error) error {
		mu.Lock()
		got = append(got, string(data))
		mu.Unlock()
		return write(data)
	})
	v, _ := subscribe(t, term, SubscribeOptions{ID: "c"})
	if err := term.Write([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := v.Input([]byte("b")); err != nil {
		t.Fatal(err)
	}
	if err := term.WriteWait(context.Background(), []byte("c")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("typist saw %q", got)
	}
}

// scrollOut puts what the screen shows, down to the cursor, in the
// history: a program that then clears the screen and paints it (ConPTY's
// first frame) leaves it there. An empty screen moves nothing.
func TestScrollOut(t *testing.T) {
	s := newScreen(20, 5, DefaultScrollback, nil)
	s.scrollOut()
	if n := s.historyLen(); n != 0 {
		t.Fatalf("an empty screen put %d rows in the history", n)
	}
	s.write([]byte("uno\r\ndos\r\n── sep ──\r\n\r\n"))
	s.scrollOut()
	s.write([]byte("\x1b[2J\x1b[Hnuevo"))
	if got, want := historyLines(s), []string{"uno", "dos", "── sep ──", ""}; !slices.Equal(got, want) {
		t.Errorf("history %q, want %q", got, want)
	}
	if got := s.text(); !slices.Equal(got, []string{"nuevo", "", "", "", ""}) {
		t.Errorf("screen %q", got)
	}
}
