// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package discovery

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

type linuxBackend struct {
	connect func() (systemBus, error)
	own     Backend
	log     *slog.Logger
}

func newBackend() Backend {
	return &linuxBackend{connect: connectBus, own: localResponder{lanInterfaces, runResponder}, log: slog.Default()}
}

func (b *linuxBackend) setLogger(log *slog.Logger) { b.log = log }

func (b *linuxBackend) Run(ctx context.Context, r Request, network <-chan struct{}, confirmed func(string)) State {
	bus, err := b.connect()
	if err == nil {
		defer bus.Close()
		setup, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		var owner bool
		if err := bus.call(setup, dbusPath, dbusName+".NameHasOwner", avahi).Store(&owner); err != nil {
			return linuxFailure(err)
		}
		if !owner {
			var names []string
			if err := bus.call(setup, dbusPath, dbusName+".ListActivatableNames").Store(&names); err != nil {
				return linuxFailure(err)
			}
			owner = slices.Contains(names, avahi)
		}
		if owner {
			b.log.Info("mDNS using Avahi")
			return registerAvahi(ctx, setup, bus, r, confirmed)
		}
	} else if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
		// An inaccessible bus is not evidence that Avahi is absent.
		return linuxFailure(err)
	}
	b.log.Info("mDNS using built-in responder", "library", "brutella/dnssd")
	return b.own.Run(ctx, r, network, confirmed)
}

func linuxFailure(err error) State {
	if errors.Is(err, os.ErrPermission) {
		return Denied
	}
	var e dbus.Error
	if errors.As(err, &e) {
		switch e.Name {
		case avahi + ".CollisionError", avahi + ".NameCollisionError":
			return Conflict
		case avahi + ".NotPermittedError", avahi + ".AccessDeniedError", dbusName + ".Error.AccessDenied", dbusName + ".Error.AuthFailed":
			return Denied
		}
	}
	return Unavailable
}
