// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil/fakeopencode/script"
)

func TestPromptImages(t *testing.T) {
	r := newRig(t, script.EnvEchoPrompts+"=1")
	s, err := r.open("S1", provider.SessionConfig{})
	if err != nil {
		t.Fatal(err)
	}
	providertest.NextEvent(t, s)
	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "see", Images: []provider.PromptImage{{Data: []byte{1, 2}, MIMEType: "image/png"}}}); err != nil {
		t.Fatal(err)
	}
	for _, req := range script.ReadLog(t, r.log) {
		if strings.HasSuffix(req.Path, "/prompt") {
			var body struct {
				Files []struct{ URI string }
				Text  string
			}
			if err := json.Unmarshal(req.Body, &body); err != nil || len(body.Files) != 1 || body.Files[0].URI != "data:image/png;base64,AQI=" || body.Text != "see" {
				t.Fatal(string(req.Body))
			}
			return
		}
	}
	t.Fatal("missing prompt")
}

func TestModelSelectionBeforeStep(t *testing.T) {
	s := newSession(provider.SessionConfig{}, nil, nil, nil)
	defer s.EndContext()
	s.mapper.Reset("root")
	s.handle([]byte(`{"type":"session.model.selected","data":{"sessionID":"root","model":{"providerID":"y","id":"a"}}}`))
	ev := providertest.NextEvent(t, s)
	if ev.Kind != provider.EvModelSelected || ev.Model != "y/a" {
		t.Fatal(ev)
	}
}
