// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// rootsByJob: RootOf decides by Job Object (rootByJob) on Windows.
const rootsByJob = true

// What x/sys does not declare.
var (
	procUpdateProcThreadAttribute = kernel32.NewProc("UpdateProcThreadAttribute")
	procSetConsoleCtrlHandler     = kernel32.NewProc("SetConsoleCtrlHandler")
)

const (
	// procThreadAttributeJobList is PROC_THREAD_ATTRIBUTE_JOB_LIST: the
	// Job Objects a process is created in.
	procThreadAttributeJobList = 0x0002000D
	// jobObjectBasicAccountingInformation is the JOBOBJECTINFOCLASS of
	// jobBasicAccounting.
	jobObjectBasicAccountingInformation = 1
	// jobObjectBasicProcessIDList is the JOBOBJECTINFOCLASS of
	// JOBOBJECT_BASIC_PROCESS_ID_LIST, the processes of a job.
	jobObjectBasicProcessIDList = 3
	// jobObjectMsgActiveProcessZero is JOB_OBJECT_MSG_ACTIVE_PROCESS_ZERO:
	// the last process of the job exited.
	jobObjectMsgActiveProcessZero = 4
)

// jobBasicAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type jobBasicAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// jobAssociateCompletionPort is JOBOBJECT_ASSOCIATE_COMPLETION_PORT.
type jobAssociateCompletionPort struct {
	CompletionKey  uintptr
	CompletionPort windows.Handle
}

// job is the Job Object of one process tree: its root is created in it
// (PROC_THREAD_ATTRIBUTE_JOB_LIST) or put in it before it runs, and what
// any of its processes starts is in it too, with no way out (no breakaway
// is allowed). The engine holds the only handle: with
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, the system ends the whole tree when
// the engine dies.
//
// Once the job has no process left, its handles are released by the first
// to read it empty (alive: from Alive, or woken by the completion port's
// JOB_OBJECT_MSG_ACTIVE_PROCESS_ZERO), and it is gone for good: nothing
// can join an empty job of the engine's.
type job struct {
	key uintptr // its key on the completion port

	mu   sync.Mutex
	h    windows.Handle // 0 once released
	root windows.Handle // the root's process, 0 before it is created
	pid  int
	// start is the root's creation time (ProcessInfo.Start).
	start uint64
}

// jobs are the engine's live jobs: by completion key and by the root's pid
// (once it has one), which RootOf and AdoptTree look up.
var jobs = struct {
	sync.Mutex
	byKey  map[uintptr]*job
	byRoot map[int]*job
	next   uintptr
}{byKey: map[uintptr]*job{}, byRoot: map[int]*job{}}

// jobPort is the one completion port of every job, read by one goroutine.
var jobPort = sync.OnceValues(func() (windows.Handle, error) {
	port, err := windows.CreateIoCompletionPort(windows.InvalidHandle, 0, 0, 1)
	if err != nil {
		return 0, err
	}
	go readJobPort(port)
	return port, nil
})

// readJobPort releases each job whose last process exited.
func readJobPort(port windows.Handle) {
	for {
		var msg uint32
		var key uintptr
		var ov *windows.Overlapped
		if err := windows.GetQueuedCompletionStatus(port, &msg, &key, &ov, windows.INFINITE); err != nil {
			continue
		}
		jobMessage(msg, key)
	}
}

// jobMessage handles one message of the completion port. The job's
// JOB_OBJECT_MSG_ACTIVE_PROCESS_ZERO only wakes the check: the job is
// released if it reads empty (alive), never on the message's word. The
// system does not promise its messages, and a nested job's are posted to
// its parents' ports too; releasing a job that still has processes ends
// them (KILL_ON_JOB_CLOSE).
func jobMessage(msg uint32, key uintptr) {
	if msg != jobObjectMsgActiveProcessZero {
		return
	}
	jobs.Lock()
	j := jobs.byKey[key]
	jobs.Unlock()
	if j != nil {
		j.alive()
	}
}

// newJob makes the Job Object of a new tree: its processes end when the
// engine does, unless outlive.
func newJob(outlive bool) (*job, error) {
	port, err := jobPort()
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	if !outlive {
		var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err := windows.SetInformationJobObject(h, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(h)
			return nil, err
		}
	}
	jobs.Lock()
	jobs.next++
	j := &job{key: jobs.next, h: h}
	jobs.byKey[j.key] = j
	jobs.Unlock()
	assoc := jobAssociateCompletionPort{CompletionKey: j.key, CompletionPort: port}
	if _, err := windows.SetInformationJobObject(h, windows.JobObjectAssociateCompletionPortInformation,
		uintptr(unsafe.Pointer(&assoc)), uint32(unsafe.Sizeof(assoc))); err != nil {
		j.release()
		return nil, err
	}
	return j, nil
}

