// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider"
)

// Co-authorship off: the session's --settings file carries the Mac's
// attribution key (commit and pr empty, sessionUrl false) and the system
// prompt the «no AI attribution» rule; on, neither. The user's
// ~/.claude/settings.json is never written.
func TestOpenCommitAttribution(t *testing.T) {
	home, state := t.TempDir(), t.TempDir()
	p := New(Options{Home: home, Shell: "/bin/sh", Executable: runnableCLI(t)})
	defer p.Close()
	for _, off := range []bool{true, false} {
		id := "S-on"
		if off {
			id = "S-off"
		}
		s, err := p.Open(context.Background(), provider.SessionConfig{
			SessionID: id, Cwd: t.TempDir(), StateDir: state, DisableCommitAttribution: off,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(SettingsPath(state, id))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		attr, has := got["attribution"]
		if has != off {
			t.Fatalf("off=%v: attribution present=%v:\n%s", off, has, data)
		}
		if off {
			var a map[string]any
			if err := json.Unmarshal(attr, &a); err != nil {
				t.Fatal(err)
			}
			if len(a) != 3 || a["commit"] != "" || a["pr"] != "" || a["sessionUrl"] != false {
				t.Fatalf("attribution = %s", attr)
			}
		}
		argv := launchArgv(t, s.Launch())
		if rule := "Never add `Co-Authored-By`"; strings.Contains(strings.Join(argv, " "), rule) != off {
			t.Fatalf("off=%v: rule in the system prompt=%v", off, !off)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("~/.claude/settings.json written: %v", err)
	}
}
