// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/projectimage"
	"koecode.ai/engine/internal/wire/koewire"
)

// ProjectImagesDir, in the state directory, holds each project's picture
// as <project id>.png; the project's `image` says which bytes it has
// (KoeWire ProjectImage).
const ProjectImagesDir = "project-images"

// ErrNoProjectImage is a project without a picture (ProjectImage).
var ErrNoProjectImage = errors.New("session: the project has no picture")

// ErrNotImage wraps projectimage.ErrNotImage for SetProjectImage.
var ErrNotImage = projectimage.ErrNotImage

func (m *Manager) projectImagePath(id string) string {
	return filepath.Join(m.cfg.StateDir, ProjectImagesDir, ids.Norm(id)+".png")
}

// SetProjectImage sets the project's picture from data, normalized
// (projectimage.Normalize), or removes it when data is empty, and
// publishes project.upsert when it changed. It returns the project as
// stored. ErrNotFound for an unknown project, ErrNotImage for data that is
// not a picture the engine reads.
func (m *Manager) SetProjectImage(id string, data []byte) (koewire.Project, error) {
	id = ids.Norm(id)
	if _, ok := m.Project(id); !ok {
		return koewire.Project{}, ErrNotFound
	}
	var img *koewire.ProjectImage
	path := m.projectImagePath(id)
	if len(data) > 0 {
		png, err := projectimage.Normalize(data)
		if err != nil {
			return koewire.Project{}, err
		}
		if err := os.MkdirAll(filepath.Dir(path), platform.DirMode); err != nil {
			return koewire.Project{}, err
		}
		if err := platform.WriteFileAtomic(path, png); err != nil {
			return koewire.Project{}, fmt.Errorf("session: cannot save the project's picture: %w", err)
		}
		img = &koewire.ProjectImage{Hash: projectimage.Hash(png), Bytes: int64(len(png))}
	}
	err := m.UpdateProject(id, func(p *koewire.Project) { p.Image = img })
	if err != nil {
		return koewire.Project{}, err
	}
	if img == nil {
		// The project no longer names it: a file left behind is never read.
		_ = os.Remove(path)
	}
	p, ok := m.Project(id)
	if !ok {
		return koewire.Project{}, ErrNotFound
	}
	return p, nil
}

// ProjectImage is the project's picture and what its `image` says of it.
// ErrNotFound for an unknown project, ErrNoProjectImage for one without a
// picture (or whose file is gone).
func (m *Manager) ProjectImage(id string) ([]byte, koewire.ProjectImage, error) {
	p, ok := m.Project(id)
	if !ok {
		return nil, koewire.ProjectImage{}, ErrNotFound
	}
	if p.Image == nil {
		return nil, koewire.ProjectImage{}, ErrNoProjectImage
	}
	data, err := os.ReadFile(m.projectImagePath(p.ID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, koewire.ProjectImage{}, ErrNoProjectImage
	}
	if err != nil {
		return nil, koewire.ProjectImage{}, err
	}
	return data, koewire.ProjectImage{Hash: projectimage.Hash(data), Bytes: int64(len(data))}, nil
}

// removeProjectImage drops the picture of a project that no longer exists
// (best effort: nothing reads a file no project names).
func (m *Manager) removeProjectImage(id string) {
	_ = os.Remove(m.projectImagePath(id))
}
