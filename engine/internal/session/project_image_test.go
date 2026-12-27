// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

// The picture lives in the state directory, private to the user; removing
// it or the project removes the file.
func TestProjectImageFile(t *testing.T) {
	var state string
	m := newStubManager(t, newStubProvider(), func(c *session.Config) { state = c.StateDir })
	p, err := m.CreateProject(koewire.Project{Name: "Con logo", Color: "blue", Icon: "folder.fill"})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 16, 16))); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetProjectImage(p.ID, buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(state, session.ProjectImagesDir, p.ID+".png")
	private.Check(t, file)
	if err := m.DeleteProject(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the picture of a removed project stayed: %v", err)
	}
	if _, err := m.SetProjectImage(p.ID, buf.Bytes()); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("an unknown project: %v", err)
	}
	if _, _, err := m.ProjectImage(p.ID); !errors.Is(err, session.ErrNotFound) {
		t.Fatalf("an unknown project: %v", err)
	}
}
