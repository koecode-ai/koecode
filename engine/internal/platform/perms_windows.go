// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Secure makes path private to the user, what mode 0700 or 0600 says on
// Unix (os.Chmod protects nothing on Windows): a protected DACL, which
// inherits nothing from the folders above, with full access for the user
// and for SYSTEM and nothing else, also not the administrators. A folder's
// entries are inherited by what is created in it.
func Secure(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	sid, err := userSID()
	if err != nil {
		return err
	}
	inherit := ""
	if fi.IsDir() {
		inherit = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;" + inherit + ";FA;;;" + sid.String() + ")(A;" + inherit + ";FA;;;SY)")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

// ReplaceFile puts src in dst's place in one step: a reader sees the old
// file or the new one, never neither. Both must be in the same folder. It
// is os.Root's rename, which asks for POSIX semantics (FileRenameInfoEx):
// a reader that opened dst sharing its deletion keeps reading the old
// file. Windows refuses the replacement while dst is open without that
// share, as os.Open opens it.
func ReplaceFile(src, dst string) error {
	dir := filepath.Dir(dst)
	r, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer r.Close()
	rel, err := filepath.Rel(dir, src)
	if err != nil {
		return err
	}
	return r.Rename(rel, filepath.Base(dst))
}

// IsExecutable reports whether the file at path is one Windows runs by its
// name: not a folder, with an extension of PATHEXT (a link is followed).
func IsExecutable(path string) bool {
	// Looking for a program in the folders of the user's PATH or where an
	// agent's settings say it is: the path is only stat'ed, never opened or
	// written, and running the user's programs is the engine's job (G204).
	fi, err := os.Stat(path) //nolint:gosec // G703: only stat'ed, see above
	return err == nil && !fi.IsDir() && HasExecutableExt(path, os.Getenv("PATHEXT"))
}
