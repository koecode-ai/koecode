// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// A device's prompt to a session that is not running, or still starting,
// waits for the agent to say it runs before it is typed, and then opens
// the user's turn: typed while starting, the state machine refused it and
// the agent (Claude Code mounting its prompt) dropped it, so the user had
// to say it again.
func TestPromptWaitsForTheAgentsStart(t *testing.T) {
	cases := map[string]func(t *testing.T, m *session.Manager, id string){
		"stopped": func(*testing.T, *session.Manager, string) {},
		"starting": func(t *testing.T, m *session.Manager, id string) {
			if err := m.Resume(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, before := range cases {
		t.Run(name, func(t *testing.T) {
			p := newStubProvider()
			m := newStubManager(t, p, nil)
			ctx := context.Background()
			rec, err := m.Create(ctx, session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
			if err != nil {
				t.Fatal(err)
			}
			id := rec.ID()
			before(t, m, id)

			if err := m.Deliver(ctx, id, session.Prompt{Text: "hola", Voice: true, MessageID: "m-1"}); err != nil {
				t.Fatal(err)
			}
			// Answered once the agent is launched; its start is not over.
			if h := m.CanTakeInput(id); !h.Has(session.HoldStarting) {
				t.Fatalf("holds after the send = %s, want starting", h)
			}
			if got := p.session(id).typed(); len(got) != 0 {
				t.Fatalf("typed before the agent said it runs: %q", got)
			}

			p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
			testutil.Eventually(t, "the prompt's turn", 10*time.Second, func() bool {
				st, err := state(m, id)
				return err == nil && busy(&st) && slices.Equal(p.session(id).typed(), []string{"hola"})
			})
		})
	}
}

type imageStub struct {
	*stubSession
	support bool
}

func (s imageStub) ImageInput() bool { return s.support }

func TestDeferredImageFailure(t *testing.T) {
	for name, support := range map[string]bool{"channel": false, "storage": true} {
		t.Run(name, func(t *testing.T) {
			p := newStubProvider()
			p.wrap = func(s *stubSession) provider.Session { return imageStub{s, support} }
			m := newStubManager(t, p, func(c *session.Config) {
				if support {
					if err := os.WriteFile(filepath.Join(c.StateDir, "attachments"), nil, 0600); err != nil {
						t.Fatal(err)
					}
				}
			})
			rec, err := m.Create(t.Context(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
			if err != nil {
				t.Fatal(err)
			}
			id := rec.ID()
			var b bytes.Buffer
			if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
				t.Fatal(err)
			}
			msg := session.Prompt{Text: "keep me", MessageID: "m1", Images: []koewire.PromptImage{{Data: b.Bytes(), MimeType: "image/png"}}}
			if err := m.Deliver(t.Context(), id, msg); err != nil {
				t.Fatal(err)
			}
			p.session(id).emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: "agent"})
			testutil.Eventually(t, "discarded prompt and error", 2*time.Second, func() bool {
				page, err := m.ChatHistory(t.Context(), id, "", "", 20)
				if err != nil {
					return false
				}
				var discarded, reason bool
				for _, it := range page.Items {
					if it.User != nil && it.ID == msg.MessageID {
						discarded = it.User.Delivery == koewire.ChatUserDeliveryDiscarded && it.User.Text == msg.Text
					}
					if it.Error != nil {
						reason = string(it.Error.Message.Code) == map[bool]string{false: "session_image_channel_unsupported", true: "session_image_not_saved"}[support]
					}
				}
				return discarded && reason
			})
		})
	}
}
func TestDeleteImageFiles(t *testing.T) {
	var root string
	m := newStubManager(t, newStubProvider(), func(c *session.Config) { root = c.StateDir })
	rec, err := m.Create(t.Context(), session.CreateRequest{Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"attachments", "image-index"} {
		dir := filepath.Join(root, d, rec.ID())
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "entry"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Delete(t.Context(), rec.ID()); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"attachments", "image-index"} {
		if _, err := os.Stat(filepath.Join(root, d, rec.ID())); !os.IsNotExist(err) {
			t.Error(d, "survived deletion")
		}
	}
}
