// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"slices"
	"testing"
	"time"
)

// Store.Replace makes definitions the project's: an id another project
// has, or an id or name repeated, is left out, and what the project had
// goes.
func TestStoreReplace(t *testing.T) {
	const (
		web   = "8f2d6c1e-3b4a-4c5d-9e8f-0a1b2c3d4e5f"
		api   = "9d0e1f2a-3b4c-4d5e-8f6a-7b8c9d0e1f2a"
		dev   = "0b6e4c1a-7d2f-4e3b-8a9c-1d2e3f4a5b6c"
		tests = "1c7f5d2b-8e3a-4f4c-9bad-2e3f4a5b6c7d"
		taken = "2d8a6e3c-9f4b-4a5d-acbe-3f4a5b6c7d8e"
	)
	s, err := OpenStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Define(web, Input{Name: "Old", Command: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(api, []Definition{{ID: taken, Name: "API", Command: "go run ."}}); err != nil {
		t.Fatal(err)
	}
	defs := []Definition{
		{ID: dev, Name: "Dev", Command: "npm run dev", Folder: "web", CreatedAt: time.UnixMilli(1_000)},
		{ID: tests, Name: "dev", Command: "go test"},
		{ID: tests, Name: "Tests", Command: "go test"},
		{ID: taken, Name: "Taken", Command: "y"},
	}
	kept, old, err := s.Replace(web, defs)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range s.List(web) {
		names = append(names, d.Name)
	}
	if len(old) != 1 || old[0].Name != "Old" || len(kept) != 2 || !slices.Equal(names, []string{"Dev", "Tests"}) {
		t.Errorf("kept %+v, old %+v, list %v", kept, old, names)
	}
	if len(s.List(api)) != 1 {
		t.Error("another project changed")
	}
}
