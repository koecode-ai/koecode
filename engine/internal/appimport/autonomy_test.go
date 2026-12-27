// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
)

func writeApp(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The app's open decisions are read as the app wrote them: the open ones
// with a UUID; no file is none, an unreadable one an error.
func TestReadOpenDecisions(t *testing.T) {
	app := t.TempDir()
	writeApp(t, app, autonomy.DecisionsFile, `{"items": [
	  {"id": "4D5E6F7A-8B9C-4DAE-BFC0-3B4C5D6E7F8A", "kind": "decision", "title": "¿Publico?", "context": "c",
	   "options": [{"label": "Sí"}, {"label": "No", "detail": "d"}], "recommendation": 0, "recommendationReason": "r",
	   "projectId": "5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D", "status": "open", "urgency": "blocking", "createdAt": "2026-11-13T09:00:00Z"},
	  {"id": "6F7A8B9C-ADBE-4FC0-D1E2-5D6E7F8A9BAC", "kind": "action", "title": "Hecha", "context": "", "options": [],
	   "status": "answered", "urgency": "normal", "createdAt": "2026-11-12T17:00:00Z", "answer": {"at": "2026-11-12T18:00:00Z", "device": "Mac"}},
	  {"id": "no-uuid", "kind": "action", "title": "Mala", "context": "", "options": [], "status": "open", "urgency": "normal", "createdAt": "2026-11-12T17:00:00Z"}
	]}`)
	items, err := ReadOpenDecisions(app)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("open items %+v", items)
	}
	d := items[0]
	if d.ID != "4D5E6F7A-8B9C-4DAE-BFC0-3B4C5D6E7F8A" || d.Urgency != autonomy.UrgencyBlocking || len(d.Options) != 2 || d.Options[1].Detail != "d" ||
		d.Recommendation == nil || *d.Recommendation != 0 || d.RecommendationReason != "r" || d.CreatedAt.IsZero() || !strings.EqualFold(d.ProjectID, "5e0b7c2a-1d3f-4a6b-8c9d-0e1f2a3b4c5d") {
		t.Errorf("decoded %+v", d)
	}
	// No file: no open decision; an unreadable one is an error.
	if items, err := ReadOpenDecisions(t.TempDir()); err != nil || items != nil {
		t.Errorf("no file: %v, %v", items, err)
	}
	writeApp(t, app, autonomy.DecisionsFile, `{"items": [`)
	if _, err := ReadOpenDecisions(app); err == nil {
		t.Error("an unreadable file read")
	}
}
