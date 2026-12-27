// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package pairing is the engine's pairing window: PIN, single-use token,
// failed attempts and the trusted devices it adds. It knows no protocol: the
// server turns a Claim and its errors into KoeWire frames.
package pairing

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/pairlink"
)

// Pairing defaults.
const (
	// DefaultWindow is how long a pairing window stays open.
	DefaultWindow = 5 * time.Minute
	// DefaultMaxFailures closes the window after this many wrong
	// PINs or tokens in total.
	DefaultMaxFailures = 5
	// DefaultMaxFailuresPerIP rejects an address after this many
	// wrong PINs or tokens, for the rest of the window.
	DefaultMaxFailuresPerIP = 3
	// maxDeviceNameRunes bounds the name a device gives itself.
	maxDeviceNameRunes = 100
)

// Config is what a Pairing needs.
type Config struct {
	// Identity is the engine's (its certificate goes in pairing_success and
	// its fingerprint in the link).
	Identity *identity.Identity
	// Devices is where a paired device is stored.
	Devices *identity.Devices
	// EngineName is the engine's display name now, the n of the links made
	// from then on (the machine's host name when nil or when it returns "").
	EngineName func() string
	// Direct returns the bound port and link hosts from one snapshot.
	Direct func() (int, []string)
	// OnWindowChanged runs outside the lock after each commit or closure.
	OnWindowChanged func()
	// Tailcat is the engine's Tailcat address for the link's tc (nil or
	// empty: none). While the tunnel is starting
	// it waits for it, until it runs or ctx ends.
	Tailcat func(ctx context.Context, wait bool) (address, state string)
	// Window, MaxFailures and MaxFailuresPerIP (the defaults when zero).
	Window           time.Duration
	MaxFailures      int
	MaxFailuresPerIP int
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// OnPaired is called, outside any lock, after a device paired.
	OnPaired func(identity.Device)
	// OnWindowClosed is called, outside any lock, each time the open
	// window closes: a device paired, Close, too many failures, or it
	// expired (a timer, not only when next looked at).
	OnWindowClosed func()
	// OnWindowReplaced is called, outside any lock, each time Open
	// replaces the open window with a new one (a new code): the old link
	// no longer pairs.
	OnWindowReplaced func()
	// OnActiveChanged is called, outside any lock, each time Active
	// changes: an Open begins (before it asks Tailcat for the address),
	// fails, or the window it opened closes.
	OnActiveChanged func()
	// Logger (discarded when nil). It never receives PINs or tokens.
	Logger *slog.Logger
}

// Window is an open pairing window as pairing.open returns it. PIN is
// empty when the window opened without a TCP port: the PIN only pairs over
// the local network, and the link is the way then.
type Window struct {
	RelayState string
	PIN        string
	Token      string
	Link       string
	ExpiresAt  time.Time
}

// Pairing is the pairing window of the legacy (PIN) and link (token)
// flows, shared by both protocols. At most one window is open at a time.
type Pairing struct {
	cfg Config
	log *slog.Logger

	mu           sync.Mutex
	generation   uint64
	openedWindow bool
	window       *pairingWindow
	// closedWindow says the window closed while p.mu was held: unlock
	// runs OnWindowClosed. replacedWindow says Open replaced it: unlock
	// runs OnWindowReplaced.
	closedWindow, replacedWindow bool
	// opening counts the Opens in course; active is Active as the last
	// unlock told it (OnActiveChanged).
	opening int
	active  bool
}

// Active reports whether a device may be pairing now: a window is open,
// or an Open is in course. The engine's remote access, on by default,
// runs only then or with a device paired (remote.Service).
func (p *Pairing) Active() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeLocked()
}

func (p *Pairing) activeLocked() bool { return p.window != nil || p.opening > 0 }

type pairingWindow struct {
	Window
	link pairlink.Link
	// links are the links it has had, the current one last.
	links []string
	// expiry closes the window when it expires.
	expiry   *time.Timer
	opened   time.Time
	failures int
	perIP    map[string]int
}

