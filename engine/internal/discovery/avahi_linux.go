// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	dbusName                 = "org.freedesktop.DBus"
	dbusPath dbus.ObjectPath = "/org/freedesktop/DBus"
	avahi                    = "org.freedesktop.Avahi"
	group                    = avahi + ".EntryGroup"
)

type systemBus interface {
	call(context.Context, dbus.ObjectPath, string, ...any) *dbus.Call
	watch(context.Context, dbus.ObjectPath) (<-chan *dbus.Signal, error)
	Close() error
}

type avahiBus struct{ *dbus.Conn }

func connectBus() (systemBus, error) {
	// A private connection also releases a group created after cancellation.
	conn, err := dbus.ConnectSystemBus()
	return avahiBus{conn}, err
}

func (b avahiBus) call(ctx context.Context, path dbus.ObjectPath, method string, args ...any) *dbus.Call {
	dest := avahi
	if path == dbusPath {
		dest = dbusName
	}
	return b.Object(dest, path).CallWithContext(ctx, method, 0, args...)
}

func (b avahiBus) watch(ctx context.Context, path dbus.ObjectPath) (<-chan *dbus.Signal, error) {
	signals := make(chan *dbus.Signal, 8)
	b.Signal(signals)
	if err := b.AddMatchSignalContext(ctx, dbus.WithMatchSender(dbusName), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, avahi)); err != nil {
		return nil, err
	}
	return signals, b.AddMatchSignalContext(ctx, dbus.WithMatchSender(avahi), dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(group), dbus.WithMatchMember("StateChanged"))
}

func registerAvahi(ctx, setup context.Context, bus systemBus, r Request, confirmed func(string)) State {
	var path dbus.ObjectPath
	if err := bus.call(setup, "/", avahi+".Server.EntryGroupNew").Store(&path); err != nil {
		return linuxFailure(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		bus.call(cleanup, path, group+".Reset")
		bus.call(cleanup, path, group+".Free")
	}()
	signals, err := bus.watch(setup, path)
	if err != nil {
		return linuxFailure(err)
	}
	// AVAHI_IF_UNSPEC, AVAHI_PROTO_UNSPEC and the default domain and host.
	const noCookie uint32 = 32 // AVAHI_PUBLISH_NO_COOKIE keeps the TXT exact.
	if err := bus.call(setup, path, group+".AddService", int32(-1), int32(-1), noCookie, r.Name, r.Service, "", "", r.Port, [][]byte{[]byte(r.TXT)}).Err; err != nil {
		return linuxFailure(err)
	}
	if err := bus.call(setup, path, group+".Commit").Err; err != nil {
		return linuxFailure(err)
	}
	timeout := setup.Done()
	for {
		select {
		case <-ctx.Done():
			return Off
		case <-timeout:
			if ctx.Err() != nil {
				return Off
			}
			return Unavailable
		case s := <-signals:
			if ctx.Err() != nil {
				return Off
			}
			if s == nil || s.Name == dbusName+".NameOwnerChanged" {
				return Unavailable
			}
			if s.Path != path || s.Name != group+".StateChanged" {
				continue
			}
			var state int32
			var reason string
			if dbus.Store(s.Body, &state, &reason) != nil {
				return Unavailable
			}
			switch state {
			case 2: // AVAHI_ENTRY_GROUP_ESTABLISHED
				timeout = nil
				confirmed(r.Name)
			case 3:
				return Conflict
			case 4:
				return linuxFailure(dbus.Error{Name: reason})
			}
		}
	}
}
