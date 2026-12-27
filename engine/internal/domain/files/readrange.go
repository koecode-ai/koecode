// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package files

import (
	"errors"
	"io"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// rangeMax is the most bytes files.read_range returns in one call, as its
// schema says: a round number a client can ask for as its length, which
// fits a frame of the default size in any encoding (in base64 it takes
// 699 052 bytes).
const rangeMax = 512 << 10

// files.read_range: the bytes of a regular file of the scope's folder from
// offset on, at most length of them, and the file's size and modification
// time at this read, whatever the file is (no extension, content or size
// is looked at). The path goes through the same barrier as files.read
// (stat, openRegular): a path or a link that leads outside the folder is
// ErrPath; a folder, a pipe, a device or a socket is not_regular; a path
// that does not exist or cannot be opened or read, or a scope whose folder
// is gone, is unreadable. Only the range is read, at its position, into a
// buffer of its size: a file of any size is never held whole.
func (s *service) readRange(c rpc.Call, p *koewire.FilesReadRangeParams) (*koewire.FilesReadRangeResult, error) {
	if p.Offset < 0 {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "offset %d: negative", p.Offset)
	}
	if p.Length <= 0 {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "length %d: not positive", p.Length)
	}
	t, err := s.resolve(p.SessionID, p.ProjectID, p.Path)
	if err != nil {
		return nil, err
	}
	unreadable := &koewire.FilesReadRangeResult{Kind: koewire.FileRangeKindUnreadable}
	notRegular := &koewire.FilesReadRangeResult{Kind: koewire.FileRangeKindNotRegular}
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
	if !fi.Mode().IsRegular() {
		return notRegular, nil
	}
	f, err := t.openRegular(r, rel, fi)
	switch {
	case errors.Is(err, ErrPath): // the file became a link between the stat and the open
		return nil, err
	case errors.Is(err, platform.ErrNotRegular): // replaced since the stat
		return notRegular, nil
	case err != nil:
		s.log.Debug("files.read_range: opening the file", "path", p.Path, "err", err)
		return unreadable, nil
	}
	defer f.Close()
	// The size and the time of what is read: the open file's, not the
	// path's.
	fi, err = f.Stat()
	if err != nil {
		s.log.Debug("files.read_range: the file's stat", "path", p.Path, "err", err)
		return unreadable, nil
	}
	size := fi.Size()
	modified := fi.ModTime().UnixMilli()

	var data []byte
	if p.Offset < size {
		n := min(rangeLen(p.Length, c.ResultBudget), size-p.Offset)
		buf := make([]byte, n)
		got, err := f.ReadAt(buf, p.Offset)
		if err != nil && !errors.Is(err, io.EOF) {
			s.log.Debug("files.read_range: reading the file", "path", p.Path, "offset", p.Offset, "err", err)
			return unreadable, nil
		}
		data = buf[:got]
		if int64(got) < n { // it got shorter since the stat: it ends here
			size = p.Offset + int64(got)
		}
	}
	eof := p.Offset+int64(len(data)) >= size
	return &koewire.FilesReadRangeResult{
		Kind:       koewire.FileRangeKindFile,
		Data:       data,
		Size:       &size,
		ModifiedAt: &modified,
		Eof:        &eof,
	}, nil
}

// rangeLen is how many bytes a range may hold when the client asks for
// length and the call has budget bytes for its result
// (rpc.Call.ResultBudget): the least of length, rangeMax and the most bytes
// whose encoding (bytesCost) fits the room the rest of the result leaves.
// At least 1, so a range with bytes left always moves on: a budget that
// cannot carry even that is answered as any result that does not fit.
func rangeLen(length int64, budget int) int64 {
	return max(min(length, rangeMax, int64(bytesRoom(rpc.Room(budget, resultOverhead)))), 1)
}

// bytesRoom is the most bytes whose bytesCost is at most room (rangeMax
// when room holds that many: Unlimited does).
func bytesRoom(room int) int {
	if room >= bytesCost(rangeMax) {
		return rangeMax
	}
	// base64 takes 4 bytes for every 3 and the quotes; a MessagePack bin
	// takes its bytes and a header of 5.
	n := max(min(room-5, (room-2)/4*3), 0)
	for n > 0 && bytesCost(n) > room {
		n--
	}
	return n
}
