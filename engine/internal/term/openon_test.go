// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import "testing"

// waitOpenOn reads v's events until one says the terminal is open on device
// (empty: on none) through viewer id (empty: that device is away), driven by
// driver.
func waitOpenOn(t *testing.T, v *Viewer, device, id, driver string) Event {
	t.Helper()
	for {
		ev := next(t, v)
		if ev.Kind == EventDriver && ev.OpenOn == device && ev.OpenID == id && ev.DriverID == driver {
			return ev
		}
		if ev.Kind == EventExit {
			t.Fatalf("viewer %q: exit while waiting for open on %q (%q) driven by %q", v.ID(), device, id, driver)
		}
	}
}

func assertOpenOn(t *testing.T, term *Terminal, device, id string) {
	t.Helper()
	if d, i := term.OpenOn(); d != device || i != id {
		t.Fatalf("open on %q (%q), want %q (%q)", d, i, device, id)
	}
}

// A terminal is open on one device at a time: a second device that opens it
// takes it, and the first one hears where it is open now; driving the size
// alone (nobody else did) opens it nowhere.
func TestASecondDeviceTakesTheTerminal(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)

	// The first viewer drives because nobody does: that is not opening it.
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	if j := mac.Joined(); j.DriverID != "mac-1" || j.OpenOn != "" || j.OpenID != "" {
		t.Fatalf("a subscription without Drive: %+v, want driving and open on no device", j)
	}
	assertOpenOn(t, term, "", "")

	// The Mac opens it.
	if err := mac.Drive(120, 40); err != nil {
		t.Fatal(err)
	}
	waitOpenOn(t, mac, "mac", "mac-1", "mac-1")

	// The iPad opens it: it is the iPad's now, at the iPad's size, and the
	// Mac hears it.
	ipad, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Drive: true})
	if j := ipad.Joined(); j.OpenOn != "ipad" || j.OpenID != "ipad-1" || j.DriverID != "ipad-1" {
		t.Fatalf("the iPad's subscription with Drive: %+v", j)
	}
	if ev := waitOpenOn(t, mac, "ipad", "ipad-1", "ipad-1"); ev.Cols != 90 || ev.Rows != 30 {
		t.Fatalf("the Mac was told %d×%d, want the iPad's 90×30", ev.Cols, ev.Rows)
	}
	assertPTYSize(t, term, 90, 30)

	// The Mac's relayout changes nothing while the iPad has it.
	if applied, err := mac.Resize(130, 45); err != nil || applied {
		t.Fatalf("the Mac's resize: applied %v, %v", applied, err)
	}
	assertPTYSize(t, term, 90, 30)

	// «Open here» on the Mac takes it back.
	if err := mac.Drive(130, 45); err != nil {
		t.Fatal(err)
	}
	waitOpenOn(t, ipad, "mac", "mac-1", "mac-1")
	assertPTYSize(t, term, 130, 45)

	// The iPad's emulator answering by itself takes nothing; typing does.
	if err := ipad.Input([]byte("\x1b[I")); err != nil {
		t.Fatal(err)
	}
	assertOpenOn(t, term, "mac", "mac-1")
	if err := ipad.Input([]byte("x")); err != nil {
		t.Fatal(err)
	}
	waitOpenOn(t, mac, "ipad", "ipad-1", "ipad-1")
}

// Each terminal has its own place: opening one session's terminal on a
// device leaves another session's where it was.
func TestTerminalsOfDifferentSessionsAreIndependent(t *testing.T) {
	needsSh(t)
	claude := startTerm(t, `cat`)
	qwen := startTerm(t, `cat`)
	subscribe(t, claude, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Drive: true})
	subscribe(t, qwen, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Drive: true})
	// Each device also watches the other's terminal (a preview).
	subscribe(t, qwen, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	subscribe(t, claude, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30})

	assertOpenOn(t, claude, "mac", "mac-1")
	assertOpenOn(t, qwen, "ipad", "ipad-1")
	assertPTYSize(t, claude, 120, 40)
	assertPTYSize(t, qwen, 90, 30)
}

