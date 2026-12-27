// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"log/slog"
	"net"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/brutella/dnssd"
	"github.com/godbus/dbus/v5"
	"github.com/miekg/dns"
)

var linuxRequest = Request{Name: "Desk (2)", Port: 3333, Service: "_koecode._tcp", TXT: "v=1"}

type fakeBus struct {
	owner, activatable, closed bool
	methods                    []string
	service                    []any
	fail                       error
	state                      int32
	onCommit                   func()
}

func (b *fakeBus) Close() error { b.closed = true; return nil }
func (b *fakeBus) watch(_ context.Context, path dbus.ObjectPath) (<-chan *dbus.Signal, error) {
	ch := make(chan *dbus.Signal, 1)
	ch <- &dbus.Signal{Name: group + ".StateChanged", Path: path, Body: []any{b.state, ""}}
	return ch, nil
}

func (b *fakeBus) call(_ context.Context, _ dbus.ObjectPath, method string, args ...any) *dbus.Call {
	b.methods = append(b.methods, method)
	switch method {
	case dbusName + ".NameHasOwner":
		return &dbus.Call{Body: []any{b.owner}}
	case dbusName + ".ListActivatableNames":
		names := []string{"other"}
		if b.activatable {
			names = append(names, avahi)
		}
		return &dbus.Call{Body: []any{names}}
	case avahi + ".Server.EntryGroupNew":
		return &dbus.Call{Body: []any{dbus.ObjectPath("/group")}}
	case group + ".AddService":
		b.service = args
		return &dbus.Call{Err: b.fail}
	case group + ".Commit":
		if b.onCommit != nil {
			b.onCommit()
		}
	}
	return &dbus.Call{}
}

func TestLinuxBackendSelectionAndTXT(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		owner, activatable, absent, own bool
	}{
		{"present", true, false, false, false},
		{"activatable", false, true, false, false},
		{"absent", false, false, false, true},
		{"no_bus", false, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			bus := &fakeBus{owner: tc.owner, activatable: tc.activatable, state: 2}
			var log strings.Builder
			b := NewBackendWithLogger(slog.New(slog.NewTextHandler(&log, nil))).(*linuxBackend)
			b.connect = func() (systemBus, error) {
				if tc.absent {
					return nil, os.ErrNotExist
				}
				return bus, nil
			}
			own := false
			b.own = localResponder{func() []string { return []string{"lan"} }, func(_ context.Context, s dnssd.Service, _ <-chan struct{}, confirmed func(string)) State {
				own = true
				if s.Name != "Desk (2)" || s.Port != 3333 || s.Type != "_koecode._tcp" || !slices.Equal(dnssd.TXT(s).Txt, []string{"v=1"}) {
					t.Fatalf("service %+v", s)
				}
				confirmed(s.Name)
				return Off
			}}
			name := ""
			b.Run(ctx, linuxRequest, nil, func(n string) { name = n; cancel() })
			if name != "Desk (2)" || own != tc.own || own != (bus.service == nil) || bus.closed == tc.absent || strings.Contains(log.String(), "brutella") != own {
				t.Fatalf("name=%q own=%v bus=%+v log=%s", name, own, bus, log.String())
			}
			if !tc.absent && !tc.owner && !slices.Contains(bus.methods, dbusName+".ListActivatableNames") {
				t.Fatal("missing activation check")
			}
			if !own {
				want := []any{int32(-1), int32(-1), uint32(32), "Desk (2)", "_koecode._tcp", "", "", uint16(3333), [][]byte{[]byte("v=1")}}
				if !reflect.DeepEqual(bus.service, want) || !slices.Equal(bus.methods[len(bus.methods)-3:], []string{group + ".Commit", group + ".Reset", group + ".Free"}) {
					t.Fatalf("%+v", bus)
				}
			}
		})
	}
}

func TestAvahiFailureAndLateClose(t *testing.T) {
	for _, tc := range []struct {
		name, fail string
		state      int32
		want       State
	}{
		{"collision", "", 3, Conflict},
		{"local_collision", avahi + ".CollisionError", 0, Conflict},
		{"denied", dbusName + ".Error.AccessDenied", 0, Denied},
		{"policy", avahi + ".NotPermittedError", 0, Denied},
		{"failed", "", 4, Unavailable},
		{"late", "", 2, Off},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			bus := &fakeBus{owner: true, state: tc.state}
			if tc.fail != "" {
				bus.fail = dbus.Error{Name: tc.fail}
			}
			if tc.name == "late" {
				bus.onCommit = cancel
			}
			b := linuxBackend{connect: func() (systemBus, error) { return bus, nil }, log: slog.Default()} // nil responder must never run
			got := b.Run(ctx, linuxRequest, nil, func(string) { t.Error("unexpected confirmation") })
			if got != tc.want || !bus.closed || !slices.Equal(bus.methods[len(bus.methods)-2:], []string{group + ".Reset", group + ".Free"}) {
				t.Fatalf("%s %+v", got, bus)
			}
		})
	}
}

