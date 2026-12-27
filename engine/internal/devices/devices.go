// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package devices makes the engine's device rpcs (the methods of x-callee
// client: webview.*, clipboard.copy, browser.open_url…) on behalf of a
// session, on the client where the user is.
//
// The caller (koecode mcp) names the session, the method and, when the
// user asked for a place, a Where. Where a call goes is decided here and
// nowhere else (Resolve), from structured signals only, never from when a
// client connected:
//
//  1. the client the caller asked for (Where): the app of the engine's
//     computer, or a client named by its device, its name or its kind. It
//     must be connected with the method's device capability; else the call
//     fails, and no other client is tried;
//  2. for a call on the page already open (webview.navigate,
//     webview.screenshot, webview.console_logs), the client where the
//     session's last webview.open went, while it is connected with the
//     capability;
//  3. the client that sent the session's last prompt (session.send, typed
//     or spoken), when it is connected with the capability. It is known by
//     its device, not by its connection, so a reconnection keeps it;
//  4. else the app of the engine's computer (the Mac app, the desktop
//     app), when it is connected with the capability. The Target says
//     which client of rule 3 it passed over (Missed), so the agent can tell
//     the user it did not open where they are;
//  5. else none: unavailable, naming the capability and the clients that
//     could be named in a Where.
//
// A Where may also carry Fits, what the call needs of its client besides
// the capability (open_webview: reaching this computer's loopback); a
// client that does not fit is passed over as one without the capability.
//
// The capability each method needs is the schema's (x-device-capability),
// in the generated koewire.DeviceCapabilities.
//
// A connection of role session is never a target. The call times out after
// DefaultTimeout and fails at once when the connection closes; it never
// enters the event rings (it is an rpc, not an event).
//
// The package knows the connections only through what the server exposes
// (Clients) and does not import the server.
package devices

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// ErrNoCapability: no connected client has the capability the call needs.
var ErrNoCapability = errors.New("no connected client has the device capability")

func init() { rpc.RegisterCode(ErrNoCapability, koewire.RPCErrorCodeUnavailable) }

// DefaultTimeout is how long a device rpc waits for its answer.
const DefaultTimeout = 30 * time.Second

// Client is a connected client as the server exposes it.
type Client struct {
	// Identity is who the client is across connections: its paired
	// device's id, the role of the app of the engine's machine, or the
	// connection's id for any other local client (which has no device).
	// LastPrompt answers with it.
	Identity string
	// ClientID is the connection's id (welcome.client_id).
	ClientID string
	// DeviceID is the paired device ("" for a local client).
	DeviceID string
	// Role is what admission made the connection.
	Role koewire.Role
	// Kind and Name are what the client said it is (hello), when it did.
	Kind koewire.ClientKind
	Name string
	// Caps are the device rpcs it can serve: hello.device_capabilities.
	Caps []koewire.DeviceCapability
	// Capabilities are the protocol capabilities it announced:
	// hello.capabilities (localhost_tunnel says it can reach this
	// computer's loopback through the engine).
	Capabilities []koewire.Capability
	// ConnectedAt is when the connection was opened; the server makes it
	// distinct for every connection, so it orders them.
	ConnectedAt time.Time
	// Conn is the connection as the registry sees it, for its Call.
	Conn rpc.Conn
}

// Has reports whether the client announced capability c.
func (c Client) Has(dc koewire.DeviceCapability) bool { return slices.Contains(c.Caps, dc) }

// Clients is what the Service needs from the server.
type Clients interface {
	// DeviceClients are the authenticated connections that are open.
	DeviceClients() []Client
	// LastPrompt is the client that sent the session's last prompt
	// (session.send, typed or spoken by the user), if any did since the
	// engine started. The engine's own messages to a session (its notices,
	// a plan's, another session's) never go through session.send, so they
	// never change it.
	LastPrompt(sessionID string) (Prompter, bool)
}

// Prompter is the client that sent a session's last prompt.
type Prompter struct {
	// Identity is the client's (Client.Identity).
	Identity string
	// Name and Kind are what it said it is when it sent it, to name it
	// while it is not connected.
	Name string
	Kind koewire.ClientKind
}

