// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
)

// A session with an effort starts its thread with
// model_reasoning_effort and asks each turn for it; a command Codex does
// not run is refused before anything is sent.
func TestEffortAndUnsupportedCommand(t *testing.T) {
	r := newRig(t, "")
	s := r.mustOpen("s1", provider.SessionConfig{Effort: "high"})
	providertest.NextEvent(t, s)
	config, _ := r.params("thread/start", 0)["config"].(map[string]any)
	if config["model_reasoning_effort"] != "high" {
		t.Fatalf("thread/start config %v", config)
	}

	err := s.SendPrompt(context.Background(), provider.Prompt{Text: "/review the diff", MessageID: "m-0"})
	var unsupported *provider.CommandUnsupportedError
	if !errors.As(err, &unsupported) || unsupported.Command != "/review" {
		t.Fatalf("unsupported command: %v", err)
	}

	if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "think", MessageID: "m-1"}); err != nil {
		t.Fatal(err)
	}
	until(t, s, provider.EvProcessingFinished)
	// The first turn/start is this prompt's: the command sent none.
	p := r.params("turn/start", 0)
	input, _ := p["input"].([]any)
	first, _ := input[0].(map[string]any)
	if p["effort"] != "high" || first["text"] != "think" {
		t.Fatalf("turn/start %v", p)
	}
}
