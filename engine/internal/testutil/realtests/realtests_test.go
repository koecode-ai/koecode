// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package realtests

import (
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/testguard"
)

// moduleTests are the top-level tests of the module's test files, by
// package ("./internal/x/"), and the packages whose files are real tests:
// built with a *_real tag or calling Start.
type moduleTests struct {
	all  map[string][]string
	real map[string][]string
	// switches are the files outside testguard and this package that name
	// a switch of the Claude Code tests, which only Start reads.
	switches []string
}

func scanModule(t *testing.T) moduleTests {
	t.Helper()
	root := filepath.Join("..", "..", "..")
	m := moduleTests{all: map[string][]string{}, real: map[string][]string{}}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && path != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := "./" + filepath.ToSlash(rel) + "/"
		own := pkg == "./internal/testutil/realtests/"
		real := realTag(f)
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == "realtests" && x.Sel.Name == "Start" && !own {
					real = true
				}
			case *ast.BasicLit:
				if s, err := strconv.Unquote(x.Value); err == nil && (s == testguard.EnvRealClaude || s == testguard.EnvRecordClaude) &&
					pkg != "./internal/testguard/" && !own {
					m.switches = append(m.switches, path)
				}
			}
			return true
		})
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			m.all[pkg] = append(m.all[pkg], fn.Name.Name)
			if real {
				m.real[pkg] = append(m.real[pkg], fn.Name.Name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(m.real) == 0 {
		t.Fatal("no real test found in the module: is the walk wrong?")
	}
	return m
}

// realTag: f's build constraint names a real agent's tag (*_real).
func realTag(f *ast.File) bool {
	for _, g := range f.Comments {
		if g.Pos() > f.Package {
			break
		}
		for _, c := range g.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return false
			}
			named := false
			expr.Eval(func(tag string) bool {
				named = named || strings.HasSuffix(tag, "_real")
				return true
			})
			return named
		}
	}
	return false
}

// Every real test of the module is in Tests, every one in Tests exists,
// and only Start reads the switches of the Claude Code tests.
func TestTestsMatchTheModule(t *testing.T) {
	m := scanModule(t)
	for pkg, names := range m.real {
		for _, name := range names {
			if _, ok := Find(pkg, name); !ok {
				t.Errorf("%s of %s runs a real agent and is not in Tests", name, pkg)
			}
		}
	}
	for _, rt := range Tests {
		if !slices.Contains(m.all[rt.Package], rt.Name) {
			t.Errorf("Tests has %s of %s, which does not exist", rt.Name, rt.Package)
		} else if !slices.Contains(m.real[rt.Package], rt.Name) {
			t.Errorf("%s of %s is in Tests but neither built with a *_real tag nor in a file that calls Start", rt.Name, rt.Package)
		}
	}
	for _, p := range m.switches {
		t.Errorf("%s reads a switch of the Claude Code tests: call realtests.Start instead", p)
	}
}

// Each entry is whole and turned on one way, each agent's free tests come
// before those that spend quota, and no test is listed twice.
func TestTestsAreWellFormed(t *testing.T) {
	seen := map[string]bool{}
	quota := map[string]bool{}
	for _, rt := range Tests {
		key := rt.Package + rt.Name
		if seen[key] {
			t.Errorf("%s of %s is listed twice", rt.Name, rt.Package)
		}
		seen[key] = true
		if rt.Agent == "" || rt.Sees == "" || rt.Prompts < 0 || !strings.HasPrefix(rt.Package, "./") || !strings.HasSuffix(rt.Package, "/") {
			t.Errorf("incomplete entry %+v", rt)
		}
		if (rt.Tag == "") == (rt.Env == "") {
			t.Errorf("%s: a build tag or a switch, one of them: %q %q", rt.Name, rt.Tag, rt.Env)
		}
		if rt.Tag != "" && !slices.Contains(testguard.RealTags, rt.Tag) {
			t.Errorf("%s: tag %s is not one of testguard.RealTags", rt.Name, rt.Tag)
		}
		if rt.Quota {
			quota[rt.Agent] = true
		} else if quota[rt.Agent] {
			t.Errorf("%s spends no quota and comes after a test of %s that does", rt.Name, rt.Agent)
		}
	}
	if claudeExecutable != claudecode.DefaultExecutable {
		t.Errorf("claudeExecutable %q, the provider's %q", claudeExecutable, claudecode.DefaultExecutable)
	}
}

