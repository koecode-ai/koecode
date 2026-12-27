// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/tuihooks"
)

func TestCopilotLog(t *testing.T) {
	for _, name := range []string{"allow", "allowed", "deny", "mcp", "cancel", "error", "steer"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.jsonl")
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			f.WriteString("{\"type\":\"abort\"}\n")
			var records []record
			w := tuihooks.WatchLog(path, time.Hour, parseRecord, func(r record) { records = append(records, r) })
			defer w.Stop()
			for _, lines := range fixture(t, name).Logs {
				for _, line := range lines {
					compact, _ := json.Marshal(line)
					f.Write(append(compact, '\n'))
				}
			}
			f.WriteString("{\"type\":\"abort\"}")
			w.Finish()
			counts := map[string]int{}
			var request string
			for _, r := range records {
				counts[r.Type]++
				switch r.Type {
				case "permission.requested":
					request = r.Data.RequestID
					if request == "" || r.Data.PermissionRequest.ToolCallID != "call_1" {
						t.Fatal(r)
					}
				case "permission.completed":
					if request == "" || r.Data.RequestID != request || r.Data.Result.Kind == "" {
						t.Fatal(r)
					}
				case "session.usage_record":
					if r.usage().Model != "scripted" || r.usage().Input != 100 {
						t.Fatal(r)
					}
				case "user.message":
					counts[r.Data.Delivery]++
				}
			}
			want := map[string]string{"allow": "permission.completed", "allowed": "assistant.message", "deny": "abort", "mcp": "permission.completed", "cancel": "abort", "error": "session.error", "steer": "steering"}
			if counts[want[name]] == 0 || counts["idle"] != 1 || (name == "allowed" && request != "") || counts["abort"] > 1 {
				t.Fatal(counts)
			}
		})
	}
}
