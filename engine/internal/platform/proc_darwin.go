// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// defaultShells is tried in order when $SHELL is not set.
var defaultShells = []string{"/bin/zsh", "/bin/bash"}

// sZomb is SZOMB from <sys/proc.h>.
const sZomb = 5

func setDeathSignal(*syscall.SysProcAttr) {}

// ProcessInfo returns the start time and state of pid, or ErrNoProcess.
func ProcessInfo(pid int) (ProcInfo, error) {
	if pid <= 0 {
		return ProcInfo{}, ErrNoProcess
	}
	if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
		return ProcInfo{}, ErrNoProcess
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		// The sysctl answers with an empty record (EIO here) for a pid
		// that is gone.
		if errors.Is(err, syscall.EIO) || errors.Is(err, syscall.ESRCH) {
			return ProcInfo{}, ErrNoProcess
		}
		return ProcInfo{}, err
	}
	if int(k.Proc.P_pid) != pid {
		return ProcInfo{}, ErrNoProcess
	}
	tv := k.Proc.P_starttime
	sid, _ := unix.Getsid(pid)
	return ProcInfo{
		Start:  uint64(tv.Sec)*1_000_000 + uint64(tv.Usec), //nolint:gosec // a process start time, never negative
		Zombie: k.Proc.P_stat == sZomb,
		PPID:   int(k.Eproc.Ppid),
		PGID:   int(k.Eproc.Pgid),
		SID:    sid,
	}, nil
}

// SessionMembers lists the processes of session sid, zombies excluded. A PTY
// leader started with setsid leads a session of that id; the processes an
// interactive shell put in process groups of their own (background jobs)
// are in it too, and only found this way.
func SessionMembers(sid int) []int {
	if sid <= 0 {
		return nil
	}
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	var out []int
	for i := range procs {
		k := &procs[i]
		pid := int(k.Proc.P_pid)
		if pid <= 0 || k.Proc.P_stat == sZomb {
			continue
		}
		if s, err := unix.Getsid(pid); err == nil && s == sid {
			out = append(out, pid)
		}
	}
	return out
}

// parents maps every live process (zombies excluded) to its parent.
func parents() map[int]int {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	out := make(map[int]int, len(procs))
	for i := range procs {
		k := &procs[i]
		if pid := int(k.Proc.P_pid); pid > 0 && k.Proc.P_stat != sZomb {
			out[pid] = int(k.Eproc.Ppid)
		}
	}
	return out
}

// ProcessCommand returns the executable path and the arguments of pid,
// from kern.procargs2 (argc, the exec path, then argv), or ErrNoProcess.
func ProcessCommand(pid int) (exe string, args []string, err error) {
	if pid <= 0 {
		return "", nil, ErrNoProcess
	}
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(buf) < 4 {
		return "", nil, ErrNoProcess
	}
	argc := int(uint32(buf[0]) | uint32(buf[1])<<8 | uint32(buf[2])<<16 | uint32(buf[3])<<24)
	rest := buf[4:]
	end := indexNUL(rest)
	exe = string(rest[:end])
	rest = rest[end:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	for i := 0; i < argc && len(rest) > 0; i++ {
		end := indexNUL(rest)
		args = append(args, string(rest[:end]))
		if end < len(rest) {
			end++
		}
		rest = rest[end:]
	}
	return exe, args, nil
}

func indexNUL(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return len(b)
}