// Where a terminal is open changes only when a device takes it. A device
// that closes its view (Close) or whose connection goes keeps it: the
// size stays as it is, nobody else drives it, and the other devices keep
// showing where it is open, with nothing to take in answer; its view gets
// it back (Resume). A client without a device that comes back (a
// command-line client) lets it go when it leaves.
func TestWhereTheTerminalStaysOpenWhenItsDeviceGoes(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Drive: true})
	iphone, _ := subscribe(t, term, SubscribeOptions{ID: "iphone-1", Device: "iphone", Cols: 50, Rows: 20, Drive: true})
	waitOpenOn(t, mac, "iphone", "iphone-1", "iphone-1")

	// The Mac's relayout changes nothing.
	if applied, err := mac.Resize(130, 45); err != nil || applied {
		t.Fatalf("the Mac's resize: applied %v, %v", applied, err)
	}
	assertPTYSize(t, term, 50, 20)

	// The iPhone goes (its connection, or its view with the subscription):
	// it is open on the iPhone, away.
	iphone.Close()
	waitOpenOn(t, mac, "iphone", "", "")
	assertOpenOn(t, term, "iphone", "")
	assertPTYSize(t, term, 50, 20)

	// Another device that subscribes meanwhile only watches.
	ipad, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30})
	if j := ipad.Joined(); j.OpenOn != "iphone" || j.OpenID != "" || j.DriverID != "" {
		t.Fatalf("a subscription while the iPhone is away: %+v", j)
	}
	assertPTYSize(t, term, 50, 20)

	// The iPhone's view comes back: it is its own again, at its size.
	back, _ := subscribe(t, term, SubscribeOptions{ID: "iphone-2", Device: "iphone", Cols: 50, Rows: 21, Resume: true})
	if j := back.Joined(); j.OpenOn != "iphone" || j.OpenID != "iphone-2" || j.DriverID != "iphone-2" {
		t.Fatalf("the iPhone back: %+v", j)
	}
	waitOpenOn(t, mac, "iphone", "iphone-2", "iphone-2")
	assertPTYSize(t, term, 50, 21)

	// Another device takes it only when its user opens it there.
	if err := mac.Drive(120, 40); err != nil {
		t.Fatal(err)
	}
	waitOpenOn(t, back, "mac", "mac-1", "mac-1")

	// A command-line client opens it and goes: it can never come back, so
	// the terminal is open on no device, and the next subscriber drives.
	cli, _ := subscribe(t, term, SubscribeOptions{ID: "cli-1", Cols: 100, Rows: 30, Drive: true})
	waitOpenOn(t, mac, "cli-1", "cli-1", "cli-1")
	cli.Close()
	waitOpenOn(t, mac, "", "", "")
	again, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-2", Device: "ipad", Cols: 90, Rows: 30})
	if j := again.Joined(); j.OpenOn != "" || j.DriverID != "ipad-2" {
		t.Fatalf("a subscription once the command-line client went: %+v, want open on no device and driving", j)
	}
}

// A subscription made again keeps the place of the one it replaces.
func TestReplacedViewerKeepsTheTerminalOpen(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	ipad, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Drive: true})
	waitOpenOn(t, mac, "ipad", "ipad-1", "ipad-1")
	again, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Replace: ipad})
	if j := again.Joined(); j.OpenOn != "ipad" || j.OpenID != "ipad-1" || j.DriverID != "ipad-1" {
		t.Fatalf("the replacing subscription: %+v", j)
	}
	assertOpenOn(t, term, "ipad", "ipad-1")
}

// A device that reconnects before the engine notices its old connection went
// (a phone that moves from wifi to data) gets the terminal on its new
// connection when its open view subscribes again (Resume): the device, not
// the connection, is where the terminal is open, so it is never «open on»
// itself, and the old connection going later changes nothing.
func TestADeviceThatReconnectsTakesItsTerminalFromItsOldConnection(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	old, _ := subscribe(t, term, SubscribeOptions{ID: "phone-1", Device: "phone", Cols: 50, Rows: 20, Drive: true})
	waitOpenOn(t, mac, "phone", "phone-1", "phone-1")

	// The old connection is still open when the new one subscribes.
	phone, _ := subscribe(t, term, SubscribeOptions{ID: "phone-2", Device: "phone", Cols: 50, Rows: 21, Resume: true})
	if j := phone.Joined(); j.OpenOn != "phone" || j.OpenID != "phone-2" || j.DriverID != "phone-2" {
		t.Fatalf("the phone's new connection: %+v, want the terminal open on it", j)
	}
	waitOpenOn(t, mac, "phone", "phone-2", "phone-2")
	assertPTYSize(t, term, 50, 21)

	// The engine notices the old connection went: nothing changes.
	old.Close()
	assertOpenOn(t, term, "phone", "phone-2")
	assertPTYSize(t, term, 50, 21)
}