func TestResponderInterfaces(t *testing.T) {
	const active = net.FlagMulticast | net.FlagRunning | net.FlagUp
	var links []net.Interface
	for _, name := range []string{"enp1s0", "wlan0", "docker0", "veth0", "br0", "tailscale0", "wg0", "utun0", "renamed"} {
		links = append(links, net.Interface{Name: name, Flags: active})
	}
	for _, flags := range []net.Flags{active | net.FlagLoopback, active | net.FlagPointToPoint, active &^ net.FlagMulticast, active &^ net.FlagUp, active &^ net.FlagRunning} {
		links = append(links, net.Interface{Name: "bad", Flags: flags})
	}
	names := filterLAN(links, func(name string) bool { return name == "enp1s0" || name == "wlan0" || name == "bad" })
	if !slices.Equal(names, []string{"enp1s0", "wlan0"}) {
		t.Fatal(names)
	}
}

type fakeSocket struct {
	net.PacketConn
	writes []dns.Msg
}

func (f *fakeSocket) WriteTo(buf []byte, _ net.Addr) (int, error) {
	var m dns.Msg
	if err := m.Unpack(buf); err != nil {
		return 0, err
	}
	f.writes = append(f.writes, m)
	return len(buf), nil
}
func (f *fakeSocket) SetWriteDeadline(time.Time) error { return nil }

func TestResponderRefreshAndGoodbye(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	network := make(chan struct{}, 1)
	names := []string{"eth0", "wlan0"}
	var seen []string
	l := localResponder{func() []string { return names[:1] }, func(ctx context.Context, s dnssd.Service, network <-chan struct{}, confirmed func(string)) State {
		if !slices.Equal(s.Ifaces, names[:1]) {
			t.Fatal(s.Ifaces)
		}
		name := names[0]
		names = names[1:]
		s.Name = "Desk (3)"
		s.IPs = []net.IP{net.IPv4(192, 0, 2, 1)}
		f := new(fakeSocket)
		link := &mdnsLink{f, nil, records(s, &net.Interface{Name: name})}
		state := serveRecords(ctx, s, network, confirmed, []*mdnsLink{link}, nil)
		if len(f.writes) != 2 || f.writes[0].Answer[0].Header().Ttl == 0 {
			t.Fatal(f.writes)
		}
		for _, rr := range f.writes[1].Answer {
			if rr.Header().Ttl != 0 {
				t.Fatal(rr)
			}
		}
		return state
	}}
	l.Run(ctx, linuxRequest, network, func(name string) {
		seen = append(seen, name)
		if len(names) == 0 {
			cancel()
		} else {
			network <- struct{}{}
		}
	})
	if !slices.Equal(seen, []string{"Desk (3)", "Desk (3)"}) {
		t.Fatal(seen)
	}
	empty := localResponder{interfaces: func() []string { return nil }}
	if empty.Run(t.Context(), linuxRequest, nil, nil) != waitForLAN {
		t.Fatal("empty filter")
	}
}

func TestResponderNetworkRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var names []string
		l := localResponder{func() []string { return names }, func(ctx context.Context, s dnssd.Service, network <-chan struct{}, confirmed func(string)) State {
			confirmed(s.Name)
			select {
			case <-ctx.Done():
				return Off
			case <-network:
				return Starting
			}
		}}
		c := New(l)
		defer c.Close()
		c.Reconcile(eligible)
		for _, want := range []State{Unavailable, Announced, Unavailable, Announced} {
			synctest.Wait()
			if got := c.Status().State; got != want {
				t.Fatalf("got %s want %s", got, want)
			}
			if names == nil {
				names = []string{"lan"}
			} else {
				names = nil
			}
			c.NetworkChanged()
		}
	})
}

func TestResponderQueriesAndCollision(t *testing.T) {
	s, err := dnssd.NewService(dnssd.Config{Name: "Desk", Type: linuxRequest.Service, Port: 3333, Host: "desk", Text: map[string]string{"v": "1"}, IPs: []net.IP{net.IPv4(192, 0, 2, 1)}})
	if err != nil {
		t.Fatal(err)
	}
	f := new(fakeSocket)
	link := &mdnsLink{f, nil, records(s, &net.Interface{Name: "lan"})}
	packets := make(chan mdnsPacket, 3)
	packets <- mdnsPacket{link, new(dns.Msg).SetQuestion("_other._tcp.local.", dns.TypePTR)}
	packets <- mdnsPacket{link, new(dns.Msg).SetQuestion("_koecode._tcp.local.", dns.TypePTR)}
	other := dnssd.SRV(s)
	other.Port++
	packets <- mdnsPacket{link, &dns.Msg{MsgHdr: dns.MsgHdr{Response: true}, Extra: []dns.RR{other}}}
	state := serveRecords(t.Context(), s, nil, func(string) {}, []*mdnsLink{link}, packets)
	if state != Conflict || len(f.writes) != 3 || !slices.Equal(f.writes[1].Answer[2].(*dns.TXT).Txt, []string{"v=1"}) || f.writes[2].Answer[0].Header().Ttl != 0 {
		t.Fatalf("state=%s writes=%v", state, f.writes)
	}
}
