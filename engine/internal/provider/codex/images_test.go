// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/provider"
)

func TestPromptImages(t *testing.T) {
	images := []provider.PromptImage{{Data: []byte{1, 2}, MIMEType: "image/png", Path: "/image.png"}}
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{})
	until(t, s, provider.EvStarted)
	startTurn(s, "gone")
	if err := s.SendPrompt(context.Background(), provider.Prompt{MessageID: "m1", Images: images}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"turn/steer", "turn/start"} {
		inputs := r.params(method, 0)["input"].([]any)
		v := inputs[0].(map[string]any)
		if len(inputs) != 1 || v["path"] != "/image.png" || v["type"] != "localImage" {
			t.Fatal(inputs)
		}
	}
}
