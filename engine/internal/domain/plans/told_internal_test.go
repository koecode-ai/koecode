// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"fmt"
	"go/ast"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"koecode.ai/engine/internal/gofiles"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// pastItsLimit says what of the text t is past a limit of what a text is
// given (told.go), "" when nothing is: an argument of more characters than
// what someone said is given of, a list of files of more names than a text
// names, or a list of more elements than the steps a text names and the
// count of the rest. Texts nested in it are read too.
func pastItsLimit(t koewire.Text) string {
	if n := saidIn(t); n > 2*maxSaid {
		return fmt.Sprintf("%s has %d characters in all its arguments", t.Code, n)
	}
	for name, v := range t.Args {
		switch v := v.(type) {
		case string:
			if n := utf8.RuneCountInString(v); n > maxSaid {
				return fmt.Sprintf("%s.%s has %d characters", t.Code, name, n)
			}
			if n := strings.Count(v, ", ") + 1; name == "files" && n > maxFilesTold {
				return fmt.Sprintf("%s.%s names %d files", t.Code, name, n)
			}
		}
		if nested, ok := texttest.Text(t, name); ok {
			if past := pastItsLimit(nested); past != "" {
				return past
			}
		}
		if list, ok := texttest.TextList(t, name); ok {
			if len(list) > maxStepsNamed+1 {
				return fmt.Sprintf("%s.%s is a list of %d", t.Code, name, len(list))
			}
			for _, nested := range list {
				if past := pastItsLimit(nested); past != "" {
					return past
				}
			}
		}
	}
	return ""
}

// saidIn is how many characters the text t carries in its arguments, those
// of the texts nested in it too: the limit of what a text is given is of the
// whole text, not of each argument.
func saidIn(t koewire.Text) int {
	n := 0
	for name, v := range t.Args {
		if words, ok := v.(string); ok {
			n += utf8.RuneCountInString(words)
		}
		if nested, ok := texttest.Text(t, name); ok {
			n += saidIn(nested)
		}
		if list, ok := texttest.TextList(t, name); ok {
			for _, nested := range list {
				n += saidIn(nested)
			}
		}
	}
	return n
}

