// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package denied

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/windows"
)

// fileDeleteChild is FILE_DELETE_CHILD (winnt.h), which x/sys does not
// name: the right to remove a folder's entries.
const fileDeleteChild = 0x40

// deny puts first in path's DACL an ACE that denies the user the rights of
// r: the access check reads denials before grants. Windows lets an entry
// be removed or renamed by its own DELETE right as well as by its folder's,
// and the engine's files have DACLs of their own that inherit nothing
// (platform.Secure), so Writes also denies DELETE to each entry the folder
// has. The owner keeps its implicit READ_CONTROL and WRITE_DAC, so undo
// can put every DACL back.
func deny(t testing.TB, path string, r right) (undo func() error) {
	t.Helper()
	dropBypass(t)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sid := user.User.Sid
	if r == reads {
		undo, err := denyTo(path, sid, windows.FILE_READ_DATA|windows.FILE_READ_EA)
		if err != nil {
			t.Fatal(err)
		}
		return undo
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		t.Fatal(err)
	}
	var undos []func() error
	undoAll := func() error {
		var errs []error
		for i := len(undos) - 1; i >= 0; i-- {
			errs = append(errs, undos[i]())
		}
		return errors.Join(errs...)
	}
	// A folder's write bits: FILE_ADD_FILE, FILE_ADD_SUBDIRECTORY and
	// FILE_DELETE_CHILD.
	u, err := denyTo(path, sid, windows.FILE_WRITE_DATA|windows.FILE_APPEND_DATA|fileDeleteChild)
	if err != nil {
		t.Fatal(err)
	}
	undos = append(undos, u)
	for _, e := range entries {
		u, err := denyTo(filepath.Join(path, e.Name()), sid, windows.DELETE)
		if err != nil {
			_ = undoAll()
			t.Fatal(err)
		}
		undos = append(undos, u)
	}
	return undoAll
}

// denyTo puts an ACE that denies sid mask, inherited by nothing, first in
// path's DACL, and returns what puts the DACL back.
func denyTo(path string, sid *windows.SID, mask windows.ACCESS_MASK) (undo func() error, err error) {
	const info = windows.DACL_SECURITY_INFORMATION
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info)
	if err != nil {
		return nil, err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return nil, err
	}
	control, _, err := sd.Control()
	if err != nil {
		return nil, err
	}
	keep := windows.SECURITY_INFORMATION(info | windows.UNPROTECTED_DACL_SECURITY_INFORMATION)
	if control&windows.SE_DACL_PROTECTED != 0 {
		keep = info | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: mask,
		AccessMode:        windows.DENY_ACCESS,
		Inheritance:       windows.NO_INHERITANCE,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, dacl)
	if err != nil {
		return nil, err
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, keep, nil, nil, acl, nil); err != nil {
		return nil, err
	}
	return func() error {
		return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, keep, nil, nil, dacl, nil)
	}, nil
}

var (
	dropOnce sync.Once
	dropErr  error
)

// dropBypass disables, in the test process's token, the privileges that
// read and write past any DACL (SeBackupPrivilege, SeRestorePrivilege): an
// elevated administrator's session may have them on, as one of OpenSSH
// does, and Go opens every file with FILE_FLAG_BACKUP_SEMANTICS, which
// uses them. It is for the whole process, which only runs tests, and for
// the rest of its life.
func dropBypass(t testing.TB) {
	t.Helper()
	dropOnce.Do(func() {
		var token windows.Token
		if dropErr = windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); dropErr != nil {
			return
		}
		defer token.Close()
		for _, name := range []string{"SeBackupPrivilege", "SeRestorePrivilege"} {
			var p windows.Tokenprivileges
			p.PrivilegeCount = 1
			if dropErr = windows.LookupPrivilegeValue(nil, windows.StringToUTF16Ptr(name), &p.Privileges[0].Luid); dropErr != nil {
				return
			}
			// Attributes 0: disabled. A privilege the token does not hold
			// is no error.
			if dropErr = windows.AdjustTokenPrivileges(token, false, &p, 0, nil, nil); dropErr != nil {
				return
			}
		}
	})
	if dropErr != nil {
		t.Fatalf("disabling the backup and restore privileges: %v", dropErr)
	}
}
