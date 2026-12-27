// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// rootEscape is the text of the error an *os.Root gives for a name that
// leads outside it (a "..", or a symbolic link that points out); the os
// package does not export the error itself.
const rootEscape = "path escapes from parent"

// IsRootEscape reports whether err is an *os.Root refusing a name that
// leads outside the root: a client asked for something it may not reach,
// which is not the same as a file that does not exist.
func IsRootEscape(err error) bool {
	if err == nil {
		return false
	}
	if pe, ok := errors.AsType[*fs.PathError](err); ok {
		err = pe.Err
	}
	return strings.Contains(err.Error(), rootEscape)
}

// The errors of OpenRegularIn and OpenDirIn for what is there but is not
// what was asked for (a named pipe, a device, a socket, a folder or a
// file).
var (
	ErrNotRegular = errors.New("not a regular file")
	ErrNotDir     = errors.New("not a folder")
)

// OpenRegularIn opens name in r for reading when it is a regular file (a
// link inside r is followed); anything else fails with ErrNotRegular.
//
// An open for reading of a named pipe with no writer waits for one forever,
// and a check before the open leaves a window to swap the file for a pipe:
// the open does not block (O_NONBLOCK) and the type is checked on what was
// opened. The file it returns reads blocking again, as any other.
func OpenRegularIn(r *os.Root, name string) (*os.File, error) {
	return openTypeIn(r, name, false)
}

// OpenDirIn is OpenRegularIn for a folder (ErrNotDir otherwise).
func OpenDirIn(r *os.Root, name string) (*os.File, error) {
	return openTypeIn(r, name, true)
}

// ReadRegularFile is os.ReadFile of a regular file only (ErrNotRegular
// otherwise), opened as OpenRegularIn opens one: a named pipe does not
// block it.
func ReadRegularFile(path string) ([]byte, error) {
	f, err := openType(path, false, func(flag int) (*os.File, error) { return os.OpenFile(path, flag, 0) })
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func openTypeIn(r *os.Root, name string, dir bool) (*os.File, error) {
	return openType(name, dir, func(flag int) (*os.File, error) { return r.OpenFile(name, flag, 0) })
}

// openType opens name for reading with open, without blocking, and keeps
// it only when it is a folder (dir) or a regular file.
func openType(name string, dir bool, open func(flag int) (*os.File, error)) (*os.File, error) {
	f, err := open(os.O_RDONLY | syscall.O_NONBLOCK)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	switch {
	case dir && !fi.IsDir():
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: ErrNotDir}
	case !dir && !fi.Mode().IsRegular():
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: name, Err: ErrNotRegular}
	}
	// A regular file or a folder ignores O_NONBLOCK on the systems the
	// engine runs on; clearing it keeps that from mattering.
	clearNonblock(f)
	return f, nil
}
