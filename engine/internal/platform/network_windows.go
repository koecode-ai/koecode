// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && !386

package platform

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// networkWatched: this build watches the system's network.
const networkWatched = true

// The IP Helper's connectivity hint, from Windows 10 2004 on.
var (
	procGetNetworkConnectivityHint          = iphlpapi.NewProc("GetNetworkConnectivityHint")
	procNotifyNetworkConnectivityHintChange = iphlpapi.NewProc("NotifyNetworkConnectivityHintChange")
	iphlpapi                                = windows.NewLazySystemDLL("iphlpapi.dll")
)

// nlNetworkConnectivityHint is NL_NETWORK_CONNECTIVITY_HINT.
type nlNetworkConnectivityHint struct {
	ConnectivityLevel    uint32
	ConnectivityCost     uint32
	ApproachingDataLimit byte
	OverDataLimit        byte
	Roaming              byte
	_                    byte
}

// Windows frees no callback. Share one per signature and find each watch
// by the context it registered.
var (
	hintCallbackOnce sync.Once
	hintCallback     uintptr
	addressCallback  uintptr
	hintWatches      sync.Map // uintptr → *windowsNetwork
	hintNextWatch    atomic.Uintptr
)

// windowsNetwork reads the connectivity hint at once and again after each
// change Windows tells.
type windowsNetwork struct {
	report     func(NetState, string)
	log        *slog.Logger
	poke       chan struct{}
	invalidate func()
}

// onConnectivityHint is the PNETWORK_CONNECTIVITY_HINT_CHANGE_CALLBACK. It
// does not read the hint it is given, whose passing differs by
// architecture (by reference on amd64, in registers on arm64): it wakes
// the watch, which asks for the hint again.
func onConnectivityHint(watch, _ uintptr) uintptr {
	if w, ok := hintWatches.Load(watch); ok {
		monitor := w.(*windowsNetwork)
		monitor.invalidate()
		select {
		case monitor.poke <- struct{}{}:
		default:
		}
	}
	return 0
}

// readConnectivityHint is GetNetworkConnectivityHint's level.
func readConnectivityHint() (uint32, error) {
	var h nlNetworkConnectivityHint
	if r, _, _ := procGetNetworkConnectivityHint.Call(uintptr(unsafe.Pointer(&h))); r != 0 {
		return 0, syscall.Errno(r)
	}
	return h.ConnectivityLevel, nil
}

// Both IP Helper callbacks receive the watch ID, a row and a change type.
func onAddressChange(watch, _, _ uintptr) uintptr {
	if w, ok := hintWatches.Load(watch); ok {
		w.(*windowsNetwork).invalidate()
	}
	return 0
}

func watchNetwork(report func(NetState, string), invalidate func(), log *slog.Logger) (stop func()) {
	hintCallbackOnce.Do(func() {
		hintCallback = windows.NewCallback(onConnectivityHint)
		addressCallback = windows.NewCallback(onAddressChange)
	})
	w := &windowsNetwork{report: report, invalidate: invalidate, log: log, poke: make(chan struct{}, 1)}
	id := hintNextWatch.Add(1)
	hintWatches.Store(id, w)
	// Pass the same integer context as the hint watch, never a Go pointer.
	var handles []windows.Handle
	for _, name := range []string{"NotifyUnicastIpAddressChange", "NotifyIpInterfaceChange"} {
		var handle windows.Handle
		if r, _, _ := iphlpapi.NewProc(name).Call(windows.AF_UNSPEC, addressCallback, id, 0, uintptr(unsafe.Pointer(&handle))); r != 0 {
			log.Warn("network: no IP Helper notifications", "source", name, "err", syscall.Errno(r))
			continue
		}
		handles = append(handles, handle)
	}
	stopNames := watchComputerNames(invalidate, log)
	stopHint := w.watchHint(id)
	return func() {
		hintWatches.Delete(id)
		for _, handle := range handles {
			if err := windows.CancelMibChangeNotify2(handle); err != nil {
				log.Debug("network: IP Helper notification not cancelled", "err", err)
			}
		}
		stopNames()
		stopHint()
	}
}

// Windows before 10 2004 still has address notifications without hints.
func (w *windowsNetwork) watchHint(id uintptr) func() {
	log := w.log
	if procGetNetworkConnectivityHint.Find() != nil || procNotifyNetworkConnectivityHintChange.Find() != nil {
		log.Warn("network: no connectivity hint in this Windows, the network stays unknown")
		return func() {}
	}
	var handle windows.Handle
	if r, _, _ := procNotifyNetworkConnectivityHintChange.Call(hintCallback, id, 0, uintptr(unsafe.Pointer(&handle))); r != 0 {
		log.Warn("network: the connectivity hint is not followed, the network stays unknown", "err", syscall.Errno(r))
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.run(ctx)
	}()
	return func() {
		// It returns once no callback runs.
		if err := windows.CancelMibChangeNotify2(handle); err != nil {
			log.Debug("network: the connectivity hint's notification not cancelled", "err", err)
		}
		cancel()
		select {
		case <-done:
		case <-time.After(netStopWait):
			log.Warn("network: the watch did not end")
		}
	}
}

// run reads the hint at once, and again after each burst of changes.
func (w *windowsNetwork) run(ctx context.Context) {
	for {
		if level, err := readConnectivityHint(); err != nil {
			w.log.Debug("network: the connectivity hint was not read", "err", err)
		} else {
			w.report(ConnectivityHintState(level), "connectivity hint")
		}
		select {
		case <-ctx.Done():
			return
		case <-w.poke:
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(netCoalesce):
		}
		select {
		case <-w.poke:
		default:
		}
	}
}

// Watch both the active/configured computer names and the DNS hostname.
// One auto-reset event per key keeps each single-shot registration distinct.
func watchComputerNames(invalidate func(), log *slog.Logger) func() {
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		log.Warn("network: no computer name watch", "err", err)
		return func() {}
	}
	var wg sync.WaitGroup
	for _, path := range []string{
		"SYSTEM\\CurrentControlSet\\Control\\ComputerName",
		"SYSTEM\\CurrentControlSet\\Services\\Tcpip\\Parameters",
	} {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.NOTIFY)
		if err != nil {
			log.Warn("network: no computer name key", "err", err)
			continue
		}
		event, err := windows.CreateEvent(nil, 0, 0, nil)
		if err != nil {
			key.Close()
			log.Warn("network: no computer name event", "err", err)
			continue
		}
		arm := func() bool {
			const filter = windows.REG_NOTIFY_CHANGE_LAST_SET | windows.REG_NOTIFY_THREAD_AGNOSTIC
			if err := windows.RegNotifyChangeKeyValue(windows.Handle(key), true, filter, event, true); err != nil {
				log.Warn("network: no computer name notifications", "err", err)
				return false
			}
			return true
		}
		armed := arm()
		wg.Go(func() {
			defer windows.CloseHandle(event)
			defer key.Close()
			for armed {
				index, err := windows.WaitForMultipleObjects([]windows.Handle{stop, event}, false, windows.INFINITE)
				if err != nil || index != windows.WAIT_OBJECT_0+1 {
					return
				}
				armed = arm()
				invalidate()
			}
		})
	}
	return func() {
		windows.SetEvent(stop)
		wg.Wait()
		windows.CloseHandle(stop)
	}
}
