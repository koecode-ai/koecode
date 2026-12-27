// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command gen writes the Go types of the Codex app-server protocol
// (package protocol) from the copy of its JSON schema kept in the
// repository: the methods the provider uses (methods.go), the types their
// parameters and results reach, and nothing marked EXPERIMENTAL (the
// engine never sends capabilities.experimentalApi). It reads the bundle's
// shape; the types are written by agentkit/protogen.
//
// Run it from the module root:
//
//	go run ./internal/provider/codex/protocol/gen          # regenerate
//	go run ./internal/provider/codex/protocol/gen -check   # exit 1 if the committed code differs
//
// The schema comes from `codex app-server generate-json-schema --out DIR`
// of the version in SchemaVersion (DIR/codex_app_server_protocol.schemas.json).
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
)

const (
	defaultSchema = "internal/provider/codex/protocol/schema/codex_app_server_protocol.schemas.json"
	defaultOut    = "internal/provider/codex/protocol/protocol_gen.go"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "exit 1 if the generated file differs from the committed one")
	schema := fs.String("schema", defaultSchema, "the schema bundle")
	out := fs.String("out", defaultOut, "the generated Go file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	src, err := os.ReadFile(*schema)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	code, err := Generate(src)
	if err != nil {
		fmt.Fprintln(stderr, "gen:", err)
		return 1
	}
	if *check {
		old, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(old, code) {
			fmt.Fprintf(stderr, "gen: %s is out of date; run go run ./internal/provider/codex/protocol/gen\n", *out)
			return 1
		}
		fmt.Fprintf(stdout, "%s is up to date\n", *out)
		return 0
	}
	if err := os.WriteFile(*out, code, 0o644); err != nil { //nolint:gosec // a generated source in the repository
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