// setRoot records the job's root, whose process handle the job keeps
// (and closes on release), so that RootOf and AdoptTree find the job by
// its pid.
func (j *job) setRoot(pid int, proc windows.Handle) {
	var start uint64
	if info, err := ProcessInfo(pid); err == nil {
		start = info.Start
	}
	j.mu.Lock()
	j.root, j.pid, j.start = proc, pid, start
	j.mu.Unlock()
	jobs.Lock()
	jobs.byRoot[pid] = j
	jobs.Unlock()
}

// release closes the job's handles and forgets it. Calling it again does
// nothing.
func (j *job) release() {
	j.mu.Lock()
	h, root, pid := j.h, j.root, j.pid
	j.h, j.root = 0, 0
	j.mu.Unlock()
	if h == 0 {
		return
	}
	jobs.Lock()
	delete(jobs.byKey, j.key)
	if jobs.byRoot[pid] == j {
		delete(jobs.byRoot, pid)
	}
	jobs.Unlock()
	windows.CloseHandle(h)
	if root != 0 {
		windows.CloseHandle(root)
	}
}

// alive reports whether any process of the job is still running. The
// first to see it empty releases it. The job counts a process out when its
// last thread exits, a moment before the system closes the process's
// handles and signals it.
func (j *job) alive() bool {
	j.mu.Lock()
	h, started := j.h, j.pid != 0
	var info jobBasicAccounting
	var err error
	if h != 0 && started {
		err = windows.QueryInformationJobObject(h, jobObjectBasicAccountingInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil)
	}
	j.mu.Unlock()
	switch {
	case h == 0:
		return false
	case !started:
		return true // its root is being created: an empty job is not an ended one yet
	case err != nil:
		return true // not known: the tree is not taken for gone
	case info.ActiveProcesses == 0:
		j.release()
		return false
	}
	return true
}

// kill ends every process of the job with code as its exit code.
func (j *job) kill(code uint32) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h != 0 {
		_ = windows.TerminateJobObject(j.h, code)
	}
}

// killRoot ends the job's root alone.
func (j *job) killRoot(code uint32) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h != 0 && j.root != 0 {
		_ = windows.TerminateProcess(j.root, code)
	}
}

// has reports whether process pid is in the job: in its list of
// processes, read on the engine's handle of the job, which also holds the
// processes of the jobs nested in it; a list that cannot be read counts it
// in. It does not open pid's process: the
// engine cannot open one that runs above its integrity level (an elevated
// program of the user).
func (j *job) has(pid int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.h == 0 || pid <= 0 {
		return false
	}
	pids, err := jobPIDs(j.h, jobPIDsFirst)
	if err != nil {
		// Not known: it fails closed. A process taken for the job's gets
		// its session's role, or is refused as a project's, never cli.
		return true
	}
	for _, p := range pids {
		if p == uintptr(pid) {
			return true
		}
	}
	return false
}

const (
	// jobPIDsFirst is the room has gives the list first.
	jobPIDsFirst = 64
	// jobPIDsRounds bounds jobPIDs' reads: a job that keeps outgrowing
	// the list is an error.
	jobPIDsRounds = 8
)

// jobPIDs reads the pids of job h's processes
// (JOBOBJECT_BASIC_PROCESS_ID_LIST: two DWORD counts, the assigned and
// the listed, then the list), with room for n first. A buffer too small
// fails with ERROR_MORE_DATA and the assigned count: it is read again with
// room for them.
func jobPIDs(h windows.Handle, n int) ([]uintptr, error) {
	// The two counts take 8 bytes: one slot on 64 bits, two on 32.
	head := int(8 / unsafe.Sizeof(uintptr(0)))
	for range jobPIDsRounds {
		buf := make([]uintptr, head+n)
		err := windows.QueryInformationJobObject(h, jobObjectBasicProcessIDList,
			uintptr(unsafe.Pointer(&buf[0])), uint32(len(buf))*uint32(unsafe.Sizeof(uintptr(0))), nil)
		counts := (*[2]uint32)(unsafe.Pointer(&buf[0]))
		if err == nil {
			return buf[head : head+min(int(counts[1]), n)], nil
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return nil, err
		}
		// Processes may join while it is read again.
		n = max(2*n, int(counts[0])+16)
	}
	return nil, errors.New("platform: a job's list of processes kept growing while it was read")
}

// rootByJob is RootOf on Windows: the root, among roots, whose job
// process pid is in, the root matched by pid and creation time. A process
// belongs to the tree whose job it is in, whoever its parent was: Windows
// reuses pids, and a parent that exited leaves no trace of who started
// whom. It is read from the jobs, not from pid's process, which the engine
// may not be allowed to open (job.has).
func rootByJob(pid int, roots []ProcRoot) (ProcRoot, bool) {
	for _, r := range roots {
		jobs.Lock()
		j := jobs.byRoot[r.PID]
		jobs.Unlock()
		if j == nil {
			continue
		}
		j.mu.Lock()
		start := j.start
		j.mu.Unlock()
		if start == r.Start && j.has(pid) {
			return r, true
		}
	}
	return ProcRoot{}, false
}
