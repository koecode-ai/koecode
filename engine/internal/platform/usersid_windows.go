// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"sync"

	"golang.org/x/sys/windows"
)

// userSID is the SID of the user the engine runs as, read once from its
// process token: what the private folders' DACL, the local pipe's DACL and
// SameUser are about.
var userSID = sync.OnceValues(func() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid.Copy()
})
