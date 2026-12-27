// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package internal_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/testutil/gosrc"
)

// The agent token rule: the
// engine never reads, copies or reuses the token or the session of any
// agent. Each agent signs in by itself, with its own binary. The engine may
// check variable presence, ask the agent's CLI for its state and detect
// a Codex account change by file metadata alone.
//
// TestAgentTokenRule checks it on the engine's code without its tests. It
// is a source check, so it looks for what such a read would have to name:
//   - a known credential store of an agent, in a string constant: Codex's
//     and OpenCode's auth.json, Claude Code's .credentials.json and its
//     keychain item, Gemini CLI's credential files and keychain service;
//   - the value of an agent token variable (a name ending in _API_KEY or
//     _TOKEN, not the engine's own KOECODE_ ones): os.Getenv, a
//     os.LookupEnv that keeps the value, an index into an environment map,
//     a literal that strips «NAME=» from an environment entry or expands
//     $NAME. Comparing os.Getenv with "" and os.LookupEnv with its value
//     discarded only tell whether it is set, and are allowed;
//   - a variable read whose name is not a constant: the check cannot tell
//     it is not a token's.
//
// The fake agents and test rigs (internal/testutil) are not the engine and
// are left out.

// credentialStores are the agents' credential stores, as a lowercase
// fragment of a string constant that names one, with whose they are.
var credentialStores = []struct{ fragment, owner string }{
	{"auth.json", "Codex (~/.codex/auth.json) and OpenCode (~/.local/share/opencode/auth.json)"},
	{".credentials.json", "Claude Code (~/.claude/.credentials.json)"},
	{"claude code-credentials", "Claude Code (its keychain item)"},
	{"oauth_creds.json", "Gemini CLI (~/.gemini/oauth_creds.json)"},
	{"google_accounts.json", "Gemini CLI (~/.gemini/google_accounts.json)"},
	{"mcp-oauth-tokens.json", "Gemini CLI (~/.gemini/mcp-oauth-tokens.json)"},
	{"gemini-cli-oauth", "Gemini CLI (its keychain service)"},
}

// tokenVar is an agent token variable's name.
var tokenVar = regexp.MustCompile(`^[A-Z][A-Z0-9_]*(_API_KEY|_TOKEN)$`)

// tokenValueInLiteral is a literal that takes a token variable's value: the
// «NAME=» of an environment entry, or a shell expansion.
var tokenValueInLiteral = regexp.MustCompile(`(\$\{?[A-Z][A-Z0-9_]*(?:_API_KEY|_TOKEN)\b|\b[A-Z][A-Z0-9_]*(?:_API_KEY|_TOKEN)=)`)

func isTokenVar(name string) bool {
	return tokenVar.MatchString(name) && !strings.HasPrefix(name, "KOECODE_")
}

// tokenFinding is one breach of the rule.
type tokenFinding struct {
	Rel  string
	Line int
	Why  string
}

func (f tokenFinding) String() string { return fmt.Sprintf("%s:%d: %s", f.Rel, f.Line, f.Why) }

// tokenScanner scans a set of files for breaches of the rule.
type tokenScanner struct {
	// consts are the string-valued constants' expressions, by package and
	// name, with the file they are in.
	consts map[string]map[string]constDecl
	files  []gosrc.File
}

type constDecl struct {
	expr ast.Expr
	file gosrc.File
}

func newTokenScanner() *tokenScanner {
	return &tokenScanner{consts: map[string]map[string]constDecl{}}
}

// add takes a file into the scan.
func (s *tokenScanner) add(f gosrc.File) {
	s.files = append(s.files, f)
	ast.Inspect(f.AST, func(n ast.Node) bool {
		d, ok := n.(*ast.GenDecl)
		if !ok || d.Tok != token.CONST {
			return true
		}
		for _, spec := range d.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if i < len(vs.Values) {
					if s.consts[f.Pkg] == nil {
						s.consts[f.Pkg] = map[string]constDecl{}
					}
					s.consts[f.Pkg][name.Name] = constDecl{vs.Values[i], f}
				}
			}
		}
		return true
	})
}

// importsOf maps each import's local name in f to its path.
func importsOf(f gosrc.File) map[string]string {
	out := map[string]string{}
	for _, imp := range f.AST.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		name := path.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		out[name] = p
	}
	return out
}