// Missed is the client of the session's last prompt that a call passed
// over (rule 4).
type Missed struct {
	// Label names it for the agent: its name and kind.
	Label string
	// Connected says it is connected but cannot take the call (no
	// capability, or it does not fit); false: it is not connected.
	Connected bool
}

// Caller makes a call on a client's connection: *rpc.Registry.
type Caller interface {
	Call(ctx context.Context, conn rpc.Conn, m koewire.AnyRPCMethod, params any) (any, error)
}

// Target is the client a call went to.
type Target struct {
	// Identity, ClientID, DeviceID, Role, Kind and Name are the client's
	// (Client).
	Identity string
	ClientID string
	DeviceID string
	Role     koewire.Role
	Kind     koewire.ClientKind
	Name     string
	// Capabilities are the client's hello.capabilities (Client).
	Capabilities []koewire.Capability
	// LastPrompt says it was chosen as the client of the session's last
	// prompt.
	LastPrompt bool
	// Missed is the client of the session's last prompt when the call
	// went to this computer instead (rule 4); nil otherwise.
	Missed *Missed
}

// Computer reports whether the target runs on the engine's computer: a
// local connection, by its role (the Mac app, the desktop app, or a cli
// that serves device rpcs); a Mac app paired to another engine is a device
// here.
func (t Target) Computer() bool { return isComputer(t.Role) }

func isComputer(r koewire.Role) bool {
	return r == koewire.RoleMacApp || r == koewire.RoleDesktopApp || r == koewire.RoleCLI
}

// computerRank ranks the local clients for rule 4: the apps (Mac app,
// desktop app) before any other local client.
func computerRank(r koewire.Role) int {
	if r == koewire.RoleCLI {
		return 1
	}
	return 0
}

// Where is the place a caller asks a call to go to, instead of the
// default (the package's rule).
type Where struct {
	// Computer asks for the app of the engine's computer.
	Computer bool
	// Name asks for a client by its device id, its identity, its name or
	// its kind (ios, ipad, android, mac_app, desktop_app), case ignored; a
	// part of a name is enough when it names one device only.
	Name string
	// Fits is what the call needs of its client besides the capability;
	// nil: nothing.
	Fits func(Target) bool
}

// Asked reports whether w names a place (Computer or Name).
func (w Where) Asked() bool { return w.Computer || strings.TrimSpace(w.Name) != "" }

// Service makes device rpcs for sessions.
type Service struct {
	clients Clients
	caller  Caller
	// Timeout of every call (DefaultTimeout when zero).
	Timeout time.Duration

	mu sync.Mutex
	// pages is, per session, the Identity of the client where its last
	// webview.open went (rule 2).
	pages map[string]string
}

// New makes a Service over the server's clients and its registry.
func New(clients Clients, caller Caller) *Service {
	return &Service{clients: clients, caller: caller, Timeout: DefaultTimeout, pages: map[string]string{}}
}

// Forget drops what the Service keeps of a session that is gone: where its
// page is.
func (s *Service) Forget(sessionID string) {
	s.mu.Lock()
	delete(s.pages, strings.ToLower(sessionID))
	s.mu.Unlock()
}

// onPage are the device rpcs that act on the page webview.open opened.
var onPage = map[string]bool{
	koewire.MethodWebviewNavigate:    true,
	koewire.MethodWebviewScreenshot:  true,
	koewire.MethodWebviewConsoleLogs: true,
}

