// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/wire/koewire"
)

const (
	markA = "aaaaaaaa-0000-4000-8000-000000000001"
	markB = "bbbbbbbb-0000-4000-8000-000000000002"
)

// The marks are appended without text, read back after a restart (the
// item key filled later wins), listed newest first by session, and the
// session's marks go when it is deleted.
func TestKoeMarksStore(t *testing.T) {
	dir := t.TempDir()
	k, err := openKoeMarks(dir)
	if err != nil {
		t.Fatal(err)
	}
	at := time.UnixMilli(1000)
	for i, mk := range []struct{ s, msg, item string }{{markA, "m1", ""}, {markB, "x1", "ix1"}, {markA, "m2", "i2"}, {markA, "m3", ""}} {
		if err := k.add(mk.s, mk.msg, mk.item, at.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if err := k.fill("m1", "uuid-1"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, KoeMarksFile))
	if strings.Contains(string(data), "text") {
		t.Fatalf("a mark keeps text: %s", data)
	}
	k, err = openKoeMarks(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{koeMarks: k, cfg: Config{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: time.Now}}
	got := m.KoeMarks(markA)
	if len(got) != 3 || got[0].MessageID != "m1" || got[1].MessageID != "m2" || got[2].MessageID != "m3" {
		t.Fatalf("marks %+v", got)
	}
	if got[0].ItemID != "uuid-1" || got[2].ItemID != "" || got[0].DeliveredAt != 1000 {
		t.Fatalf("m1 %+v m3 %+v", got[0], got[2])
	}

	// The rebuilt history: by message id while paired, by item key after.
	items := []koewire.ChatItem{
		{ID: "m2", Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "two"}},
		{ID: "uuid-1", Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "one"}},
		{ID: "mine", Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: "user"}},
	}
	m.applyKoeMarks(markA, nil, items)
	for i, want := range []bool{true, true, false} {
		isKoe := items[i].Kind == koewire.ChatItemKindPeer && items[i].Peer != nil && items[i].Peer.PeerKind == koewire.ChatPeerKindKoe
		if isKoe != want {
			t.Fatalf("item %d %+v", i, items[i])
		}
	}
	if items[1].Peer.Text != "one" || items[1].User != nil {
		t.Fatalf("peer %+v", items[1])
	}

	if err := k.forget(markA); err != nil {
		t.Fatal(err)
	}
	k, _ = openKoeMarks(dir)
	m.koeMarks = k
	if got := m.KoeMarks(markA); len(got) != 0 {
		t.Fatalf("after delete %+v", got)
	}
	if got := m.KoeMarks(markB); len(got) != 1 {
		t.Fatalf("other session %+v", got)
	}
}