// Nothing a stop tells goes as long as it came: what an agent, git or the
// system said is given up to a limit, and of the files and the steps it is
// about the first are named and the rest counted, to a person in a client
// and to whoever reads the tools alike. A question of half a megabyte, the
// five thousand files of a merge and the files of two hundred steps are
// told in a few thousand characters, and the count of what is not named
// goes to a client as a number, which it says in its language.
func TestWhatAStopTellsHasALimit(t *testing.T) {
	huge := strings.Repeat("ñ", 500_000)
	failed := errors.New(huge)
	files := make([]string, 5_000)
	for i := range files {
		files[i] = fmt.Sprintf("pkg/file-%04d.go", i)
	}
	rest := len(files) - maxFilesTold
	others := make([]othersChanged, MaxSteps)
	for i := range others {
		others[i] = othersChanged{Owner: stepPaths{Number: int64(i + 1), Title: fmt.Sprintf("Step %d", i+1)}, Files: files}
	}
	// Twelve steps with ten long paths each: each line of files within its
	// limit, and the whole of them many times past it.
	long := make([]othersChanged, maxStepsNamed)
	for i := range long {
		paths := make([]string, maxFilesTold)
		for k := range paths {
			paths[k] = strings.Repeat("d/", 250) + fmt.Sprintf("s%02d-f%02d.go", i, k)
		}
		long[i] = othersChanged{Owner: stepPaths{Number: int64(i + 1), Title: fmt.Sprintf("Step %d", i+1)}, Files: paths}
	}
	lane := &koewire.PlanLane{Path: "/w/lane", Branch: "plan/x-lane"}
	conflict := &MergeConflict{Files: files}
	counted := fmt.Sprintf("%s and %d more", files[maxFilesTold-1], rest)

	cases := []struct {
		name  string
		cause stopCause
		code  string
		// told is in what the owner is told; args are among the text's.
		told string
		args map[string]any
	}{
		{"a question", stopQuestion(huge), texts.CodePlanStopQuestion, "…", nil},
		{"a refusal of the agent", stopCannot(huge), texts.CodePlanStopCannot, "…", nil},
		{"an agent not launched", stopCutOff(agentNotLaunched(failed)), texts.CodePlanStopCutOff, "…", nil},
		{"an agent that failed", stopCutOff(agentFailure(huge, agentNotClosed())), texts.CodePlanStopCutOff, "…", nil},
		{"an agent that cannot run", stopAgentCannotRun(failed), texts.CodePlanStopAgentCannotRun, "…", nil},
		{"a copy not made", stopCopyNotMade(failed), texts.CodePlanStopCopyNotMade, "…", nil},
		{"git", stopGit("/w/copy", failed), texts.CodePlanStopGitFailed, "…", nil},
		{"a lane git could not merge", stopMergeFailed(lane, true, failed), texts.CodePlanStopGitFailed, "…", nil},
		{"leftovers", stopLeftovers("/w/copy", failed), texts.CodePlanStopLeftoversNotSetAside, "…", nil},
		{"a merge left in conflict", stopMergeUnresolved("/w/copy", files), texts.CodePlanStopMergeUnresolvedMore, counted, map[string]any{"more": rest}},
		{"a lane in conflict", stopMergeFailed(lane, true, conflict), texts.CodePlanStopMergeConflictMore, counted, map[string]any{"more": rest}},
		{"a lane in conflict, of a step that holds others", stopMergeFailed(lane, false, conflict), texts.CodePlanStopMergeConflictMore, counted, map[string]any{"more": rest}},
		{"files of other steps", stopOthersFiles(others, true), texts.CodePlanStopOthersFiles,
			fmt.Sprintf("%s (of #%d «Step %d»); and those of %d more steps", counted, maxStepsNamed, maxStepsNamed, MaxSteps-maxStepsNamed),
			map[string]any{"files": MaxSteps * len(files)}},
		{"files of other steps, in long paths", stopOthersFiles(long, true), texts.CodePlanStopOthersFiles,
			fmt.Sprintf("s00-f06.go and 3 more (of #1 «Step 1»); and those of %d more steps", maxStepsNamed-1),
			map[string]any{"files": maxStepsNamed * maxFilesTold}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text, told := c.cause.text, c.cause.told
			if text.Code != c.code {
				t.Fatalf("a person is told with the code %s, want %s", text.Code, c.code)
			}
			if past := pastItsLimit(text); past != "" {
				t.Errorf("what a person is told is past its limit: %s", past)
			}
			if n := utf8.RuneCountInString(text.Text); n > 2*maxSaid {
				t.Errorf("the English a client falls back to has %d characters", n)
			}
			if n := utf8.RuneCountInString(told); n > 2*maxSaid {
				t.Errorf("the owner is told %d characters", n)
			}
			if !strings.Contains(told, c.told) {
				t.Errorf("the owner is not told %q: %s", c.told, told)
			}
			for name, want := range c.args {
				if differs := texttest.Differs(text, map[string]any{name: want}); differs != "" {
					t.Errorf("what a person is told: %s", differs)
				}
			}
		})
	}

	// The files of each step, and the steps past those named, as a client
	// gets them.
	owners, _ := texttest.TextList(stopOthersFiles(others, true).text, "owners")
	if len(owners) != maxStepsNamed+1 {
		t.Fatalf("a client is given the files of %d steps, want %d and the count of the rest", len(owners), maxStepsNamed)
	}
	for i, owner := range owners[:maxStepsNamed] {
		want := map[string]any{"count": len(files), "number": i + 1, "more": rest}
		if differs := texttest.Differs(owner, want); owner.Code != texts.CodePlanStopFilesOfStepMore || differs != "" {
			t.Fatalf("the files of step %d go as %s: %s", i+1, owner.Code, differs)
		}
	}
	last := owners[maxStepsNamed]
	if differs := texttest.Differs(last, map[string]any{"more": MaxSteps - maxStepsNamed}); last.Code != texts.CodePlanListMore || differs != "" {
		t.Fatalf("the steps that are not named go as %s: %s", last.Code, differs)
	}

	// At the limit nothing is cut or counted: the text is as it came.
	whole := strings.Repeat("ñ", maxSaid)
	if q := stopQuestion(whole); q.told != whole || q.text.Text != whole {
		t.Error("a question of as many characters as the limit was cut")
	}
	if q := stopQuestion(whole + "ñ"); utf8.RuneCountInString(q.told) != maxSaid || !strings.HasSuffix(q.told, "…") || q.text.Text != q.told {
		t.Errorf("a question of one character more than the limit is told in %d characters", utf8.RuneCountInString(q.told))
	}
	few := stopMergeUnresolved("/w/copy", files[:maxFilesTold])
	if few.text.Code != texts.CodePlanStopMergeUnresolved || strings.Contains(few.told, " more") || !strings.Contains(few.told, files[maxFilesTold-1]) {
		t.Errorf("as many files as the limit are not all named: %s, %s", few.text.Code, few.told)
	}
	if one := stopMergeUnresolved("/w/copy", files[:maxFilesTold+1]); one.text.Code != texts.CodePlanStopMergeUnresolvedMore ||
		!strings.Contains(one.told, files[maxFilesTold-1]+" and 1 more.") || strings.Contains(one.told, files[maxFilesTold]) {
		t.Errorf("one file more than the limit is not counted: %s, %s", one.text.Code, one.told)
	}
}

