// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

// networkWatched: this build watches the system's network.
const networkWatched = true

const (
	nmName      = "org.freedesktop.NetworkManager"
	nmPath      = dbus.ObjectPath("/org/freedesktop/NetworkManager")
	dbusProps   = "org.freedesktop.DBus.Properties"
	nmCallLimit = 2 * time.Second
)

// linuxNetwork reads the network again at each change of its two sources:
// NetworkManager's properties over the system bus, and the kernel's links
// and routes over rtnetlink (LinuxNetState).
type linuxNetwork struct {
	report     func(NetState, string)
	invalidate func()
	log        *slog.Logger
	// bus is the system bus, nil without one.
	bus *dbus.Conn
	// events is the rtnetlink socket of the links' and routes' changes,
	// nil when it did not open.
	events *os.File
	poke   chan struct{}
}

// watchNetwork follows NetworkManager over D-Bus (its Connectivity and
// PropertiesChanged, and its coming and going on the bus) and the kernel's
// routing table over rtnetlink, and reads both again at each change.
func watchNetwork(report func(NetState, string), invalidate func(), log *slog.Logger) (stop func()) {
	w := &linuxNetwork{invalidate: invalidate, report: report, log: log, poke: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	stopHostname := watchHostname(&wg, invalidate, log)
	if f, err := openRouteEvents(); err != nil {
		log.Debug("network: no rtnetlink events", "err", err)
	} else {
		w.events = f
		wg.Go(w.followRoutes)
	}
	if bus, err := dbus.ConnectSystemBus(); err != nil {
		log.Debug("network: no system bus", "err", err)
	} else {
		w.bus = bus
		w.followNetworkManager(&wg)
	}
	wg.Go(func() { w.run(ctx) })
	return func() {
		cancel()
		stopHostname()
		if w.events != nil {
			w.events.Close()
		}
		if w.bus != nil {
			w.bus.Close()
		}
		done := make(chan struct{})
		go func() { wg.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(netStopWait):
			log.Warn("network: the watch did not end")
		}
	}
}

func (w *linuxNetwork) changed() {
	w.invalidate()
	select {
	case w.poke <- struct{}{}:
	default:
	}
}

// run reads the network at once, and again after each burst of changes.
func (w *linuxNetwork) run(ctx context.Context) {
	for {
		w.report(w.read(ctx))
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

func (w *linuxNetwork) read(ctx context.Context) (NetState, string) {
	nm, nmOK := w.connectivity(ctx)
	route, err := readDefaultRoute()
	if err != nil {
		w.log.Debug("network: the routing table was not read", "err", err)
	}
	return LinuxNetState(nm, nmOK, route, err == nil)
}

// connectivity is NetworkManager's Connectivity property, when it runs.
func (w *linuxNetwork) connectivity(ctx context.Context) (uint32, bool) {
	if w.bus == nil {
		return 0, false
	}
	ctx, cancel := context.WithTimeout(ctx, nmCallLimit)
	defer cancel()
	var v dbus.Variant
	var c uint32
	if err := w.bus.Object(nmName, nmPath).CallWithContext(ctx, dbusProps+".Get", 0, nmName, "Connectivity").Store(&v); err != nil {
		return 0, false
	}
	if err := v.Store(&c); err != nil {
		return 0, false
	}
	return c, true
}

// followNetworkManager wakes the reading at each change of
// NetworkManager's properties, and when it starts or stops on the bus.
func (w *linuxNetwork) followNetworkManager(wg *sync.WaitGroup) {
	for _, match := range [][]dbus.MatchOption{
		{dbus.WithMatchObjectPath(nmPath), dbus.WithMatchInterface(dbusProps), dbus.WithMatchMember("PropertiesChanged")},
		{dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, nmName)},
	} {
		if err := w.bus.AddMatchSignal(match...); err != nil {
			w.log.Debug("network: NetworkManager's changes not followed", "err", err)
			return
		}
	}
	signals := make(chan *dbus.Signal, 16)
	w.bus.Signal(signals)
	wg.Go(func() {
		// The channel closes with the connection.
		for range signals {
			w.changed()
		}
	})
}

// openRouteEvents opens an rtnetlink socket subscribed to the changes of
// links, IPv4 and IPv6 addresses and routes. Non-blocking mode lets Close
// end a pending read.
func openRouteEvents() (*os.File, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, err
	}
	sa := &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: unix.RTMGRP_LINK | unix.RTMGRP_IPV4_ROUTE | unix.RTMGRP_IPV6_ROUTE |
		unix.RTMGRP_IPV4_IFADDR | unix.RTMGRP_IPV6_IFADDR}
	if err := unix.Bind(fd, sa); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "rtnetlink"), nil
}

