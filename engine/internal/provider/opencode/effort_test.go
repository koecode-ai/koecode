// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"encoding/json"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// TestConfigEffort: the session's effort is its model's variant
// ("provider/model#variant"), in the config and in the session OpenCode
// creates; without an effort, or without a model, no variant is named.
func TestConfigEffort(t *testing.T) {
	model := func(c ServerConfig) string {
		t.Helper()
		b, err := c.JSON()
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(b, &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg.Model
	}
	for _, tc := range []struct {
		model, effort, want string
	}{
		{"anthropic/claude-x", "high", "anthropic/claude-x#high"},
		{"anthropic/claude-x", "", "anthropic/claude-x"},
		{"", "high", ""},
	} {
		if got := model(ServerConfig{PermissionMode: koewire.PermissionModeDefault, Model: tc.model, Effort: tc.effort}); got != tc.want {
			t.Errorf("model %q effort %q: %q, want %q", tc.model, tc.effort, got, tc.want)
		}
	}
	b, _ := json.Marshal(engineModel("anthropic/claude-x", "low"))
	if string(b) != `{"id":"claude-x","providerID":"anthropic","variant":"low"}` {
		t.Errorf("session model %s", b)
	}
}