// A subscription of the device that is not its open view (a preview, a
// terminal kept behind another screen) neither takes the terminal back nor
// drives its size while the device that has it is away.
func TestAPreviewOfTheDeviceWhereItIsOpenTakesNothing(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	phone, _ := subscribe(t, term, SubscribeOptions{ID: "phone-1", Device: "phone", Cols: 50, Rows: 20, Drive: true})
	waitOpenOn(t, mac, "phone", "phone-1", "phone-1")
	phone.Close()
	waitOpenOn(t, mac, "phone", "", "")

	preview, _ := subscribe(t, term, SubscribeOptions{ID: "phone-2", Device: "phone", Cols: 80, Rows: 24})
	if j := preview.Joined(); j.OpenOn != "phone" || j.OpenID != "" || j.DriverID != "" {
		t.Fatalf("the phone's preview: %+v, want the terminal still away on the phone, driven by nobody", j)
	}
	if applied, err := preview.Resize(70, 22); err != nil || applied {
		t.Fatalf("the preview's resize: applied %v, %v", applied, err)
	}
	assertPTYSize(t, term, 50, 20)

	// The phone's view opens again: it is its own again, at its size.
	view, _ := subscribe(t, term, SubscribeOptions{ID: "phone-2", Device: "phone", Cols: 50, Rows: 22, Resume: true, Replace: preview})
	if j := view.Joined(); j.OpenOn != "phone" || j.OpenID != "phone-2" || j.DriverID != "phone-2" {
		t.Fatalf("the phone's view back: %+v", j)
	}
	assertPTYSize(t, term, 50, 22)

	// Resume does not take a terminal open on another device.
	if err := mac.Drive(120, 40); err != nil {
		t.Fatal(err)
	}
	other, _ := subscribe(t, term, SubscribeOptions{ID: "phone-3", Device: "phone", Cols: 50, Rows: 20, Resume: true})
	if j := other.Joined(); j.OpenOn != "mac" || j.OpenID != "mac-1" {
		t.Fatalf("Resume while the Mac has it: %+v", j)
	}
}

// Two connections of one device at once (two Mac apps on the same Mac):
// when the one where the terminal is open goes, the other one that had
// opened it gets it, as the same device; one that never opened it (a
// preview) does not.
func TestTheTerminalStaysWithTheDeviceWhenOneOfItsConnectionsGoes(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	ipad, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30})
	daily, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Drive: true})
	build, _ := subscribe(t, term, SubscribeOptions{ID: "mac-2", Device: "mac", Cols: 110, Rows: 35, Drive: true})
	if err := daily.Drive(120, 40); err != nil {
		t.Fatal(err)
	}
	waitOpenOn(t, ipad, "mac", "mac-1", "mac-1")

	daily.Close()
	waitOpenOn(t, ipad, "mac", "mac-2", "mac-2")
	assertPTYSize(t, term, 110, 35)
	_ = build

	// A preview of the phone does not inherit it.
	phone, _ := subscribe(t, term, SubscribeOptions{ID: "phone-1", Device: "phone", Cols: 50, Rows: 20, Drive: true})
	subscribe(t, term, SubscribeOptions{ID: "phone-2", Device: "phone", Cols: 80, Rows: 24})
	waitOpenOn(t, ipad, "phone", "phone-1", "phone-1")
	phone.Close()
	waitOpenOn(t, ipad, "phone", "", "")
	assertPTYSize(t, term, 50, 20)
}

// A device that can never come back (its pairing was revoked) is forgotten:
// a terminal left open on it, away, is open on no device; one open on a
// viewer of it is, once that viewer goes.
func TestAForgottenDeviceLetsTheTerminalGo(t *testing.T) {
	needsSh(t)
	away := startTerm(t, `cat`)
	mac, _ := subscribe(t, away, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40})
	phone, _ := subscribe(t, away, SubscribeOptions{ID: "phone-1", Device: "phone", Cols: 50, Rows: 20, Drive: true})
	phone.Close()
	waitOpenOn(t, mac, "phone", "", "")
	away.Forget("phone")
	waitOpenOn(t, mac, "", "", "")
	assertPTYSize(t, away, 50, 20)

	live := startTerm(t, `cat`)
	ipad, _ := subscribe(t, live, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30})
	phone, _ = subscribe(t, live, SubscribeOptions{ID: "phone-2", Device: "phone", Cols: 50, Rows: 20, Drive: true})
	waitOpenOn(t, ipad, "phone", "phone-2", "phone-2")
	live.Forget("phone")
	assertOpenOn(t, live, "phone", "phone-2")
	phone.Close()
	waitOpenOn(t, ipad, "", "", "")

	// Forgetting another device changes nothing.
	if err := ipad.Drive(90, 30); err != nil {
		t.Fatal(err)
	}
	live.Forget("phone")
	assertOpenOn(t, live, "ipad", "ipad-1")
}