// Call calls method, a device rpc, for the session on the client the
// package's rule chooses (no Where), and returns its result and the client
// it went to.
//
// params is the method's generated params type (*koewire.XParams) or a
// map[string]any of its fields; its session_id is set to sessionID. The
// result is the method's generated result type (*koewire.XResult).
//
// It fails, as an *rpc.Error, with:
//   - unknown_method when method is not a device rpc (koewire.DeviceCapabilities);
//   - invalid_params when params do not make the method's params;
//   - unavailable, as Resolve, when no client is chosen;
//   - the client's own error (unknown_method when it cannot do it: no
//     other client is tried);
//   - unavailable when the time runs out or the connection closes first.
//
// When the call reached a client, the Target is that client's, also on
// failure.
func (s *Service) Call(ctx context.Context, sessionID, method string, params any) (any, Target, error) {
	if _, ok := koewire.DeviceCapabilities[method]; !ok {
		return nil, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnknownMethod, "%s is not a device rpc", method)
	}
	m, typed, err := withSession(method, sessionID, params)
	if err != nil {
		return nil, Target{}, err
	}
	c, t, err := s.resolve(sessionID, method, Where{})
	if err != nil {
		return nil, Target{}, err
	}
	return s.call(ctx, sessionID, method, c, t, m, typed)
}

// Resolve is the client a call of method for the session goes to, by the
// package's rule with w, without calling it. It fails, as an *rpc.Error,
// with unknown_method when method is not a device rpc and with unavailable
// when no client is chosen: its message names the capability and, when
// some connected client could do it, those clients, to name in a Where.
func (s *Service) Resolve(sessionID, method string, w Where) (Target, error) {
	_, t, err := s.resolve(sessionID, method, w)
	return t, err
}

// Able are the clients that could serve method, most recent first: every
// candidate, not only the one Call would choose (copy_to_clipboard also
// writes to every Mac app and desktop app).
func (s *Service) Able(method string) []Target {
	dc, ok := koewire.DeviceCapabilities[method]
	if !ok {
		return nil
	}
	var out []Target
	for _, c := range s.able(dc) {
		out = append(out, targetOf(c, false))
	}
	return out
}

// CallOn is Call on the client of the connection clientID (a Target's
// ClientID, as Resolve and Able give them) instead of the one Call would
// choose. It fails as Call does, and with unavailable when that client is
// no longer connected or lost the capability.
func (s *Service) CallOn(ctx context.Context, sessionID, method, clientID string, params any) (any, Target, error) {
	dc, ok := koewire.DeviceCapabilities[method]
	if !ok {
		return nil, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnknownMethod, "%s is not a device rpc", method)
	}
	m, typed, err := withSession(method, sessionID, params)
	if err != nil {
		return nil, Target{}, err
	}
	for _, c := range s.able(dc) {
		if c.ClientID == clientID {
			return s.call(ctx, sessionID, method, c, targetOf(c, s.isLastPrompt(sessionID, c)), m, typed)
		}
	}
	return nil, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "client %s is not connected with the device capability %s", clientID, dc)
}

// call makes the call on c with the Service's timeout; a webview.open that
// succeeded makes c the client of the session's page (rule 2), and a
// browser.open_url that succeeded leaves the session with no page there:
// the page went to a browser, which the calls on the page cannot reach.
func (s *Service) call(ctx context.Context, sessionID, method string, c Client, t Target, m koewire.AnyRPCMethod, typed any) (any, Target, error) {
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := s.caller.Call(ctx, c.Conn, m, typed)
	if err == nil && (method == koewire.MethodWebviewOpen || method == koewire.MethodBrowserOpenURL) {
		key := strings.ToLower(sessionID)
		s.mu.Lock()
		if s.pages == nil {
			s.pages = map[string]string{}
		}
		if method == koewire.MethodWebviewOpen {
			s.pages[key] = c.Identity
		} else {
			delete(s.pages, key)
		}
		s.mu.Unlock()
	}
	return res, t, err
}

// targetOf is the Target of a call to c.
func targetOf(c Client, last bool) Target {
	return Target{
		Identity: c.Identity, ClientID: c.ClientID, DeviceID: c.DeviceID,
		Role: c.Role, Kind: c.Kind, Name: c.Name, Capabilities: c.Capabilities, LastPrompt: last,
	}
}

