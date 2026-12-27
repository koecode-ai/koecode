// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"tailscale.com/ipn/ipnstate"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/tailscale/tailcat"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/platform"
)

// ClientKeyFile is the engine's own Tailcat client key in its state folder
// (0600): the node key its local forwards present to remote engines. It is
// apart from KeyFile so that rotating the engine's address leaves the
// forwards' identity, which remote engines admit, alone.
const ClientKeyFile = "tailcat_client.json"

// clientKeys is ClientKeyFile's content: the legacy key, and one key per
// local client identity.
type clientKeys struct {
	Node    key.NodePrivate         `json:"node_key"`
	Clients map[string]*clientEntry `json:"clients,omitempty"`
}

// clientEntry is one local client's key, and when it was made and last
// asked for (milliseconds since 1970-01-01 UTC).
type clientEntry struct {
	Node    key.NodePrivate `json:"node_key"`
	AddedAt int64           `json:"added_at"`
	UsedAt  int64           `json:"used_at"`
}

// MaxClientIdentities bounds the local client identities with a key of
// their own. A new one beyond it takes the place of the one unused for
// longest, when that one is unused for EvictUnusedAfter and did not adopt
// the legacy key; otherwise it is refused.
const MaxClientIdentities = 64

// EvictUnusedAfter is how long an identity goes unused before a new one
// may take its place in a full table.
const EvictUnusedAfter = 90 * 24 * time.Hour

// usedAtEvery is how stale an identity's used_at may get before asking
// for its key writes the file again.
const usedAtEvery = 24 * time.Hour

var (
	// ErrBadIdentity: an identity that is not 64 lower-case hex characters.
	ErrBadIdentity = errors.New("tailcat: a client identity is the SHA-256 of its certificate, 64 lower-case hex characters")
	// ErrTooManyClients: a new identity beyond MaxClientIdentities.
	ErrTooManyClients = fmt.Errorf("tailcat: at most %d local clients have a key of their own", MaxClientIdentities)
)

// ValidIdentity reports whether id is a client identity: the SHA-256 of
// its device certificate in lower-case hex.
func ValidIdentity(id string) bool {
	if len(id) != 64 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// loadClientKeys reads ClientKeyFile, or makes the legacy key when there
// is none (made reports it, to be saved). A file that cannot be read is an
// error, never overwritten: remote engines know its keys. Only a caller
// that rewrites the file checks the clients' entries (strict): the legacy key
// does not depend on them. Called with keysMu held.
func loadClientKeys(path string, strict bool) (k clientKeys, made bool, err error) {
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(b, &k); err != nil {
			return clientKeys{}, false, fmt.Errorf("%w: %s: %v", ErrBadKeys, ClientKeyFile, err)
		}
		if k.Node.IsZero() {
			return clientKeys{}, false, fmt.Errorf("%w: %s has no key", ErrBadKeys, ClientKeyFile)
		}
		for id, c := range k.Clients {
			if strict && (c == nil || c.Node.IsZero() || !ValidIdentity(id)) {
				return clientKeys{}, false, fmt.Errorf("%w: %s has a bad client %q", ErrBadKeys, ClientKeyFile, id)
			}
		}
		return k, false, nil
	case errors.Is(err, os.ErrNotExist):
		return clientKeys{Node: key.NewNode()}, true, nil
	default:
		return clientKeys{}, false, fmt.Errorf("%w: %v", ErrBadKeys, err)
	}
}

// saveClientKeys writes ClientKeyFile (0600). Called with keysMu held.
func saveClientKeys(stateDir string, k clientKeys) error {
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("tailcat: %w", err)
	}
	b, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}
	if err := platform.WriteFileAtomic(filepath.Join(stateDir, ClientKeyFile), b); err != nil {
		return fmt.Errorf("tailcat: %w", err)
	}
	return nil
}

// ClientKey loads the engine's legacy client node key from stateDir, or
// makes and saves one: the key of the forwards that name no client, and of
// the CLI's dial.
//
// In the engine's state folder it is the legacy client key. Removal
// condition: it is removed when no in-repo client sends remote.forward
// without identity or reads forward_node_key, that is,
// when the Mac app's EngineForwardTunnel.open and
// EngineRemoteForward.forwardNodeKey and the desktop app's
// RemoteForwards.params always send identity. Then the engine answers
// invalid_params to a forward without identity, and forward_node_key leaves
// the schema.
func ClientKey(stateDir string) (key.NodePrivate, error) {
	keysMu.Lock()
	defer keysMu.Unlock()
	k, made, err := loadClientKeys(filepath.Join(stateDir, ClientKeyFile), false)
	if err != nil {
		return key.NodePrivate{}, err
	}
	if made {
		if err := saveClientKeys(stateDir, k); err != nil {
			return key.NodePrivate{}, err
		}
	}
	return k.Node, nil
}