// followRoutes wakes the reading at each message of the rtnetlink socket,
// whatever it says, and when the kernel dropped some (ENOBUFS).
func (w *linuxNetwork) followRoutes() {
	buf := make([]byte, 64<<10)
	for {
		_, err := w.events.Read(buf)
		if err != nil && !errors.Is(err, syscall.ENOBUFS) {
			if !errors.Is(err, os.ErrClosed) {
				w.log.Debug("network: rtnetlink events ended", "err", err)
			}
			return
		}
		w.changed()
	}
}

// readDefaultRoute dumps the kernel's routes (RTM_GETROUTE) and tells
// whether the main table has a default route (defaultRouteIn).
func readDefaultRoute() (bool, error) {
	b, err := syscall.NetlinkRIB(syscall.RTM_GETROUTE, syscall.AF_UNSPEC)
	if err != nil {
		return false, err
	}
	msgs, err := syscall.ParseNetlinkMessage(b)
	if err != nil {
		return false, err
	}
	return defaultRouteIn(msgs), nil
}

// defaultRouteIn tells whether msgs, a dump of the routes, hold a default
// route (IPv4 or IPv6) of the main table that leads somewhere: a unicast
// route, not an unreachable or blackhole one, whose link is not down.
func defaultRouteIn(msgs []syscall.NetlinkMessage) bool {
	for i := range msgs {
		m := &msgs[i]
		if m.Header.Type != syscall.RTM_NEWROUTE || len(m.Data) < syscall.SizeofRtMsg {
			continue
		}
		rt := (*syscall.RtMsg)(unsafe.Pointer(&m.Data[0])) //nolint:gosec // The kernel route header fits after the SizeofRtMsg check above.
		if rt.Dst_len != 0 || rt.Type != syscall.RTN_UNICAST || rt.Flags&(unix.RTNH_F_LINKDOWN|unix.RTNH_F_DEAD) != 0 {
			continue
		}
		// A table above 255 is in RTA_TABLE alone.
		table := uint32(rt.Table)
		if attrs, err := syscall.ParseNetlinkRouteAttr(m); err == nil {
			for _, a := range attrs {
				if a.Attr.Type == syscall.RTA_TABLE && len(a.Value) >= 4 {
					table = binary.NativeEndian.Uint32(a.Value)
				}
			}
		}
		if table == syscall.RT_TABLE_MAIN {
			return true
		}
	}
	return false
}

// Linux signals sethostname on the hostname sysctl with POLLPRI. Wait
// indefinitely for that event or the shutdown pipe, even without D-Bus.
func watchHostname(wg *sync.WaitGroup, invalidate func(), log *slog.Logger) func() {
	fd, err := unix.Open("/proc/sys/kernel/hostname", unix.O_RDONLY|unix.O_CLOEXEC, 0)
	if err != nil {
		log.Debug("network: no hostname notifications", "err", err)
		return func() {}
	}
	var pipe [2]int
	if err := unix.Pipe2(pipe[:], unix.O_CLOEXEC); err != nil {
		unix.Close(fd)
		log.Debug("network: no hostname notification pipe", "err", err)
		return func() {}
	}
	wg.Go(func() {
		defer unix.Close(fd)
		defer unix.Close(pipe[0])
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLPRI}, {Fd: int32(pipe[0]), Events: unix.POLLIN}} //nolint:gosec // Linux returns both descriptors as signed C ints.
		for {
			_, err := unix.Poll(fds, -1)
			if err == unix.EINTR {
				continue
			}
			if err != nil || fds[1].Revents != 0 || fds[0].Revents&unix.POLLPRI == 0 {
				return
			}
			invalidate()
		}
	})
	return func() { unix.Close(pipe[1]) }
}
