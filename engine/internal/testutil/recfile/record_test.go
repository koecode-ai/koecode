// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"path/filepath"
	"testing"
)

// Without the variables a recorder records the version its recordings
// hold and writes beside itself; with them, the version and the folder
// it is given.
func TestRecordFromOutside(t *testing.T) {
	t.Setenv(EnvRecordVersion("grok"), "")
	t.Setenv(EnvRecordDir, "")
	if got := RecordVersion("grok", "1.0.106"); got != "1.0.106" {
		t.Errorf("version %q", got)
	}
	if got := RecordVersion("claude", ""); got != "" {
		t.Errorf("version %q, want the binary's", got)
	}
	if got := RecordPath("grok_text.jsonl"); got != "grok_text.jsonl" {
		t.Errorf("path %q", got)
	}

	dir := t.TempDir()
	t.Setenv("KOECODE_RECORD_GROK_VERSION", "1.0.110")
	t.Setenv("KOECODE_RECORD_DIR", dir)
	if got := RecordVersion("grok", "1.0.106"); got != "1.0.110" {
		t.Errorf("version %q", got)
	}
	if got := RecordVersion("codex", "0.175.0"); got != "0.175.0" {
		t.Errorf("another agent's version %q", got)
	}
	if got := RecordPath("grok_text.jsonl"); got != filepath.Join(dir, "grok_text.jsonl") {
		t.Errorf("path %q", got)
	}
}