// The texts a failure of an agent, of git or of integrate_plan gives a
// person keep what the failure said within its limit, the same as a stop
// does (said, saidBy). None is reached by TestWhatAStopTellsHasALimit, which is
// of a step's stops.
func TestAFailureTextIsCapped(t *testing.T) {
	huge := strings.Repeat("ñ", 500_000)
	failed := errors.New(huge)
	textCases := []struct {
		name string
		text koewire.Text
	}{
		{"an agent that failed", agentFailure(huge, agentNotClosed())},
	}
	for _, c := range textCases {
		t.Run(c.name, func(t *testing.T) {
			if past := pastItsLimit(c.text); past != "" {
				t.Errorf("what a person is told is past its limit: %s", past)
			}
			if n := utf8.RuneCountInString(c.text.Text); n > 2*maxSaid {
				t.Errorf("the English a client falls back to has %d characters", n)
			}
		})
	}
	// What is told in words alone, to whoever reads the tools.
	fault := func(string, []string) error { return failed }
	gitFault.Store(&fault)
	t.Cleanup(func() { gitFault.Store(nil) })
	base := "main"
	warnings := upstreamWarnings([]koewire.PlanWorktree{{RepoRoot: "/repo", BaseBranch: &base}})
	if len(warnings) != 1 || !strings.Contains(warnings[0], "could not compare branch main with its upstream") {
		t.Fatalf("a branch git cannot compare with its upstream is told as %d warnings", len(warnings))
	}
	files := make([]string, 5_000)
	for i := range files {
		files[i] = fmt.Sprintf("pkg/file-%04d.go", i)
	}
	conflict := (&MergeConflict{Files: files}).Error()
	if !strings.HasPrefix(conflict, "conflicts in pkg/file-0000.go, ") ||
		!strings.HasSuffix(conflict, fmt.Sprintf("pkg/file-%04d.go and %d more", maxFilesTold-1, len(files)-maxFilesTold)) {
		t.Errorf("a merge in conflict in %d files says of them: %.200s", len(files), conflict)
	}
	for name, words := range map[string]string{
		"the warning of a start":           warnings[0],
		"a merge in conflict, as an error": conflict,
	} {
		if n := utf8.RuneCountInString(words); n > maxSaid+200 {
			t.Errorf("%s has %d characters", name, n)
		}
	}

	// With no words of its own, an agent's failure falls back to the text given.
	if got, fallback := agentFailure("", agentNotClosed()), agentNotClosed(); got.Code != fallback.Code {
		t.Errorf("an agent that reported no failure is told %s, not its fallback %s", got.Code, fallback.Code)
	}

	// The refusals that carry what a failure said, those of integrate_plan and
	// the ones whoever reads the tools alone is given: the detail a person
	// reads, when it has one, and the message are both kept within the limit.
	refusals := []struct {
		name string
		err  *rpc.Error
		// person: it is read by a person too, in a client.
		person bool
	}{
		{"a git failure with no refusal of its own", integrateFailed(huge, failed), true},
		{"an integration that could not be undone", integrateNotUndone(failed, []string{huge}), true},
		{"a failure about an agent", agentRPCError(failed).(*rpc.Error), false},
	}
	for _, c := range refusals {
		t.Run(c.name, func(t *testing.T) {
			if c.person && c.err.Detail == nil {
				t.Fatal("a person is given no detail to read")
			}
			if c.err.Detail != nil {
				if past := pastItsLimit(*c.err.Detail); past != "" {
					t.Errorf("what a person is told is past its limit: %s", past)
				}
			}
			if n := utf8.RuneCountInString(c.err.Message); n > 2*maxSaid+200 {
				t.Errorf("the message whoever reads the tools is given has %d characters", n)
			}
		})
	}
}

