// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package discovery

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

// Keep the fake descriptor readable until the scripted replies are exhausted.
func bonjourPipe(t *testing.T, replies int) *os.File {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	if _, err := w.Write(make([]byte, replies)); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestBonjourTXTAndConfirmedName(t *testing.T) {
	r := bonjourPipe(t, 2)
	var releases int
	names := []string{"Studio (2)", "Studio (3)"}
	backend := bonjourBackend(func(name, service string, port uint16, txt []byte, reply func(int32, string)) (bonjourRegistration, int32) {
		if name != "Studio" || service != "_koecode._tcp" || port != 4422 || string(txt) != "\x03v=1" {
			t.Errorf("unexpected record %q %q %d %q", name, service, port, txt)
		}
		return bonjourRegistration{
			fd: int(r.Fd()),
			process: func() int32 {
				if _, err := r.Read(make([]byte, 1)); err != nil {
					t.Error(err)
					return -1
				}
				reply(0, names[0])
				names = names[1:]
				return 0
			},
			deallocate: func() { releases++ },
		}, 0
	})
	c := New(backend)
	c.Reconcile(eligible)
	deadline := time.After(5 * time.Second)
	for c.Status() != (Status{Announced, "Studio (3)"}) {
		select {
		case <-c.Changed():
		case <-deadline:
			t.Fatalf("last status %+v", c.Status())
		}
	}
	c.Close()
	if releases != 1 {
		t.Fatalf("deallocated %d times", releases)
	}
}

func TestBonjourLateConfirmation(t *testing.T) {
	r := bonjourPipe(t, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var events []string
	backend := bonjourBackend(func(_, _ string, _ uint16, _ []byte, reply func(int32, string)) (bonjourRegistration, int32) {
		return bonjourRegistration{
			fd: int(r.Fd()),
			process: func() int32 {
				cancel()
				reply(0, "Late")
				events = append(events, "returned")
				return 0
			},
			deallocate: func() { events = append(events, "released") },
		}, 0
	})
	backend.Run(ctx, Request{}, nil, func(name string) { events = append(events, name) })
	if !slices.Equal(events, []string{"returned", "released"}) {
		t.Fatalf("callback and cleanup order %v", events)
	}
}

func TestBonjourFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int32
		want State
	}{
		{"PolicyDenied", -65570, Denied},
		{"NameConflict", -65548, Conflict},
		{"ServiceNotRunning", -65563, Unavailable},
		{"Removed", 0, Unavailable},
	} {
		for _, stage := range []string{"register", "callback", "process"} {
			if tc.code == 0 && stage != "callback" {
				continue
			}
			t.Run(tc.name+"/"+stage, func(t *testing.T) {
				r := bonjourPipe(t, 1)
				releases, wantReleases := 0, 1
				backend := bonjourBackend(func(_, _ string, _ uint16, _ []byte, reply func(int32, string)) (bonjourRegistration, int32) {
					if stage == "register" {
						wantReleases = 0
						return bonjourRegistration{}, tc.code
					}
					return bonjourRegistration{
						fd: int(r.Fd()),
						process: func() int32 {
							if stage == "process" {
								return tc.code
							}
							reply(tc.code, "")
							return 0
						},
						deallocate: func() { releases++ },
					}, 0
				})
				got := backend.Run(t.Context(), Request{}, nil, func(string) { t.Error("unexpected success") })
				if got != tc.want || releases != wantReleases {
					t.Fatalf("got %s and %d releases, want %s and %d", got, releases, tc.want, wantReleases)
				}
			})
		}
	}
}
