// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// kinds are the kinds of opts, in order.
func kinds(opts []koewire.PermissionOption) []koewire.PermissionOptionKind {
	out := []koewire.PermissionOptionKind{}
	for _, o := range opts {
		out = append(out, o.Kind)
	}
	return out
}

// An agent that names no options gets the engine's: allow once, allow
// always only when offered and not for a tool asked every time, reject
// once, with their fixed ids and no name. A question lists none.
func TestPermissionOptionsBuiltByTheEngine(t *testing.T) {
	once := koewire.PermissionOption{OptionID: provider.PermissionOptionAllowOnce, Kind: koewire.PermissionOptionKindAllowOnce}
	always := koewire.PermissionOption{OptionID: provider.PermissionOptionAllowAlways, Kind: koewire.PermissionOptionKindAllowAlways}
	reject := koewire.PermissionOption{OptionID: provider.PermissionOptionRejectOnce, Kind: koewire.PermissionOptionKindRejectOnce}
	for _, c := range []struct {
		name        string
		ev          provider.Event
		question    bool
		alwaysAsked bool
		want        []koewire.PermissionOption
	}{
		{"with always", provider.Event{AllowAlways: true}, false, false, []koewire.PermissionOption{once, always, reject}},
		{"without always", provider.Event{}, false, false, []koewire.PermissionOption{once, reject}},
		{"always on a tool asked every time", provider.Event{AllowAlways: true}, false, true, []koewire.PermissionOption{once, reject}},
		{"empty list of the agent's", provider.Event{Options: []koewire.PermissionOption{}}, false, false, []koewire.PermissionOption{once, reject}},
		{"question", provider.Event{AllowAlways: true}, true, false, nil},
		{"question with the agent's options", provider.Event{Options: []koewire.PermissionOption{once}}, true, false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := permissionOptions(c.ev, c.question, c.alwaysAsked)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("options %+v, want %+v", got, c.want)
			}
		})
	}
}

// The agent's own options are kept as it names them, an unknown kind too;
// one that could not be answered by (empty, oversized, invalid or repeated
// id) is dropped, and so is allow_always on a tool asked every time.
func TestPermissionOptionsOfTheAgent(t *testing.T) {
	name := "Allow for this project"
	agent := []koewire.PermissionOption{
		{OptionID: "proceed_once", Kind: koewire.PermissionOptionKindAllowOnce, Name: &name},
		{OptionID: "proceed_always", Kind: koewire.PermissionOptionKindAllowAlways},
		{OptionID: "modify", Kind: "modify_and_allow"},
		{OptionID: "", Kind: koewire.PermissionOptionKindRejectOnce},
		{OptionID: strings.Repeat("x", maxOptionIDBytes+1), Kind: koewire.PermissionOptionKindRejectOnce},
		{OptionID: "bad\xff", Kind: koewire.PermissionOptionKindRejectOnce},
		{OptionID: "proceed_once", Kind: koewire.PermissionOptionKindRejectOnce},
		{OptionID: "cancel", Kind: koewire.PermissionOptionKindRejectAlways},
	}
	got := permissionOptions(provider.Event{Options: agent}, false, false)
	want := []koewire.PermissionOption{agent[0], agent[1], agent[2], agent[7]}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("options %+v, want %+v", got, want)
	}
	got = permissionOptions(provider.Event{Options: agent}, false, true)
	if k := kinds(got); !reflect.DeepEqual(k, []koewire.PermissionOptionKind{koewire.PermissionOptionKindAllowOnce, "modify_and_allow", koewire.PermissionOptionKindRejectAlways}) {
		t.Fatalf("kinds on a tool asked every time %v, want no allow_always", k)
	}
}

