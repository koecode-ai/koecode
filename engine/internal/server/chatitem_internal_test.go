// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"strings"
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// An input of many small texts keeps to the limit of all of it, and what says
// the call goes first.
func TestClipInputOfManyTexts(t *testing.T) {
	edits := make([]any, 5000)
	for i := range edits {
		edits[i] = map[string]any{"old_string": strings.Repeat("a", 20), "new_string": strings.Repeat("b", 20)}
	}
	it := koewire.ChatItem{Tool: &koewire.ChatTool{Input: map[string]any{"edits": edits, "file_path": "/tmp/a", "replace_all": true}}}
	got := clipInput(it, inputTextLimit, inputLimit)
	if got.Tool.InputTruncated == nil || got.Tool.Input["file_path"] != "/tmp/a" || got.Tool.Input["replace_all"] != true {
		t.Fatalf("input %v, truncated %v", len(got.Tool.Input), got.Tool.InputTruncated)
	}
	if n := len(got.Tool.Input["edits"].([]any)); n == 0 || n >= len(edits) {
		t.Errorf("%d edits left of %d", n, len(edits))
	}
	if n := itemCost(&got); n > 2*inputLimit {
		t.Errorf("clipped to %d bytes", n)
	}
	if len(it.Tool.Input["edits"].([]any)) != len(edits) || it.Tool.InputTruncated != nil {
		t.Error("the session's item changed")
	}
}
