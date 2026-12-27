// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	acpprotocol "koecode.ai/engine/internal/provider/acp/protocol"
	codexprotocol "koecode.ai/engine/internal/provider/codex/protocol"
)

// The repository's generators and what they write, from the module root.
const (
	codexGen       = "./internal/provider/codex/protocol/gen"
	codexGenerated = "internal/provider/codex/protocol/protocol_gen.go"
	codexBundle    = "codex-rs/app-server-protocol/schema/json/codex_app_server_protocol.schemas.json"
	acpGen         = "./internal/provider/acp/protocol/gen"
	acpGenerated   = "internal/provider/acp/protocol/protocol_gen.go"
)

// checkCodexSchema runs the repository's generator on the app-server
// bundle of Codex's latest release and compares its code with the
// committed one: a difference is a change in what the engine speaks.
func checkCodexSchema(ctx context.Context, w *watch) report {
	rel, v, err := w.net.latestTag(ctx, codexRepo, codexTag)
	if err != nil {
		return report{err: err}
	}
	bundle, err := w.net.rawFile(ctx, codexRepo, rel.Tag, codexBundle)
	if err != nil {
		return report{err: err}
	}
	dir, err := os.MkdirTemp("", "agentwatch-codex-")
	if err != nil {
		return report{err: err}
	}
	defer os.RemoveAll(dir)
	schema := filepath.Join(dir, "schema.json")
	if err := os.WriteFile(schema, bundle, 0o600); err != nil {
		return report{err: err}
	}
	links := fmt.Sprintf("Release: %s\nSchema: https://github.com/%s/blob/%s/%s", rel.URL, codexRepo, rel.Tag, codexBundle)
	return generatedReport(ctx, "Codex", codexprotocol.SchemaVersion, v, codexGen, codexGenerated, schema, dir, links,
		"Copy the bundle into `internal/provider/codex/protocol/schema/`, raise `SchemaVersion` in `gen/methods.go`, regenerate and adapt the provider.")
}

// checkACPSchema does the same with schema/v1 of ACP's latest v1 schema
// release.
func checkACPSchema(ctx context.Context, w *watch) report {
	rel, v, err := w.net.latestTag(ctx, acpRepo, acpSchemaTag)
	if err != nil {
		return report{err: err}
	}
	dir, err := os.MkdirTemp("", "agentwatch-acp-")
	if err != nil {
		return report{err: err}
	}
	defer os.RemoveAll(dir)
	schemaDir := filepath.Join(dir, "schema")
	if err := os.Mkdir(schemaDir, 0o700); err != nil {
		return report{err: err}
	}
	for _, f := range []string{"schema.json", "meta.json"} {
		data, err := w.net.rawFile(ctx, acpRepo, rel.Tag, "schema/v1/"+f)
		if err != nil {
			return report{err: err}
		}
		if err := os.WriteFile(filepath.Join(schemaDir, f), data, 0o600); err != nil {
			return report{err: err}
		}
	}
	links := fmt.Sprintf("Release: %s\nSchema: https://github.com/%s/tree/%s/schema/v1", rel.URL, acpRepo, rel.Tag)
	if next, nv, err := w.net.latestTag(ctx, acpRepo, acpNextTag); err == nil {
		links += fmt.Sprintf("\nNext major schema: %s (%s)", nv, next.URL)
	}
	return generatedReport(ctx, "ACP", acpprotocol.SchemaVersion, v, acpGen, acpGenerated, schemaDir, dir, links,
		"Copy `schema.json` and `meta.json` into `internal/provider/acp/protocol/schema/`, raise `SchemaVersion` in `gen/methods.go`, regenerate and adapt the provider.")
}

