// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"runtime"
	"slices"
	"testing"
)

func TestReplaceEnv(t *testing.T) {
	got := ReplaceEnv([]string{"A=1", "B=2", "A=3", "C=4"}, "A=x", "D=", "A=y")
	want := []string{"B=2", "C=4", "D=", "A=y"}
	if !slices.Equal(got, want) {
		t.Fatalf("ReplaceEnv = %q, want %q", got, want)
	}
	if env := []string{"A=1"}; !slices.Equal(ReplaceEnv(env), env) {
		t.Fatal("nothing set changed the environment")
	}
}

// ReplaceEnv compares names as the system does: on Windows Path is PATH,
// so the user's Path does not stay beside the PATH it sets.
func TestReplaceEnvNames(t *testing.T) {
	got := ReplaceEnv([]string{"Path=old", "X=1"}, "PATH=new")
	want := []string{"Path=old", "X=1", "PATH=new"}
	if runtime.GOOS == "windows" {
		want = []string{"X=1", "PATH=new"}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("ReplaceEnv = %q, want %q", got, want)
	}
}
