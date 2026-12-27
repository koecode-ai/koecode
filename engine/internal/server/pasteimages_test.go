// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
)

// newPasteFixture is a terminal fixture whose state folder has a space in
// its name, as on macOS («Application Support»).
func newPasteFixture(t *testing.T, sc script.Script) (f *dispatchFixture, state string) {
	t.Helper()
	state = filepath.Join(t.TempDir(), "Application Support")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	return newDispatchFixtureWith(t, sc, func(cfg *session.Config) {
		cfg.StateDir = state
		cfg.ShellEnv = append(testshell.Env(t.TempDir()), "TERM=xterm-256color")
	}), state
}

func pngImage(t *testing.T, side int) koewire.PromptImage {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return koewire.PromptImage{Data: b.Bytes(), MimeType: "image/png"}
}

func savedImages(t *testing.T, state, id string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(state, "attachments", id, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// An image pasted from another machine reaches the agent as the paste of its
// file's path, one per image, with no Enter: what the user types next is in
// the same prompt.
func TestPastedImagesReachTheAgentAsPaths(t *testing.T) {
	f, state := newPasteFixture(t, script.Script{
		Steps: []script.Step{{Print: "\x1b[?2004hpaste-ready"}},
		Turns: [][]script.Step{script.DefaultTurn()},
	})
	c := f.termClientFor(t)
	id := f.terminalSession(t, c)
	if sub := subscribeTerminal(t, c, id, "agent", 100, 30, true); !bytes.Contains(sub.Buffer, []byte("paste-ready")) {
		outputUntil(t, c, id, "agent", "paste-ready")
	}
	images := []koewire.PromptImage{pngImage(t, 1), pngImage(t, 2)}
	c.mustDo(t, koewire.MethodTerminalPasteImages, &koewire.TerminalPasteImagesParams{SessionID: id, Slot: "agent", Images: images})
	typeIn(t, c.KoeWire, id, "agent", " look\r")

	// The fake drops the Escape of the paste's marks.
	want := regexp.MustCompile(`^\[200~([^\[]+)\[201~ \[200~([^\[]+)\[201~ look$`)
	var words []string
	testutil.Eventually(t, "the agent's prompt with both paths", 20*time.Second, func() bool {
		res, err := koewire.RPCChatHistory.ParseResult(c.do(t, koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id}))
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range res.Items {
			if it.User != nil {
				words = want.FindStringSubmatch(it.User.Text)
			}
		}
		return words != nil
	})
	for i, word := range words[1:] {
		path := strings.ReplaceAll(word, `\`, "")
		if runtime.GOOS == "windows" {
			path = strings.Trim(word, `"`)
		}
		if filepath.Dir(path) != filepath.Join(state, "attachments", id) {
			t.Fatalf("pasted %q, outside the session's images", word)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, images[i].Data) {
			t.Fatalf("image %d at %q: %v", i, path, err)
		}
	}
}

// A shell reads the pasted path as one word.
func TestAPastedImageIsOneWordOfTheShell(t *testing.T) {
	f, _ := newPasteFixture(t, script.Script{})
	c := f.termClientFor(t)
	id := f.terminalSession(t, c)
	subscribeTerminal(t, c, id, "shell", 200, 30, true)
	im := pngImage(t, 1)
	typeIn(t, c.KoeWire, id, "shell", "cp ")
	c.mustDo(t, koewire.MethodTerminalPasteImages, &koewire.TerminalPasteImagesParams{SessionID: id, Slot: "shell", Images: []koewire.PromptImage{im}})
	typeIn(t, c.KoeWire, id, "shell", " copy.png\r")
	testutil.Eventually(t, "the shell to copy the image", 20*time.Second, func() bool {
		data, err := os.ReadFile(filepath.Join(f.cwd, "copy.png"))
		return err == nil && bytes.Equal(data, im.Data)
	})
}

func TestRefusedPastesSaveNothing(t *testing.T) {
	f, state := newPasteFixture(t, script.Script{})
	c := f.termClientFor(t)
	id := f.terminalSession(t, c)
	im := pngImage(t, 1)
	notAnImage := koewire.PromptImage{Data: []byte("#!/bin/sh"), MimeType: "image/png"}
	for _, tc := range []struct {
		name, slot string
		images     []koewire.PromptImage
		code       koewire.RPCErrorCode
	}{
		{"not an image", "agent", []koewire.PromptImage{im, notAnImage}, koewire.RPCErrorCodeInvalidParams},
		{"no image", "agent", nil, koewire.RPCErrorCodeInvalidParams},
		{"a shell that is not open", "shell", []koewire.PromptImage{im}, koewire.RPCErrorCodeConflict},
		{"not a session's terminal", "process", []koewire.PromptImage{im}, koewire.RPCErrorCodeNotFound},
	} {
		res := c.do(t, koewire.MethodTerminalPasteImages, &koewire.TerminalPasteImagesParams{SessionID: id, Slot: tc.slot, Images: tc.images})
		if res.Error == nil || res.Error.Code != tc.code {
			t.Errorf("%s: %+v, want %s", tc.name, res.Error, tc.code)
		}
	}
	if files := savedImages(t, state, id); len(files) != 0 {
		t.Fatalf("saved %q", files)
	}
}
