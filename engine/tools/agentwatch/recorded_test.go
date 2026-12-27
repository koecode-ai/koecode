// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Each agent's committed recordings compare equal to a copy of them; a
// changed one, a missing one and a new one each differ, with its diff.
func TestCompareRecordings(t *testing.T) {
	needsDiff(t)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range recordedAgents {
		t.Run(a.id, func(t *testing.T) {
			committed := filepath.Join(root, a.pkg)
			names, err := a.recordingFiles(committed)
			if err != nil || len(names) < 2 {
				t.Fatalf("recordings %v, %v", names, err)
			}
			dir := t.TempDir()
			for _, n := range names {
				b, err := os.ReadFile(filepath.Join(committed, n))
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if diffs, err := a.compareRecordings(committed, dir); err != nil || len(diffs) != 0 {
				t.Fatalf("a copy: %d differ, %v", len(diffs), err)
			}

			changed := filepath.Join(dir, names[0])
			b, _ := os.ReadFile(changed)
			lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
			lines = slices.Insert(lines, 2, lines[2]) // a line twice
			if err := os.WriteFile(changed, append(bytes.Join(lines, []byte("\n")), '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, names[1])); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, a.prefix+"zz_new.jsonl"), b, 0o600); err != nil {
				t.Fatal(err)
			}
			diffs, err := a.compareRecordings(committed, dir)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]recordingDiff{}
			for _, d := range diffs {
				got[d.name] = d
			}
			if len(diffs) != 3 || got[names[1]].new != nil || got[a.prefix+"zz_new.jsonl"].old != nil {
				t.Fatalf("%d diffs: %v", len(diffs), slices.Collect(maps.Keys(got)))
			}
			text, err := got[names[0]].diffText(context.Background())
			if err != nil || !strings.Contains(text, "--- a/"+names[0]) || !strings.Contains(text, "\n+") {
				t.Errorf("diff %q, %v", text, err)
			}
		})
	}
}