// candidates are the clients that could serve a call, most recent first:
// every open connection that is not of role session, with its capabilities
// read (capable false: whatever it announced).
func (s *Service) candidates() []Client {
	var out []Client
	for _, cl := range s.clients.DeviceClients() {
		if cl.Role == koewire.RoleSession || cl.Role == koewire.RoleUnauthenticated || cl.Conn == nil {
			continue
		}
		out = append(out, cl)
	}
	// Most recent first; the stable sort keeps the server's order on a tie.
	// Of several connections of one client, the one it uses now.
	slices.SortStableFunc(out, func(a, b Client) int { return b.ConnectedAt.Compare(a.ConnectedAt) })
	return out
}

// able are the clients that could serve a call needing dc, most recent
// first.
func (s *Service) able(dc koewire.DeviceCapability) []Client {
	var able []Client
	for _, cl := range s.candidates() {
		if cl.Has(dc) {
			able = append(able, cl)
		}
	}
	return able
}

// isLastPrompt reports whether c is the client of the session's last
// prompt.
func (s *Service) isLastPrompt(sessionID string, c Client) bool {
	pr, ok := s.clients.LastPrompt(sessionID)
	return ok && pr.Identity != "" && pr.Identity == c.Identity
}

// resolve is the package's rule: the client for a call of method for the
// session, with its Target.
func (s *Service) resolve(sessionID, method string, w Where) (Client, Target, error) {
	dc, ok := koewire.DeviceCapabilities[method]
	if !ok {
		return Client{}, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnknownMethod, "%s is not a device rpc", method)
	}
	able := s.able(dc)
	fits := func(c Client) bool { return w.Fits == nil || w.Fits(targetOf(c, false)) }
	chosen := func(c Client) (Client, Target, error) {
		return c, targetOf(c, s.isLastPrompt(sessionID, c)), nil
	}
	byIdentity := func(id string) (Client, bool) {
		for _, c := range able {
			if c.Identity == id && fits(c) {
				return c, true
			}
		}
		return Client{}, false
	}

	// 1. The place the caller asked for.
	if w.Asked() {
		c, err := s.asked(w, dc)
		if err != nil {
			return Client{}, Target{}, err
		}
		if !fits(c) {
			return Client{}, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s cannot take this call", label(c))
		}
		return chosen(c)
	}
	// 2. The client of the session's page.
	if onPage[method] {
		s.mu.Lock()
		id := s.pages[strings.ToLower(sessionID)]
		s.mu.Unlock()
		if c, ok := byIdentity(id); ok && id != "" {
			return chosen(c)
		}
	}
	// 3. The client of the session's last prompt.
	pr, prompted := s.clients.LastPrompt(sessionID)
	prompted = prompted && pr.Identity != ""
	if prompted {
		if c, ok := byIdentity(pr.Identity); ok {
			return chosen(c)
		}
	}
	// 4. The app of the engine's computer.
	if c, ok := computer(able, fits); ok {
		c, t, err := chosen(c)
		if prompted && pr.Identity != c.Identity {
			t.Missed = s.missed(pr)
		}
		return c, t, err
	}
	// 5. None.
	var others []Client
	for _, c := range able {
		if fits(c) {
			others = append(others, c)
		}
	}
	if len(others) == 0 {
		return Client{}, Target{}, fmt.Errorf("%w %s", ErrNoCapability, dc)
	}
	return Client{}, Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable,
		"neither the client the user last wrote or spoke from nor this computer's app is connected with the device capability %s; connected clients that have it: %s",
		dc, labels(others))
}

// missed is the client of the last prompt, pr, as a Target's Missed: by
// its connection when it is connected, else by what it said it was.
func (s *Service) missed(pr Prompter) *Missed {
	for _, c := range s.candidates() {
		if c.Identity == pr.Identity {
			return &Missed{Label: label(c), Connected: true}
		}
	}
	return &Missed{Label: label(Client{Name: pr.Name, Kind: pr.Kind, ClientID: pr.Identity})}
}

