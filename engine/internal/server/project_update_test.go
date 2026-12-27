// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// project.update: a project's name, colour and
// icon, as the Mac app's sidebar changes them.

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// Only the fields given change and every client gets the project; a new
// name renames the main session; a new icon removes the picture and its
// file. Empty fields are invalid_params and an unknown project not_found,
// changing nothing.
func TestKoeWireProjectUpdate(t *testing.T) {
	var stateDir string
	f := newDispatchFixtureWith(t, script.Script{}, func(c *session.Config) { stateDir = c.StateDir })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	created := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: f.cwd})).Project
	id := created.ID
	main, err := f.m.Create(context.Background(), session.CreateRequest{Name: "Proyecto", Cwd: f.cwd, ProjectID: id, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	mainID := main.ID()
	if err := f.m.UpdateProject(id, func(p *koewire.Project) { p.MainSessionID = &mainID }); err != nil {
		t.Fatal(err)
	}

	name := "  Otro nombre "
	renamed := rpctest.Decode[koewire.ProjectUpdateResult](t, a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: id, Name: &name})).Project
	if renamed.Name != "Otro nombre" || renamed.Color != created.Color || renamed.Icon != created.Icon || renamed.Rev <= created.Rev {
		t.Fatalf("renamed %+v", renamed)
	}
	testclient.ExpectKoeWire(t, b, func(u *koewire.ProjectUpsert) bool { return u.Project.ID == id && u.Project.Name == "Otro nombre" })
	if s, _ := f.m.Session(mainID); s.Name != "Otro nombre" {
		t.Errorf("main session named %q", s.Name)
	}

	logo := testPNG(t, 64, color.NRGBA{R: 200, A: 255})
	if _, err := f.m.SetProjectImage(id, logo); err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(stateDir, session.ProjectImagesDir, id+".png")
	if _, err := os.Stat(picture); err != nil {
		t.Fatal(err)
	}
	purple, icon := "purple", "waveform"
	painted := rpctest.Decode[koewire.ProjectUpdateResult](t, a.Call(koewire.MethodProjectUpdate, &koewire.ProjectUpdateParams{ProjectID: id, Color: &purple, Icon: &icon})).Project
	if painted.Color != purple || painted.Icon != icon || painted.Image != nil || painted.Name != "Otro nombre" {
		t.Fatalf("painted %+v", painted)
	}
	testclient.ExpectKoeWire(t, b, func(u *koewire.ProjectUpsert) bool {
		return u.Project.ID == id && u.Project.Icon == icon && u.Project.Image == nil
	})
	if _, err := os.Stat(picture); !os.IsNotExist(err) {
		t.Errorf("the picture's file stays: %v", err)
	}

	empty := " "
	for what, params := range map[string]*koewire.ProjectUpdateParams{
		"an empty name":      {ProjectID: id, Name: &empty},
		"an empty colour":    {ProjectID: id, Color: &empty},
		"an unknown project": {ProjectID: unknownProject, Name: &name},
	} {
		code := koewire.RPCErrorCodeInvalidParams
		if params.ProjectID == unknownProject {
			code = koewire.RPCErrorCodeNotFound
		}
		if res := a.Call(koewire.MethodProjectUpdate, params); res.Error == nil || res.Error.Code != code {
			t.Errorf("%s: %+v, want %s", what, res.Error, code)
		}
	}
	if p, _ := f.m.Project(id); p.Rev != painted.Rev || p.Name != "Otro nombre" {
		t.Errorf("a refused update changed the project: %+v", p)
	}
}

// What an agent changes with update_project reaches every client as
// project.upsert, so the Mac's sidebar follows it.
func TestMCPUpdateProjectReachesTheClients(t *testing.T) {
	f := newKoeToolFixture(t)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	created := rpctest.Decode[koewire.ProjectCreateResult](t, c.Call(koewire.MethodProjectCreate,
		&koewire.ProjectCreateParams{Name: "Web", RootDirectory: f.cwd})).Project
	wantJSON(t, f.asKoe("update_project", mcptools.Args{"project": created.ID, "name": "Website", "color": "red", "icon": "star"}))
	testclient.ExpectKoeWire(t, c, func(u *koewire.ProjectUpsert) bool {
		return u.Project.ID == created.ID && u.Project.Name == "Website" && u.Project.Color == "red" &&
			u.Project.Icon == "star.fill" && u.Project.Rev > created.Rev
	})
}
