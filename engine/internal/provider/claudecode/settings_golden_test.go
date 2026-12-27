// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/recordings"
)

// The --settings files for ordinary sessions and Koe match the recorded
// goldens, with {{engine}} in place of the test binary. The minimum and
// unknown CLI versions get the same settings as the recorded CLI. Pin the
// exact changes for attribution, the user's status line and denied servers.
func TestSettingsJSONGolden(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the goldens are of the command lines of a Unix shell; Windows quotes them otherwise")
	}
	recorded, ok := parseCLIVersion([]byte(recordings.Version()))
	if !ok {
		t.Fatalf("the recordings' version %q", recordings.Version())
	}
	self, err := selfcmd.Path()
	if err != nil {
		t.Fatal(err)
	}
	const url = "http://127.0.0.1:1/hook/0123456789abcdef"
	userStatus := map[string]any{"type": "command", "command": "~/bin/status --short 'it''s'", "padding": 1}
	cases := []struct {
		name          string
		version       agentkit.Version
		noAttribution bool
		orchestrator  bool
		userStatus    map[string]any
		denied        []string
		field         string
		want          string
	}{
		{name: "min-version", version: MinVersion},
		{name: "recorded", version: recorded},
		{name: "unknown-version"},
		{name: "recorded-koe", version: recorded, orchestrator: true},
		{
			name: "recorded-no-attribution", version: recorded, noAttribution: true,
			field: "attribution", want: `{"commit":"","pr":"","sessionUrl":false}`,
		},
		{
			name: "recorded-user-status", version: recorded, userStatus: userStatus,
			field: "statusLine", want: `{"command":"'{{engine}}' 'statusline' '--url' 'http://127.0.0.1:1/hook/0123456789abcdef/status' '--then' '~/bin/status --short '\\''it'\\'''\\''s'\\'''","padding":1,"type":"command"}`,
		},
		{
			name: "recorded-mcp-denied", version: recorded, denied: []string{"aws-mcp", "tracker"},
			field: "deniedMcpServers", want: `[{"serverName":"aws-mcp"},{"serverName":"tracker"}]`,
		},
	}
	// Each ordinary variant must differ from the recorded settings only
	// in the field named above. Keep the two permission sets in full.
	base, err := SettingsJSON(url, recorded, false, false, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data, err := SettingsJSON(url, c.version, c.noAttribution, c.orchestrator, c.userStatus, c.denied)
			if err != nil {
				t.Fatal(err)
			}
			if c.name == "recorded" || c.orchestrator {
				got := strings.ReplaceAll(string(data), self, "{{engine}}") + "\n"
				testutil.Golden(t, filepath.Join("testdata", "golden", "claude-settings-"+c.name+".json.golden"), got)
				return
			}
			want := base
			if c.field != "" {
				var settings map[string]json.RawMessage
				if err := json.Unmarshal(base, &settings); err != nil {
					t.Fatal(err)
				}
				settings[c.field] = json.RawMessage(c.want)
				var err error
				want, err = json.MarshalIndent(settings, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
			}
			if got := strings.ReplaceAll(string(data), self, "{{engine}}"); got != strings.ReplaceAll(string(want), self, "{{engine}}") {
				t.Errorf("settings changed:\n%s", got)
			}
		})
	}
}
