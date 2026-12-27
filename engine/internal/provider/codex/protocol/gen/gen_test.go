// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"testing"
)

// Regenerating the types from the schema copy gives the
// committed code.
func TestGeneratedCodeMatchesSchema(t *testing.T) {
	src, err := os.ReadFile("../schema/codex_app_server_protocol.schemas.json")
	if err != nil {
		t.Fatal(err)
	}
	code, err := Generate(src)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../protocol_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(code, committed) {
		t.Fatal("protocol_gen.go is out of date: run go run ./internal/provider/codex/protocol/gen from the module root")
	}
	again, err := Generate(src)
	if err != nil || !bytes.Equal(again, code) {
		t.Fatal("the generator is not deterministic")
	}
}

// Every configured method exists in the schema (Generate fails otherwise)
// and nothing experimental gets a type.
func TestExperimentalLeftOut(t *testing.T) {
	committed, err := os.ReadFile("../protocol_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"type ToolRequestUserInputParams", "type PlanThreadItem", "type ToolRequestUserInputResponse"} {
		if bytes.Contains(committed, []byte(name)) {
			t.Errorf("%s is EXPERIMENTAL and was generated", name)
		}
	}
}