// New makes a Pairing with no window open.
func New(cfg Config) (*Pairing, error) {
	if cfg.Identity == nil || cfg.Devices == nil {
		return nil, errors.New("pairing: pairing needs the identity and the devices store")
	}
	if cfg.Window <= 0 {
		cfg.Window = DefaultWindow
	}
	if cfg.MaxFailures <= 0 {
		cfg.MaxFailures = DefaultMaxFailures
	}
	if cfg.MaxFailuresPerIP <= 0 {
		cfg.MaxFailuresPerIP = DefaultMaxFailuresPerIP
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Pairing{cfg: cfg, log: log}, nil
}

// engineName is the n of a new link: the engine's name now, else the
// machine's host name.
func (p *Pairing) engineName() string {
	if p.cfg.EngineName != nil {
		if n := p.cfg.EngineName(); n != "" {
			return n
		}
	}
	return pairlink.Hostname()
}

// dropLocked closes the open window. Called with p.mu held; the unlock
// that follows tells OnWindowClosed.
func (p *Pairing) dropLocked() {
	if p.window == nil {
		return
	}
	if p.window.expiry != nil {
		p.window.expiry.Stop()
	}
	p.window = nil
	p.closedWindow = true
}

// unlock releases p.mu, then runs OnWindowClosed when the window closed
// meanwhile, OnWindowReplaced when Open replaced it, and OnActiveChanged
// when Active changed.
func (p *Pairing) unlock() {
	changed := p.openedWindow || p.closedWindow
	p.openedWindow = false
	closed, replaced := p.closedWindow, p.replacedWindow
	p.closedWindow, p.replacedWindow = false, false
	active := p.activeLocked()
	activeChanged := active != p.active
	p.active = active
	p.mu.Unlock()
	if changed && p.cfg.OnWindowChanged != nil {
		p.cfg.OnWindowChanged()
	}
	if closed && p.cfg.OnWindowClosed != nil {
		p.cfg.OnWindowClosed()
	}
	if replaced && p.cfg.OnWindowReplaced != nil {
		p.cfg.OnWindowReplaced()
	}
	if activeChanged && p.cfg.OnActiveChanged != nil {
		p.cfg.OnActiveChanged()
	}
}

// expire closes w when it is still the open window at its expiry.
func (p *Pairing) expire(w *pairingWindow) {
	p.mu.Lock()
	if p.window == w {
		p.dropLocked()
		p.log.Info("pairing window expired")
	}
	p.unlock()
}

// WindowGeneration is zero unless a window has committed. Unlike Current
// this observation never triggers callbacks. The expiry timer closes it.
func (p *Pairing) WindowGeneration() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.window == nil {
		return 0
	}
	return p.generation
}

// ErrNoListener is returned by Open when the engine has no TCP port (serve
// --listen none, or connections from the local network off) nor a Tailcat
// address: no device could reach it to pair.
var ErrNoListener = errors.New("pairing: no device could reach the engine: remote access is not running and the engine is not open to the local network")

// Open opens a pairing window with a new PIN and token, replacing the one
// open, if any (the schema's pairing.open). Without a TCP port
// the tunnel is the only way to pair, so a tunnel that is starting is
// waited for, up to ctx; with the port the window opens at once, and its
// link carries the tunnel's address only when it already runs. It fails
// with ErrNoListener while there is neither a TCP port nor a Tailcat
// address; with only the address, the link carries no hosts (h is empty)
// and the window no PIN.
func (p *Pairing) Open(ctx context.Context) (Window, error) {
	// In course, the Open makes the pairing Active before it asks for the
	// Tailcat address (OnActiveChanged): remote access on by default
	// starts for it. Its end leaves Active to the window it opened, if any.
	p.mu.Lock()
	p.opening++
	p.unlock()
	defer func() {
		p.mu.Lock()
		p.opening--
		p.unlock()
	}()
	var port int
	var linkHosts []string
	if p.cfg.Direct != nil {
		port, linkHosts = p.cfg.Direct()
	}
	tc, state := "", "off"
	if p.cfg.Tailcat != nil {
		tc, state = p.cfg.Tailcat(ctx, port <= 0)
	}
	if port <= 0 && tc == "" {
		return Window{}, ErrNoListener
	}
	var pin string
	if port > 0 {
		var err error
		if pin, err = newPIN(); err != nil {
			return Window{}, err
		}
	}
	// A random 128-bit token.
	token := ids.Token(16)
	p.mu.Lock()
	defer p.unlock()
	now := p.cfg.Now()
	w := &pairingWindow{
		Window: Window{
			RelayState: state,
			PIN:        pin,
			Token:      token,
			ExpiresAt:  now.Add(p.cfg.Window),
		},
		opened: now,
		perIP:  map[string]int{},
	}
	w.link = pairlink.Link{
		Hosts:   linkHosts,
		Port:    port,
		FP:      p.cfg.Identity.FingerprintHex(),
		Token:   token,
		Name:    p.engineName(),
		Tailcat: tc,
	}
	w.Link = w.link.String()
	w.links = []string{w.Link}
	replaced := p.window != nil
	if replaced && p.window.expiry != nil {
		p.window.expiry.Stop()
	}
	p.window = w
	p.generation++
	p.openedWindow = true
	p.replacedWindow = replaced
	w.expiry = time.AfterFunc(p.cfg.Window, func() { p.expire(w) })
	p.log.Info("pairing window opened", "expires_at", w.ExpiresAt.Format(time.RFC3339), "replaced", replaced, "hosts", len(linkHosts), "tailcat", tc != "")
	return w.Window, nil
}

