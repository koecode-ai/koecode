// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"time"

	"koecode.ai/engine/internal/platform"
)

// CurrentSystem is the System of this process: its home, environment, user
// and the real tools.
func CurrentSystem() System {
	home, _ := os.UserHomeDir()
	name := os.Getenv("USER")
	sid := ""
	if u, err := user.Current(); err == nil && u.Username != "" {
		name = u.Username
		if runtime.GOOS == "windows" {
			// os/user's Uid is the user's SID there.
			sid = u.Uid
		}
	}
	state := ""
	if dirs, err := platform.DefaultDirs(""); err == nil {
		state = dirs.State
	}
	return System{
		Home:     home,
		Getenv:   os.Getenv,
		User:     name,
		UID:      os.Getuid(),
		SID:      sid,
		StateDir: state,
		ReadTask: platform.ReadScheduledTask,
		Run:      Exec,
		LookPath: exec.LookPath,
		Exists:   platform.FileExists,
		Wait:     time.Sleep,
	}
}
