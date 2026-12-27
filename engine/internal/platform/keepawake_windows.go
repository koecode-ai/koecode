// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "runtime"

// SetThreadExecutionState's flags.
const (
	esSystemRequired = 0x00000001
	esContinuous     = 0x80000000
)

// systemHold is Windows' way to keep the machine awake: no process, but
// SetThreadExecutionState(ES_SYSTEM_REQUIRED|ES_CONTINUOUS), which keeps
// the machine from sleeping when idle for as long as the thread that
// called it keeps that state. The hold has a thread of its own, locked to
// its goroutine; releasing it clears the state, and so would the thread's
// end if the engine died.
func systemHold() func() (release func(), err error) {
	return func() (func(), error) {
		started := make(chan error, 1)
		stop := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			if r, _, err := procSetThreadExecutionState.Call(esSystemRequired | esContinuous); r == 0 {
				started <- err
				return
			}
			started <- nil
			<-stop
			_, _, _ = procSetThreadExecutionState.Call(esContinuous)
		}()
		if err := <-started; err != nil {
			<-done
			return nil, err
		}
		return func() { close(stop); <-done }, nil
	}
}
