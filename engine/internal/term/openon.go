// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

// Where a terminal is open is decided here, in one place: a device opens it
// when its user takes it (Drive, a subscription with Drive, typing), and it
// stays that device's until another device takes it or its own user chooses
// the chat (Release). Nothing else moves it: a view that closes, a
// connection that goes, a device that comes back. Whoever keeps it beyond
// the terminal's life (a session's agent terminal, whose next terminal opens
// on the same device) follows it with FollowOpenOn.

// openFollow is FollowOpenOn's: changed hears the latest device, in order,
// on a goroutine of its own, outside the terminal's lock.
type openFollow struct {
	changed func(device string)
	latest  string
	kick    chan struct{}
}

// setOpenDeviceLocked makes device (empty: none) where the terminal is
// open, and tells its follower. t.mu is held.
func (t *Terminal) setOpenDeviceLocked(device string) {
	if t.openDevice == device {
		return
	}
	t.openDevice = device
	if f := t.follow; f != nil {
		f.latest = device
		select {
		case f.kick <- struct{}{}:
		default:
		}
	}
}

// FollowOpenOn keeps where the terminal is open beyond its life. A terminal
// nobody opened yet opens on initial (empty: none), where the one before it
// was; from then on changed hears each device it opens on (empty: none),
// the latest one when several come at once, on a goroutine of its own,
// until the terminal ends. The end of the terminal is not a change: the
// next one opens where this one was. Only the first call follows; the
// others do nothing.
func (t *Terminal) FollowOpenOn(initial string, changed func(device string)) {
	t.mu.Lock()
	if t.follow != nil || t.ended || t.closed {
		t.mu.Unlock()
		return
	}
	f := &openFollow{changed: changed, kick: make(chan struct{}, 1)}
	t.follow = f
	if t.open == nil && t.openDevice == "" && initial != "" {
		t.openDevice = initial
		t.broadcastDriverLocked()
	}
	f.latest = t.openDevice
	if f.latest != initial {
		// Taken before it was followed: the keeper hears it.
		f.kick <- struct{}{}
	}
	done := t.done
	t.mu.Unlock()
	go func() {
		deliver := func() {
			t.mu.Lock()
			device := f.latest
			t.mu.Unlock()
			f.changed(device)
		}
		for {
			select {
			case <-f.kick:
				deliver()
			case <-done:
				select {
				case <-f.kick:
					deliver()
				default:
				}
				return
			}
		}
	}()
}

// Release says the user of device chose the chat: when the terminal is open
// on that device it is open on no device now, and Release reports true. One
// open on another device stays. Nothing is resized: whoever drives the size
// keeps it.
func (t *Terminal) Release(device string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended || device == "" || t.openDevice != device {
		return false
	}
	t.open = nil
	t.setOpenDeviceLocked("")
	t.broadcastDriverLocked()
	return true
}

// Give opens the terminal on device, which asked for it without a view of
// it to take it with (session.open_view), and reports whether it moved.
// The device that had it loses it. The device's newest open view, when it
// has one, drives; otherwise nobody drives until one comes (Resume).
func (t *Terminal) Give(device string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended || device == "" || t.openDevice == device {
		return false
	}
	var heir *Viewer
	for w := range t.viewers {
		if w.device == device && w.viewing && (heir == nil || w.seq > heir.seq) {
			heir = w
		}
	}
	if heir != nil {
		t.openLocked(heir)
	} else {
		t.open = nil
		t.setOpenDeviceLocked(device)
		t.driver = nil
	}
	t.broadcastDriverLocked()
	return true
}