func TestCommand(t *testing.T) {
	got := Command([]Test{
		{Package: "./a/", Name: "TestA", Tag: "x_real"},
		{Package: "./a/", Name: "TestB", Tag: "x_real"},
		{Package: "./e2e/", Name: "TestRestart", Tag: "acp_real"},
		{Package: "./b/", Name: "TestC", Env: "K=1"},
		{Package: "./b/", Name: "TestD", Env: "R=<folder>"},
	})
	want := []string{
		"go test -count=1 -tags x_real -run '^(TestA|TestB)$' -v ./a/",
		"go test -count=1 -tags e2e,acp_real -run '^(TestRestart)$' -v ./e2e/",
		"K=1 go test -count=1 -run '^(TestC)$' -v ./b/",
		"R=<folder> go test -count=1 -run '^(TestD)$' -v ./b/",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Command:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if len(Of("claude")) == 0 || len(Of("nobody")) != 0 {
		t.Error("Of")
	}
}

// failTB records Fatalf instead of ending the test, under name.
type failTB struct {
	testing.TB
	name   string
	failed string
}

func (f *failTB) Name() string {
	if f.name != "" {
		return f.name
	}
	return f.TB.Name()
}

func (f *failTB) Helper() {}
func (f *failTB) Fatalf(format string, args ...any) {
	f.failed = fmt.Sprintf(format, args...)
}

// The Meter fails the prompt that would go over the budget, and only it.
func TestMeterBudget(t *testing.T) {
	m := &Meter{test: Test{Name: "TestX", Prompts: 2}}
	tb := &failTB{TB: t}
	m.Prompt(tb)
	m.Prompt(tb)
	if tb.failed != "" || m.Sent() != 2 {
		t.Fatalf("within the budget: %q, sent %d", tb.failed, m.Sent())
	}
	m.Prompt(tb)
	if !strings.Contains(tb.failed, "prompt 3, over its budget of 2") {
		t.Errorf("over the budget: %q", tb.failed)
	}
	var none *Meter
	none.Prompt(tb)
	if none.Sent() != 0 {
		t.Error("a nil Meter counts")
	}
}

// Start skips a test whose switch is not set, fails one that is not in
// Tests, and gives a subtest its top-level test's Meter.
func TestStart(t *testing.T) {
	pkg, err := packageOf()
	if err != nil || pkg != "./internal/testutil/realtests/" {
		t.Fatalf("packageOf: %q %v", pkg, err)
	}
	saved := Tests
	t.Cleanup(func() { Tests = saved })
	Tests = append(slices.Clone(saved),
		Test{Agent: "claude", Package: pkg, Name: "TestStart", Env: "KOECODE_TEST_REALTESTS_UNSET=1", Prompts: 1, Sees: "-"})
	t.Setenv("KOECODE_TEST_REALTESTS_UNSET", "")
	if skipped := t.Run("unasked", func(t *testing.T) {
		Start(t)
		t.Error("not skipped")
	}); !skipped {
		t.Error("an unasked real test ran")
	}

	Tests = append(slices.Clone(saved), Test{Agent: "x", Package: pkg, Name: "TestStart", Tag: "acp_real", Prompts: 2, Sees: "-"})
	top := Start(t)
	t.Run("sub", func(t *testing.T) {
		if m := Start(t); m != top {
			t.Error("a subtest got a Meter of its own")
		}
		top.Prompt(t)
	})
	if top.Sent() != 1 {
		t.Errorf("sent %d", top.Sent())
	}
	if os.Getenv("KOECODE_TEST_REALTESTS_UNSET") != "" {
		t.Error("Setenv")
	}
}

// A subtest that starts before its test did fails: its budget would be
// its own and not the whole test's.
func TestStartSubtestFirst(t *testing.T) {
	saved := Tests
	t.Cleanup(func() { Tests = saved })
	Tests = append(slices.Clone(saved), Test{Agent: "x", Package: "./internal/testutil/realtests/", Name: "TestStartSubtestFirst", Tag: "acp_real", Sees: "-"})
	tb := &failTB{TB: t, name: "TestStartSubtestFirst/sub"}
	Start(tb)
	if !strings.Contains(tb.failed, "before its subtests") {
		t.Errorf("a subtest first: %q", tb.failed)
	}
}
