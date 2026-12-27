// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/selfcmd"
	"koecode.ai/engine/internal/testutil/hooktest"
)

func TestAgyUserStatus(t *testing.T) {
	in := launchInput(t, `{"statusLine":{"type":"command","command":"echo mine","padding":3}}`)
	s, err := Start(hooktest.StartServer(t), provider.AllowAll{}, in, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	dir := s.Profile.Hooks.Folder(in.Config.StateDir, in.Config.SessionID)
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	var st struct {
		StatusLine struct {
			Command string
			Padding int
		}
	}
	want, _ := selfcmd.StatusLineCommand(s.Route.URL()+"/status", "echo mine")
	if err != nil || json.Unmarshal(b, &st) != nil || st.StatusLine.Command != want || st.StatusLine.Padding != 3 {
		t.Fatal(st, err)
	}
	b, err = os.ReadFile(filepath.Join(dir, ".agents", "hooks.json"))
	if err != nil || strings.Contains(string(b), "curl") || !strings.Contains(string(b), "--reply") {
		t.Fatal("missing native hook command", err)
	}
}
