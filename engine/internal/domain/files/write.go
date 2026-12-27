// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/wire/koewire"
)

// files.write: the file's new text, written atomically through an *os.Root
// of the folder: a temporary next to it, synced and renamed over
// it, so a concurrent reader sees the old text or the new one, never half.
// A file that exists keeps its mode; a missing parent folder is
// ErrNotFound.
//
// A symbolic link in the file's place must lead inside the folder (else
// ErrPath, and nothing is written); it is then replaced by the file (the
// rename takes the link's name). A link on the way to the file is followed
// when it stays inside.
//
// An opened file (Opened) is only replaced, never created: one that is gone
// is ErrNotFound, and a link in its place, wherever it leads, ErrPath.
//
// With if_version the file is only replaced while it holds what the client
// read (textsave.Saves).
func (s *service) write(_ rpc.Call, p *koewire.FilesWriteParams) (*koewire.FilesWriteResult, error) {
	t, err := s.resolve(p.SessionID, p.ProjectID, p.Path)
	if err != nil {
		return nil, err
	}
	if t.rel == "." {
		return nil, fmt.Errorf("%w: %q is the folder itself", ErrWrite, p.Path)
	}
	r, ok := t.open()
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNotFound, p.Path)
	}
	defer r.Close()

	if t.opened != nil {
		_, fi, err := t.stat(r)
		switch {
		case errors.Is(err, ErrPath):
			return nil, err
		case err != nil:
			return nil, fmt.Errorf("%w: %q", ErrNotFound, p.Path)
		case !fi.Mode().IsRegular():
			return nil, fmt.Errorf("%w: %q is not a regular file", ErrWrite, p.Path)
		}
	}

	rel := t.rel
	fi, err := r.Lstat(rel)
	if platform.IsRootEscape(err) { // a link on the way to the file
		if alt, ok := t.resolvedParent(rel); ok { // absolute, and it stays inside
			rel = alt
			fi, err = r.Lstat(rel)
		}
	}
	if err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		_, err = r.Stat(rel) // where the link in the file's place leads
		if _, ok := t.resolved(rel); ok && platform.IsRootEscape(err) {
			err = nil // absolute, and it stays inside
		}
	}
	if platform.IsRootEscape(err) {
		return nil, fmt.Errorf("%w: %q leads outside the folder", ErrPath, p.Path)
	}

	version, err := s.saves.Write(r, rel, p.Content, p.IfVersion, func() ([]byte, error) { return t.current(r) })
	if err != nil {
		switch {
		case errors.Is(err, ErrPath), errors.Is(err, textsave.ErrChanged):
			return nil, err
		case platform.IsRootEscape(err):
			return nil, fmt.Errorf("%w: %q leads outside the folder", ErrPath, p.Path)
		case errors.Is(err, fs.ErrNotExist):
			return nil, fmt.Errorf("%w: %q", ErrNotFound, p.Path)
		}
		s.log.Debug("files.write: writing the file", "path", p.Path, "err", err)
		return nil, fmt.Errorf("%w: %v", ErrWrite, err)
	}
	return &koewire.FilesWriteResult{Version: &version}, nil
}

// current is the text t's file holds, through r. One that is gone or cannot
// be read as a text now is not the one the client read (ErrChanged).
func (t target) current(r *os.Root) ([]byte, error) {
	rel, fi, err := t.stat(r)
	if err == nil && !fi.Mode().IsRegular() {
		err = platform.ErrNotRegular
	}
	var data []byte
	if err == nil {
		data, err = t.readFile(r, rel, fi, textLimit)
	}
	if err != nil && !errors.Is(err, ErrPath) {
		err = textsave.ErrChanged
	}
	return data, err
}
