// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

// OpenShared opens path to read it while others write it or delete it:
// what a program does to a file the engine follows. On Windows os.Open
// does not share the deletion (FILE_SHARE_DELETE), so deleting the file
// fails while it is open; this handle shares reading, writing and
// deletion. A rename over the open file is still refused, whatever the
// handle shares (measured on Windows 11, from Go and from Node).
func OpenShared(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