// constString is e's value when it is a string constant the scanner can
// work out: a literal, a sum of them, or a constant of the module.
func (s *tokenScanner) constString(f gosrc.File, e ast.Expr, depth int) (string, bool) {
	if depth > 10 {
		return "", false
	}
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		return v, err == nil
	case *ast.ParenExpr:
		return s.constString(f, e.X, depth+1)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		a, ok := s.constString(f, e.X, depth+1)
		if !ok {
			return "", false
		}
		b, ok := s.constString(f, e.Y, depth+1)
		return a + b, ok
	case *ast.Ident:
		if d, ok := s.consts[f.Pkg][e.Name]; ok {
			return s.constString(d.file, d.expr, depth+1)
		}
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return "", false
		}
		if d, ok := s.consts[importsOf(f)[x.Name]][e.Sel.Name]; ok {
			return s.constString(d.file, d.expr, depth+1)
		}
	}
	return "", false
}

// envCall tells a call that reads an environment variable: the function's
// name (Getenv or LookupEnv) or "".
func envCall(imports map[string]string, call *ast.CallExpr) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	switch p := imports[x.Name]; {
	case (p == "os" || p == "syscall") && (sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv"):
		return sel.Sel.Name
	}
	return ""
}

func isEmptyString(e ast.Expr) bool {
	lit, ok := e.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && (lit.Value == `""` || lit.Value == "``")
}

// scan is every breach in the files added.
func (s *tokenScanner) scan() []tokenFinding {
	var out []tokenFinding
	for _, f := range s.files {
		out = append(out, s.scanFile(f)...)
	}
	return out
}

func (s *tokenScanner) scanFile(f gosrc.File) []tokenFinding {
	var out []tokenFinding
	report := func(n ast.Node, why string) {
		out = append(out, tokenFinding{f.Rel, f.Fset.Position(n.Pos()).Line, why})
	}
	imports := importsOf(f)
	// presenceOnly are the calls whose value is only checked for being
	// set: _, ok := os.LookupEnv(…), and os.Getenv(…) compared with "".
	presenceOnly := map[*ast.CallExpr]bool{}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Rhs) == 1 && len(n.Lhs) == 2 {
				if call, ok := n.Rhs[0].(*ast.CallExpr); ok && envCall(imports, call) == "LookupEnv" {
					if id, ok := n.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
						presenceOnly[call] = true
					}
				}
			}
		case *ast.BinaryExpr:
			if n.Op == token.EQL || n.Op == token.NEQ {
				for _, pair := range [][2]ast.Expr{{n.X, n.Y}, {n.Y, n.X}} {
					if call, ok := pair[0].(*ast.CallExpr); ok && envCall(imports, call) == "Getenv" && isEmptyString(pair[1]) {
						presenceOnly[call] = true
					}
				}
			}
		}
		return true
	})
	ast.Inspect(f.AST, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit, *ast.BinaryExpr:
			v, ok := s.constString(f, n.(ast.Expr), 0)
			if !ok {
				return true
			}
			if _, lit := n.(*ast.BasicLit); !lit {
				// A sum of constants: only what its parts do not say on
				// their own, so a breach is reported once.
				if bin := n.(*ast.BinaryExpr); s.constStoreOrValue(f, bin.X) || s.constStoreOrValue(f, bin.Y) {
					return true
				}
			}
			s.checkString(v, func(why string) { report(n, why) })
			if _, lit := n.(*ast.BasicLit); !lit {
				return false
			}
		case *ast.CallExpr:
			// Only the direct metadata query may name the store. A path
			// assigned to a variable could later be used to read its contents.
			if f.Rel == "internal/provider/codex/usagequery.go" && imports["os"] == "os" &&
				imports["filepath"] == "path/filepath" && types.ExprString(n) == `os.Stat(filepath.Join(home, "auth.json"))` {
				return false
			}
			fn := envCall(imports, n)
			if fn == "" || len(n.Args) != 1 || presenceOnly[n] {
				return true
			}
			name, ok := s.constString(f, n.Args[0], 0)
			switch {
			case !ok:
				report(n, fmt.Sprintf("%s of a variable whose name is not a constant: the rule cannot tell it is not an agent token's", fn))
			case isTokenVar(name):
				report(n, fmt.Sprintf("%s reads the value of agent token variable %s", fn, name))
			}
		case *ast.IndexExpr:
			if name, ok := s.constString(f, n.Index, 0); ok && isTokenVar(name) {
				report(n, fmt.Sprintf("indexes by agent token variable %s: reads its value", name))
			}
		}
		return true
	})
	return out
}

