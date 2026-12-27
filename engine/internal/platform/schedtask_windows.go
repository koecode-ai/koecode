// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The Task Scheduler's COM API (taskschd.h), only as far as reading a
// task's action: schtasks.exe exits with 1 on any failure of /Query, so it
// cannot tell a task that is not there from one the user may not read, or
// from a Task Scheduler that does not answer, and its listing of a task is
// text for people. The API returns the system's error and the action's
// fields.
var (
	procCoCreateInstance = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	oleaut32             = windows.NewLazySystemDLL("oleaut32.dll")
	procSysAllocString   = oleaut32.NewProc("SysAllocString")
	procSysFreeString    = oleaut32.NewProc("SysFreeString")

	clsidTaskScheduler = windows.GUID{Data1: 0x0f87369f, Data2: 0xa4e5, Data3: 0x4cfc, Data4: [8]byte{0xbd, 0x3e, 0x73, 0xe6, 0x15, 0x45, 0x72, 0xdd}}
	iidITaskService    = windows.GUID{Data1: 0x2faba4c7, Data2: 0x4da9, Data3: 0x4013, Data4: [8]byte{0x96, 0x97, 0x20, 0xcc, 0x3f, 0xd4, 0x0f, 0x85}}
	iidIExecAction     = windows.GUID{Data1: 0x4c3d624d, Data2: 0xfd6b, Data3: 0x49a3, Data4: [8]byte{0xb9, 0xb7, 0x09, 0xcb, 0x3c, 0xd3, 0xf0, 0x47}}
)

// The methods' places in the interfaces' tables, after IUnknown's three
// and IDispatch's four.
const (
	comQueryInterface           = 0
	comRelease                  = 2
	taskServiceGetFolder        = 7
	taskServiceConnect          = 10
	taskFolderGetTask           = 13
	registeredTaskGetDefinition = 19
	taskDefinitionGetActions    = 17
	actionCollectionGetCount    = 7
	actionCollectionGetItem     = 8
	actionGetType               = 9
	execActionGetPath           = 10
	execActionGetArguments      = 12
)

// taskActionExec is TASK_ACTION_EXEC, the type of an action that starts a
// program.
const taskActionExec = 0

// comObject is a COM interface pointer: its first word is its table of
// methods.
type comObject struct{ methods *[32]uintptr }

func (o *comObject) call(method int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.methods[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hresultError(hr)
}

func (o *comObject) release() { _ = o.call(comRelease) }

// hresultError is nil for a success; a failure that carries one of the
// system's errors (FACILITY_WIN32) is that error, a windows.Errno.
func hresultError(hr uintptr) error {
	switch h := uint32(hr); {
	case int32(h) >= 0:
		return nil
	case h&0xffff0000 == 0x80070000:
		return windows.Errno(h & 0xffff)
	default:
		return fmt.Errorf("HRESULT 0x%08x", h)
	}
}

// variant is an empty VARIANT (VT_EMPTY): 24 bytes on 64-bit Windows,
// where it goes by reference to a copy (x64 and arm64 pass by value
// nothing larger than 8 and 16 bytes).
type variant [3]uint64

// bstr is s as a BSTR, freed by the function returned.
func bstr(s string) (uintptr, func(), error) {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return 0, nil, err
	}
	b, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(p)))
	if b == 0 {
		return 0, nil, windows.ERROR_NOT_ENOUGH_MEMORY
	}
	return b, func() { _, _, _ = procSysFreeString.Call(b) }, nil
}

// bstrProperty is the BSTR a property's getter returns, as a string.
func (o *comObject) bstrProperty(method int) (string, error) {
	var b *uint16
	if err := o.call(method, uintptr(unsafe.Pointer(&b))); err != nil {
		return "", err
	}
	if b == nil {
		return "", nil
	}
	defer func() { _, _, _ = procSysFreeString.Call(uintptr(unsafe.Pointer(b))) }()
	return windows.UTF16PtrToString(b), nil
}

