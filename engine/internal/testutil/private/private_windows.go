// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package private

import (
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Err says how path is not private to the user: its DACL, its own or
// inherited from a private folder, gives access to the user and SYSTEM
// only, and a folder's entries pass to what it holds.
func Err(path string) error { return accessErr(path, false) }

// OwnErr is Err with a protected DACL: nothing inherited from the folders
// above (platform.Secure).
func OwnErr(path string) error { return accessErr(path, true) }

func accessErr(path string, protected bool) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	ctl, _, err := sd.Control()
	if err != nil {
		return err
	}
	if protected && ctl&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("%s: the DACL inherits from the folders above", path)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	user := u.User.Sid
	system, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid)
	if err != nil {
		return err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			return err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("%s: entry %d is of type %d, not an allowed one", path, i, ace.Header.AceType)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if !sid.Equals(user) && !sid.Equals(system) {
			return fmt.Errorf("%s: %s has access", path, sid)
		}
		if fi.IsDir() && ace.Header.AceFlags&(windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE) != windows.OBJECT_INHERIT_ACE|windows.CONTAINER_INHERIT_ACE {
			return fmt.Errorf("%s: entry %d does not pass to what the folder holds", path, i)
		}
		seen[sid.String()] = true
	}
	if !seen[user.String()] {
		return fmt.Errorf("%s: the user has no access", path)
	}
	return nil
}