// constStoreOrValue tells whether e, a constant string, breaks the rule on
// its own.
func (s *tokenScanner) constStoreOrValue(f gosrc.File, e ast.Expr) bool {
	v, ok := s.constString(f, e, 0)
	if !ok {
		return false
	}
	broke := false
	s.checkString(v, func(string) { broke = true })
	return broke
}

// checkString reports a string constant that names a credential store or
// takes a token variable's value.
func (s *tokenScanner) checkString(v string, report func(why string)) {
	lower := strings.ToLower(v)
	for _, c := range credentialStores {
		if strings.Contains(lower, c.fragment) {
			report(fmt.Sprintf("names %q, a credential store of %s", c.fragment, c.owner))
			return
		}
	}
	for _, m := range tokenValueInLiteral.FindAllString(v, -1) {
		if name := strings.Trim(m, "${}="); isTokenVar(name) {
			report(fmt.Sprintf("%q takes the value of agent token variable %s", m, name))
			return
		}
	}
}

// notEngineCode tells a folder the rule leaves out: the fake agents and
// the test rigs.
func notEngineCode(rel string) bool { return rel == "internal/testutil" }

func TestAgentTokenRule(t *testing.T) {
	s := newTokenScanner()
	gosrc.Walk(t, moduleRoot, 100, notEngineCode, func(f gosrc.File) {
		if !f.Test {
			s.add(f)
		}
	})
	for _, f := range s.scan() {
		t.Errorf("%s (the engine never reads an agent's token: docs/engine.md, «Agents' credentials»)", f)
	}
}

// TestAgentTokenRuleCatchesPlantedReads runs the check on a planted file:
// every line marked «// want» must be reported, and no other.
func TestAgentTokenRuleCatchesPlantedReads(t *testing.T) {
	s := newTokenScanner()
	want := map[string]bool{}
	const fixture = "testdata/agenttoken"
	gosrc.Walk(t, fixture, 2, nil, func(f gosrc.File) {
		s.add(f)
		// The walk parses without comments: the marks are read from the
		// source.
		src, err := os.ReadFile(filepath.Join(fixture, filepath.FromSlash(f.Rel)))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, "// want") {
				want[fmt.Sprintf("%s:%d", f.Rel, i+1)] = true
			}
		}
	})
	if len(want) < 10 {
		t.Fatalf("only %d planted reads: is the fixture there?", len(want))
	}
	got := map[string]bool{}
	for _, f := range s.scan() {
		at := fmt.Sprintf("%s:%d", f.Rel, f.Line)
		if !want[at] {
			t.Errorf("reported a line that does not break the rule: %s", f)
		}
		if got[at] {
			t.Errorf("reported twice: %s", f)
		}
		got[at] = true
		if f.Why == "" || f.Rel == "" || f.Line == 0 {
			t.Errorf("a report must name the file, the line and why: %+v", f)
		}
	}
	var missed []string
	for at := range want {
		if !got[at] {
			missed = append(missed, at)
		}
	}
	slices.Sort(missed)
	for _, at := range missed {
		t.Errorf("planted read not reported: %s", at)
	}
}

// A content read in the very same position must still fail the rule.
func TestAgentTokenRuleCodexMetadataOnly(t *testing.T) {
	const rel = "internal/provider/codex/usagequery.go"
	const src = `package codex
import ("os"; "path/filepath")
func stampOf(home string) { %s }
`
	for _, tc := range []struct {
		body string
		want int
	}{
		{`os.Stat(filepath.Join(home, "auth.json"))`, 0},
		{`os.Open(filepath.Join(home, "auth.json"))`, 1},
		{`os.ReadFile(filepath.Join(home, "auth.json"))`, 1},
		{`p := filepath.Join(home, "auth.json"); os.Stat(p); os.Open(p)`, 1},
		{`os.Stat(filepath.Join(home, "auth.json")); os.ReadFile(filepath.Join(home, "auth.json"))`, 1},
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, rel, fmt.Sprintf(src, tc.body), 0)
		if err != nil {
			t.Fatal(err)
		}
		got := newTokenScanner().scanFile(gosrc.File{Rel: rel, AST: file, Fset: fset})
		if len(got) != tc.want {
			t.Errorf("%s: want %d findings, got %v", tc.body, tc.want, got)
		}
	}
}