// The user choosing the chat on the device where the terminal is open
// leaves it open on no device, and nothing is resized; a device where it is
// not open releases nothing.
func TestTheChatReleasesTheTerminalOfItsDevice(t *testing.T) {
	needsSh(t)
	term := startTerm(t, `cat`)
	ipad, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Drive: true})
	mac, _ := subscribe(t, term, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Resume: true})
	assertOpenOn(t, term, "ipad", "ipad-1")

	if term.Release("mac") {
		t.Fatal("the Mac released a terminal open on the iPad")
	}
	assertOpenOn(t, term, "ipad", "ipad-1")

	if !term.Release("ipad") {
		t.Fatal("the iPad did not release its terminal")
	}
	waitOpenOn(t, mac, "", "", "ipad-1")
	assertOpenOn(t, term, "", "")
	assertPTYSize(t, term, 90, 30)

	// The iPad's view coming back takes nothing: it chose the chat.
	again, _ := subscribe(t, term, SubscribeOptions{ID: "ipad-2", Device: "ipad", Cols: 80, Rows: 24, Resume: true, Replace: ipad})
	if j := again.Joined(); j.OpenOn != "" {
		t.Fatalf("the iPad's view after its chat: %+v, want open on no device", j)
	}
}

// Where a terminal is open outlives it: a follower hears each device it
// opens on (and none after a release), a new terminal opens where the one
// before it was, and its end is not a change.
func TestAFollowerKeepsWhereTheTerminalIsOpen(t *testing.T) {
	needsSh(t)
	heard := make(chan string, 16)
	first := startTerm(t, `cat`)
	first.FollowOpenOn("", func(device string) { heard <- device })
	ipad, _ := subscribe(t, first, SubscribeOptions{ID: "ipad-1", Device: "ipad", Cols: 90, Rows: 30, Drive: true})
	if got := <-heard; got != "ipad" {
		t.Fatalf("heard %q, want ipad", got)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	<-first.Done()
	_ = ipad
	select {
	case got := <-heard:
		t.Fatalf("the end of the terminal was heard as open on %q", got)
	default:
	}

	// The next terminal of the slot opens on the iPad before anyone takes
	// it, and the iPad's view coming back drives it.
	second := startTerm(t, `cat`)
	second.FollowOpenOn("ipad", func(device string) { heard <- device })
	assertOpenOn(t, second, "ipad", "")
	mac, _ := subscribe(t, second, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Resume: true})
	if j := mac.Joined(); j.OpenOn != "ipad" || j.DriverID != "" {
		t.Fatalf("the Mac's view: %+v, want open on the away iPad and nobody driving", j)
	}
	back, _ := subscribe(t, second, SubscribeOptions{ID: "ipad-2", Device: "ipad", Cols: 90, Rows: 30, Resume: true})
	if j := back.Joined(); j.OpenOn != "ipad" || j.OpenID != "ipad-2" || j.DriverID != "ipad-2" {
		t.Fatalf("the iPad's view: %+v, want open and driving here", j)
	}

	if !second.Release("ipad") {
		t.Fatal("the iPad did not release")
	}
	if got := <-heard; got != "" {
		t.Fatalf("heard %q after the release, want none", got)
	}
}

// A device that asks for the terminal gets it, also from another device;
// its own open view drives then.
func TestGiveOpensTheTerminalOnTheDeviceThatAsked(t *testing.T) {
	tm := startTerm(t, `cat`)
	mac, _ := subscribe(t, tm, SubscribeOptions{ID: "mac-1", Device: "mac", Cols: 120, Rows: 40, Resume: true})
	if !tm.Give("ipad") {
		t.Fatal("the iPad did not get the terminal")
	}
	if got, _ := tm.OpenOn(); got != "ipad" {
		t.Fatalf("open on %q, want the iPad", got)
	}
	if tm.Give("ipad") {
		t.Fatal("giving the iPad what it has moved something")
	}
	if !tm.Give("mac") {
		t.Fatal("the Mac did not get it back")
	}
	if got, id := tm.OpenOn(); got != "mac" || id != "mac-1" {
		t.Fatalf("open on %q (%q), want the Mac's view", got, id)
	}
	_ = mac
}
