// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows"

// The kernel32 functions the engine calls that golang.org/x/sys/windows
// does not declare.
var (
	kernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	procGetSystemPowerStatus    = kernel32.NewProc("GetSystemPowerStatus")
	procSetThreadExecutionState = kernel32.NewProc("SetThreadExecutionState")
	procWaitNamedPipeW          = kernel32.NewProc("WaitNamedPipeW")
	procGetProcessHandleCount   = kernel32.NewProc("GetProcessHandleCount")
	procAttachConsole           = kernel32.NewProc("AttachConsole")
	procFreeConsole             = kernel32.NewProc("FreeConsole")
	procGetConsoleProcessList   = kernel32.NewProc("GetConsoleProcessList")
)