// Refresh follows the relay's state signal outside the pairing lock. A
// replacement or claim during startup must never return a different code.
func (p *Pairing) Refresh(ctx context.Context, link string) (Window, bool) {
	p.mu.Lock()
	w := p.openLocked()
	if w == nil || w.Link != link || p.cfg.Tailcat == nil {
		p.unlock()
		return Window{}, false
	}
	p.unlock()
	address, state := p.cfg.Tailcat(ctx, true)
	p.mu.Lock()
	defer p.unlock()
	if p.openLocked() != w {
		return Window{}, false
	}
	w.link.Tailcat = address
	w.Link = w.link.String()
	w.links = append(w.links, w.Link)
	w.RelayState = state
	return w.Window, true
}

// Close closes the pairing window, if open (the schema's pairing.close).
func (p *Pairing) Close() {
	p.mu.Lock()
	defer p.unlock()
	if p.window != nil {
		p.dropLocked()
		p.log.Info("pairing window closed")
	}
}

// CloseLink closes the window whose link is link, and no other: Open may have
// replaced it since. Any link the window has had names it (Refresh changes
// it).
func (p *Pairing) CloseLink(link string) {
	p.mu.Lock()
	defer p.unlock()
	if p.window != nil && slices.Contains(p.window.links, link) {
		p.dropLocked()
		p.log.Info("pairing window closed")
	}
}

// Current returns the open window, if there is one that has not expired.
func (p *Pairing) Current() (Window, bool) {
	p.mu.Lock()
	defer p.unlock()
	w := p.openLocked()
	if w == nil {
		return Window{}, false
	}
	return w.Window, true
}

// openLocked returns the open window, closing it first when it expired.
func (p *Pairing) openLocked() *pairingWindow {
	if p.window != nil && !p.cfg.Now().Before(p.window.ExpiresAt) {
		p.dropLocked()
		p.log.Info("pairing window expired")
	}
	return p.window
}

// Why a claim failed. The server turns them into KoeWire frames, with English
// texts.
var (
	// ErrNoCertificate: the client presented no certificate to pair.
	ErrNoCertificate = errors.New("pairing: no client certificate")
	// ErrClosed: no pairing window is open (for a PIN: none with a PIN).
	ErrClosed = errors.New("pairing: no pairing window is open")
	// ErrTooManyAttempts: the address failed too many times in this window.
	ErrTooManyAttempts = errors.New("pairing: too many failed attempts")
	// ErrWrongPIN and ErrWrongToken: the secret does not match.
	ErrWrongPIN   = errors.New("pairing: wrong PIN")
	ErrWrongToken = errors.New("pairing: wrong token")
	// ErrStore: the paired device could not be stored. The window stays
	// open unless that was its last PIN attempt.
	ErrStore = errors.New("pairing: cannot store the paired device")
	// ErrNoToken: a claim without the link's token (the PIN goes through
	// StartPIN). Nothing is counted.
	ErrNoToken = errors.New("pairing: a claim needs the link's token")
	// ErrInvalidExchange: a PIN exchange message that is wrong whatever the
	// PIN (a session id or share of the wrong size, a low-order share).
	// Nothing is counted.
	ErrInvalidExchange = errors.New("pairing: invalid PIN exchange message")
	// ErrNoExchange: a confirmation with no PIN exchange pending (none
	// started, or it was already confirmed or abandoned).
	ErrNoExchange = errors.New("pairing: no PIN exchange pending")
)

