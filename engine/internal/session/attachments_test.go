// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestImageValidation(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mime  string
		data  []byte
		valid bool
	}{
		{"image/png", b.Bytes(), true}, {"image/jpeg", b.Bytes(), false}, {"image/png", b.Bytes()[:32], false}, {"image/png", make([]byte, imageBudget+1), false},
	} {
		if (validateImages([]koewire.PromptImage{{Data: tc.data, MimeType: tc.mime}}) == nil) != tc.valid {
			t.Fatal(tc.mime, len(tc.data))
		}
	}
}

func TestImageCleanup(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "session")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "image.png")
	if err := os.WriteFile(path, []byte("image"), 0600); err != nil {
		t.Fatal(err)
	}
	removeOldAttachments(root, time.Now().Add(-attachmentsKept))
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	removeOldAttachments(root, time.Now().Add(time.Hour))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

type imageSession struct {
	provider.Session
	state bool
}

func (s imageSession) ImageInput() bool { return s.state }

func TestImageTranscriptBinding(t *testing.T) {
	cfg := Config{StateDir: t.TempDir(), Now: time.Now}
	m := &Manager{cfg: cfg}
	p := Prompt{MessageID: "client", Images: []koewire.PromptImage{{MimeType: "image/png", Data: []byte{1}}}}
	var out provider.Prompt
	if _, err := m.prepareImages("s", imageSession{}, p, &out); err != provider.ErrImageChannel {
		t.Fatal(err)
	}
	refs, err := m.prepareImages("s", imageSession{state: true}, p, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := out.BindImages("agent"); err != nil {
		t.Fatal(err)
	}
	afterRestart := &Manager{cfg: cfg}
	items := []koewire.ChatItem{{ID: "agent", User: &koewire.ChatUser{}}, {ID: "different", User: &koewire.ChatUser{Text: "[Image: " + out.Images[0].Path + "]"}}}
	afterRestart.restoreImages("s", items)
	if items[0].ID != "client" || len(items[0].User.Images) != 1 || items[0].User.Images[0] != refs[0] || items[1].User.Images != nil {
		t.Fatal(items)
	}
}

type imageTerminal struct{ imageSession }

func (imageTerminal) ImageText(text string, ims []provider.PromptImage) string {
	return text + "\n\n[Image: " + ims[0].Path + "]"
}
func TestTerminalImageReplay(t *testing.T) {
	cfg := Config{StateDir: t.TempDir(), Now: time.Now}
	m := &Manager{cfg: cfg}
	text := "a\r\n\tb"
	out := provider.Prompt{Text: text}
	_, err := m.prepareImages("s", imageTerminal{imageSession{state: true}}, Prompt{Text: text, MessageID: "m", Images: []koewire.PromptImage{{Data: []byte{1}, MimeType: "image/png"}}}, &out)
	if err != nil {
		t.Fatal(err)
	}
	items := []koewire.ChatItem{{ID: "agent", User: &koewire.ChatUser{Text: provider.TypedText(out.Text)}}}
	(&Manager{cfg: cfg}).restoreImages("s", items)
	if items[0].ID != "m" || len(items[0].User.Images) != 1 || items[0].User.Text != provider.TypedText(text) {
		t.Fatal(items[0].User)
	}
}

func TestImageRetryAndIndexLimit(t *testing.T) {
	m := &Manager{cfg: Config{StateDir: t.TempDir(), Now: time.Now}}
	p := Prompt{MessageID: "retry", Images: []koewire.PromptImage{{MimeType: "image/jpeg", Data: []byte{1}}}}
	send := func() string {
		var out provider.Prompt
		if _, err := m.prepareImages("s", imageSession{state: true}, p, &out); err != nil {
			t.Fatal(err)
		}
		if err := out.BindImages("key"); err != nil {
			t.Fatal(err)
		}
		return out.Images[0].Path
	}
	old := send()
	current := send()
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old copy retained", err)
	}
	if _, err := os.Stat(current); err != nil {
		t.Fatal(err)
	}
	x := m.imageIndexes["s"]
	records := make([]imageRecord, provider.HistoryItemLimit)
	records[0] = x.records[0]
	m.imageIndexes["s"] = makeImageIndex(records)
	if err := m.saveImageRecord("s", imageRecord{Message: "new"}); err != nil {
		t.Fatal(err)
	}
	if got := m.imageIndexes["s"]; len(got.records) != provider.HistoryItemLimit || got.byID["retry"].Message != "" {
		t.Fatal("index not bounded")
	}
}
