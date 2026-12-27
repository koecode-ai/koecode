// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"log/slog"
	"strings"
	"testing"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The default name is the machine's friendly one, else the host name
// without its domain; an engine on a data folder of its own names it, so
// its sessions' tag differs from the user's engine's.
func TestDefaultEngineName(t *testing.T) {
	def, err := platform.DefaultDirs("")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ machine, host, dataDir, want string }{
		{"MacBook Pro 16", "MacBook-Pro-16.local", "", "MacBook Pro 16"},
		{"", "MacBook-Pro-16.local", "", "MacBook-Pro-16"},
		{"", "build.example.com", "", "build"},
		{"MacBook Pro 16", "x", "/tmp/koe-dev/data", "MacBook Pro 16 (koe-dev)"},
		{"MacBook Pro 16", "x", "/srv/koe-test", "MacBook Pro 16 (koe-test)"},
		{"", "", "/tmp/koe-dev/data", "koe-dev"},
		{"MacBook Pro 16", "x", def.State, "MacBook Pro 16"},
		{strings.Repeat("M", 70), "studio.local", "", "studio"},
	} {
		if got := defaultEngineName(c.machine, c.host, c.dataDir); got != c.want {
			t.Errorf("defaultEngineName(%q, %q, %q) = %q, want %q", c.machine, c.host, c.dataDir, got, c.want)
		}
	}
	if got := provider.EngineTag(defaultEngineName("MacBook Pro 16", "", "/tmp/koe-dev/data")); got != "macbook-pro-16-koe-dev" {
		t.Errorf("dev engine's tag %q", got)
	}
}

// A computer with a battery of its own is a laptop, one without a desktop,
// and one whose system does not say is left unsaid.
func TestEngineMachine(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	read := func(has bool, err error) func() (bool, error) { return func() (bool, error) { return has, err } }
	if got := engineMachine(read(true, nil), log); got == nil || *got != koewire.MachineKindLaptop {
		t.Errorf("with a battery: %v, want laptop", got)
	}
	if got := engineMachine(read(false, nil), log); got == nil || *got != koewire.MachineKindDesktop {
		t.Errorf("without a battery: %v, want desktop", got)
	}
	if got := engineMachine(read(false, errors.ErrUnsupported), log); got != nil {
		t.Errorf("unreadable: %v, want none", *got)
	}
}
