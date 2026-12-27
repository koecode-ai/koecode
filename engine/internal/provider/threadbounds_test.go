// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider_test

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestThreadLocations: a location keeps the path place gives it and a line
// from 1; one with a path too long or placed nowhere is left out, and only
// the first MaxToolLocations stay.
func TestThreadLocations(t *testing.T) {
	place := func(p string) string {
		if p == "skip" {
			return ""
		}
		return "at/" + p
	}
	in := []koewire.ToolLocation{
		{Path: "a", Line: new(int64(3))},
		{Path: "b", Line: new(int64(0))},
		{Path: "skip"},
		{Path: strings.Repeat("x", provider.MaxLocationPath+1)},
	}
	got := provider.ThreadLocations(in, place)
	if len(got) != 2 || got[0].Path != "at/a" || *got[0].Line != 3 || got[1].Path != "at/b" || got[1].Line != nil {
		t.Errorf("locations %+v", got)
	}
	if got := provider.ThreadLocations(nil, place); got == nil || len(got) != 0 {
		t.Errorf("no locations %+v", got)
	}
	many := make([]koewire.ToolLocation, 200)
	for i := range many {
		many[i].Path = fmt.Sprint(i)
	}
	if got := provider.ThreadLocations(many, place); len(got) != provider.MaxToolLocations || got[0].Path != "at/0" {
		t.Errorf("%d locations, first %+v", len(got), got[0])
	}
}

// TestThreadPlan: a plan keeps its first MaxPlanEntries entries, each
// content cut within MaxPlanEntryBytes at a character's start.
func TestThreadPlan(t *testing.T) {
	in := make([]koewire.ChatPlanEntry, 150)
	for i := range in {
		in[i] = koewire.ChatPlanEntry{Content: fmt.Sprint(i), Status: koewire.ChatPlanEntryStatusPending}
	}
	in[0].Content = strings.Repeat("é", provider.MaxPlanEntryBytes)
	got := provider.ThreadPlan(in)
	if len(got) != provider.MaxPlanEntries || got[1].Content != "1" {
		t.Fatalf("plan of %d entries", len(got))
	}
	if c := got[0].Content; len(c) > provider.MaxPlanEntryBytes || !utf8.ValidString(c) || in[0].Content == c {
		t.Errorf("first entry of %d bytes, valid %v", len(c), utf8.ValidString(c))
	}
	if got := provider.ThreadPlan(nil); got == nil {
		t.Error("an empty plan is nil")
	}
	if got := provider.CutUTF8("aé", 2); got != "a" {
		t.Errorf("CutUTF8 %q", got)
	}
}
