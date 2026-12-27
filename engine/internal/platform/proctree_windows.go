// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// KillExitCode is the exit code of a process the engine ended (Kill,
// KillRoot: TerminateJobObject, TerminateProcess), which ExitStatus reads
// as -SIGKILL, as on Unix. Windows has no death by signal; the code is the
// engine's own, «K» and 9, and no program exits with it by accident.
const KillExitCode = 0x4B000009

// treeSys is what a tree is on Windows: its Job Object (nil for a tree an
// earlier run left, which is its root's pid alone) and, for a terminal,
// its console.
type treeSys struct {
	job     *job
	console *Console
}

// adoptedSys is the job of root when it is a tree of this run.
func adoptedSys(root int) treeSys {
	jobs.Lock()
	defer jobs.Unlock()
	return treeSys{job: jobs.byRoot[root]}
}

// killedByEngine reports whether code is KillExitCode.
func killedByEngine(code int) bool { return uint32(code) == KillExitCode }

var (
	errStartFunc  = errors.New("platform: a start function is not supported on Windows (a terminal is TreeSpec.Console)")
	errConsoleIO  = errors.New("platform: a program in a console has no stdin, stdout or stderr of its own")
	errNoThread   = errors.New("platform: the new process has no thread to resume")
	errBatchFiles = errors.New("platform: a batch file is not started: cmd.exe would parse its arguments")
)

// startTree is StartTree on Windows. The tree is a Job Object made before
// the root. The root is created suspended: in the job from its creation
// (PROC_THREAD_ATTRIBUTE_JOB_LIST) when it starts in a console, or put in
// it before it runs (AssignProcessToJobObject) when os/exec starts it,
// which keeps os/exec's handling of its stdin, stdout and stderr; either
// way it runs no instruction outside the job. Then spec.Admit is told its
// pid, and only then it runs. A batch file (.bat, .cmd) is refused: it
// would run in cmd.exe, which parses the arguments again.
func startTree(cmd *exec.Cmd, spec TreeSpec, start func(*exec.Cmd) error) (*ProcTree, error) {
	if start != nil {
		return nil, errStartFunc
	}
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	switch strings.ToLower(filepath.Ext(cmd.Path)) {
	case ".bat", ".cmd":
		return nil, fmt.Errorf("%s: %w", cmd.Path, errBatchFiles)
	}
	j, err := newJob(spec.Outlive)
	if err != nil {
		return nil, err
	}
	flags := uint32(windows.CREATE_SUSPENDED)
	if spec.LowPriority {
		flags |= windows.BELOW_NORMAL_PRIORITY_CLASS
	}
	var pid int
	var proc, thread windows.Handle
	if spec.Console != nil {
		takeCtrlCBack()
		pid, proc, thread, err = startInConsole(cmd, spec.Console, j, flags)
	} else {
		pid, proc, thread, err = startSuspended(cmd, j, flags|windows.CREATE_NO_WINDOW)
	}
	if err != nil {
		j.release()
		return nil, err
	}
	j.setRoot(pid, proc)
	var undo func()
	if spec.Admit != nil {
		undo = spec.Admit(pid)
	}
	_, err = windows.ResumeThread(thread)
	windows.CloseHandle(thread)
	if err != nil {
		j.kill(KillExitCode)
		_ = cmd.Wait()
		if undo != nil {
			undo()
		}
		j.release()
		return nil, err
	}
	return &ProcTree{root: pid, hangup: spec.Console != nil, sys: treeSys{job: j, console: spec.Console}}, nil
}

// takeCtrlCBack clears, once, the engine's «ignore Ctrl+C», which a
// process inherits from the one that created it (one started with
// CREATE_NEW_PROCESS_GROUP has it: sshd's sessions, some services) and
// passes on to what it creates. A program in a console the engine made
// must stop on a Ctrl+C typed there, as in the user's terminal.
var takeCtrlCBack = sync.OnceFunc(func() {
	_, _, _ = procSetConsoleCtrlHandler.Call(0, 0)
})

// startSuspended starts cmd with os/exec, suspended, and puts it in j. It
// returns the process (the job keeps it) and its only thread, to resume.
func startSuspended(cmd *exec.Cmd, j *job, flags uint32) (pid int, proc, thread windows.Handle, err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: flags}
	if err := cmd.Start(); err != nil {
		return 0, 0, 0, err
	}
	pid = cmd.Process.Pid
	fail := func(err error) (int, windows.Handle, windows.Handle, error) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if proc != 0 {
			windows.CloseHandle(proc)
		}
		return 0, 0, 0, err
	}
	// While os/exec holds its handle, the pid names this process.
	proc, err = windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|
		windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return fail(err)
	}
	if err := windows.AssignProcessToJobObject(j.h, proc); err != nil {
		return fail(err)
	}
	if thread, err = firstThread(uint32(pid)); err != nil {
		return fail(err)
	}
	return pid, proc, thread, nil
}

// firstThread opens the thread of a process created suspended: its only
// one, since nothing of it ran yet.
func firstThread(pid uint32) (windows.Handle, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	for err = windows.Thread32First(snap, &te); err == nil; err = windows.Thread32Next(snap, &te) {
		if te.OwnerProcessID == pid {
			return windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, te.ThreadID)
		}
	}
	return 0, errNoThread
}

