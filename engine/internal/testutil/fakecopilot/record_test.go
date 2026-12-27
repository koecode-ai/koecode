// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build copilot_record && darwin

package fakecopilot

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestRecordCopilot replaces only a verified recording. Run with -count=1.
func TestRecordCopilot(t *testing.T) {
	for name := range cases {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command("python3", "-I", "record.py", name)
			cmd.Stderr = os.Stderr
			data, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			check(t, name, data)
			if !t.Failed() {
				if err := os.WriteFile(filepath.Join("recordings", name+".json"), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
