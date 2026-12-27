// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package protocol is the Codex app-server protocol (JSON-RPC 2.0 over
// stdio) as Go types, generated from the copy of the schema of the
// Codex release in SchemaVersion kept in schema/: only the methods the
// provider uses, the types they reach, and nothing marked EXPERIMENTAL.
//
// Regenerate it from the module root after changing the schema copy or
// the method lists of gen/methods.go:
//
//	go run ./internal/provider/codex/protocol/gen
//
// gen reads the schema bundle's shape and leaves the types to the shared
// generator (agentkit/protogen). A test of gen checks that the committed
// code is what the schema gives.
package protocol

//go:generate go run ./gen -schema schema/codex_app_server_protocol.schemas.json -out protocol_gen.go
