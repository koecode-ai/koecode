// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package discovery

/*
#include <dns_sd.h>
#include <arpa/inet.h>
#include <stdlib.h>

extern void bonjourReply(uintptr_t handle, int32_t code, char *name);

static void registered(DNSServiceRef ref, DNSServiceFlags flags, DNSServiceErrorType code,
                       const char *name, const char *type, const char *domain, void *ctx) {
    // On failure neither the flags nor the name can be used.
    if (code != 0 || !(flags & kDNSServiceFlagsAdd)) {
        bonjourReply((uintptr_t)ctx, code, NULL);
        return;
    }
    bonjourReply((uintptr_t)ctx, 0, (char *)name);
}

static DNSServiceErrorType registerLocal(DNSServiceRef *ref, char *name, char *type,
                                         uint16_t port, uint16_t size, void *txt, uintptr_t handle) {
    return DNSServiceRegister(ref, 0, kDNSServiceInterfaceIndexAny, name, type, "local.", NULL,
                              htons(port), size, txt, registered, (void *)handle);
}
*/
import "C"

import (
	"context"
	"os"
	"runtime/cgo"
	"unsafe"

	"golang.org/x/sys/unix"
)

type bonjourRegistration struct {
	fd         int
	process    func() int32
	deallocate func()
}

type bonjourBackend func(name, service string, port uint16, txt []byte, reply func(int32, string)) (bonjourRegistration, int32)

func newBackend() Backend { return bonjourBackend(registerBonjour) }

//export bonjourReply
func bonjourReply(handle C.uintptr_t, code C.int32_t, name *C.char) {
	reply := cgo.Handle(handle).Value().(func(int32, string))
	reply(int32(code), C.GoString(name))
}

func registerBonjour(name, service string, port uint16, txt []byte, reply func(int32, string)) (bonjourRegistration, int32) {
	label, kind := C.CString(name), C.CString(service)
	defer C.free(unsafe.Pointer(label))
	defer C.free(unsafe.Pointer(kind))
	handle := cgo.NewHandle(reply)
	var ref C.DNSServiceRef
	code := C.registerLocal(&ref, label, kind, C.uint16_t(port), C.uint16_t(len(txt)), unsafe.Pointer(&txt[0]), C.uintptr_t(handle))
	if code != 0 {
		handle.Delete()
		return bonjourRegistration{}, int32(code)
	}
	return bonjourRegistration{
		fd:      int(C.DNSServiceRefSockFD(ref)),
		process: func() int32 { return int32(C.DNSServiceProcessResult(ref)) },
		deallocate: func() {
			C.DNSServiceRefDeallocate(ref)
			handle.Delete()
		},
	}, 0
}

func bonjourFailure(code int32) State {
	switch code {
	case C.kDNSServiceErr_PolicyDenied:
		return Denied
	case C.kDNSServiceErr_NameConflict:
		return Conflict
	default:
		return Unavailable
	}
}

func (register bonjourBackend) Run(ctx context.Context, req Request, _ <-chan struct{}, confirmed func(string)) State {
	if ctx.Err() != nil {
		return Off
	}
	// ProcessResult calls back synchronously. Wake poll on cancellation so
	// only this goroutine touches the ref, even during a late confirmation.
	reader, writer, err := os.Pipe()
	if err != nil {
		return Unavailable
	}
	defer reader.Close()
	stop := context.AfterFunc(ctx, func() { writer.Close() })
	defer func() {
		if stop() {
			writer.Close()
		}
	}()

	var failure State
	txt := append([]byte{byte(len(req.TXT))}, req.TXT...)
	reg, code := register(req.Name, req.Service, req.Port, txt, func(code int32, name string) {
		if code != 0 || name == "" {
			failure = bonjourFailure(code)
		} else if failure == "" && ctx.Err() == nil {
			confirmed(name)
		}
	})
	if code != 0 {
		return bonjourFailure(code)
	}
	defer reg.deallocate()
	if reg.fd < 0 {
		return Unavailable
	}
	fds := []unix.PollFd{
		{Fd: int32(reg.fd), Events: unix.POLLIN},
		{Fd: int32(reader.Fd()), Events: unix.POLLIN},
	}
	for ctx.Err() == nil {
		_, err := unix.Poll(fds, -1)
		if ctx.Err() != nil {
			return Off
		}
		if err == unix.EINTR {
			continue
		}
		if err != nil || fds[0].Revents&unix.POLLIN == 0 {
			return Unavailable
		}
		code := reg.process()
		if failure != "" {
			return failure
		}
		if code != 0 {
			return bonjourFailure(code)
		}
	}
	return Off
}
