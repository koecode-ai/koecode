// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package appfixture is a fixture of the Mac app's data, shared by the
// engine's tests of its imports (serve's start, legacy.import) and by the
// app's own scenarios that test the import:
//
//   - preferences/savedProjects.json and savedSessions.json: the JSON the
//     app's SessionStore keeps under those keys of its UserDefaults (the
//     JSONEncoder() of [Project] and [SessionConfig]: ids in upper case,
//     dates in seconds since 2001, workingDirectory a file URL). "__ROOT__"
//     stands for the folder the projects live in.
//   - support/: the app's Application Support/KoeCode folder (Tasks,
//     Knowledge, autonomy).
//
// Two projects: P (Web), with three sessions (the main one, one with a role
// and a task area, an OpenCode one), two processes, three tasks, a note and
// a skill; and Q (API), with one session, a process, a task and a note.
// Plus Koe, the orchestrator, of no project; global knowledge; wake
// settings, two followed sessions, a delegation policy in the app's old
// format (the engine migrates it on import), and two open decisions and an
// answered one.
//
// Install copies it to temporary folders and points the engine at it
// (KOECODE_APP_DIR, KOECODE_APP_PREFS); the app's scenarios build a
// defaults suite from the same JSON.
package appfixture

import (
	"bytes"
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"koecode.ai/engine/internal/testutil/plistfixture"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/platform"
)

// The fixture's ids, as the app writes them (upper case).
const (
	ProjectP = "5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D"
	ProjectQ = "9A8B7C6D-5E4F-4321-8765-0FEDCBA98765"

	// SessionPMain is P's main session; SessionPRole has role standard and
	// task area web; SessionPOpenCode is an OpenCode session.
	SessionPMain     = "C1A2B3C4-D5E6-4F70-8192-A3B4C5D6E7F8"
	SessionPRole     = "E3C4D5E6-F708-4192-A3B4-C5D6E7F8091A"
	SessionPOpenCode = "F4D5E6F7-0819-42A3-B4C5-D6E7F8091A2B"
	SessionQMain     = "D2B3C4D5-E6F7-4081-92A3-B4C5D6E7F809"
	// SessionKoe is the app's orchestrator: of no project, never imported
	// with one.
	SessionKoe = "A0B1C2D3-E4F5-4607-8819-2A3B4C5D6E7F"
)

// RootToken stands in the preferences' JSON for Fixture.Root.
const RootToken = "__ROOT__"

// Fixture is an installed copy.
type Fixture struct {
	// AppDir is the app's data folder (KOECODE_APP_DIR).
	AppDir string
	// Prefs is the property list of the app's preferences
	// (KOECODE_APP_PREFS).
	Prefs string
	// Root holds the projects' folders: Root/web (P, with frontend/),
	// Root/api (Q) and Root/koe.
	Root string
}

// files are the fixture's files, built into the test binary so that no
// test depends on where the source tree is (a build with -trimpath has no
// source paths); all: keeps the knowledge's .claude-plugin folders.
//
//go:embed all:support preferences
var files embed.FS

// FS is the fixture's files: support/ and preferences/.
func FS() fs.FS { return files }

// File is the fixture's file at name, a slash-separated path within FS
// ("support/autonomy/decisions.json").
func File(t testing.TB, name string) []byte {
	t.Helper()
	b, err := fs.ReadFile(files, name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Install copies the fixture to temporary folders, writes its preferences
// as a property list with RootToken replaced, and sets KOECODE_APP_DIR and
// KOECODE_APP_PREFS for the test.
//
// It skips the test on Windows: the app is the macOS one, whose data
// (folders as file URLs of macOS paths) is on a Mac alone, and the engine
// imports it on macOS alone (appimport.Configured).
func Install(t testing.TB) Fixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the macOS app's data is on a Mac alone, and the engine imports it on macOS alone")
	}
	f := Fixture{AppDir: t.TempDir(), Root: t.TempDir()}
	support, err := fs.Sub(files, "support")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(f.AppDir, support); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.AppDir, TrustedDevicesFile), TrustedDevices(t), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"web/frontend", "api", "koe"} {
		if err := os.MkdirAll(filepath.Join(f.Root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f.Prefs = filepath.Join(t.TempDir(), "preferences.plist")
	f.WritePrefs(t, ReadJSON(t, appimport.ProjectsKey), ReadJSON(t, appimport.SessionsKey))
	t.Setenv(platform.EnvAppDir, f.AppDir)
	t.Setenv(appimport.EnvVar, f.Prefs)
	return f
}

// ReadJSON is the fixture's JSON of key (savedProjects or savedSessions),
// with RootToken as it is.
func ReadJSON(t testing.TB, key string) []byte {
	t.Helper()
	return File(t, "preferences/"+key+".json")
}

// WritePrefs replaces the installed preferences with projects and sessions
// (their JSON, RootToken replaced by f.Root): a test changes the app's data
// and imports again. A nil value leaves its key out.
func (f Fixture) WritePrefs(t testing.TB, projects, sessions []byte) {
	t.Helper()
	var entries []plistfixture.Entry
	if projects != nil {
		entries = append(entries, plistfixture.Entry{Key: appimport.ProjectsKey, Value: f.rooted(projects)})
	}
	if sessions != nil {
		entries = append(entries, plistfixture.Entry{Key: appimport.SessionsKey, Value: f.rooted(sessions)})
	}
	if err := os.WriteFile(f.Prefs, plistfixture.Encode(entries...), 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f Fixture) rooted(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte(RootToken), []byte(f.Root))
}
