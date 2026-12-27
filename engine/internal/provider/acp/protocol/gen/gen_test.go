// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func readSchema(t *testing.T) (schema, meta []byte) {
	t.Helper()
	schema, err := os.ReadFile("../schema/schema.json")
	if err != nil {
		t.Fatal(err)
	}
	meta, err = os.ReadFile("../schema/meta.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema, meta
}

// Regenerating the types from the schema copy gives the committed code.
func TestGeneratedCodeMatchesSchema(t *testing.T) {
	schema, meta := readSchema(t)
	code, err := Generate(schema, meta)
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile("../protocol_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(code, committed) {
		t.Fatal("protocol_gen.go is out of date: run go run ./internal/provider/acp/protocol/gen from the module root")
	}
	again, err := Generate(schema, meta)
	if err != nil || !bytes.Equal(again, code) {
		t.Fatal("the generator is not deterministic")
	}
}

// The header carries both licences, and only the methods the engine uses
// get types: nothing of the unstable schema, nor the stable methods the
// engine never calls.
func TestOnlyUsedStableMethods(t *testing.T) {
	committed, err := os.ReadFile("../protocol_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(committed)
	if !strings.Contains(src, "SPDX-License-Identifier: GPL-3.0-or-later AND Apache-2.0\n") {
		t.Error("the header lacks the double licence")
	}
	for _, name := range []string{
		// Stable, not used.
		"type AuthenticateRequest", "type LogoutRequest", "type ListSessionsRequest",
		"type DeleteSessionRequest", "type CreateElicitationRequest", "MethodAuthenticate",
		// Only in schema.unstable.json.
		"type ForkSessionRequest", "type SetProviderRequest", "type AuthStatusRequest",
		"MethodSessionFork", "MethodProvidersList", "MethodMcpMessage",
	} {
		if strings.Contains(src, name) {
			t.Errorf("%s was generated", name)
		}
	}
	for _, name := range []string{
		"type InitializeRequest", "type InitializeResponse", "type NewSessionRequest",
		"type PromptRequest", "type PromptResponse", "type CancelNotification",
		"type SessionNotification", "type RequestPermissionRequest", "type RequestPermissionResponse",
		"type ReadTextFileRequest", "type WriteTextFileRequest", "type CreateTerminalRequest",
		"type WaitForTerminalExitResponse", "type LoadSessionRequest", "type ResumeSessionRequest",
		"type CloseSessionRequest", "type SetSessionModeRequest", "type McpServerStdio",
		"MethodElicitationCreate", "const ProtocolV1 ProtocolVersion = 1",
	} {
		if !strings.Contains(src, name) {
			t.Errorf("%s is missing", name)
		}
	}
}

// A method missing from meta.json or from the schema, or another protocol
// version, is an error instead of a silent gap.
func TestSchemaMismatch(t *testing.T) {
	schema, meta := readSchema(t)
	if _, err := Generate(schema, bytes.Replace(meta, []byte(`"version": 1`), []byte(`"version": 2`), 1)); err == nil {
		t.Error("another protocol version was accepted")
	}
	if _, err := Generate(schema, bytes.Replace(meta, []byte(`"session/prompt"`), []byte(`"session/other"`), 1)); err == nil {
		t.Error("a method missing from meta.json was accepted")
	}
	if _, err := Generate(bytes.ReplaceAll(schema, []byte(`"x-method": "fs/read_text_file"`), []byte(`"x-method": "fs/other"`)), meta); err == nil {
		t.Error("a method without types was accepted")
	}
}
