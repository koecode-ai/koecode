// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport_test

import (
	"context"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/wire/koewire"
)

// recordingImporter records what legacy.import asked of it.
type recordingImporter struct{ calls []string }

func (r *recordingImporter) ImportProject(_ context.Context, id string) (*koewire.LegacyImportResult, error) {
	r.calls = append(r.calls, "project "+id)
	one := int64(1)
	return &koewire.LegacyImportResult{Imported: koewire.LegacyImportCounts{Projects: &one}}, nil
}

func (r *recordingImporter) ImportGlobal(context.Context) (*koewire.LegacyImportResult, error) {
	r.calls = append(r.calls, "global")
	return &koewire.LegacyImportResult{}, nil
}

func (r *recordingImporter) ImportProjectImages(context.Context) (*koewire.LegacyImportResult, error) {
	r.calls = append(r.calls, "project_images")
	return &koewire.LegacyImportResult{}, nil
}

func (r *recordingImporter) ImportLooseSessions(context.Context) (*koewire.LegacyImportResult, error) {
	r.calls = append(r.calls, "loose_sessions")
	return &koewire.LegacyImportResult{}, nil
}

// legacy.import is the Mac app's alone, with exactly one of its modes: any other role is unauthorized, the parameters are checked
// before the engine is asked, and the project's id reaches it in lower
// case.
func TestLegacyImportParamsAndRoles(t *testing.T) {
	const p = "5E0B7C2A-1D3F-4A6B-8C9D-0E1F2A3B4C5D"
	call := func(reg *rpc.Registry, role rpc.Role, params map[string]any) *koewire.RPCResult {
		return rpctest.Dispatch(t, reg, &rpc.Principal{Role: role, ClientID: "c", Session: "s1"},
			&koewire.RPC{ID: "1", Method: koewire.MethodLegacyImport, Params: params})
	}
	imp := &recordingImporter{}
	reg := rpc.NewRegistry(nil)
	appimport.RegisterLegacyImport(reg, imp)
	for _, role := range []rpc.Role{rpc.RoleCLI, rpc.RoleDevice, rpc.RoleSession} {
		if res := call(reg, role, map[string]any{"project_id": p}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("from %s: %+v, want unauthorized", role, res.Error)
		}
	}
	for name, params := range map[string]map[string]any{
		"both":                   {"project_id": p, "global": true},
		"neither":                {},
		"global false":           {"global": false},
		"not a UUID":             {"project_id": "web"},
		"an empty id":            {"project_id": ""},
		"both, no value":         {"project_id": "", "global": true},
		"pictures false":         {"project_images": false},
		"pictures and global":    {"project_images": true, "global": true},
		"loose false":            {"loose_sessions": false},
		"loose and global":       {"loose_sessions": true, "global": true},
		"pictures and a project": {"project_images": true, "project_id": p},
	} {
		if res := call(reg, rpc.RoleMacApp, params); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
			t.Errorf("%s: %+v, want invalid_params", name, res.Error)
		}
	}
	if len(imp.calls) != 0 {
		t.Fatalf("the engine was asked %v", imp.calls)
	}

	res := call(reg, rpc.RoleMacApp, map[string]any{"project_id": p})
	if out := rpctest.Decode[koewire.LegacyImportResult](t, res); out.Imported.Projects == nil || *out.Imported.Projects != 1 {
		t.Errorf("result = %+v", out)
	}
	if res := call(reg, rpc.RoleMacApp, map[string]any{"global": true}); res.Error != nil {
		t.Errorf("global: %+v", res.Error)
	}
	if res := call(reg, rpc.RoleMacApp, map[string]any{"project_images": true}); res.Error != nil {
		t.Errorf("project_images: %+v", res.Error)
	}
	if res := call(reg, rpc.RoleMacApp, map[string]any{"loose_sessions": true}); res.Error != nil {
		t.Errorf("loose_sessions: %+v", res.Error)
	}
	if len(imp.calls) != 4 || imp.calls[0] != "project 5e0b7c2a-1d3f-4a6b-8c9d-0e1f2a3b4c5d" || imp.calls[1] != "global" || imp.calls[2] != "project_images" || imp.calls[3] != "loose_sessions" {
		t.Errorf("calls = %v", imp.calls)
	}

	// An engine without an importer reads nothing.
	reg = rpc.NewRegistry(nil)
	appimport.RegisterLegacyImport(reg, nil)
	if res := call(reg, rpc.RoleMacApp, map[string]any{"project_id": p}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnavailable {
		t.Errorf("without an importer: %+v, want unavailable", res.Error)
	}
}
