// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

var windowsRequest = Request{Name: "Taller", Service: "_koecode._tcp", Port: 4321, TXT: "v=1"}

func TestWindowsMissingProcedure(t *testing.T) {
	// Only look up symbols. Never call a real registration procedure.
	dll := windows.NewLazySystemDLL("dnsapi.dll")
	b := loadDNS(func(name string) *windows.LazyProc {
		if name == "DnsServiceFreeInstance" {
			name = "MissingProcedureForTest"
		}
		return dll.NewProc(name)
	})
	if _, ok := b.(unsupportedBackend); !ok {
		t.Fatal("accepted incomplete DNS API")
	}
}

// Exercise the actual stdcall trampoline without going through dnsapi.
func completeDNS(r *dnsRequest, status syscall.Errno, i *dnsInstance) {
	syscall.SyscallN(r.callback, uintptr(status), uintptr(unsafe.Pointer(r.context)), uintptr(unsafe.Pointer(i)))
}

func TestWindowsDnsServiceFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   syscall.Errno
		want  State
		async bool
	}{
		{"conflict", windows.DNS_ERROR_RECORD_ALREADY_EXISTS, Conflict, true},
		{"duplicate", windows.ERROR_DUP_NAME, Conflict, false},
		{"denied", windows.ERROR_ACCESS_DENIED, Denied, true},
		{"unavailable", windows.ERROR_NOT_SUPPORTED, Unavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copy := new(dnsInstance)
			freed := 0
			b := windowsBackend{
				register: func(r *dnsRequest, _ *dnsCancel) syscall.Errno {
					if !tc.async {
						return tc.err
					}
					completeDNS(r, tc.err, copy)
					return windows.DNS_REQUEST_PENDING
				},
				free: func(i *dnsInstance) {
					if i != copy {
						t.Error("wrong instance freed")
					}
					freed++
				},
			}
			if got := b.Run(t.Context(), windowsRequest, nil, func(string) { t.Fatal("unexpected confirmation") }); got != tc.want || (tc.async && freed != 1) || (!tc.async && freed != 0) {
				t.Fatalf("got %s, freed %d", got, freed)
			}
		})
	}
}

func TestWindowsDnsServiceTXTAndWithdrawal(t *testing.T) {
	for _, mode := range []string{"confirmed", "late", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			registered := make(chan *dnsRequest, 1)
			cancelled := make(chan *dnsCancel, 1)
			withdrawn := make(chan *dnsRequest, 1)
			confirmed := make(chan string, 1)
			freed := make(chan *dnsInstance, 2)
			done := make(chan State, 1)
			var handle *dnsCancel
			b := windowsBackend{
				register: func(r *dnsRequest, c *dnsCancel) syscall.Errno {
					handle = c
					registered <- r
					return windows.DNS_REQUEST_PENDING
				},
				cancel:   func(c *dnsCancel) { cancelled <- c },
				withdraw: func(r *dnsRequest) syscall.Errno { withdrawn <- r; return windows.DNS_REQUEST_PENDING },
				free:     func(i *dnsInstance) { freed <- i },
			}
			go func() { done <- b.Run(ctx, windowsRequest, nil, func(name string) { confirmed <- name }) }()
			r := <-registered
			runtime.GC()
			i := r.instance
			str := windows.UTF16PtrToString
			host, _ := os.Hostname()
			if r.version != 1 || r.index != 0 || r.unicast != 0 || str(i.name) != "Taller._koecode._tcp.local" || str(i.host) != host+".local" || i.port != 4321 {
				t.Fatalf("unexpected service %q on %q:%d", str(i.name), str(i.host), i.port)
			}
			if i.count != 1 || str(*i.keys) != "v" || str(*i.values) != "1" {
				t.Fatal("expected exactly v=1")
			}
			if mode != "confirmed" {
				cancel()
				if <-cancelled != handle {
					t.Fatal("incorrect cancellation handle")
				}
				runtime.GC()
			}
			if mode == "cancelled" {
				completeDNS(r, windows.ERROR_CANCELLED, nil)
				<-done
				if len(withdrawn)+len(freed)+len(confirmed) != 0 {
					t.Fatal("unexpected activity after cancellation")
				}
				return
			}
			name, _ := windows.UTF16PtrFromString("Taller (2)._koecode._tcp.local.")
			actual := &dnsInstance{name: name}
			completeDNS(r, 0, actual)
			if mode == "confirmed" {
				if got := <-confirmed; got != "Taller (2)" {
					t.Fatalf("confirmed %q", got)
				}
				cancel()
			}
			removal := <-withdrawn
			runtime.GC()
			if removal.instance != actual || len(confirmed)+len(freed)+len(done)+len(cancelled) != 0 {
				t.Fatal("invalid withdrawal or premature release")
			}
			removed := new(dnsInstance)
			completeDNS(removal, 0, removed)
			if state := <-done; state != Off || len(freed) != 2 || <-freed != removed || <-freed != actual {
				t.Fatalf("state %s or incorrect instance ownership", state)
			}
		})
	}
}