// ClientKeyFor is the client node key of the local client identity (the
// SHA-256 of its device certificate), made and saved on first use. The
// first identity to ask, when none has a key yet, adopts the legacy key,
// which the remote engines paired before already know. A new identity
// beyond MaxClientIdentities evicts the stalest one (evictable), logged
// to logf (nil drops it), or is ErrTooManyClients when none may go.
func ClientKeyFor(stateDir, identity string, now time.Time, logf func(format string, args ...any)) (key.NodePrivate, error) {
	if !ValidIdentity(identity) {
		return key.NodePrivate{}, ErrBadIdentity
	}
	keysMu.Lock()
	defer keysMu.Unlock()
	k, made, err := loadClientKeys(filepath.Join(stateDir, ClientKeyFile), true)
	if err != nil {
		return key.NodePrivate{}, err
	}
	ms := now.UnixMilli()
	c := k.Clients[identity]
	switch {
	case c != nil && !made && time.Duration(ms-c.UsedAt)*time.Millisecond < usedAtEvery:
		return c.Node, nil
	case c != nil:
		// Only a mark of use: the key is had even when it cannot be saved
		// (a full disk must not cut a client's forwards).
		c.UsedAt = ms
		_ = saveClientKeys(stateDir, k)
		return c.Node, nil
	case len(k.Clients) >= MaxClientIdentities && !k.evict(ms, identity, logf):
		return key.NodePrivate{}, ErrTooManyClients
	default:
		c = &clientEntry{Node: key.NewNode(), AddedAt: ms, UsedAt: ms}
		if len(k.Clients) == 0 {
			// The first identity adopts the legacy client key. Removal condition: it is
			// removed when no in-repo client sends remote.forward without identity or
			// reads forward_node_key, that is, when the Mac app's
			// EngineForwardTunnel.open and EngineRemoteForward.forwardNodeKey and the
			// desktop app's RemoteForwards.params always send identity. Then the engine
			// answers invalid_params to a forward without identity, and
			// forward_node_key leaves the schema.
			c.Node = k.Node
		}
		if k.Clients == nil {
			k.Clients = map[string]*clientEntry{}
		}
		k.Clients[identity] = c
	}
	if err := saveClientKeys(stateDir, k); err != nil {
		return key.NodePrivate{}, err
	}
	return c.Node, nil
}

// evict removes the identity unused for longest, to make room for
// identity, when it is unused for EvictUnusedAfter and does not hold the
// legacy key (the remote engines paired before know it). False when none
// may go.
func (k *clientKeys) evict(nowMs int64, identity string, logf func(format string, args ...any)) bool {
	stalest := ""
	for id, c := range k.Clients {
		// The identity that adopted the legacy client key is never evicted. Removal
		// condition: it is removed when no in-repo client sends remote.forward
		// without identity or reads forward_node_key, that is, when the Mac app's
		// EngineForwardTunnel.open and EngineRemoteForward.forwardNodeKey and the
		// desktop app's RemoteForwards.params always send identity. Then the engine
		// answers invalid_params to a forward without identity, and forward_node_key
		// leaves the schema.
		if c.Node.Equal(k.Node) || time.Duration(nowMs-c.UsedAt)*time.Millisecond < EvictUnusedAfter {
			continue
		}
		if stalest == "" || c.UsedAt < k.Clients[stalest].UsedAt || (c.UsedAt == k.Clients[stalest].UsedAt && id < stalest) {
			stalest = id
		}
	}
	if stalest == "" {
		return false
	}
	if logf != nil {
		logf("tailcat: local client %s… lost its forward key, unused since %s, to make room for %s…",
			stalest[:12], time.UnixMilli(k.Clients[stalest].UsedAt).UTC().Format(time.RFC3339), identity[:12])
	}
	delete(k.Clients, stalest)
	return true
}

// NewClient is a Tailcat client to the engine at address addr with node
// key k: the one way the engine and its clients make one (a local
// forward, the CLI's dial). mapURL is the relay map of an address that
// carries only its region's id ("" is Tailcat's default); logf gets
// Tailcat's log lines (nil drops them).
func NewClient(addr string, k key.NodePrivate, mapURL string, logf func(format string, args ...any)) *tailcat.Client {
	cl := tailcat.NewClient(tailcat.Addr(expandAddress(addr)))
	cl.Key = k
	cl.DERPMapURL = mapURL
	if logf == nil {
		logf = func(string, ...any) {}
	}
	cl.Logf = logf
	return cl
}

