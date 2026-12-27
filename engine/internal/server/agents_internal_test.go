// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"slices"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A native agent leaves the optional fields absent; an ACP one carries its
// command, version, preview, limitations, default mode, Auto kind and
// install page.
func TestCatalogAgent(t *testing.T) {
	native := CatalogAgent(provider.AgentInfo{
		ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code",
		Available: true, Origin: provider.AgentIncluded, Login: provider.AgentLoginUnknown,
		PermissionModes: provider.AllPermissionModes(),
	}, nil)
	if native.Command != nil || native.Preview != nil || native.Limitations != nil ||
		native.Unavailable != nil || native.LastError != nil || native.DefaultPermissionMode != nil || native.AutoKind != nil ||
		native.Models != nil || native.DefaultModel != nil || native.InstallURL != nil || native.Version != nil {
		t.Errorf("native agent has optional fields: %+v", native)
	}
	if !native.Installed || native.Login != koewire.AgentLoginUnchecked || len(native.PermissionModes) != 5 {
		t.Errorf("native agent = %+v", native)
	}

	gemini := CatalogAgent(provider.AgentInfo{
		ID: "gemini", Kind: koewire.AgentProviderAcp, Name: "Gemini CLI",
		Unavailable: provider.AgentNotInstalled, UnavailableText: texts.AgentNotFound("Gemini CLI", "gemini"),
		Version: "0.30.0-preview.1",
		Origin:  provider.AgentIncluded, Login: provider.AgentLoginRequired, Preview: true,
		Limitations:           texts.AgentLimitationsGeminiCLI(),
		DefaultPermissionMode: koewire.PermissionModeAutoMode, AutoKind: provider.AutoRules,
		Command: "gemini", Args: []string{"--acp"}, InstallURL: "https://github.com/google-gemini/gemini-cli",
	}, nil)
	if gemini.Installed || gemini.Command == nil || *gemini.Command != "gemini" ||
		!slices.Equal(gemini.Args, []string{"--acp"}) || gemini.Preview == nil || !*gemini.Preview ||
		gemini.Limitations == nil || gemini.Unavailable == nil ||
		gemini.DefaultPermissionMode == nil || *gemini.DefaultPermissionMode != koewire.PermissionModeAutoMode ||
		gemini.AutoKind == nil || *gemini.AutoKind != koewire.AgentAutoKindRules ||
		gemini.Version == nil || *gemini.Version != "0.30.0-preview.1" ||
		gemini.InstallURL == nil || *gemini.InstallURL != "https://github.com/google-gemini/gemini-cli" {
		t.Errorf("ACP agent = %+v", gemini)
	}
}

// An agent whose CLI is there is installed also when the engine cannot run
// it, and says why; only one not found is not installed.
func TestCatalogAgentInstalled(t *testing.T) {
	for _, tc := range []struct {
		why  provider.AgentUnavailable
		want bool
	}{
		{provider.AgentNotInstalled, false},
		{provider.AgentTooOld, true},
		{provider.AgentNoAnswer, true},
	} {
		a := CatalogAgent(provider.AgentInfo{
			ID: "codex", Kind: koewire.AgentProviderCodex, Name: "Codex",
			Unavailable: tc.why, UnavailableText: koewire.Text{Code: "why", Text: "why"},
		}, nil)
		if a.Installed != tc.want || a.Unavailable == nil {
			t.Errorf("%s: installed %v, unavailable %v", tc.why, a.Installed, a.Unavailable)
		}
	}
}

// With the agent settings, the entry carries the effective default mode
// and model, and the models the agent offers.
func TestCatalogAgentDefaults(t *testing.T) {
	info := provider.AgentInfo{
		ID: "claude_code", Kind: koewire.AgentProviderClaudeCode, Name: "Claude Code",
		PermissionModes: provider.AllPermissionModes(), DefaultPermissionMode: koewire.PermissionModeDefault,
		Models: []provider.AgentModel{{ID: "opus", Name: "Opus"}, {ID: "sonnet"}},
	}
	a := CatalogAgent(info, func(got provider.AgentInfo) (koewire.PermissionMode, string, string) {
		if got.ID != info.ID {
			t.Errorf("defaults asked for %q", got.ID)
		}
		return koewire.PermissionModePlan, "opus", ""
	})
	if a.DefaultPermissionMode == nil || *a.DefaultPermissionMode != koewire.PermissionModePlan ||
		a.DefaultModel == nil || *a.DefaultModel != "opus" ||
		!slices.Equal(a.Models, []koewire.PlanModelOption{{Value: "opus", DisplayName: "Opus"}, {Value: "sonnet", DisplayName: "sonnet"}}) {
		t.Errorf("entry with settings = %+v", a)
	}
	// Without them: the catalogue's own mode and no default model.
	if a := CatalogAgent(info, nil); a.DefaultPermissionMode == nil || *a.DefaultPermissionMode != koewire.PermissionModeDefault || a.DefaultModel != nil {
		t.Errorf("entry without settings = %+v", a)
	}
}

// An unknown id is not_found and the other catalogue errors invalid_params,
// each with its text as detail; other errors pass through.
func TestAgentRPCError(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code koewire.RPCErrorCode
	}{
		{provider.AgentUnknownError("user-x"), koewire.RPCErrorCodeNotFound},
		{provider.AgentIncludedError("Gemini CLI"), koewire.RPCErrorCodeInvalidParams},
		{provider.AgentLauncherError("npx"), koewire.RPCErrorCodeInvalidParams},
		{provider.AgentIDTakenError("user-qwen"), koewire.RPCErrorCodeInvalidParams},
	} {
		var re *rpc.Error
		if !errors.As(agentRPCError(tc.err), &re) {
			t.Fatalf("%v: not an rpc error", tc.err)
		}
		var ae *provider.AgentError
		errors.As(tc.err, &ae)
		if re.Code != tc.code || re.Detail == nil || re.Detail.Code != ae.Text.Code {
			t.Errorf("%v: code %s detail %+v", tc.err, re.Code, re.Detail)
		}
	}
	other := errors.New("disk full")
	if agentRPCError(other) != other {
		t.Error("an error not of the catalogue changed")
	}
}
