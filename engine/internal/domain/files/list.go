// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"fmt"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// files.list: the children of a folder (workspace.Children: without hidden
// entries, symbolic links and the skipped folders; folders first, then files,
// in natural order). A path that is not a folder, or that cannot be read,
// lists nothing. An opened file (Opened) is still outside the folder here
// (ErrPath): a folder that took its place is not listed.
func (s *service) list(_ rpc.Call, p *koewire.FilesListParams) (*koewire.FilesListResult, error) {
	t, err := s.resolve(p.SessionID, p.ProjectID, p.Path)
	if err != nil {
		return nil, err
	}
	if t.opened != nil {
		return nil, fmt.Errorf("%w: %q", ErrPath, p.Path)
	}
	res := &koewire.FilesListResult{Entries: []koewire.FileEntry{}}
	r, ok := t.open()
	if !ok {
		return res, nil
	}
	defer r.Close()

	// Only a folder is opened: a named pipe would block the open.
	d, err := platform.OpenDirIn(r, t.rel)
	if platform.IsRootEscape(err) {
		if rel, ok := t.resolved(t.rel); ok { // an absolute link that stays inside
			d, err = platform.OpenDirIn(r, rel)
		}
	}
	if platform.IsRootEscape(err) {
		return nil, fmt.Errorf("%w: %q leads outside the folder", ErrPath, p.Path)
	}
	if err != nil {
		return res, nil
	}
	defer d.Close()
	ents, err := d.ReadDir(-1)
	if err != nil {
		s.log.Debug("files.list: reading the folder", "path", p.Path, "err", err)
		return res, nil
	}
	res.Entries = workspace.Children(ents)
	return res, nil
}