// ReadScheduledTask reads the task path (\Folder\Name) of the Task
// Scheduler that this user can see, and reports whether it is there. A
// task or folder that is not there is false with no error; any other
// failure (access denied, the Task Scheduler not answering) is the error.
func ReadScheduledTask(path string) (ScheduledTask, bool, error) {
	var none ScheduledTask
	i := strings.LastIndexByte(path, '\\')
	if i < 0 {
		return none, false, fmt.Errorf("platform: %q is not a task's full name", path)
	}
	folder, name := path[:i], path[i+1:]
	if folder == "" {
		folder = `\`
	}

	// COM belongs to the thread that starts it.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	switch err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err {
	case nil, syscall.Errno(1): // S_FALSE: already started on this thread
		defer windows.CoUninitialize()
	case syscall.Errno(windows.RPC_E_CHANGED_MODE):
		// Started by someone else in another mode: usable as it is.
	default:
		return none, false, fmt.Errorf("platform: COM: %w", err)
	}

	var svc *comObject
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTaskScheduler)), 0, windows.CLSCTX_INPROC_SERVER, uintptr(unsafe.Pointer(&iidITaskService)), uintptr(unsafe.Pointer(&svc)))
	if err := hresultError(hr); err != nil {
		return none, false, fmt.Errorf("platform: the Task Scheduler: %w", err)
	}
	defer svc.release()
	var server, user, domain, password variant
	if err := svc.call(taskServiceConnect, uintptr(unsafe.Pointer(&server)), uintptr(unsafe.Pointer(&user)), uintptr(unsafe.Pointer(&domain)), uintptr(unsafe.Pointer(&password))); err != nil {
		return none, false, fmt.Errorf("platform: connecting to the Task Scheduler: %w", err)
	}

	folderName, freeFolder, err := bstr(folder)
	if err != nil {
		return none, false, err
	}
	defer freeFolder()
	var dir *comObject
	if err := svc.call(taskServiceGetFolder, folderName, uintptr(unsafe.Pointer(&dir))); err != nil {
		if notThere(err) {
			return none, false, nil
		}
		return none, false, fmt.Errorf("platform: the Task Scheduler's folder %s: %w", folder, err)
	}
	defer dir.release()

	taskName, freeTask, err := bstr(name)
	if err != nil {
		return none, false, err
	}
	defer freeTask()
	var task *comObject
	if err := dir.call(taskFolderGetTask, taskName, uintptr(unsafe.Pointer(&task))); err != nil {
		if notThere(err) {
			return none, false, nil
		}
		return none, false, fmt.Errorf("platform: the scheduled task %s: %w", path, err)
	}
	defer task.release()
	action, err := firstAction(task)
	if err != nil {
		return none, false, fmt.Errorf("platform: the scheduled task %s: %w", path, err)
	}
	return action, true, nil
}

// firstAction is the program and the arguments of task's first action,
// task being an IRegisteredTask; empty when that action starts no program.
func firstAction(task *comObject) (ScheduledTask, error) {
	var none ScheduledTask
	var def *comObject
	if err := task.call(registeredTaskGetDefinition, uintptr(unsafe.Pointer(&def))); err != nil {
		return none, err
	}
	defer def.release()
	var list *comObject
	if err := def.call(taskDefinitionGetActions, uintptr(unsafe.Pointer(&list))); err != nil {
		return none, err
	}
	defer list.release()
	var count int32
	if err := list.call(actionCollectionGetCount, uintptr(unsafe.Pointer(&count))); err != nil || count < 1 {
		return none, err
	}
	var action *comObject
	// The collection counts from 1.
	if err := list.call(actionCollectionGetItem, 1, uintptr(unsafe.Pointer(&action))); err != nil {
		return none, err
	}
	defer action.release()
	var kind int32
	if err := action.call(actionGetType, uintptr(unsafe.Pointer(&kind))); err != nil || kind != taskActionExec {
		return none, err
	}
	var exec *comObject
	if err := action.call(comQueryInterface, uintptr(unsafe.Pointer(&iidIExecAction)), uintptr(unsafe.Pointer(&exec))); err != nil {
		return none, err
	}
	defer exec.release()
	command, err := exec.bstrProperty(execActionGetPath)
	if err != nil {
		return none, err
	}
	arguments, err := exec.bstrProperty(execActionGetArguments)
	if err != nil {
		return none, err
	}
	return ScheduledTask{Command: command, Arguments: arguments}, nil
}

// notThere: the Task Scheduler's errors of a folder or a task it does not
// have.
func notThere(err error) bool {
	return errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)
}
