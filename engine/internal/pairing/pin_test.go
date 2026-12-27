// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pairing_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/cpace"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/testutil/denied"
)

// pinFixture is a Pairing on a temporary identity, with a clock the test
// moves and a record of the devices OnPaired saw.
type pinFixture struct {
	p       *pairing.Pairing
	dir     string
	id      *identity.Identity
	devices *identity.Devices
	log     *bytes.Buffer

	mu     sync.Mutex
	now    time.Time
	paired []identity.Device
}

func newPINFixture(t *testing.T) *pinFixture {
	t.Helper()
	dir := t.TempDir()
	id, err := identity.LoadOrCreate(dir, "test-engine")
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := identity.OpenDevices(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := &pinFixture{dir: dir, id: id, devices: devices, now: time.Unix(1_700_000_000, 0), log: &bytes.Buffer{}}
	f.p, err = pairing.New(pairing.Config{
		Identity:   id,
		Devices:    devices,
		EngineName: func() string { return "test-engine" },

		Direct: func() (int, []string) { return 1, nil },
		Now:    f.clock,
		OnPaired: func(d identity.Device) {
			f.mu.Lock()
			f.paired = append(f.paired, d)
			f.mu.Unlock()
		},
		Logger: newTestLogger(f.log),
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *pinFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *pinFixture) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

func (f *pinFixture) open(t *testing.T) pairing.Window {
	t.Helper()
	w, err := f.p.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// pinClient is a client's side of one exchange: its certificates and
// CPace's initiator.
type pinClient struct {
	a          *cpace.Initiator
	serverCert []byte
	clientCert []byte
	remote     string
}

func newPINClient(t *testing.T, f *pinFixture, pin, remote string) *pinClient {
	t.Helper()
	c := &pinClient{serverCert: f.id.CertificateDER(), clientCert: []byte("client certificate of " + remote), remote: remote}
	a, err := cpace.NewInitiator(pin, c.serverCert, c.clientCert, nil)
	if err != nil {
		t.Fatal(err)
	}
	c.a = a
	return c
}

func (c *pinClient) exchange() pairing.PINExchange {
	return pairing.PINExchange{
		SID:                  c.a.SID(),
		Share:                c.a.Share(),
		DeviceName:           "iPhone",
		ServerCertificateDER: c.serverCert,
		CertificateDER:       c.clientCert,
		Remote:               c.remote,
		Client:               "conn-" + c.remote,
	}
}

// start runs pairing.pin_exchange for c.
func (c *pinClient) start(t *testing.T, f *pinFixture) (*pairing.PINAttempt, error) {
	t.Helper()
	return f.p.StartPIN(c.exchange())
}

// confirm computes Ta for the attempt's Yb and runs pairing.pin_confirm.
func (c *pinClient) confirm(t *testing.T, at *pairing.PINAttempt) (pairing.Paired, error) {
	t.Helper()
	ta, err := c.a.Confirm(at.Share())
	if err != nil {
		t.Fatal(err)
	}
	paired, tb, err := at.Confirm(ta)
	if err != nil {
		return paired, err
	}
	if verr := c.a.Verify(tb); verr != nil {
		t.Fatalf("the engine's Tb does not verify: %v", verr)
	}
	return paired, nil
}

func wrongPIN(pin string) string {
	if pin == "000000" {
		return "000001"
	}
	return "000000"
}

func TestPINExchangePairs(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := c.confirm(t, at)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(paired.CertificateDER, f.id.CertificateDER()) {
		t.Error("the result does not carry the engine's certificate")
	}
	if dev, ok := f.devices.Lookup(c.clientCert); !ok || dev.ID != paired.Device.ID || dev.Name != "iPhone" {
		t.Errorf("stored device %+v %v, paired %+v", dev, ok, paired.Device)
	}
	if len(f.paired) != 1 {
		t.Errorf("OnPaired called %d times", len(f.paired))
	}
	if _, open := f.p.Current(); open {
		t.Error("the window stays open after pairing")
	}
	// The attempt is used once.
	if _, _, err := at.Confirm(make([]byte, cpace.ConfirmationSize)); !errors.Is(err, pairing.ErrNoExchange) {
		t.Errorf("second confirmation: %v", err)
	}
	if bytes.Contains(f.log.Bytes(), []byte(w.PIN)) {
		t.Error("the PIN reached the log")
	}
}

func TestPINExchangeWrongPIN(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	c := newPINClient(t, f, wrongPIN(w.PIN), "192.0.2.1:5000")
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); !errors.Is(err, pairing.ErrWrongPIN) {
		t.Fatalf("wrong PIN: %v", err)
	}
	if len(f.devices.List()) != 0 || len(f.paired) != 0 {
		t.Error("a wrong PIN paired")
	}
	if _, open := f.p.Current(); !open {
		t.Error("one wrong PIN closed the window")
	}
}

// What does not depend on the PIN is refused before anything is counted.
func TestPINExchangeInvalidMessagesCountNothing(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
	lowOrder := make([]byte, cpace.ShareSize) // the point 0
	for name, mutate := range map[string]func(*pairing.PINExchange){
		"short sid":       func(e *pairing.PINExchange) { e.SID = e.SID[:8] },
		"short share":     func(e *pairing.PINExchange) { e.Share = e.Share[:31] },
		"low-order share": func(e *pairing.PINExchange) { e.Share = lowOrder },
	} {
		for range pairing.DefaultMaxFailures + 1 {
			e := c.exchange()
			mutate(&e)
			if _, err := f.p.StartPIN(e); !errors.Is(err, pairing.ErrInvalidExchange) {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
	e := c.exchange()
	e.CertificateDER = nil
	if _, err := f.p.StartPIN(e); !errors.Is(err, pairing.ErrNoCertificate) {
		t.Fatalf("no client certificate: %v", err)
	}
	e = c.exchange()
	e.ServerCertificateDER = nil
	if _, err := f.p.StartPIN(e); !errors.Is(err, pairing.ErrNoCertificate) {
		t.Fatalf("no served certificate: %v", err)
	}
	// None counted: the right PIN still pairs, from the same address.
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); err != nil {
		t.Fatal(err)
	}
}

// An exchange cut in the middle (Abandon: the connection closed) is a
// failed attempt: five of them close the window.
func TestPINExchangeCutCounts(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	for i := range pairing.DefaultMaxFailures {
		// Distinct addresses, so the per-address limit stays out of it.
		c := newPINClient(t, f, w.PIN, fmt.Sprintf("192.0.2.%d:5000", i+1))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		at.Abandon()
		at.Abandon() // settled once
		if _, _, err := at.Confirm(make([]byte, cpace.ConfirmationSize)); !errors.Is(err, pairing.ErrNoExchange) {
			t.Fatalf("confirmation of an abandoned attempt: %v", err)
		}
	}
	if _, open := f.p.Current(); open {
		t.Fatal("five cut exchanges left the window open")
	}
	c := newPINClient(t, f, w.PIN, "192.0.2.99:5000")
	if _, err := c.start(t, f); !errors.Is(err, pairing.ErrClosed) {
		t.Errorf("after five cut exchanges: %v", err)
	}
}

// Five exchanges started and pending keep a sixth from starting; once one
// fails the window closes and the others get pairing_closed.
func TestPINExchangeFiveStartedStopASixth(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	var clients []*pinClient
	var attempts []*pairing.PINAttempt
	for i := range pairing.DefaultMaxFailures {
		c := newPINClient(t, f, w.PIN, fmt.Sprintf("192.0.2.%d:5000", i+1))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		clients, attempts = append(clients, c), append(attempts, at)
	}
	sixth := newPINClient(t, f, w.PIN, "192.0.2.99:5000")
	if _, err := sixth.start(t, f); !errors.Is(err, pairing.ErrTooManyAttempts) {
		t.Fatalf("a sixth exchange: %v", err)
	}
	// A pending one with the right PIN still pairs: the window stayed open.
	if _, err := clients[0].confirm(t, attempts[0]); err != nil {
		t.Fatalf("a pending exchange with the right PIN: %v", err)
	}
	for i := 1; i < len(attempts); i++ {
		if _, err := clients[i].confirm(t, attempts[i]); !errors.Is(err, pairing.ErrClosed) {
			t.Errorf("attempt %d after the pairing: %v", i+1, err)
		}
	}

	// The same with the first pending one failing: the window closes.
	w = f.open(t)
	attempts = attempts[:0]
	clients = clients[:0]
	for i := range pairing.DefaultMaxFailures {
		pin := w.PIN
		if i == 0 {
			pin = wrongPIN(w.PIN)
		}
		c := newPINClient(t, f, pin, fmt.Sprintf("192.0.2.%d:5000", i+1))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		clients, attempts = append(clients, c), append(attempts, at)
	}
	if _, err := clients[0].confirm(t, attempts[0]); !errors.Is(err, pairing.ErrWrongPIN) {
		t.Fatalf("the wrong PIN: %v", err)
	}
	if _, open := f.p.Current(); open {
		t.Fatal("the fifth failure left the window open")
	}
	if _, err := clients[1].confirm(t, attempts[1]); !errors.Is(err, pairing.ErrClosed) {
		t.Errorf("a right PIN after the window closed: %v", err)
	}
	if n := len(f.devices.List()); n != 1 {
		t.Errorf("%d devices stored, want the first window's only", n)
	}
}

// breakStore makes storing a device fail until the returned func runs: the
// devices' folder takes no new file.
func (f *pinFixture) breakStore(t *testing.T) (fix func()) {
	t.Helper()
	return denied.Writes(t, f.dir)
}

// A device the engine cannot store is ErrStore, with no detail for the
// unpaired client. The window stays open for it to try again, unless that
// was the window's last attempt: then no exchange could start in it, so it
// closes instead of staying open and useless.
func TestPINExchangeStoreFailure(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	fix := f.breakStore(t)
	c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); err != pairing.ErrStore {
		t.Fatalf("a device that cannot be stored: %v, want ErrStore alone", err)
	}
	if _, open := f.p.Current(); !open {
		t.Fatal("a store failure with attempts left closed the window")
	}
	fix()
	c = newPINClient(t, f, w.PIN, "192.0.2.2:5000")
	at, err = c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); err != nil {
		t.Fatalf("trying again once the store works: %v", err)
	}

	// The last attempt of the window.
	w = f.open(t)
	for i := range pairing.DefaultMaxFailures - 1 {
		c := newPINClient(t, f, wrongPIN(w.PIN), fmt.Sprintf("192.0.2.%d:5000", i+10))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		if _, err := c.confirm(t, at); !errors.Is(err, pairing.ErrWrongPIN) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	fix = f.breakStore(t)
	c = newPINClient(t, f, w.PIN, "192.0.2.20:5000")
	at, err = c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); err != pairing.ErrStore {
		t.Fatalf("the last attempt: %v, want ErrStore", err)
	}
	fix()
	if _, open := f.p.Current(); open {
		t.Error("the window stays open with no attempt left")
	}
	c = newPINClient(t, f, w.PIN, "192.0.2.21:5000")
	if _, err := c.start(t, f); !errors.Is(err, pairing.ErrClosed) {
		t.Errorf("an exchange after the last attempt failed to store: %v, want ErrClosed", err)
	}
}

// Three exchanges started from one address block it for the window.
func TestPINExchangePerAddress(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	for i := range pairing.DefaultMaxFailuresPerIP {
		c := newPINClient(t, f, wrongPIN(w.PIN), fmt.Sprintf("192.0.2.1:%d", 5000+i))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		if _, err := c.confirm(t, at); !errors.Is(err, pairing.ErrWrongPIN) {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
	}
	c := newPINClient(t, f, w.PIN, "192.0.2.1:6000")
	if _, err := c.start(t, f); !errors.Is(err, pairing.ErrTooManyAttempts) {
		t.Errorf("a blocked address: %v", err)
	}
	other := newPINClient(t, f, w.PIN, "192.0.2.2:5000")
	at, err := other.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.confirm(t, at); err != nil {
		t.Errorf("another address with the right PIN: %v", err)
	}
}

// A window that expires, closes or is replaced between the two messages
// gives pairing_closed, even with the right PIN, and nothing pairs.
func TestPINExchangeWindowGoneBetweenSteps(t *testing.T) {
	for name, gone := range map[string]func(*testing.T, *pinFixture){
		"expired":  func(_ *testing.T, f *pinFixture) { f.advance(pairing.DefaultWindow) },
		"closed":   func(_ *testing.T, f *pinFixture) { f.p.Close() },
		"replaced": func(t *testing.T, f *pinFixture) { f.open(t) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newPINFixture(t)
			w := f.open(t)
			c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
			at, err := c.start(t, f)
			if err != nil {
				t.Fatal(err)
			}
			gone(t, f)
			if _, err := c.confirm(t, at); !errors.Is(err, pairing.ErrClosed) {
				t.Fatalf("confirmation: %v", err)
			}
			if len(f.devices.List()) != 0 || len(f.paired) != 0 {
				t.Error("paired with a gone window")
			}
		})
	}
}

// A replacing window starts with its own counts: the old window's pending
// attempts, abandoned, do not close it.
func TestPINExchangeOldAttemptsDoNotCloseTheNewWindow(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	var attempts []*pairing.PINAttempt
	for i := range pairing.DefaultMaxFailures {
		c := newPINClient(t, f, w.PIN, fmt.Sprintf("192.0.2.%d:5000", i+1))
		at, err := c.start(t, f)
		if err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, at)
	}
	w = f.open(t)
	for _, at := range attempts {
		at.Abandon()
	}
	c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.confirm(t, at); err != nil {
		t.Fatal(err)
	}
}

// A claim without the token is refused before anything is counted: the PIN
// never pairs through Claim.
func TestClaimNeedsTheToken(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	for range pairing.DefaultMaxFailures + 1 {
		if _, err := f.p.Claim(pairing.Claim{DeviceName: "x", CertificateDER: []byte("cert"), Remote: "192.0.2.1:5000"}); !errors.Is(err, pairing.ErrNoToken) {
			t.Fatalf("claim without a token: %v", err)
		}
	}
	if _, err := f.p.Claim(pairing.Claim{Token: w.Token, DeviceName: "x", CertificateDER: []byte("cert"), Remote: "192.0.2.1:5000"}); err != nil {
		t.Fatalf("the token after the refused claims: %v", err)
	}
}

// The attempt formats as its type only: it holds the exchange's secrets.
func TestPINAttemptDoesNotFormatSecrets(t *testing.T) {
	f := newPINFixture(t)
	w := f.open(t)
	c := newPINClient(t, f, w.PIN, "192.0.2.1:5000")
	at, err := c.start(t, f)
	if err != nil {
		t.Fatal(err)
	}
	defer at.Abandon()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%x"} {
		if got := fmt.Sprintf(verb, at); got != "pairing.PINAttempt" {
			t.Errorf("%s: %q", verb, got)
		}
	}
}

// newTestLogger logs everything, debug included, to buf.
func newTestLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
