// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"strings"
	"testing"
)

// TestTypeScriptKeys: keys.ts has a member per key that reaches the desktop, with the tuple of its arguments in
// their order (a plural's a number), no member for a key the desktop does not get, the position of each plural's
// argument, and the header that says it is generated and how to regenerate it.
func TestTypeScriptKeys(t *testing.T) {
	cat, probs := load(t, swiftFS(t))
	file, err := GenerateTypeScript(cat, probs)
	if err != nil {
		t.Fatal(err)
	}
	if file.Path != "desktop/packages/texts/src/generated/keys.ts" {
		t.Fatalf("path %s", file.Path)
	}
	ts := string(file.Data)
	for _, want := range []string{
		"// SPDX-License-Identifier: GPL-3.0-or-later\n",
		"// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts typescript`.\n",
		"  /** Cancel */\n  readonly \"cancel\": readonly [];\n",
		"  readonly \"delete_title\": readonly [name: TextArgument];\n",
		"  readonly \"lines_more\": readonly [count: number];\n",
		"  readonly \"plan_steps_done\": readonly [done: TextArgument, total: TextArgument, who: TextArgument];\n",
		"  readonly \"plan_desktop_only\": readonly [];\n",
		"  readonly \"plan_mac_desktop\": readonly [];\n",
		"export type TextKey = keyof TextArguments;\n",
		"  \"lines_more\": 0,\n",
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("keys.ts lacks %q:\n%s", want, ts)
		}
	}
	for _, absent := range []string{`"plan_mac_only"`, `"plan_mac_phones"`, `"delete_title": 0`} {
		if strings.Contains(ts, absent) {
			t.Errorf("keys.ts has %s, which is not the desktop's or not a plural", absent)
		}
	}
	// A reserved word cannot label a tuple's element.
	fs := edit(t, validFS(), "common.en.arb", `"delete_title": "Delete “{name}”?"`, `"delete_title": "Delete “{default}”?"`)
	fs = edit(t, fs, "common.en.arb", `"name": {"type": "string"}`, `"default": {"type": "string"}`)
	fs = edit(t, fs, "common.es.arb", `«{name}»`, `«{default}»`)
	cat, probs = load(t, fs)
	if file, err = GenerateTypeScript(cat, probs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file.Data), `"delete_title": readonly [defaultValue: TextArgument]`) {
		t.Errorf("a reserved word as a label:\n%s", file.Data)
	}
	// A catalog that breaks a rule gives no file.
	fs = edit(t, validFS(), "common.es.arb", `"cancel": "Cancelar",`, ``)
	cat, probs = load(t, fs)
	if _, err := GenerateTypeScript(cat, probs); err == nil {
		t.Fatal("keys.ts from a broken catalog")
	}
}

// TestTypeScriptSpoken: keys.ts has a member per phrase of the voice that reaches the desktop, with no argument or
// the object of its arguments by name, none for a phrase the desktop does not get, and the union SpokenKey.
func TestTypeScriptSpoken(t *testing.T) {
	fs := edit(t, spokenFS(), "spoken.en.arb", `"spoken_permission_read_detail": "I need`, `"spoken_mac_only": "{count} on the Mac",
  "@spoken_mac_only": {"x-platforms": ["mac"], "x-platforms-reason": "Only the Mac.", "placeholders": {"count": {"type": "int"}}},
  "spoken_permission_other_detail": "I need permission for {tool}: {detail}.",
  "@spoken_permission_other_detail": {"placeholders": {"tool": {"type": "string"}, "detail": {"type": "string"}}},
  "spoken_permission_read_detail": "I need`)
	fs = edit(t, fs, "spoken.es.arb", `"spoken_permission_read_detail": "Necesito`, `"spoken_mac_only": "{count} en el Mac",
  "spoken_permission_other_detail": "Necesito permiso para {tool}: {detail}.",
  "spoken_permission_read_detail": "Necesito`)
	cat, probs := load(t, fs)
	file, err := GenerateTypeScript(cat, probs)
	if err != nil {
		t.Fatal(err)
	}
	ts := string(file.Data)
	for _, want := range []string{
		"export interface SpokenArguments {\n",
		"  /** I need permission for {tool}: {detail}. */\n  readonly \"spoken_permission_other_detail\": readonly [arguments: { readonly \"tool\": TextArgument; readonly \"detail\": TextArgument }];\n",
		"  readonly \"spoken_permission_read_detail\": readonly [arguments: { readonly \"detail\": TextArgument }];\n",
		"  /** Hello, this is a voice test in English. */\n  readonly \"spoken_test_phrase\": readonly [];\n",
		"export type SpokenKey = keyof SpokenArguments;\n",
	} {
		if !strings.Contains(ts, want) {
			t.Errorf("keys.ts lacks %q:\n%s", want, ts)
		}
	}
	if strings.Contains(ts, "spoken_mac_only") {
		t.Error("keys.ts has a phrase the desktop does not get")
	}
	// The interface's keys do not get the voice's phrases.
	if iface, _, _ := strings.Cut(ts, "export type TextKey"); strings.Contains(iface, "spoken_") {
		t.Error("TextArguments has a phrase of the voice")
	}
}