// The files a text names are cut to a limit of length, not only of how many:
// a few paths of their own can be longer than what a text gives of what
// someone said. The cut counts what it cuts: the line names whole names, as
// many as fit, and those that do not fit are counted with the rest, so every
// file is either named or counted. A line cut in the middle of a name left
// the files past the cut neither named nor counted.
func TestTheFilesNamedAreCappedInSizeAndCounted(t *testing.T) {
	long := func(n int) []string {
		files := make([]string, n)
		for i := range files {
			files[i] = strings.Repeat("d/", 250) + fmt.Sprintf("f%02d.go", i) // 506 characters: a valid path
		}
		return files
	}
	// How many names of that length fit whole in the line.
	fit := 0
	for size := 0; size+len(long(1)[0]) <= maxSaid; size += len(long(1)[0]) + len(filesBetween) {
		fit++
	}
	if fit == 0 || fit >= maxFilesTold {
		t.Fatalf("%d of these names fit in the line: the test needs some, and fewer than a text names", fit)
	}
	for _, total := range []int{maxFilesTold, maxFilesTold + 5} {
		files := long(total)
		list, more := filesNamed(files)
		if n := utf8.RuneCountInString(list); n > maxSaid {
			t.Errorf("of %d files, the line of names has %d characters", total, n)
		}
		if list != strings.Join(files[:fit], ", ") {
			t.Errorf("of %d files, the line does not name the first %d whole: …%s", total, fit, list[max(0, len(list)-40):])
		}
		if more != total-fit {
			t.Errorf("of %d files, %d named, the text counts %d more: %d are neither named nor counted", total, fit, more, total-fit-more)
		}
		if told := filesTold(files); !strings.HasSuffix(told, fmt.Sprintf("f%02d.go and %d more", fit-1, total-fit)) {
			t.Errorf("of %d files, whoever reads the tools is told …%s", total, told[max(0, len(told)-40):])
		}
	}
	// The stop that carries them, seen whole as a client gets it: its files
	// argument is not past the limit, and it says how many more there are.
	stop := stopMergeUnresolved("/w/copy", long(maxFilesTold)).text
	if past := pastItsLimit(stop); past != "" {
		t.Errorf("a merge left in conflict tells past its limit: %s", past)
	}
	if differs := texttest.Differs(stop, map[string]any{"more": maxFilesTold - fit}); stop.Code != texts.CodePlanStopMergeUnresolvedMore || differs != "" {
		t.Errorf("a merge left in conflict in long paths goes as %s: %s", stop.Code, differs)
	}
	// One name longer than the line is named, cut, and is not counted too.
	endless := []string{strings.Repeat("d/", maxSaid), "b.go", "c.go"}
	list, more := filesNamed(endless)
	if utf8.RuneCountInString(list) != maxSaid || !strings.HasSuffix(list, "…") || more != 2 {
		t.Errorf("a name longer than the line is told in %d characters, with %d more", utf8.RuneCountInString(list), more)
	}
	// And names that fit are all named, with nothing counted.
	if list, more := filesNamed([]string{"a.go", "b.go"}); list != "a.go, b.go" || more != 0 {
		t.Errorf("two short names are told as %q and %d more", list, more)
	}
}