// asked is the client w names (rule 1), with the capability dc.
func (s *Service) asked(w Where, dc koewire.DeviceCapability) (Client, error) {
	all := s.candidates()
	if w.Computer {
		if c, ok := computer(s.able(dc), nil); ok {
			return c, nil
		}
		for _, c := range all {
			if isComputer(c.Role) {
				return Client{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s does not have the device capability %s", label(c), dc)
			}
		}
		return Client{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "this computer's KoeCode app is not connected")
	}
	named := matching(all, w.Name)
	if len(named) == 0 {
		return Client{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "no connected client is named %q; connected: %s", strings.TrimSpace(w.Name), labels(all))
	}
	if ids := identities(named); len(ids) > 1 {
		return Client{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%q names more than one connected client: %s", strings.TrimSpace(w.Name), labels(named))
	}
	for _, c := range named {
		if c.Has(dc) {
			return c, nil
		}
	}
	return Client{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s does not have the device capability %s", label(named[0]), dc)
}

// computer is the client of rule 4 among cs (most recent first): the app
// of the engine's computer, else another local client, that fits.
func computer(cs []Client, fits func(Client) bool) (Client, bool) {
	for rank := range 2 {
		for _, c := range cs {
			if isComputer(c.Role) && computerRank(c.Role) == rank && (fits == nil || fits(c)) {
				return c, true
			}
		}
	}
	return Client{}, false
}

// matching are the clients name names: by device id, identity, connection,
// name or kind, case ignored; else those whose name contains it.
func matching(all []Client, name string) []Client {
	n := strings.ToLower(strings.TrimSpace(name))
	if n == "" {
		return nil
	}
	var exact, part []Client
	for _, c := range all {
		switch {
		case n == strings.ToLower(c.DeviceID), n == strings.ToLower(c.Identity), n == strings.ToLower(c.ClientID),
			n == strings.ToLower(c.Name), n == string(c.Kind):
			exact = append(exact, c)
		case c.Name != "" && strings.Contains(strings.ToLower(c.Name), n):
			part = append(part, c)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return part
}

// identities are the distinct identities of cs.
func identities(cs []Client) []string {
	var out []string
	for _, c := range cs {
		if !slices.Contains(out, c.Identity) {
			out = append(out, c.Identity)
		}
	}
	return out
}

// label names a client for the agent: its name and kind, and "this
// computer" for the app of the engine's computer.
func label(c Client) string {
	l := c.Name
	switch {
	case l != "" && c.Kind != "":
		l += " (" + string(c.Kind) + ")"
	case l == "":
		l = string(c.Kind)
	}
	if l == "" {
		l = "client " + c.ClientID
	}
	if isComputer(c.Role) {
		l += ", this computer"
	}
	return l
}

// labels names the clients of cs, one per identity; "none" when empty.
func labels(cs []Client) string {
	var out []string
	seen := map[string]bool{}
	for _, c := range cs {
		if seen[c.Identity] {
			continue
		}
		seen[c.Identity] = true
		out = append(out, label(c))
	}
	if len(out) == 0 {
		return "none"
	}
	return strings.Join(out, ", ")
}

// withSession is the method's descriptor, and params made the method's
// generated params type with the session's id in session_id.
func withSession(method, sessionID string, params any) (koewire.AnyRPCMethod, any, error) {
	rm, ok := koewire.RPCMethodByName(method)
	if !ok {
		return nil, nil, rpc.Errorf(koewire.RPCErrorCodeUnknownMethod, "%s is not a method of the schema", method)
	}
	var m map[string]any
	switch p := params.(type) {
	case nil:
		m = map[string]any{}
	case map[string]any:
		m = make(map[string]any, len(p)+1)
		for k, v := range p {
			m[k] = v
		}
	default:
		var ok bool
		if m, ok = koewire.ToMap(params); !ok {
			return nil, nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s: params %T do not encode", method, params)
		}
	}
	m["session_id"] = strings.ToLower(sessionID)
	typed, err := rm.ParseParamsAny(&koewire.RPC{Method: method, Params: m})
	if err != nil {
		return nil, nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%s: %v", method, err)
	}
	return rm, typed, nil
}

// Announced reports whether the client announced capability c in its
// hello.
func (t Target) Announced(c koewire.Capability) bool { return slices.Contains(t.Capabilities, c) }

// String is the target for logs.
func (t Target) String() string {
	return fmt.Sprintf("%s (%s %s, client %s)", t.Name, t.Role, t.Kind, t.ClientID)
}
