// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// CopyKey keeps processed input for Ctrl+C and enables virtual terminal
// output for OSC 52. Read input records so mouse and resize events cannot
// block a character read while the command waits for the engine.
func CopyKey(in, out int) (func() bool, func() error) {
	h, w := windows.Handle(in), windows.Handle(out)
	var input, output uint32
	if windows.GetConsoleMode(h, &input) != nil || windows.GetConsoleMode(w, &output) != nil {
		return nil, nil
	}
	if windows.SetConsoleMode(w, output|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) != nil {
		return nil, nil
	}
	if windows.SetConsoleMode(h, input&^(windows.ENABLE_LINE_INPUT|windows.ENABLE_ECHO_INPUT)) != nil {
		windows.SetConsoleMode(w, output)
		return nil, nil
	}
	read := windows.NewLazySystemDLL("kernel32.dll").NewProc("ReadConsoleInputW")
	return func() bool {
			var count uint32
			if windows.GetNumberOfConsoleInputEvents(h, &count) != nil || count == 0 {
				return false
			}
			// INPUT_RECORD with its union interpreted as KEY_EVENT_RECORD.
			var records [64]struct {
				kind, padding               uint16
				down                        int32
				repeat, virtual, scan, char uint16
				state                       uint32
			}
			var n uint32
			read.Call(uintptr(h), uintptr(unsafe.Pointer(&records[0])), uintptr(min(count, 64)), uintptr(unsafe.Pointer(&n)))
			for _, r := range records[:n] {
				if r.kind == 1 && r.down != 0 && r.char == 'c' {
					return true
				}
			}
			return false
		}, func() error {
			defer windows.SetConsoleMode(w, output)
			return windows.SetConsoleMode(h, input)
		}
}
