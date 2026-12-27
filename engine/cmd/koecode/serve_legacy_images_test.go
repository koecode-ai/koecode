// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/appimport"
	"koecode.ai/engine/internal/projectimage"
	"koecode.ai/engine/internal/testutil/appfixture"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// appPNG is a picture as the Mac app writes it: a 256-pixel PNG.
func appPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// prefsWithPicture is the fixture's savedProjects with P's customIconPath
// set to path ("" removes it).
func prefsWithPicture(t *testing.T, path string) []byte {
	t.Helper()
	var projects []map[string]any
	if err := json.Unmarshal(appfixture.ReadJSON(t, appimport.ProjectsKey), &projects); err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if strings.EqualFold(p["id"].(string), appfixture.ProjectP) {
			if path == "" {
				delete(p, "customIconPath")
			} else {
				p["customIconPath"] = path
			}
		}
	}
	return mustJSON(t, projects)
}

// The app's pictures reach the engine: legacy.import of a
// project copies its PNG from the app's ProjectIcons folder (only its
// name counts), and project_images copies them again for the projects the
// engine already has, without touching anything else. project.image
// serves the same bytes.
func TestLegacyImportProjectPictures(t *testing.T) {
	fix := appfixture.Install(t)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--embedded"})
	c := r.dialKoeWire(t)
	pID := strings.ToLower(appfixture.ProjectP)
	sessions := appfixture.ReadJSON(t, appimport.SessionsKey)

	icons := filepath.Join(fix.AppDir, "ProjectIcons")
	if err := os.MkdirAll(icons, 0o700); err != nil {
		t.Fatal(err)
	}
	red := appPNG(t, color.NRGBA{R: 255, A: 255})
	name := appfixture.ProjectP + "-9643CDB6.png"
	if err := os.WriteFile(filepath.Join(icons, name), red, 0o600); err != nil {
		t.Fatal(err)
	}
	// The path the app saved is on its own machine: only the name counts.
	fix.WritePrefs(t, prefsWithPicture(t, "/Volumes/Other/Library/Application Support/KoeCode/ProjectIcons/"+name), sessions)

	project := func() koewire.Project {
		t.Helper()
		for _, p := range rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects {
			if p.ID == pID {
				return p
			}
		}
		t.Fatal("P is not in the engine")
		return koewire.Project{}
	}
	picture := func() *koewire.ProjectImageResult {
		t.Helper()
		res := c.Call(koewire.MethodProjectImage, &koewire.ProjectImageParams{ProjectID: pID})
		if res.Error != nil {
			if res.Error.Code != koewire.RPCErrorCodeNotFound {
				t.Fatalf("project.image: %+v", res.Error)
			}
			return nil
		}
		return new(rpctest.Decode[koewire.ProjectImageResult](t, res))
	}

	res := rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"project_id": pID}))
	if n := res.Imported.ProjectImages; n == nil || *n != 1 || len(res.Failed) != 0 {
		t.Fatalf("import = %s", mustJSON(t, res))
	}
	img := project().Image
	if img == nil || img.Hash != projectimage.Hash(red) || img.Bytes != int64(len(red)) {
		t.Fatalf("P's picture = %+v", img)
	}
	if got := picture(); got == nil || !bytes.Equal(got.Data, red) || got.Image != *img {
		t.Fatalf("project.image = %+v", got)
	}

	// Imported again without a picture in the app: P has none.
	fix.WritePrefs(t, prefsWithPicture(t, ""), sessions)
	rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"project_id": pID}))
	if img := project().Image; img != nil || picture() != nil {
		t.Fatalf("P kept its picture: %+v", img)
	}

	// project_images, for an engine that took P before pictures existed:
	// only P's picture changes.
	blue := appPNG(t, color.NRGBA{B: 255, A: 255})
	if err := os.WriteFile(filepath.Join(icons, name), blue, 0o600); err != nil {
		t.Fatal(err)
	}
	fix.WritePrefs(t, prefsWithPicture(t, filepath.Join(icons, name)), sessions)
	before := project()
	res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"project_images": true}))
	if n := res.Imported.ProjectImages; n == nil || *n != 1 || res.Imported.Projects != nil || res.Imported.Sessions != nil || len(res.Failed) != 0 {
		t.Fatalf("project_images = %s", mustJSON(t, res))
	}
	// A client sees it.
	testclient.ExpectKoeWire(t, c, func(u *koewire.ProjectUpsert) bool {
		return u.Project.ID == pID && u.Project.Image != nil && u.Project.Image.Hash == projectimage.Hash(blue)
	})
	after := project()
	if after.Image == nil || after.Image.Hash != projectimage.Hash(blue) || after.Name != before.Name || after.Rev <= before.Rev {
		t.Fatalf("P after project_images = %s", mustJSON(t, after))
	}
	if n := len(rpctest.Decode[koewire.ProjectListResult](t, c.Call(koewire.MethodProjectList, &koewire.ProjectListParams{})).Projects); n != 1 {
		t.Fatalf("project_images created projects: %d", n)
	}

	// A broken file is named in the result, and P keeps the picture it had.
	if err := os.WriteFile(filepath.Join(icons, name), []byte("no es un PNG"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = rpctest.Decode[koewire.LegacyImportResult](t, r.macAppImport(t, map[string]any{"project_id": pID}))
	if len(res.Failed) != 1 || res.Failed[0].Area != koewire.LegacyImportAreaProjectImage || res.Failed[0].Source != "ProjectIcons/"+name {
		t.Fatalf("broken picture: %s", mustJSON(t, res))
	}
	if img := project().Image; img == nil || img.Hash != projectimage.Hash(blue) {
		t.Fatalf("P lost its picture: %+v", img)
	}
}
