// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/domain/tasks"
)

func TestImportSessionTasks(t *testing.T) {
	f := newTaskFixture(t)
	root := t.TempDir()
	project := "6B1C2D3E-4F5A-4B6C-8D7E-9F0A1B2C3D4E"
	app := &appimport.App{}
	ids := []string{"C1A2B3C4-D5E6-4F70-8192-A3B4C5D6E7F8", "E3C4D5E6-F708-4192-A3B4-C5D6E7F8091A", "F4D5E6F7-0819-42A3-B4C5-D6E7F8091A2B", "D2B3C4D5-E6F7-4081-92A3-B4C5D6E7F809", "A0B1C2D3-E4F5-4607-8819-2A3B4C5D6E7F"}
	dir := filepath.Join(root, ".koecode", "tasks")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(i int, data string) {
		if err := os.WriteFile(filepath.Join(dir, ids[i]+".json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	data := func(id string) string {
		return `[{"id":"` + id + `","title":"Review","priority":2,"status":2,"createdAt":12.5,"completedAt":13,"verifiedAt":14,"notes":"N","resolution":"R","workingSubdirectory":"src","activeRunId":"A0B1C2D3-E4F5-4607-8819-2A3B4C5D6E7F"}]`
	}
	for i, id := range ids {
		write(i, data(id))
		if i == 4 {
			continue
		}
		session := appimport.Session{ID: strings.ToLower(id), Name: []string{"Web", "API", "Loose", "Broken"}[i], WorkingDirectory: (&url.URL{Scheme: "file", Path: root}).String(), ProjectID: &project}
		if i == 2 {
			session.ProjectID = nil
		}
		app.Sessions = append(app.Sessions, session)
	}
	write(3, "[")
	app.Sessions = append(app.Sessions, appimport.Session{ID: project, WorkingDirectory: app.Sessions[0].WorkingDirectory + "/missing"})
	run := func(want, bad int) {
		t.Helper()
		n, failed, err := f.imp().Import(app, nil)
		if err != nil || n != want || len(failed) != bad {
			t.Fatalf("added %d failures %+v err %v", n, failed, err)
		}
	}
	run(4, 2)
	list := f.list(t, tasks.ProjectScope(project))
	if len(list) != 3 || *list[0].Area != "Web" || *list[1].Area != "API" || list[2].Area != nil {
		t.Fatal(list)
	}
	x := list[0]
	if x.CreatedAt != 978307212500 || *x.VerifiedAt != 978307214000 || *x.CompletedAt != 978307213000 || x.Status != "done" || x.Priority != "medium" || *x.Notes != "N" || *x.Resolution != "R" {
		t.Fatal(x)
	}
	if loose := f.list(t, tasks.SessionScope(ids[2])); len(loose) != 1 || loose[0].Area != nil {
		t.Fatal(loose)
	}
	if readFile(t, filepath.Join(dir, ids[0]+".json")) != data(ids[0]) {
		t.Fatal("source changed")
	}
	// Simulate interruption between saving the list and recording the import.
	if err := os.Remove(filepath.Join(f.s.Dir(), appimport.LedgerName)); err != nil {
		t.Fatal(err)
	}
	f.reopen(t)
	run(0, 2)
	write(0, data(project))
	write(3, data(ids[3]))
	run(1, 1)
	run(0, 1)
	if os.Geteuid() != 0 {
		if err := os.Chmod(root, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(root, 0700)
		run(0, 2)
	}
}