// What a failure said is read in one place, saidBy, which keeps it within its
// limit: a refusal (rpc.New, rpc.Fail), a warning, a note kept in the plan
// or a text of the catalogue that carries it gets it from there. Everywhere
// else in the package X.Error() is read only to make another error of it,
// which is read through saidBy in turn, or by one of the cuts themselves.
func TestWhatAFailureSaidIsReadOnlyWithinItsLimit(t *testing.T) {
	// cuts take what a failure said and give it within a limit.
	cuts := map[string]bool{"said": true, "saidWithin": true, "oneLine": true}
	// makers make an error of what another said: errors.New, and unread, the
	// maker of the errors of gitOnBranch.
	makers := map[string]bool{"errors.New": true, "unread": true}
	// named is the function a call names, as it is written: f or p.f.
	named := func(fun ast.Expr) string {
		if sel, ok := fun.(*ast.SelectorExpr); ok && exprText(sel.X) == "" {
			return ""
		}
		return exprText(fun)
	}
	found := 0
	read, err := gofiles.Walk(".", "koecode.ai/engine/internal/domain/plans", gofiles.Options{
		SkipDir: func(string) bool { return true },
		Want:    func(rel string, _ []byte) bool { return !strings.HasSuffix(rel, "_test.go") },
	}, func(file gofiles.File) {
		// A node that returns false is one where what a failure said may be
		// read as it came: nothing inside it is looked at.
		ast.Inspect(file.AST, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				// What an error, or a leftover, says of itself.
				if n.Recv != nil && (n.Name.Name == "Error" || n.Name.Name == "String") {
					return false
				}
			case *ast.CompositeLit:
				// &gitError{Message: ...}: an error made of another.
				if isIdent(n.Type, "gitError") {
					return false
				}
			case *ast.CallExpr:
				if name := named(n.Fun); cuts[name] || makers[name] {
					found++
					return false
				}
				if isErrorCall(n) {
					t.Errorf("%s reads what a failure said as it came (%s.Error()): it goes through saidBy",
						file.Rel, exprText(n.Fun.(*ast.SelectorExpr).X))
				}
			}
			return true
		})
	})
	if err != nil || read < 20 || found < 5 {
		t.Fatalf("the package's files were not read: %d files, %d cuts and makers, %v", read, found, err)
	}
}

// A list of files is put in words in one place, told.go, which names the
// first and counts the rest: nowhere else in the package are the files of a
// merge or the folders of a removal joined into a line by hand. The briefs
// of the agents are not what a client or the tools are told: they give the
// agent that resolves a merge every file of it.
func TestFilesAreToldOnlyWithTheirLimit(t *testing.T) {
	briefs := map[string]bool{"runprompts.go": true, "step_brief.go": true}
	lists := []string{"files", "conflicts", "mergeconflicts", "failed"}
	seen := 0
	read, err := gofiles.Walk(".", "koecode.ai/engine/internal/domain/plans", gofiles.Options{
		SkipDir: func(string) bool { return true },
		Want: func(rel string, _ []byte) bool {
			return !strings.HasSuffix(rel, "_test.go") && rel != "told.go" && !briefs[rel]
		},
	}, func(file gofiles.File) {
		ast.Inspect(file.AST, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 || exprText(call.Fun) != "strings.Join" {
				return true
			}
			seen++
			// The list as it is named: files, mc.Files, b.MergeConflicts.
			list := strings.ToLower(exprText(call.Args[0]))
			if i := strings.LastIndex(list, "."); i >= 0 {
				list = list[i+1:]
			}
			if slices.Contains(lists, list) {
				t.Errorf("%s joins the list of files %s by hand: it is told through filesTold or filesNamed", file.Rel, exprText(call.Args[0]))
			}
			return true
		})
	})
	if err != nil || read < 20 || seen < 20 {
		t.Fatalf("the package's files were not read: %d files, %d lists joined, %v", read, seen, err)
	}
}

// exprText is the expression as it is written, for a name or a selector:
// x, x.y, x.y.z; "" for anything else.
func exprText(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x := exprText(e.X); x != "" {
			return x + "." + e.Sel.Name
		}
	}
	return ""
}

// isErrorCall says the expression is a call X.Error() with no arguments: what
// a failure said, as it came.
func isErrorCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Error"
}
