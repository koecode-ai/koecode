// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appfixture

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/platform"
)

// The installed fixture is what the engine's sources read: the preferences
// through appimport.Configured (even with --data-dir) with the projects'
// folders under Root, and the app's folder through platform.AppDir. Its
// ids are the constants, and every session of a project lives in its
// project's folder.
func TestInstall(t *testing.T) {
	f := Install(t)
	if got := platform.AppDir("/tmp/data"); got != f.AppDir {
		t.Fatalf("AppDir %q, want %q", got, f.AppDir)
	}
	src := appimport.Configured("/tmp/data")
	if src == nil {
		t.Fatal("no preferences source")
	}
	plist, err := src(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var projects []struct {
		ID            string `json:"id"`
		RootDirectory string `json:"rootDirectory"`
		MainSessionID string `json:"mainSessionId"`
	}
	var sessions []struct {
		ID               string  `json:"id"`
		WorkingDirectory string  `json:"workingDirectory"`
		ProjectID        *string `json:"projectId"`
		Role             *string `json:"role"`
	}
	for key, v := range map[string]any{appimport.ProjectsKey: &projects, appimport.SessionsKey: &sessions} {
		b, found, err := appimport.Data(plist, key)
		if err != nil || !found {
			t.Fatalf("%s: %v %v", key, found, err)
		}
		if strings.Contains(string(b), RootToken) {
			t.Errorf("%s keeps %s", key, RootToken)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	roots := map[string]string{}
	for _, p := range projects {
		roots[p.ID] = p.RootDirectory
		if fi, err := os.Stat(p.RootDirectory); err != nil || !fi.IsDir() {
			t.Errorf("project %s's folder: %v", p.ID, err)
		}
	}
	if len(projects) != 2 || projects[0].ID != ProjectP || projects[1].ID != ProjectQ ||
		projects[0].MainSessionID != SessionPMain || projects[1].MainSessionID != SessionQMain {
		t.Fatalf("projects %+v", projects)
	}
	byProject := map[string][]string{}
	for _, s := range sessions {
		if s.ProjectID == nil {
			if s.ID != SessionKoe || s.Role == nil || *s.Role != "orchestrator" {
				t.Errorf("a session of no project that is not Koe: %+v", s)
			}
			continue
		}
		byProject[*s.ProjectID] = append(byProject[*s.ProjectID], s.ID)
		if !strings.HasPrefix(s.WorkingDirectory, "file://"+roots[*s.ProjectID]+"/") {
			t.Errorf("session %s at %s, out of its project's %s", s.ID, s.WorkingDirectory, roots[*s.ProjectID])
		}
	}
	if got := strings.Join(byProject[ProjectP], ","); got != SessionPMain+","+SessionPRole+","+SessionPOpenCode {
		t.Errorf("P's sessions %s", got)
	}
	if got := strings.Join(byProject[ProjectQ], ","); got != SessionQMain {
		t.Errorf("Q's sessions %s", got)
	}
	for _, rel := range []string{
		"autonomy/settings.json", "autonomy/followed.json", "autonomy/delegation.json", "autonomy/decisions.json"} {
		if _, err := os.Stat(filepath.Join(f.AppDir, rel)); err != nil {
			t.Errorf("app folder: %v", err)
		}
	}

	// A test changes the app's data: empty projects.
	f.WritePrefs(t, []byte(`[]`), nil)
	plist, err = src(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if b, found, _ := appimport.Data(plist, appimport.ProjectsKey); !found || string(b) != "[]" {
		t.Errorf("rewritten projects %q", b)
	}
	if _, found, _ := appimport.Data(plist, appimport.SessionsKey); found {
		t.Error("a nil value is written")
	}
}

// Every JSON file of the fixture is valid JSON.
func TestFixtureJSON(t *testing.T) {
	err := fs.WalkDir(FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".json" {
			return err
		}
		b, err := fs.ReadFile(FS(), path)
		if err != nil {
			return err
		}
		if !json.Valid(b) {
			t.Errorf("%s is not valid JSON", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
