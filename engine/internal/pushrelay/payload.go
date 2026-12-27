// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package pushrelay

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/webpush"
	"koecode.ai/engine/internal/wire/koewire"
)

// PlaintextVersion is the version of PushPayload and PushResolved.
const PlaintextVersion = 2

// MaxCiphertext is the relay's cap on one item's payload, decoded.
const MaxCiphertext = 2048

// MaxPlaintext is the longest plaintext whose ciphertext fits the relay's
// cap: the PushPayload size rule.
const MaxPlaintext = MaxCiphertext - webpush.Overhead

// errNoFit: the alert does not fit even with every string clipped, which
// only ids, codes or options too many for the cap could cause.
var errNoFit = errors.New("pushrelay: the alert does not fit the relay's payload")

// newAlertID is a random alert id, 16 bytes in unpadded base64url: the id
// of the test alert, the only alert not of an event.
func newAlertID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // crypto/rand.Read never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// fit is p as JSON within MaxPlaintext bytes. When it is longer, the
// string arguments of the alert's title and body (nested ones too) and the
// labels of its reply's options are clipped to one length, the longest that
// fits, at a character boundary with «…»; when even one character each does
// not fit, the English texts of the title and of the body are clipped the
// same way. Ids, the family, the reason, the codes and the number of
// options are never cut.
func fit(p koewire.PushPayload) ([]byte, error) {
	if b, err := json.Marshal(p); err != nil || len(b) <= MaxPlaintext {
		return b, err
	}
	args := func(n int) (koewire.PushPayload, []byte) {
		q := p
		q.Alert.Title = clipText(p.Alert.Title, n, -1)
		q.Alert.Body = clipText(p.Alert.Body, n, -1)
		if r := p.Alert.Reply; r != nil && len(r.Options) > 0 {
			c := *r
			c.Options = make([]koewire.AlertReplyOption, len(r.Options))
			for i, o := range r.Options {
				o.Label = ids.ClipWithin(o.Label, n)
				c.Options[i] = o
			}
			q.Alert.Reply = &c
		}
		b, _ := json.Marshal(q)
		return q, b
	}
	if q, b := args(1); len(b) > MaxPlaintext {
		english := func(n int) []byte {
			r := q
			r.Alert.Title.Text = ids.ClipWithin(q.Alert.Title.Text, n)
			r.Alert.Body.Text = ids.ClipWithin(q.Alert.Body.Text, n)
			b, _ := json.Marshal(r)
			return b
		}
		return longestFit(max(runes(q.Alert.Body.Text), runes(q.Alert.Title.Text)), english)
	}
	return longestFit(longestArg(p.Alert), func(n int) []byte { _, b := args(n); return b })
}

// longestFit is build(n) for the largest n in 1…hi whose JSON fits, by
// bisection (a longer cap never gives a shorter payload).
func longestFit(hi int, build func(n int) []byte) ([]byte, error) {
	lo, best := 1, []byte(nil)
	for lo <= hi {
		mid := (lo + hi) / 2
		if b := build(mid); len(b) <= MaxPlaintext {
			lo, best = mid+1, b
		} else {
			hi = mid - 1
		}
	}
	if best == nil {
		return nil, errNoFit
	}
	return best, nil
}

func runes(s string) int { return utf8.RuneCountInString(s) }

// longestArg is the length, in characters, of the longest string argument
// of a's title and body, or label of its options.
func longestArg(a koewire.Alert) int {
	n := max(maxString(a.Title.Args), maxString(a.Body.Args))
	if a.Reply != nil {
		for _, o := range a.Reply.Options {
			n = max(n, runes(o.Label))
		}
	}
	return n
}

func maxString(v any) int {
	n := 0
	switch v := v.(type) {
	case string:
		return runes(v)
	case map[string]any:
		for k, e := range v {
			if _, isCode := e.(string); isCode && k == "code" && isText(v) {
				continue
			}
			n = max(n, maxString(e))
		}
	case []any:
		for _, e := range v {
			n = max(n, maxString(e))
		}
	}
	return n
}

// clipText is t with every string argument, nested Texts' included (their
// English text too, but never a code), clipped to n characters; t's own
// English text is clipped to english characters, or kept when negative.
// The caller's maps are not touched.
func clipText(t koewire.Text, n, english int) koewire.Text {
	if t.Args != nil {
		t.Args = clipArgs(t.Args, n)
	}
	if english >= 0 {
		t.Text = ids.ClipWithin(t.Text, english)
	}
	return t
}

func clipArgs(m map[string]any, n int) map[string]any {
	out := make(map[string]any, len(m))
	text := isText(m)
	for k, v := range m {
		if s, ok := v.(string); ok && k == "code" && text {
			out[k] = s
			continue
		}
		out[k] = clipValue(v, n)
	}
	return out
}

func clipValue(v any, n int) any {
	switch v := v.(type) {
	case string:
		return ids.ClipWithin(v, n)
	case map[string]any:
		return clipArgs(v, n)
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = clipValue(e, n)
		}
		return out
	}
	return v
}

// isText reports whether m is a nested Text (koewire.Text.Value): it has a code.
func isText(m map[string]any) bool {
	_, ok := m["code"].(string)
	return ok
}
