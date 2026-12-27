// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// The bounds of a permission request's options, whatever the agent sends:
// at most maxPermissionOptions options (the first ones), each name cut to
// maxOptionNameRunes characters. An option whose id is empty, longer than
// maxOptionIDBytes, not UTF-8 or already listed is dropped: it could not be
// answered by.
const (
	maxPermissionOptions = 16
	maxOptionNameRunes   = 200
	maxOptionIDBytes     = 256
)

// permissionOptions are the options a permission request lists
// (pending_permission.options and its chat item's), the one place they are
// decided for every agent: none for a question; the agent's own when it
// names some (ev.Options), bounded; otherwise the engine's, which carry no
// name: allow once, allow always when the request offers it
// (ev.AllowAlways), reject once. A tool the session's role is asked about
// every time (alwaysAsked) never lists an allow_always option, the agent's
// or the engine's.
func permissionOptions(ev provider.Event, question, alwaysAsked bool) []koewire.PermissionOption {
	if question {
		return nil
	}
	var opts []koewire.PermissionOption
	seen := map[string]bool{}
	for _, o := range ev.Options {
		if len(opts) == maxPermissionOptions {
			break
		}
		if o.OptionID == "" || len(o.OptionID) > maxOptionIDBytes || !utf8.ValidString(o.OptionID) || seen[o.OptionID] {
			continue
		}
		if alwaysAsked && o.Kind == koewire.PermissionOptionKindAllowAlways {
			continue
		}
		seen[o.OptionID] = true
		if o.Name != nil {
			o.Name = koewire.OptString(boundName(*o.Name))
		}
		opts = append(opts, o)
	}
	if len(opts) > 0 {
		return opts
	}
	opts = []koewire.PermissionOption{{OptionID: provider.PermissionOptionAllowOnce, Kind: koewire.PermissionOptionKindAllowOnce}}
	if ev.AllowAlways && !alwaysAsked {
		opts = append(opts, koewire.PermissionOption{OptionID: provider.PermissionOptionAllowAlways, Kind: koewire.PermissionOptionKindAllowAlways})
	}
	return append(opts, koewire.PermissionOption{OptionID: provider.PermissionOptionRejectOnce, Kind: koewire.PermissionOptionKindRejectOnce})
}

// boundName is an option's name as valid UTF-8 of at most
// maxOptionNameRunes characters.
func boundName(name string) string {
	name = strings.ToValidUTF8(name, "�")
	if utf8.RuneCountInString(name) <= maxOptionNameRunes {
		return name
	}
	n := 0
	for i := range name {
		if n == maxOptionNameRunes {
			return name[:i]
		}
		n++
	}
	return name
}

// hasOptionKind reports whether opts offer an option of kind.
func hasOptionKind(opts []koewire.PermissionOption, kind koewire.PermissionOptionKind) bool {
	_, ok := optionOfKind(opts, kind)
	return ok
}

// optionOfKind is the first option of kind in opts.
func optionOfKind(opts []koewire.PermissionOption, kind koewire.PermissionOptionKind) (koewire.PermissionOption, bool) {
	for _, o := range opts {
		if o.Kind == kind {
			return o, true
		}
	}
	return koewire.PermissionOption{}, false
}

// chooseOption is the option of the open request's opts an answer picks,
// the one place a decision becomes an option: the one a.OptionID names,
// else the one of a.Granted and a.Always's kind (allow: allow_once;
// always: allow_always; deny: reject_once, else reject_always). It never
// widens the answer: a decision whose kind the request does not offer, an
// id that is not one of opts, or an option of a kind the engine does not
// know (it could not tell the agent's answer nor its outcome) is
// provider.ErrInvalidAnswer.
func chooseOption(opts []koewire.PermissionOption, a provider.PermissionAnswer) (koewire.PermissionOption, error) {
	if a.OptionID != "" {
		for _, o := range opts {
			if o.OptionID == a.OptionID {
				if !o.Kind.Known() {
					return o, fmt.Errorf("session: option %q is of a kind the engine does not know (%q): %w", o.OptionID, o.Kind, provider.ErrInvalidAnswer)
				}
				return o, nil
			}
		}
		return koewire.PermissionOption{}, fmt.Errorf("session: option %q is not one of the open request's: %w", a.OptionID, provider.ErrInvalidAnswer)
	}
	kinds := []koewire.PermissionOptionKind{koewire.PermissionOptionKindRejectOnce, koewire.PermissionOptionKindRejectAlways}
	switch {
	case a.Granted && a.Always:
		kinds = []koewire.PermissionOptionKind{koewire.PermissionOptionKindAllowAlways}
	case a.Granted:
		kinds = []koewire.PermissionOptionKind{koewire.PermissionOptionKindAllowOnce}
	}
	for _, k := range kinds {
		if o, ok := optionOfKind(opts, k); ok {
			return o, nil
		}
	}
	return koewire.PermissionOption{}, fmt.Errorf("session: the open request offers no %s option: %w", kinds[0], provider.ErrInvalidAnswer)
}

// optionAnswer is what an option of kind answers: granted, and granted for
// the rest of the session (always). Only allow options grant.
func optionAnswer(kind koewire.PermissionOptionKind) (granted, always bool) {
	switch kind {
	case koewire.PermissionOptionKindAllowOnce:
		return true, false
	case koewire.PermissionOptionKindAllowAlways:
		return true, true
	}
	return false, false
}
