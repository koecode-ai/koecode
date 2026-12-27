// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// A project's picture over KoeWire (project.image, project.set_image).

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"koecode.ai/engine/internal/projectimage"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func testPNG(t *testing.T, side int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// project.set_image keeps the picture and publishes the project with its
// image; project.image serves the same bytes; without data it is removed.
// An unknown project is not_found, data that is not a picture
// invalid_params and changes nothing.
func TestKoeWireProjectImage(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	created, err := koewire.RPCProjectCreate.ParseResult(a.Call(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: f.cwd}))
	if err != nil {
		t.Fatal(err)
	}
	id := created.Project.ID
	if res := a.Call(koewire.MethodProjectImage, &koewire.ProjectImageParams{ProjectID: id}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("a project without a picture: %+v", res.Error)
	}

	logo := testPNG(t, 256, color.NRGBA{R: 30, G: 120, B: 200, A: 255})
	set := rpctest.Decode[koewire.ProjectSetImageResult](t, a.Call(koewire.MethodProjectSetImage, &koewire.ProjectSetImageParams{ProjectID: id, Data: logo}))
	want := koewire.ProjectImage{Hash: projectimage.Hash(logo), Bytes: int64(len(logo))}
	if set.Project.Image == nil || *set.Project.Image != want || set.Project.Icon != created.Project.Icon || set.Project.Rev <= created.Project.Rev {
		t.Fatalf("set_image %+v", set.Project)
	}
	testclient.ExpectKoeWire(t, b, func(u *koewire.ProjectUpsert) bool {
		return u.Project.ID == id && u.Project.Image != nil && *u.Project.Image == want
	})
	got := rpctest.Decode[koewire.ProjectImageResult](t, b.Call(koewire.MethodProjectImage, &koewire.ProjectImageParams{ProjectID: id}))
	if !bytes.Equal(got.Data, logo) || got.Image != want {
		t.Fatalf("project.image %+v", got.Image)
	}

	for name, params := range map[string]*koewire.ProjectSetImageParams{
		"not a picture":      {ProjectID: id, Data: []byte("hola")},
		"an unknown project": {ProjectID: unknownProject, Data: logo},
	} {
		res := a.Call(koewire.MethodProjectSetImage, params)
		code := koewire.RPCErrorCodeInvalidParams
		if params.ProjectID == unknownProject {
			code = koewire.RPCErrorCodeNotFound
		}
		if res.Error == nil || res.Error.Code != code {
			t.Errorf("%s: %+v, want %s", name, res.Error, code)
		}
	}
	if p, _ := f.m.Project(id); p.Image == nil || *p.Image != want {
		t.Fatalf("a refused picture changed the project: %+v", p.Image)
	}

	cleared := rpctest.Decode[koewire.ProjectSetImageResult](t, a.Call(koewire.MethodProjectSetImage, &koewire.ProjectSetImageParams{ProjectID: id}))
	if cleared.Project.Image != nil {
		t.Fatalf("removed: %+v", cleared.Project.Image)
	}
	if res := a.Call(koewire.MethodProjectImage, &koewire.ProjectImageParams{ProjectID: id}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("after removing it: %+v", res.Error)
	}
}