// startInConsole creates cmd's program with CreateProcessW, attached to
// console and in j from its creation, suspended, and sets cmd.Process so
// that cmd.Wait reaps it. The program is cmd.Path itself
// (lpApplicationName), never a shell; its standard handles are null
// (STARTF_USESTDHANDLES), so that it takes none of the engine's (redirected
// when it runs as a service, over SSH or under the app) and uses the
// console's.
func startInConsole(cmd *exec.Cmd, console *Console, j *job, flags uint32) (pid int, proc, thread windows.Handle, err error) {
	if cmd.Stdin != nil || cmd.Stdout != nil || cmd.Stderr != nil {
		return 0, 0, 0, errConsoleIO
	}
	console.mu.Lock()
	hpc := console.h
	console.mu.Unlock()
	if hpc == 0 {
		return 0, 0, 0, ErrConsoleClosed
	}
	attrs, err := windows.NewProcThreadAttributeList(2)
	if err != nil {
		return 0, 0, 0, err
	}
	defer attrs.Delete()
	// The attribute's value is the console's handle itself, not a pointer
	// to it, so it goes to UpdateProcThreadAttribute as a number.
	if r, _, err := procUpdateProcThreadAttribute.Call(uintptr(unsafe.Pointer(attrs.List())), 0,
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, uintptr(hpc), unsafe.Sizeof(hpc), 0, 0); r == 0 {
		return 0, 0, 0, err
	}
	jobList := []windows.Handle{j.h}
	if err := attrs.Update(procThreadAttributeJobList, unsafe.Pointer(&jobList[0]), unsafe.Sizeof(jobList[0])); err != nil {
		return 0, 0, 0, err
	}
	app, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return 0, 0, 0, err
	}
	line, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(cmd.Args))
	if err != nil {
		return 0, 0, 0, err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return 0, 0, 0, err
		}
	}
	env, err := envBlock(cmd.Environ())
	if err != nil {
		return 0, 0, 0, err
	}
	var si windows.StartupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = windows.STARTF_USESTDHANDLES
	si.ProcThreadAttributeList = attrs.List()
	var pi windows.ProcessInformation
	flags |= windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT
	if err := windows.CreateProcess(app, line, nil, nil, false, flags, &env[0], dir, &si.StartupInfo, &pi); err != nil {
		return 0, 0, 0, &os.PathError{Op: "CreateProcess", Path: cmd.Path, Err: err}
	}
	// FindProcess opens the process by its pid, which pi.Process keeps
	// from being reused.
	p, err := os.FindProcess(int(pi.ProcessId))
	if err != nil {
		_ = windows.TerminateProcess(pi.Process, KillExitCode)
		windows.CloseHandle(pi.Thread)
		windows.CloseHandle(pi.Process)
		return 0, 0, 0, err
	}
	cmd.Process = p
	return int(pi.ProcessId), pi.Process, pi.Thread, nil
}

// envBlock is env as CreateProcessW takes it: NAME=value strings, each
// ending in a NUL, and one more NUL at the end.
func envBlock(env []string) ([]uint16, error) {
	var b []uint16
	for _, kv := range env {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		b = append(b, u...)
	}
	if len(b) == 0 {
		b = append(b, 0)
	}
	return append(b, 0), nil
}

// Terminate asks the tree to end. A tree with a console is hung up
// (CTRL_CLOSE_EVENT to every process attached to it), as SIGHUP on Unix.
// Windows has no SIGTERM to send any process: a program without a console
// ends by its own protocol (its stdin closed, which Piped does first), and
// otherwise by Kill when the grace period ends.
func (t *ProcTree) Terminate() {
	if t.sys.console != nil {
		t.sys.console.Hangup()
	}
}

// Kill ends every process of the tree's job at once (TerminateJobObject),
// with KillExitCode. A tree an earlier run left is its root alone.
func (t *ProcTree) Kill() {
	if t.sys.job != nil {
		t.sys.job.kill(KillExitCode)
		return
	}
	t.KillRoot()
}

// KillRoot ends the tree's root alone, with KillExitCode. A root that is
// already exiting keeps the status it exits with.
func (t *ProcTree) KillRoot() {
	if t.sys.job != nil {
		t.sys.job.killRoot(KillExitCode)
		return
	}
	if t.root <= 0 {
		return
	}
	h, err := openProcess(uint32(t.root), windows.PROCESS_TERMINATE)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	_ = windows.TerminateProcess(h, KillExitCode)
}

// Alive reports whether any process of the tree's job still runs: the end
// of a tree is its job's, not its root's (a CLI can exit and leave what it
// started running). A tree an earlier run left is its root alone.
func (t *ProcTree) Alive() bool {
	if t.sys.job != nil {
		return t.sys.job.alive()
	}
	return ProcessExists(t.root)
}

// Detached is always empty on Windows: no process can leave its job,
// whatever it does to start another (start, Start-Process, a new console).
func (t *ProcTree) Detached() []*ProcTree { return nil }