// generatedReport runs gen (a generator package) on schema into dir and
// compares the code with the committed file generated.
func generatedReport(ctx context.Context, name, pinned, latest, gen, generated, schema, dir, links, todo string) report {
	out := filepath.Join(dir, "protocol_gen.go")
	cmd := exec.CommandContext(ctx, "go", "run", gen, "-schema", schema, "-out", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		body := fmt.Sprintf("The repository's generator (`%s`) fails on the schema of %s %s (the code is generated from %s):\n\n```\n%s\n```\n\n%s\n\n%s\n",
			gen, name, latest, pinned, truncate(strings.TrimSpace(stderr.String()), 4000), links, todo)
		return report{finding: true, summary: fmt.Sprintf("%s: the generator fails on %s", latest, name), body: body}
	}
	old, err := os.ReadFile(generated)
	if err != nil {
		return report{err: err}
	}
	now, err := os.ReadFile(out)
	if err != nil {
		return report{err: err}
	}
	if bytes.Equal(old, now) {
		s := fmt.Sprintf("%s gives the committed code", latest)
		if latest != pinned {
			s += fmt.Sprintf(" (generated from %s)", pinned)
		}
		return report{summary: s}
	}
	added, removed, changed, err := declDiff(old, now)
	if err != nil {
		return report{err: err}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The types the engine generates from %s's schema change from %s (committed) to %s (latest release). Only the methods the provider uses and the types they reach are generated, so each difference is something the engine sends or reads.\n\n", name, pinned, latest)
	writeNames(&b, "Added", added)
	writeNames(&b, "Removed", removed)
	writeNames(&b, "Changed", changed)
	if d := unifiedDiff(ctx, generated, out, "committed", "latest"); d != "" {
		fmt.Fprintf(&b, "\n<details><summary>Diff of %s</summary>\n\n```diff\n%s\n```\n</details>\n", filepath.Base(generated), truncate(d, 30000))
	}
	fmt.Fprintf(&b, "\n%s\n\n%s\n", links, todo)
	summary := fmt.Sprintf("%s → %s: %d added, %d removed, %d changed", pinned, latest, len(added), len(removed), len(changed))
	return report{finding: true, summary: summary, body: b.String()}
}

func writeNames(b *strings.Builder, label string, names []string) {
	if len(names) == 0 {
		return
	}
	fmt.Fprintf(b, "- %s (%d): `%s`\n", label, len(names), strings.Join(names, "`, `"))
}

// declDiff compares the top-level declarations of two Go files by name
// (a method is Type.Method): those only in now, only in old, and in both
// but printed differently. Comments are not compared.
func declDiff(old, now []byte) (added, removed, changed []string, err error) {
	a, err := decls(old)
	if err != nil {
		return nil, nil, nil, err
	}
	b, err := decls(now)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, k := range sortedKeys(a, b) {
		x, inA := a[k]
		y, inB := b[k]
		switch {
		case !inA:
			added = append(added, k)
		case !inB:
			removed = append(removed, k)
		case x != y:
			changed = append(changed, k)
		}
	}
	return added, removed, changed, nil
}

// decls are a Go file's top-level declarations by name, printed.
func decls(src []byte) (map[string]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	print := func(n any) string {
		var buf bytes.Buffer
		_ = printer.Fprint(&buf, fset, n)
		return buf.String()
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil && len(d.Recv.List) > 0 {
				name = recvName(d.Recv.List[0].Type) + "." + name
			}
			out[name] = print(d)
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					out[s.Name.Name] = print(s)
				case *ast.ValueSpec:
					for i, n := range s.Names {
						v := ""
						if i < len(s.Values) {
							v = print(s.Values[i])
						}
						t := ""
						if s.Type != nil {
							t = print(s.Type)
						}
						out[n.Name] = t + " = " + v
					}
				}
			}
		}
	}
	return out, nil
}

func recvName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return recvName(e.X)
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return recvName(e.X)
	}
	return "?"
}

// unifiedDiff is diff -u of two files, labelled la and lb, "" when diff
// is not there.
func unifiedDiff(ctx context.Context, a, b, la, lb string) string {
	out, _ := exec.CommandContext(ctx, "diff", "-u", "--label", la, "--label", lb, a, b).Output()
	return strings.TrimRight(string(out), "\n")
}

// truncate cuts s to about n bytes, at a line's end.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := strings.LastIndexByte(s[:n], '\n')
	if cut < 0 {
		cut = n
	}
	lines := strings.Count(s[cut:], "\n")
	return s[:cut] + fmt.Sprintf("\n… (%d more lines)", lines)
}