// Attacker: a request with 100 options named with 10 KB each lists the
// first 16, each name cut to 200 characters of valid UTF-8.
func TestPermissionOptionsBounded(t *testing.T) {
	big := strings.Repeat("ñ", 5*1024) // 10 KB, two bytes a character
	bad := strings.Repeat("a", 199) + "\xffñ" + strings.Repeat("b", 10*1024)
	var agent []koewire.PermissionOption
	for i := range 100 {
		n := big
		if i%2 == 1 {
			n = bad
		}
		agent = append(agent, koewire.PermissionOption{OptionID: fmt.Sprintf("opt-%d", i), Kind: koewire.PermissionOptionKindAllowOnce, Name: &n})
	}
	got := permissionOptions(provider.Event{Options: agent}, false, false)
	if len(got) != maxPermissionOptions {
		t.Fatalf("%d options, want %d", len(got), maxPermissionOptions)
	}
	for i, o := range got {
		if o.OptionID != fmt.Sprintf("opt-%d", i) || o.Name == nil {
			t.Fatalf("option %d: %+v", i, o)
		}
		if !utf8.ValidString(*o.Name) || utf8.RuneCountInString(*o.Name) != maxOptionNameRunes {
			t.Fatalf("option %d: name of %d characters (valid %v), want %d", i, utf8.RuneCountInString(*o.Name), utf8.ValidString(*o.Name), maxOptionNameRunes)
		}
	}
	if *got[0].Name != strings.Repeat("ñ", maxOptionNameRunes) {
		t.Fatalf("name cut inside a character: %q", *got[0].Name)
	}
	if *got[1].Name != strings.Repeat("a", 199)+"�" {
		t.Fatalf("invalid byte not replaced: %q", *got[1].Name)
	}
	// The caller's options are not changed.
	if *agent[0].Name != big {
		t.Fatal("the agent's option was changed in place")
	}
}

// The one translation of a decision into an option: allow is allow_once,
// always allow_always, deny reject_once and else reject_always; never a
// wider one. An option id is taken as named, if it is the request's and of
// a kind the engine knows.
func TestChooseOption(t *testing.T) {
	once := koewire.PermissionOption{OptionID: "o", Kind: koewire.PermissionOptionKindAllowOnce}
	always := koewire.PermissionOption{OptionID: "a", Kind: koewire.PermissionOptionKindAllowAlways}
	rejectOnce := koewire.PermissionOption{OptionID: "r", Kind: koewire.PermissionOptionKindRejectOnce}
	rejectAlways := koewire.PermissionOption{OptionID: "R", Kind: koewire.PermissionOptionKindRejectAlways}
	unknown := koewire.PermissionOption{OptionID: "u", Kind: "allow_with_edits"}
	all := []koewire.PermissionOption{once, always, rejectOnce, rejectAlways, unknown}
	allow := provider.PermissionAnswer{Granted: true}
	allowAlways := provider.PermissionAnswer{Granted: true, Always: true}
	deny := provider.PermissionAnswer{}
	byID := func(id string) provider.PermissionAnswer { return provider.PermissionAnswer{OptionID: id} }
	for _, c := range []struct {
		name string
		opts []koewire.PermissionOption
		a    provider.PermissionAnswer
		want string // "" = provider.ErrInvalidAnswer
	}{
		{"allow", all, allow, "o"},
		{"allow_always", all, allowAlways, "a"},
		{"deny", all, deny, "r"},
		{"deny without reject_once", []koewire.PermissionOption{once, rejectAlways}, deny, "R"},
		{"allow without allow_once", []koewire.PermissionOption{always, rejectOnce}, allow, ""},
		{"allow_always without allow_always", []koewire.PermissionOption{once, rejectOnce}, allowAlways, ""},
		{"deny without a reject", []koewire.PermissionOption{once, always}, deny, ""},
		{"no options", nil, allow, ""},
		{"by id, allow_once", all, byID("o"), "o"},
		{"by id, reject_always", all, byID("R"), "R"},
		{"by id, the decision ignored", all, provider.PermissionAnswer{OptionID: "r", Granted: true, Always: true}, "r"},
		{"unknown id", all, byID("nope"), ""},
		{"unknown kind", all, byID("u"), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := chooseOption(c.opts, c.a)
			if c.want == "" {
				if !errors.Is(err, provider.ErrInvalidAnswer) {
					t.Fatalf("got %+v, %v; want ErrInvalidAnswer", got, err)
				}
				return
			}
			if err != nil || got.OptionID != c.want {
				t.Fatalf("got %+v, %v; want option %s", got, err, c.want)
			}
		})
	}
	for _, c := range []struct {
		kind            koewire.PermissionOptionKind
		granted, always bool
	}{
		{koewire.PermissionOptionKindAllowOnce, true, false},
		{koewire.PermissionOptionKindAllowAlways, true, true},
		{koewire.PermissionOptionKindRejectOnce, false, false},
		{koewire.PermissionOptionKindRejectAlways, false, false},
	} {
		if g, a := optionAnswer(c.kind); g != c.granted || a != c.always {
			t.Errorf("%s answers granted %v always %v, want %v %v", c.kind, g, a, c.granted, c.always)
		}
	}
}
