// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openProcess opens process pid with access: ErrNoProcess when there is
// no such process (Windows answers an invalid parameter).
func openProcess(pid uint32, access uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(access, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return 0, ErrNoProcess
	}
	return h, err
}

// signalable reports whether process id is running, also when it belongs
// to another user (access denied). A process that has exited is gone even
// while some program's handle keeps its object: no parent reaps it, so it
// is no zombie. Windows has no process groups: a negative id (a group)
// never exists.
func signalable(id int) bool {
	if id <= 0 {
		return false
	}
	h, err := openProcess(uint32(id), windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return true
	}
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	return err == nil && ev == uint32(windows.WAIT_TIMEOUT)
}

// ProcessInfo reads pid's creation time (Start, in 100 ns units since
// 1601, GetProcessTimes) and whether it has exited while a handle keeps
// its object (Zombie). Windows has no process sessions nor groups, and
// who belongs to whom is not told by its parent there: PPID, PGID and SID
// are 0.
func ProcessInfo(pid int) (ProcInfo, error) {
	if pid <= 0 {
		return ProcInfo{}, ErrNoProcess
	}
	h, err := openProcess(uint32(pid), windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return ProcInfo{}, fmt.Errorf("%w: %w", ErrProcessDenied, err)
	}
	if err != nil {
		return ProcInfo{}, err
	}
	defer windows.CloseHandle(h)
	return procInfoOf(h)
}

// procInfoOf is ProcessInfo of the process h, opened with
// PROCESS_QUERY_LIMITED_INFORMATION and SYNCHRONIZE.
func procInfoOf(h windows.Handle) (ProcInfo, error) {
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return ProcInfo{}, err
	}
	ev, err := windows.WaitForSingleObject(h, 0)
	if err != nil {
		return ProcInfo{}, err
	}
	return ProcInfo{
		Start:  uint64(created.HighDateTime)<<32 | uint64(created.LowDateTime),
		Zombie: ev == windows.WAIT_OBJECT_0,
	}, nil
}

// ProcessCommand returns pid's executable (QueryFullProcessImageName) and
// its arguments, from the command line the process was given, split as
// Windows' programs split it.
func ProcessCommand(pid int) (string, []string, error) {
	h, err := openProcess(uint32(pid), windows.PROCESS_QUERY_LIMITED_INFORMATION)
	if err != nil {
		return "", nil, err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", nil, err
	}
	exe := windows.UTF16ToString(buf[:n])
	line, err := commandLine(h)
	if err != nil {
		return exe, nil, err
	}
	args, err := windows.DecomposeCommandLine(line)
	return exe, args, err
}

// commandLine is the command line of process h
// (ProcessCommandLineInformation).
func commandLine(h windows.Handle) (string, error) {
	size := uint32(1024)
	for {
		// A UNICODE_STRING followed by its text; uint64s keep it aligned.
		buf := make([]uint64, (size+7)/8)
		err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)*8), &size)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			continue
		}
		if err != nil {
			return "", err
		}
		return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String(), nil
	}
}
