// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package protocol is the Agent Client Protocol v1 (JSON-RPC 2.0 over
// stdio) as Go types, generated from the copy of the official JSON
// schema of the release in SchemaVersion kept in schema/: only the
// methods of both sides the provider uses (the requests and notifications
// it sends to the agent, and the agent's ones it serves and reads), the
// types they reach, and nothing of the unstable schema.
//
// Regenerate it from the module root after changing the schema copy or
// the method lists of gen/methods.go:
//
//	go run ./internal/provider/acp/protocol/gen
//
// gen reads the schema's shape (schema.json's $defs, marked with x-side
// and x-method, and meta.json) and leaves the types to the shared
// generator (agentkit/protogen). A test of gen checks that the committed
// code is what the schema gives.
package protocol

//go:generate go run ./gen -schema schema -out protocol_gen.go
