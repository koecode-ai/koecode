// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"os"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Layouts from windns.h. A single property needs one pointer per array.
type dnsInstance struct {
	name, host             *uint16
	ipv4, ipv6             uintptr
	port, priority, weight uint16
	count                  uint32
	keys, values           **uint16
	index                  uint32
}

type dnsRequest struct {
	version, index uint32
	instance       *dnsInstance
	callback       uintptr
	context        *chan dnsResult
	credentials    uintptr
	unicast        int32
}

type dnsCancel struct{ reserved uintptr }

type dnsResult struct {
	status   syscall.Errno
	instance *dnsInstance
}

// NewCallback allocates a permanent thunk. Share it across all windows.
// Both operations complete once and can call back before the syscall returns.
var dnsCallback = windows.NewCallback(func(status uint32, result *chan dnsResult, instance *dnsInstance) uintptr {
	*result <- dnsResult{syscall.Errno(status), instance}
	return 0
})

type windowsBackend struct {
	register func(*dnsRequest, *dnsCancel) syscall.Errno
	cancel   func(*dnsCancel)
	withdraw func(*dnsRequest) syscall.Errno
	free     func(*dnsInstance)
}

func newBackend() Backend {
	return loadDNS(windows.NewLazySystemDLL("dnsapi.dll").NewProc)
}

func loadDNS(proc func(string) *windows.LazyProc) Backend {
	register := proc("DnsServiceRegister")
	cancel := proc("DnsServiceRegisterCancel")
	withdraw := proc("DnsServiceDeRegister")
	free := proc("DnsServiceFreeInstance")
	// Resolve all four before registering. LazyProc.Call panics on missing exports.
	for _, p := range []*windows.LazyProc{register, cancel, withdraw, free} {
		if p.Find() != nil {
			return unsupportedBackend{}
		}
	}
	return windowsBackend{
		register: func(r *dnsRequest, c *dnsCancel) syscall.Errno {
			status, _, _ := register.Call(uintptr(unsafe.Pointer(r)), uintptr(unsafe.Pointer(c)))
			return syscall.Errno(status)
		},
		cancel: func(c *dnsCancel) { cancel.Call(uintptr(unsafe.Pointer(c))) },
		withdraw: func(r *dnsRequest) syscall.Errno {
			status, _, _ := withdraw.Call(uintptr(unsafe.Pointer(r)), 0)
			return syscall.Errno(status)
		},
		free: func(i *dnsInstance) { free.Call(uintptr(unsafe.Pointer(i))) },
	}
}

func dnsFailure(status syscall.Errno) State {
	switch status {
	case windows.ERROR_DUP_NAME, windows.ERROR_ALREADY_EXISTS, windows.DNS_ERROR_RECORD_ALREADY_EXISTS,
		windows.DNS_ERROR_RCODE_YXDOMAIN, windows.DNS_ERROR_RCODE_YXRRSET:
		return Conflict
	case windows.ERROR_ACCESS_DENIED, windows.ERROR_ACCESS_DISABLED_BY_POLICY:
		return Denied
	default:
		return Unavailable
	}
}

func (b windowsBackend) Run(ctx context.Context, req Request, _ <-chan struct{}, confirmed func(string)) State {
	host, err := os.Hostname()
	key, value, ok := strings.Cut(req.TXT, "=")
	if err != nil || host == "" || !ok || key == "" || value == "" || ctx.Err() != nil {
		return Unavailable
	}

	// Windows may retain the request, its nested pointers and cancellation
	// handle beyond the syscall. Pin them through the last completion.
	var pins runtime.Pinner
	defer pins.Unpin()
	suffix := "." + req.Service + ".local"
	name, err := windows.UTF16PtrFromString(req.Name + suffix)
	if err != nil {
		return Unavailable
	}
	target, err := windows.UTF16PtrFromString(host + ".local")
	if err != nil {
		return Unavailable
	}
	k, err := windows.UTF16PtrFromString(key)
	if err != nil {
		return Unavailable
	}
	v, err := windows.UTF16PtrFromString(value)
	if err != nil {
		return Unavailable
	}
	instance := &dnsInstance{name: name, host: target, port: req.Port, count: 1, keys: &k, values: &v}
	results := make(chan dnsResult, 1)
	r := &dnsRequest{version: 1, instance: instance, callback: dnsCallback, context: &results}
	cancel := new(dnsCancel)
	for _, p := range []any{name, target, k, v, &k, &v, instance, &results, r, cancel} {
		pins.Pin(p)
	}

	if status := b.register(r, cancel); status != windows.DNS_REQUEST_PENDING {
		return dnsFailure(status)
	}
	var result dnsResult
	select {
	case result = <-results:
	case <-ctx.Done():
		// Cancellation can lose the race to registration. Only the callback
		// tells us whether we now own a service that must be withdrawn.
		b.cancel(cancel)
		result = <-results
	}
	if result.instance != nil {
		defer b.free(result.instance)
	}
	if result.status != 0 {
		return dnsFailure(result.status)
	}

	actual := req.Name
	if result.instance != nil {
		// Use the system's copy for withdrawal, including any rename.
		r.instance = result.instance
		if result.instance.name != nil {
			fqdn := strings.TrimSuffix(windows.UTF16PtrToString(result.instance.name), ".")
			if len(fqdn) > len(suffix) && strings.EqualFold(fqdn[len(fqdn)-len(suffix):], suffix) {
				actual = fqdn[:len(fqdn)-len(suffix)]
			}
		}
	}
	if ctx.Err() == nil {
		confirmed(actual)
	}
	<-ctx.Done()

	if status := b.withdraw(r); status != windows.DNS_REQUEST_PENDING {
		return dnsFailure(status)
	}
	removed := <-results
	if removed.instance != nil {
		b.free(removed.instance)
	}
	if removed.status != 0 {
		return dnsFailure(removed.status)
	}
	return Off
}
