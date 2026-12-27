// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command gen writes the Go types of the Agent Client Protocol v1
// (package protocol) from the copy of its JSON schema kept in the
// repository (schema/schema.json and schema/meta.json): the methods of
// both sides the provider uses (methods.go) and the types their
// parameters and results reach. It reads only the stable schema: what is
// in schema.unstable.json is never generated. It reads the schema's shape;
// the types are written by agentkit/protogen.
//
// Run it from the module root:
//
//	go run ./internal/provider/acp/protocol/gen          # regenerate
//	go run ./internal/provider/acp/protocol/gen -check   # exit 1 if the committed code differs
//
// The schema comes from schema/v1/ of the agentclientprotocol/agent-client-protocol
// repository at tag schema-v<SchemaVersion>.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	defaultSchema = "internal/provider/acp/protocol/schema"
	defaultOut    = "internal/provider/acp/protocol/protocol_gen.go"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "exit 1 if the generated file differs from the committed one")
	schema := fs.String("schema", defaultSchema, "the folder with schema.json and meta.json")
	out := fs.String("out", defaultOut, "the generated Go file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	types, err := os.ReadFile(filepath.Join(*schema, "schema.json"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	meta, err := os.ReadFile(filepath.Join(*schema, "meta.json"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	code, err := Generate(types, meta)
	if err != nil {
		fmt.Fprintln(stderr, "gen:", err)
		return 1
	}
	if *check {
		old, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(old, code) {
			fmt.Fprintf(stderr, "gen: %s is out of date; run go run ./internal/provider/acp/protocol/gen\n", *out)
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
