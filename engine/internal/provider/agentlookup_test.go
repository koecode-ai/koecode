// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package provider

import (
	"context"
	"errors"
	"testing"
)

// fakeCatalog is an AgentCatalog of fixed entries.
type fakeCatalog map[string]AgentInfo

func (c fakeCatalog) List(context.Context) []AgentInfo { return nil }
func (c fakeCatalog) Lookup(_ context.Context, id string) (AgentInfo, bool) {
	info, ok := c[id]
	return info, ok
}
func (c fakeCatalog) Add(context.Context, string, string, []string) (AgentInfo, error) {
	return AgentInfo{}, nil
}
func (c fakeCatalog) Remove(context.Context, string) error { return nil }

// An agent's entry and name come from the catalogue; with no catalogue, an
// id it does not have or an entry without a name, the name is the id.
func TestAgentLookup(t *testing.T) {
	ctx := context.Background()
	cat := fakeCatalog{
		"claude_code": {ID: "claude_code", Name: "Claude Code"},
		"user-bare":   {ID: "user-bare"},
	}
	for _, tc := range []struct {
		name   string
		c      AgentCatalog
		id     string
		found  bool
		wantID string
		want   string
	}{
		{"nil catalogue", nil, "claude_code", false, "", "claude_code"},
		{"unknown id", cat, "gemini", false, "", "gemini"},
		{"empty name", cat, "user-bare", true, "user-bare", "user-bare"},
		{"named", cat, "claude_code", true, "claude_code", "Claude Code"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info, ok := LookupAgent(ctx, tc.c, tc.id)
			if ok != tc.found || info.ID != tc.wantID {
				t.Errorf("LookupAgent(%q) = %q, %v; want %q, %v", tc.id, info.ID, ok, tc.wantID, tc.found)
			}
			if got := AgentName(ctx, tc.c, tc.id); got != tc.want {
				t.Errorf("AgentName(%q) = %q; want %q", tc.id, got, tc.want)
			}
		})
	}
}

// An agent can run while it is installed and does not ask to sign in; a
// sign-in nobody checked yet does not stop it.
func TestAgentCanRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		info AgentInfo
		want error
	}{
		{"ready", AgentInfo{Name: "Codex", Available: true, Login: AgentLoginOK}, nil},
		{"unchecked", AgentInfo{Name: "Codex", Available: true, Login: AgentLoginUnknown}, nil},
		{"not installed", AgentInfo{Name: "Codex", Login: AgentLoginOK}, ErrAgentNotInstalled},
		{"signed out", AgentInfo{Name: "Codex", Available: true, Login: AgentLoginRequired}, ErrAgentNotSignedIn},
		{"both: not installed first", AgentInfo{Name: "Codex", Login: AgentLoginRequired}, ErrAgentNotInstalled},
	} {
		err := AgentCanRun(tc.info)
		if tc.want == nil {
			if err != nil {
				t.Errorf("%s: %v", tc.name, err)
			}
			continue
		}
		var ae *AgentError
		if !errors.Is(err, tc.want) || !errors.As(err, &ae) || ae.Text.Code == "" {
			t.Errorf("%s: %v, want %v with its text", tc.name, err, tc.want)
		}
	}
}

// snapshotCatalog is a fakeCatalog that keeps what its last read saw.
type snapshotCatalog struct{ fakeCatalog }

func (snapshotCatalog) Snapshot() []AgentInfo { return []AgentInfo{{ID: "codex", Name: "as read"}} }

// The last read of a catalogue answers without reading any agent; a
// catalogue that keeps none is itself.
func TestLastRead(t *testing.T) {
	ctx := context.Background()
	cat := fakeCatalog{"codex": {ID: "codex", Name: "now"}, "gemini": {ID: "gemini"}}
	read := LastRead(snapshotCatalog{cat})
	if info, ok := read.Lookup(ctx, "codex"); !ok || info.Name != "as read" {
		t.Errorf("codex: %+v, %v", info, ok)
	}
	if _, ok := read.Lookup(ctx, "gemini"); ok {
		t.Error("an agent the last read did not see was found")
	}
	if got := read.List(ctx); len(got) != 1 || got[0].Name != "as read" {
		t.Errorf("list %+v", got)
	}
	if info, ok := LastRead(cat).Lookup(ctx, "codex"); !ok || info.Name != "now" {
		t.Errorf("a catalogue without a last read: %+v, %v", info, ok)
	}
	if LastRead(nil) != nil {
		t.Error("no catalogue became one")
	}
}
