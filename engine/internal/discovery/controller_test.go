// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
)

type fakeRegistration struct {
	req       Request
	network   <-chan struct{}
	confirm   func(string)
	fail      chan State
	canceled  bool
	withdrawn bool
}

type fakeBackend struct {
	calls []*fakeRegistration
	late  chan string
}

func (b *fakeBackend) Run(ctx context.Context, req Request, network <-chan struct{}, confirm func(string)) State {
	r := &fakeRegistration{req: req, network: network, confirm: confirm, fail: make(chan State)}
	b.calls = append(b.calls, r)
	defer func() { r.withdrawn = true }()
	select {
	case failure := <-r.fail:
		return failure
	case <-ctx.Done():
		r.canceled = true
		if b.late != nil {
			confirm(<-b.late)
		}
		return Off
	}
}

func checkDiscovery(t *testing.T, c *Controller, b *fakeBackend, calls int, want Status) {
	t.Helper()
	synctest.Wait()
	if got := c.Status(); got != want || len(b.calls) != calls {
		t.Fatalf("got %+v after %d calls, want %+v after %d", got, len(b.calls), want, calls)
	}
}

var eligible = Inputs{Enabled: true, Port: 4422, Window: 1, Name: "Studio"}

func TestDiscoveryEligibility(t *testing.T) {
	for name, change := range map[string]func(*Inputs){
		"direct disabled": func(i *Inputs) { i.Enabled = false },
		"listener closed": func(i *Inputs) { i.Port = 0 },
		"invalid port":    func(i *Inputs) { i.Port = 65536 },
		"window closed":   func(i *Inputs) { i.Window = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := new(fakeBackend)
				c := New(b)
				defer c.Close()
				inactive := eligible
				change(&inactive)
				c.Reconcile(inactive)
				checkDiscovery(t, c, b, 0, Status{State: Off})
				c.Reconcile(eligible)
				checkDiscovery(t, c, b, 1, Status{State: Starting})
				r := b.calls[0]
				r.confirm("Studio")
				c.Reconcile(eligible)
				checkDiscovery(t, c, b, 1, Status{Announced, "Studio"})
				c.Reconcile(inactive)
				checkDiscovery(t, c, b, 1, Status{State: Off})
				if !r.canceled || !r.withdrawn {
					t.Fatal("registration still active")
				}
			})
		})
	}
}

func TestAnnouncementTXTAndRename(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := new(fakeBackend)
		c := New(b)
		defer c.Close()
		c.Reconcile(eligible)
		<-c.Changed()
		checkDiscovery(t, c, b, 1, Status{State: Starting})
		r := b.calls[0]
		if want := (Request{Name: "Studio", Port: 4422, Service: "_koecode._tcp", TXT: "v=1"}); r.req != want {
			t.Fatalf("public record: %+v", r.req)
		}
		for _, name := range []string{"Studio", "Studio (2)"} {
			r.confirm(name)
			<-c.Changed()
			checkDiscovery(t, c, b, 1, Status{Announced, name})
			r.confirm(name)
			if len(c.Changed()) != 0 {
				t.Fatal("duplicate notification")
			}
		}
		c.NetworkChanged()
		<-r.network
		checkDiscovery(t, c, b, 1, Status{Announced, "Studio (2)"})
	})
}

func TestDiscoveryInstanceLabel(t *testing.T) {
	prefix := strings.Repeat("a", 61)
	for raw, want := range map[string]string{
		prefix + "éx": prefix + "é", prefix + "界": prefix, " \x00\xff ": "KoeCode", " A\nB ": "AB",
	} {
		if got := instanceName(raw); got != want {
			t.Errorf("%q became %q, want %q", raw, got, want)
		}
	}
}

func TestDiscoveryFailureAndRetry(t *testing.T) {
	for _, state := range []State{Denied, Conflict, Unavailable} {
		t.Run(string(state), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				b := new(fakeBackend)
				c := New(b)
				defer c.Close()
				in := eligible
				c.Reconcile(in)
				checkDiscovery(t, c, b, 1, Status{State: Starting})
				r := b.calls[0]
				r.confirm("Studio")
				r.fail <- state
				checkDiscovery(t, c, b, 1, Status{State: state})
				r.confirm("Stale")
				c.Reconcile(in)
				checkDiscovery(t, c, b, 1, Status{State: state})
				in.Window++
				c.Reconcile(in)
				checkDiscovery(t, c, b, 2, Status{State: Starting})
				b.calls[1].confirm("Studio")
				checkDiscovery(t, c, b, 2, Status{Announced, "Studio"})
			})
		})
	}
}

func TestRegistrationReplacement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{late: make(chan string)}
		c := New(b)
		in := eligible
		c.Reconcile(in)
		checkDiscovery(t, c, b, 1, Status{State: Starting})
		in.Window++
		c.Reconcile(in)
		checkDiscovery(t, c, b, 1, Status{State: Starting})
		if !b.calls[0].canceled {
			t.Fatal("old window not canceled")
		}
		in.Port++
		c.Reconcile(in)
		in.Name = "Office"
		c.Reconcile(in)
		b.late <- "Late"
		checkDiscovery(t, c, b, 2, Status{State: Starting})
		if !b.calls[0].withdrawn || b.calls[1].req.Name != "Office" || b.calls[1].req.Port != 4423 {
			t.Fatal("wrong replacement")
		}
		b.calls[1].confirm("Office")
		b.calls[0].confirm("Old")
		checkDiscovery(t, c, b, 2, Status{Announced, "Office"})
		b.late = nil
		in.Port++
		c.Reconcile(in)
		checkDiscovery(t, c, b, 3, Status{State: Starting})
		if !b.calls[1].withdrawn || b.calls[2].req.Port != 4424 {
			t.Fatal("port change did not replace registration")
		}
		in.Name = "Lab"
		c.Reconcile(in)
		checkDiscovery(t, c, b, 4, Status{State: Starting})
		if !b.calls[2].withdrawn || b.calls[3].req.Name != "Lab" {
			t.Fatal("machine rename did not replace registration")
		}
		b.calls[3].confirm("Lab")
		c.Close()
		checkDiscovery(t, c, b, 4, Status{State: Off})
		if !b.calls[3].withdrawn {
			t.Fatal("shutdown left a registration")
		}
	})
}

func TestRegistrationLateConfirmationAndShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{late: make(chan string)}
		c := New(b)
		c.Reconcile(eligible)
		checkDiscovery(t, c, b, 1, Status{State: Starting})
		c.Reconcile(Inputs{})
		checkDiscovery(t, c, b, 1, Status{State: Off})
		<-c.Changed()
		stopped := make(chan struct{})
		go func() { c.Close(); close(stopped) }()
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("shutdown returned before cleanup")
		default:
		}
		b.late <- "Studio"
		<-stopped
		c.Reconcile(eligible)
		c.Close()
		checkDiscovery(t, c, b, 1, Status{State: Off})
		if !b.calls[0].withdrawn || len(c.Changed()) != 0 {
			t.Fatal("late success leaked")
		}
	})
}

func TestAnnouncementReasons(t *testing.T) {
	for state, code := range map[State]string{Off: "", Starting: "", Announced: "", Denied: "announcement_denied", Conflict: "announcement_conflict", Unavailable: "announcement_unavailable"} {
		a := (Status{State: state, Name: "Box"}).Announcement()
		if a.State != state || (a.Name != nil) != (state == Announced) || (a.Name != nil && *a.Name != "Box") ||
			(a.Reason != nil) != (code != "") || (a.Reason != nil && a.Reason.Code != code) {
			t.Errorf("%s: %+v", state, a)
		}
	}
}
