// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/wire/koewire"
)

// The limits of the remote viewer: a file larger is too_large, whatever the
// connection could carry.
const (
	textLimit  = 5_000_000
	imageLimit = 10_000_000
)

// imageExtensions are the extensions the viewer shows as an image, compared
// without case.
var imageExtensions = map[string]bool{
	"png": true, "jpg": true, "jpeg": true, "gif": true, "bmp": true,
	"tiff": true, "tif": true, "heic": true, "heif": true, "webp": true,
	"ico": true, "svg": true,
}

// isImage reports whether path names an image, by its extension.
func isImage(path string) bool {
	ext := strings.TrimPrefix(filepath.Ext(path), ".")
	return imageExtensions[strings.ToLower(ext)]
}

// files.read: what the path is, with the text or the image's bytes when it
// is one. A path that does not exist, cannot be read or is not a
// regular file (a pipe, a device) is unreadable; a link inside the folder is
// followed, one that leads out is ErrPath. A file over its kind's limit, or
// whose result would not fit in the call's budget (a KoeWire frame), is
// too_large with its size.
func (s *service) read(c rpc.Call, p *koewire.FilesReadParams) (*koewire.FilesReadResult, error) {
	t, err := s.resolve(p.SessionID, p.ProjectID, p.Path)
	if err != nil {
		return nil, err
	}
	unreadable := &koewire.FilesReadResult{Kind: koewire.FileReadKindUnreadable}
	r, ok := t.open()
	if !ok {
		return unreadable, nil
	}
	defer r.Close()

	rel, fi, err := t.stat(r)
	if errors.Is(err, ErrPath) {
		return nil, err
	}
	if err != nil {
		return unreadable, nil
	}
	if fi.IsDir() {
		return &koewire.FilesReadResult{Kind: koewire.FileReadKindDirectory}, nil
	}
	if !fi.Mode().IsRegular() {
		return unreadable, nil
	}

	image := isImage(p.Path)
	limit := int64(textLimit)
	if image {
		limit = imageLimit
	}
	size := fi.Size()
	room := rpc.Room(c.ResultBudget, resultOverhead)
	// The least the result can take is the file's bytes as they are: one
	// that does not fit even so is not read.
	if size > limit || size > int64(room) {
		return tooLarge(size), nil
	}

	data, err := t.readFile(r, rel, fi, limit)
	if errors.Is(err, ErrPath) { // the file became a link between the stat and the open
		return nil, err
	}
	if err != nil {
		s.log.Debug("files.read: reading the file", "path", p.Path, "err", err)
		return unreadable, nil
	}
	n := int64(len(data))
	if n > limit { // it grew since the stat
		return tooLarge(n), nil
	}
	if image {
		if bytesCost(len(data)) > room {
			return tooLarge(n), nil
		}
		return &koewire.FilesReadResult{Kind: koewire.FileReadKindImage, Data: data, Bytes: &n}, nil
	}
	if !utf8.Valid(data) {
		return &koewire.FilesReadResult{Kind: koewire.FileReadKindBinary, Bytes: &n}, nil
	}
	text := string(data)
	if rpc.TextCost(text) > room {
		return tooLarge(n), nil
	}
	version := textsave.Version(data)
	return &koewire.FilesReadResult{Kind: koewire.FileReadKindText, Content: &text, Version: &version}, nil
}

func tooLarge(size int64) *koewire.FilesReadResult {
	return &koewire.FilesReadResult{Kind: koewire.FileReadKindTooLarge, Bytes: &size}
}

// readFile reads name through r, at most limit+1 bytes (one more than the
// limit tells a file that grew past it). Only a regular file is opened
// (openRegular): one replaced by a named pipe since the stat does not block
// the open.
func (t target) readFile(r *os.Root, name string, fi fs.FileInfo, limit int64) ([]byte, error) {
	f, err := t.openRegular(r, name, fi)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// The size of a result: a call has a budget of bytes for its
// encoded result (rpc.Call.ResultBudget, 0 is no limit), and the cost of
// the text (rpc.TextCost) or the bytes (bytesCost) is estimated in the
// costliest encoding a connection may use, so a result that fits never
// makes a frame larger than the limit.

// resultOverhead is what a result takes besides its text or bytes: the
// keys, the map header, the kind and the size.
const resultOverhead = 256

// bytesCost is what n bytes take encoded: the larger of a MessagePack bin
// (the bytes and a header) and base64 in a JSON string.
func bytesCost(n int) int {
	return max(n+5, base64.StdEncoding.EncodedLen(n)+2)
}
