// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// defaultShells is tried in order when $SHELL is not set.
var defaultShells = []string{"/bin/bash", "/bin/zsh"}

// setDeathSignal makes the kernel send SIGTERM to the child when the engine
// dies. The signal fires when the thread that started the child exits; the Go
// runtime only ends threads locked with runtime.LockOSThread, which the engine
// never does around a start, so in practice it fires when the engine dies.
func setDeathSignal(attr *syscall.SysProcAttr) {
	attr.Pdeathsig = syscall.SIGTERM
}

// ProcessInfo returns the start time and state of pid, or ErrNoProcess.
func ProcessInfo(pid int) (ProcInfo, error) {
	if pid <= 0 {
		return ProcInfo{}, ErrNoProcess
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			return ProcInfo{}, ErrNoProcess
		}
		return ProcInfo{}, err
	}
	return parseProcStat(data)
}

// parseProcStat reads the state (field 3), ppid (field 4), process group
// (field 5), session (field 6) and starttime (field 22) of a
// /proc/<pid>/stat line. The command (field 2) is in parentheses and may hold
// spaces or parentheses, so fields are counted from the last ')'.
func parseProcStat(data []byte) (ProcInfo, error) {
	end := bytes.LastIndexByte(data, ')')
	if end < 0 {
		return ProcInfo{}, fmt.Errorf("platform: malformed /proc stat")
	}
	fields := bytes.Fields(data[end+1:])
	// fields[0] is field 3 (state); field 22 is fields[19].
	if len(fields) < 20 {
		return ProcInfo{}, fmt.Errorf("platform: short /proc stat")
	}
	start, err := strconv.ParseUint(string(fields[19]), 10, 64)
	if err != nil {
		return ProcInfo{}, fmt.Errorf("platform: /proc stat starttime: %w", err)
	}
	ppid, _ := strconv.Atoi(string(fields[1]))
	pgid, _ := strconv.Atoi(string(fields[2]))
	sid, _ := strconv.Atoi(string(fields[3]))
	state := string(fields[0])
	return ProcInfo{Start: start, Zombie: state == "Z" || state == "X", PPID: ppid, PGID: pgid, SID: sid}, nil
}

// SessionMembers lists the processes of session sid, zombies excluded. A PTY
// leader started with setsid leads a session of that id; the processes an
// interactive shell put in process groups of their own (background jobs)
// are in it too, and only found this way.
func SessionMembers(sid int) []int {
	if sid <= 0 {
		return nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if s, zombie, ok := parseProcSession(data); ok && s == sid && !zombie {
			out = append(out, pid)
		}
	}
	return out
}

// parseProcSession reads the state (field 3) and session (field 6) of a
// /proc/<pid>/stat line.
func parseProcSession(data []byte) (sid int, zombie, ok bool) {
	end := bytes.LastIndexByte(data, ')')
	if end < 0 {
		return 0, false, false
	}
	fields := bytes.Fields(data[end+1:])
	if len(fields) < 4 {
		return 0, false, false
	}
	sid, err := strconv.Atoi(string(fields[3]))
	if err != nil {
		return 0, false, false
	}
	state := string(fields[0])
	return sid, state == "Z" || state == "X", true
}

// parents maps every live process (zombies excluded) to its parent.
func parents() map[int]int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	out := make(map[int]int, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if info, err := parseProcStat(data); err == nil && !info.Zombie {
			out[pid] = info.PPID
		}
	}
	return out
}

// ProcessCommand returns the executable path and the arguments of pid,
// from /proc/<pid>/exe and /proc/<pid>/cmdline, or ErrNoProcess.
func ProcessCommand(pid int) (exe string, args []string, err error) {
	if pid <= 0 {
		return "", nil, ErrNoProcess
	}
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return "", nil, ErrNoProcess
	}
	exe, _ = os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	for _, a := range bytes.Split(bytes.TrimRight(data, "\x00"), []byte{0}) {
		if len(a) > 0 {
			args = append(args, string(a))
		}
	}
	return exe, args, nil
}
