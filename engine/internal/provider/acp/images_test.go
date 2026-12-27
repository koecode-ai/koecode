// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

func TestPromptImages(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		sc := script.Script{}
		if allowed {
			sc.Capabilities = []byte(`{"promptCapabilities":{"image":true}}`)
		}
		r := newRig(t, sc)
		s := r.mustOpen(provider.SessionConfig{})
		until(t, s, provider.EvStarted)
		err := s.SendPrompt(context.Background(), provider.Prompt{Images: []provider.PromptImage{{Data: []byte{1, 2}, MIMEType: "image/png"}}})
		if !allowed {
			if err != provider.ErrImageChannel || s.ImageInput() {
				t.Fatal("unadvertised")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		until(t, s, provider.EvProcessingFinished)
		b := r.params("session/prompt", 0)["prompt"].([]any)[0].(map[string]any)
		if !s.ImageInput() || b["type"] != "image" || b["mimeType"] != "image/png" || b["data"] != "AQI=" {
			t.Fatal(b)
		}
	}
}

func TestImageReplayKey(t *testing.T) {
	r := newRig(t, script.Script{Capabilities: []byte(`{"promptCapabilities":{"image":true}}`)})
	s := r.mustOpen(provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	var key string
	text := "look  \n"
	err := s.SendPrompt(t.Context(), provider.Prompt{Text: text, Images: []provider.PromptImage{{Data: []byte{1}, MIMEType: "image/png"}}, BindImages: func(k string) error { key = k; return nil }})
	if err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	if key != promptKey(s.AgentSessionID(), userText(text), 1) {
		t.Fatal("different transcript key", key)
	}
}