// ServerKey is the public node key of the engine's own address, from
// stateDir's KeyFile; ok is false when there is none (or it cannot be
// read).
func ServerKey(stateDir string) (k key.NodePublic, ok bool) {
	b, err := os.ReadFile(filepath.Join(stateDir, KeyFile))
	if err != nil {
		return key.NodePublic{}, false
	}
	var ks keys
	if json.Unmarshal(b, &ks) != nil || ks.Node.IsZero() {
		return key.NodePublic{}, false
	}
	return ks.Node.Public(), true
}

// MaxAddressLen bounds a Tailcat address read from outside (a link, a
// forward, a client's configuration): the longest the engine makes, with
// its relay region inside, is a few hundred bytes.
const MaxAddressLen = 1024

// ErrBadAddress is a Tailcat address that cannot be used.
var ErrBadAddress = errors.New("not a Tailcat address")

// strictCBOR refuses indefinite lengths, which no engine writes, so that
// the engine takes the same addresses as the Apple and Android apps.
var strictCBOR = func() cbor.DecMode {
	dm, err := cbor.DecOptions{IndefLength: cbor.IndefLengthForbidden}.DecMode()
	if err != nil {
		panic(err)
	}
	return dm
}()

// definiteCBOR checks that tc carries well-formed CBOR with definite
// lengths only. A tc whose prefix or base64 is wrong passes here and is
// refused by tailcat.ParseAddr.
func definiteCBOR(tc string) error {
	rest, ok := strings.CutPrefix(tc, "tc")
	if !ok {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return nil
	}
	return strictCBOR.Wellformed(b)
}

// ParseAddress checks a Tailcat address from outside: not empty, at most
// MaxAddressLen bytes, decodable CBOR with definite lengths only (as the
// apps check it), with a server key, and not hybrid; it never panics.
//
// A hybrid address is one of a server that uses Tailcat's experimental
// post-quantum handshake (tailcat.Server.Hybrid), which has no fallback to
// the usual one. No engine serves one, and the apps' Tailcat cannot use it,
// so the engine refuses it as they do.
func ParseAddress(tc string) (ci tailcat.ConnInfo, err error) {
	if tc == "" || len(tc) > MaxAddressLen {
		return tailcat.ConnInfo{}, fmt.Errorf("%w: %d bytes", ErrBadAddress, len(tc))
	}
	defer func() {
		if r := recover(); r != nil {
			ci, err = tailcat.ConnInfo{}, fmt.Errorf("%w: %v", ErrBadAddress, r)
		}
	}()
	if err := definiteCBOR(tc); err != nil {
		return tailcat.ConnInfo{}, fmt.Errorf("%w: %v", ErrBadAddress, err)
	}
	ci, err = tailcat.ParseAddr(tailcat.Addr(tc))
	if err != nil {
		return tailcat.ConnInfo{}, fmt.Errorf("%w: %v", ErrBadAddress, err)
	}
	if ci.ServerPublic.IsZero() {
		return tailcat.ConnInfo{}, fmt.Errorf("%w: no server key", ErrBadAddress)
	}
	if ci.Hybrid {
		return tailcat.ConnInfo{}, fmt.Errorf("%w: a hybrid (post-quantum) address", ErrBadAddress)
	}
	return ci, nil
}

// ClientDirect reads an established client's current peer without sending a
// ping. Call only after DialTCPPort succeeds and before Close. By then the
// client's backend is set and never replaced.
//
// Tailcat v0.8.0 exposes Status on Server and on the backend, but not on
// Client. Remove this adapter when Client exposes Status. Restrict access
// to the actual backend type and its exported method, without assuming
// memory offsets or copying locks. TestRemoteForward exercises this on
// a live client so dependency updates cannot silently lose diagnostics.
func ClientDirect(cl *tailcat.Client, k key.NodePublic) (direct, ok bool) {
	lb := reflect.ValueOf(cl).Elem().FieldByName("lb")
	if lb.Kind() != reflect.Pointer || lb.IsNil() || lb.Type().Elem().Name() != "locoBackend" || lb.Type().Elem().PkgPath() != "github.com/tailscale/tailcat" {
		return false, false
	}
	backend, ok := reflect.NewAt(lb.Type().Elem(), lb.UnsafePointer()).Interface().(interface{ Status() *ipnstate.Status })
	if !ok {
		return false, false
	}
	return peerDirect(backend.Status(), k)
}
