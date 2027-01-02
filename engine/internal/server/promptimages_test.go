// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestSessionSendWithAnImage(t *testing.T) {
	var state string
	f := newDispatchFixtureWith(t, script.Script{Turns: [][]script.Step{{script.Say("vale"), script.Stop()}}}, func(cfg *session.Config) { state = cfg.StateDir })
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))

	if ses, ok := f.m.Session(id); !ok || ses.ImageInput == nil || !*ses.ImageInput {
		t.Fatal("missing terminal image support")
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	img := b.Bytes()
	res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Images: []koewire.PromptImage{{Data: img, MimeType: "image/jpeg"}}})
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	var key string
	testclient.ExpectKoeWire(t, c, func(m *koewire.ChatUpsert) bool {
		if m.Item.SessionID != id || m.Item.User == nil || m.Item.User.Delivery != koewire.ChatUserDeliveryDelivered {
			return false
		}
		u := m.Item.User
		if u.Text != "" || len(u.Images) != 1 || u.Images[0].Size != int64(len(img)) {
			t.Fatalf("%+v", u)
		}
		key = u.Images[0].ID
		return true
	})
	other := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	read := func(sid string, expired bool) {
		r := other.Call(koewire.MethodChatImage, &koewire.ChatImageParams{SessionID: sid, ImageID: key})
		if r.Error != nil {
			t.Fatal(r.Error)
		}
		v, err := koewire.RPCChatImage.ParseResult(r)
		if err != nil || v.Expired != expired || expired && len(v.Data) > 0 || !expired && !bytes.Equal(v.Data, img) {
			t.Fatalf("image %v %v", v, err)
		}
	}
	read(id, false)
	read(f.createSessionKoeWire(t, c, koewireCreateProject(t, c, t.TempDir())), true)
	old := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(filepath.Join(state, "attachments", id, key+".jpg"), old, old); err != nil {
		t.Fatal(err)
	}
	read(id, true)
	page, err := koewire.RPCChatHistory.ParseResult(other.Call(koewire.MethodChatHistory, &koewire.ChatHistoryParams{SessionID: id}))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if it.ID == "M1" && it.User != nil && len(it.User.Images) == 1 && it.User.Images[0].ID == key {
			return
		}
	}
	t.Fatal("missing history image")
}

// An image the engine does not take fails the call, and nothing is typed.
func TestSessionSendRefusesABadImage(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	for _, img := range []koewire.PromptImage{{Data: []byte("GIF89a"), MimeType: "image/gif"}, {MimeType: "image/png"}} {
		res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "mira",
			Images: []koewire.PromptImage{img}})
		if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams || res.Error.Detail == nil ||
			res.Error.Detail.Code != "session_image_refused" {
			t.Fatalf("%s: %+v", img.MimeType, res)
		}
	}
}

func TestSessionSendJoinsVisibleDraftAndPreservesStash(t *testing.T) {
	f := newDispatchFixture(t, script.Script{EchoInput: true})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	terminal, err := f.m.Terminal(id, term.SlotAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := terminal.Write([]byte("first\x13second")); err != nil {
		t.Fatal(err)
	}
	res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "chat"})
	if res.Error != nil {
		t.Fatal(res.Error)
	}
	received := func(text string) {
		t.Helper()
		testclient.ExpectKoeWire(t, c, func(m *koewire.ChatUpsert) bool {
			return m.Item.SessionID == id && m.Item.Assistant != nil && m.Item.Assistant.Text == "Received: "+text
		})
	}
	received("second chat")
	if err := terminal.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	received("first")
}