// Claim is a device asking to pair with the link's token, the name it gives
// itself and the certificate it will connect with. The PIN never travels in
// a claim: it is the exchange of StartPIN.
type Claim struct {
	Token, DeviceName string
	// CertificateDER is the client certificate of the connection.
	CertificateDER []byte
	// Remote is the client's address (host or host:port), counted for the
	// per-address limit.
	Remote string
	// Client is the connection's id, for the log.
	Client string
	// NodeKey is the Tailcat node key of a connection that came through
	// the tunnel ("" otherwise): the paired device gets it.
	NodeKey string
}

// Paired is a successful claim: the stored device and the engine's
// certificate, which the device pins.
type Paired struct {
	Device identity.Device
	// CertificateDER is the engine's certificate.
	CertificateDER []byte
}

// Claim checks a token claim against the open window. On success the device
// is stored, the window closes (the token is single-use) and OnPaired runs;
// the caller tells the client and closes its connection, which reconnects
// with its now trusted certificate. A claim without a token is ErrNoToken,
// which counts nothing.
func (p *Pairing) Claim(req Claim) (Paired, error) {
	if len(req.CertificateDER) == 0 {
		return Paired{}, ErrNoCertificate
	}
	if req.Token == "" {
		return Paired{}, ErrNoToken
	}
	ip := RemoteIP(req.Remote)

	p.mu.Lock()
	w, err := p.admitLocked(req.Client, ip)
	if err != nil {
		p.unlock()
		return Paired{}, err
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(w.Token)) != 1 {
		w.failures++
		w.perIP[ip]++
		closed := p.closeIfSpentLocked(w)
		failures := w.failures
		p.unlock()
		p.log.Warn("pairing failed", "client", req.Client, "remote", ip, "by_token", true, "failures", failures, "window_closed", closed)
		return Paired{}, ErrWrongToken
	}
	return p.pairLocked(req, w, ip, true)
}

// admitLocked is the open window a pairing attempt from ip may be tried
// against: ErrClosed when none is open, ErrTooManyAttempts when the address
// is blocked. Called with p.mu held.
func (p *Pairing) admitLocked(client, ip string) (*pairingWindow, error) {
	w := p.openLocked()
	if w == nil {
		p.log.Info("pairing attempt with no window open", "client", client, "remote", ip)
		return nil, ErrClosed
	}
	if w.perIP[ip] >= p.cfg.MaxFailuresPerIP {
		p.log.Warn("pairing attempt from a blocked address", "client", client, "remote", ip)
		return nil, ErrTooManyAttempts
	}
	return w, nil
}

// closeIfSpentLocked closes w when it has used up its attempts and is still
// the open window; it reports whether it did. Called with p.mu held.
func (p *Pairing) closeIfSpentLocked(w *pairingWindow) bool {
	if w.failures < p.cfg.MaxFailures || p.window != w {
		return false
	}
	p.dropLocked()
	return true
}

// pairLocked stores the device of a claim whose secret matched, closes the
// window and runs OnPaired. Called with p.mu held; it releases it. When the
// device cannot be stored the answer is ErrStore, without the detail (the
// caller is not paired yet), and the window stays open for the device to
// try again, unless w is the window of a PIN attempt that was its last:
// that window could start no other exchange, so it closes.
func (p *Pairing) pairLocked(req Claim, w *pairingWindow, ip string, byToken bool) (Paired, error) {
	dev, err := p.cfg.Devices.AddWithNodeKey(DeviceName(req.DeviceName), req.CertificateDER, "", req.NodeKey)
	if err != nil {
		closed := !byToken && p.closeIfSpentLocked(w)
		p.unlock()
		p.log.Error("cannot store the paired device", "client", req.Client, "err", err, "window_closed", closed)
		return Paired{}, ErrStore
	}
	p.dropLocked()
	p.unlock()

	p.log.Info("device paired", "client", req.Client, "device", dev.ID, "name", dev.Name, "remote", ip, "by_token", byToken)
	if p.cfg.OnPaired != nil {
		p.cfg.OnPaired(dev)
	}
	return Paired{
		Device:         dev,
		CertificateDER: p.cfg.Identity.CertificateDER(),
	}, nil
}

// DeviceName is the name a device gave itself, cleaned: no control
// characters, at most 100 runes; "" when it gave none, for the clients to
// name it in their language.
func DeviceName(name string) string {
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name))
	if utf8.RuneCountInString(name) > maxDeviceNameRunes {
		name = string([]rune(name)[:maxDeviceNameRunes])
	}
	return name
}

// RemoteIP is the host of a host:port address (the address itself when it
// has no port).
func RemoteIP(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return addr
}

// newPIN is a uniformly random 6-digit PIN.
func newPIN() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}
