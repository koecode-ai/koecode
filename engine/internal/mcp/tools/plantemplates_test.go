// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/plantemplates"
	"koecode.ai/engine/internal/testutil/denied"
)

// builtInTemplates are the templates the engine carries, by name.
var builtInTemplates = []string{"document", "research", "software-full", "software-light"}

// templateFolder writes a template's folder under root: its files by name.
func templateFolder(t *testing.T, root, name string, files map[string]string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, text := range files {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// templateOf are the files of a template that can be served, which says
// where it is from in its texts.
func templateOf(from string) map[string]string {
	return map[string]string{
		plantemplates.HeadFile: `{"when": "When ` + from + ` fits.", "steps": [{"title": "Block of ` + from + `", "steps": [` +
			`{"title": "Contract", "kind": "contract"}, {"title": "Work", "brief": "Do it."}, {"title": "Review", "kind": "review"}]}]}`,
		plantemplates.GuideFile: "The guide of " + from + ".\n",
	}
}

// templatePlaces gives the fixture's project and its engine a folder of
// templates each, and returns both.
func templatePlaces(t *testing.T, f *planFixture) (project, engine string) {
	t.Helper()
	project = filepath.Join(f.root, filepath.FromSlash(plantemplates.ProjectDir))
	engine = filepath.Join(t.TempDir(), plantemplates.DirName)
	f.tl.deps.TemplatesDir = engine
	return project, engine
}

// listed are the templates of a list by name.
func listed(t *testing.T, out map[string]any) (names []string, by map[string]map[string]any) {
	t.Helper()
	by = map[string]map[string]any{}
	for _, item := range at(t, out, "templates").([]any) {
		tpl := item.(map[string]any)
		name := tpl["name"].(string)
		names, by[name] = append(names, name), tpl
	}
	return names, by
}

// plan_templates reads the three places with the one reader: the
// project's folder in its repository, the engine's in its data and the
// templates the binary carries. A name several have is the template of the
// most own, and the list says where each is from and who else has it.
func TestPlanTemplatesReadsItsThreePlaces(t *testing.T) {
	f := newPlanFixture(t)
	project, engine := templatePlaces(t, f)
	// «research» is in the three; «house» in the project's and the
	// engine's; «ours» only in the engine's.
	templateFolder(t, project, "research", templateOf("the project"))
	templateFolder(t, project, "house", templateOf("the project"))
	templateFolder(t, engine, "research", templateOf("the engine"))
	templateFolder(t, engine, "house", templateOf("the engine"))
	templateFolder(t, engine, "ours", map[string]string{
		plantemplates.HeadFile:  templateOf("the engine")[plantemplates.HeadFile],
		plantemplates.GuideFile: "The guide of the engine.\n",
		"checklist.md":          "- one\n",
	})

	out := f.ok(t, "plan_templates", nil)
	names, by := listed(t, out)
	if want := []string{"document", "house", "ours", "research", "software-full", "software-light"}; !slices.Equal(names, want) {
		t.Fatalf("templates %q, want %q", names, want)
	}
	for name, want := range map[string]string{
		"document": `{"name":"document","origin":"built_in"}`,
		"house":    `{"also_in":["engine"],"name":"house","origin":"project","when":"When the project fits."}`,
		"ours":     `{"name":"ours","origin":"engine","when":"When the engine fits."}`,
		"research": `{"also_in":["engine","built_in"],"name":"research","origin":"project","when":"When the project fits."}`,
	} {
		tpl := by[name]
		if tpl["origin"] == "built_in" {
			// What the binary's say of when is theirs to change.
			delete(tpl, "when")
		}
		if got := asJSON(t, tpl); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	eq(t, "folders", asJSON(t, out["folders"]), asJSON(t, map[string]any{"project": project, "engine": engine}))
	// Its note says how a template is asked for and what to do with one:
	// nothing fills in a skeleton.
	note, _ := out["note"].(string)
	if out["not_read"] != nil || !strings.HasPrefix(note, "plan_templates with `name` gives ") || !strings.HasSuffix(note, templateNote) {
		t.Errorf("not_read %v, note %v", out["not_read"], out["note"])
	}

	// A template in full is the one of the most own place.
	research := f.ok(t, "plan_templates", Args{"name": "research"})
	eq(t, "research's guide", research["guide"], "The guide of the project.\n")
	eq(t, "research's origin", research["origin"], "project")
	eq(t, "research's first step", at(t, research, "steps", 0, "title"), "Block of the project")
	eq(t, "research's documents", asJSON(t, research["documents"]), `[]`)
	// A template says it too: whoever reads one by its name, without the
	// list, is told that what is left as it is reaches the step's agent.
	eq(t, "research's note", research["note"], "A template is a starting point: copy its skeleton and adapt it as its guide says. "+
		"Nothing fills it in for you: what you leave as the template wrote it is what the agent of the step reads. "+
		"Keep the `template` of its steps: what the plan spent is told by it.")
	// A template is given with the name and the size of each of its
	// documents and the text of none; `document` gives that one's text, and
	// nothing else.
	ours := f.ok(t, "plan_templates", Args{"name": "ours"})
	eq(t, "ours' documents", asJSON(t, ours["documents"]), `[{"bytes":6,"name":"checklist.md"}]`)
	eq(t, "one document", asJSON(t, f.ok(t, "plan_templates", Args{"name": "ours", "document": "checklist.md"})),
		`{"document":"checklist.md","origin":"engine","template":"ours","text":"- one\n"}`)

	// The built-in one of delicate software carries its documents.
	full := f.ok(t, "plan_templates", Args{"name": "software-full"})
	eq(t, "software-full's origin", full["origin"], "built_in")
	var docs []string
	answer := asJSON(t, full)
	for _, d := range full["documents"].([]any) {
		doc := d.(map[string]any)
		name := doc["name"].(string)
		docs = append(docs, name)
		// Its text is in the answer of its own name alone, whole, and
		// the size the template gives of it is that text's.
		one := f.ok(t, "plan_templates", Args{"name": "software-full", "document": name})
		text, _ := one["text"].(string)
		if len(doc) != 2 || text == "" || doc["bytes"] != float64(len(text)) {
			t.Errorf("the document %s in its template: %v, and its text has %d bytes", name, doc, len(text))
		}
		if first, _, _ := strings.Cut(text, "\n"); strings.Contains(answer, strings.Trim(asJSON(t, first), `"`)) {
			t.Errorf("the template's answer carries the text of %s: its first line %q", name, first)
		}
		eq(t, "the answer of "+name, asJSON(t, one), asJSON(t, map[string]any{"template": "software-full", "origin": "built_in", "document": name, "text": text}))
	}
	if want := []string{"plan-template.md", "spec-kit-LICENSE.txt", "spec-template.md", "tasks-template.md"}; !slices.Equal(docs, want) {
		t.Errorf("software-full's documents %q, want %q", docs, want)
	}
	if strings.Contains(answer, `"text"`) {
		t.Errorf("the template's answer has a `text`: %.200s", answer)
	}

	// A skeleton is the `steps` of create_plan, as it is.
	f.ok(t, "create_plan", Args{"title": "From a template", "steps": research["steps"]})
	eq(t, "the plan's first step", at(t, f.ok(t, "get_plan", nil), "steps", 0, "title"), "Block of the project")

	f.fails(t, f.std, "plan_templates", Args{"name": "nope"},
		"plan_templates failed: no template 'nope': there are document, house, ours, research, software-full, software-light")
	f.fails(t, f.std, "plan_templates", Args{"name": "ours", "document": "nope.md"},
		"plan_templates failed: template 'ours' (engine) has no document 'nope.md': it has checklist.md")
	f.fails(t, f.std, "plan_templates", Args{"name": "research", "document": "nope.md"},
		"plan_templates failed: template 'research' (project) has no documents")
	// A document is one of the names read, never a path: one that leaves
	// the template's folder, or names its head or its guide, is not found,
	// and the refusal says which there are.
	if err := os.WriteFile(filepath.Join(engine, "secret.md"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{"../secret.md", "../house/GUIDE.md", "./checklist.md", filepath.Join(engine, "ours", "checklist.md"),
		plantemplates.HeadFile, plantemplates.GuideFile} {
		f.fails(t, f.std, "plan_templates", Args{"name": "ours", "document": doc},
			"plan_templates failed: template 'ours' (engine) has no document '"+doc+"': it has checklist.md")
	}
	f.fails(t, f.std, "plan_templates", Args{"document": "checklist.md"},
		"plan_templates failed: `document` names a document of a template: give the template's `name` too")
}

// A place with more folders than are read of it says so wherever a name
// is looked for in it, not only in the list: a template behind the limit
// is not found, or the one a more general place has of its name is served
// in its place, and neither is told as if the whole place had been read.
func TestPlanTemplatesSaysWhatItDidNotReadWhenAskedByName(t *testing.T) {
	f := newPlanFixture(t)
	project, _ := templatePlaces(t, f)
	var read []string
	for i := range plantemplates.MaxTemplates {
		read = append(read, fmt.Sprintf("a-%03d", i))
		templateFolder(t, project, read[i], templateOf("the project"))
	}
	// Two more, behind the limit: one named as a built-in template is, with
	// a document that one lacks, and one of the project alone.
	light := templateOf("the project")
	light["notes.md"] = "- one\n"
	templateFolder(t, project, "software-light", light)
	templateFolder(t, project, "zz-own", templateOf("the project"))
	notRead := "the project folder of templates has 52 folders and only its first 50 were read"
	said := asJSON(t, []string{notRead})

	out := f.ok(t, "plan_templates", nil)
	eq(t, "the list's not_read", asJSON(t, out["not_read"]), said)
	_, by := listed(t, out)
	if by["zz-own"] != nil || by["software-light"]["origin"] != "built_in" {
		t.Fatalf("behind the limit: zz-own %v, software-light %v", by["zz-own"], by["software-light"])
	}
	// The built-in one is served for the name, and the answer says a
	// place was cut: with the template, and with a document of it.
	served := f.ok(t, "plan_templates", Args{"name": "software-light"})
	eq(t, "the origin of the one served", served["origin"], "built_in")
	eq(t, "not_read with a name", asJSON(t, served["not_read"]), said)
	spec := f.ok(t, "plan_templates", Args{"name": "software-full", "document": "spec-template.md"})
	eq(t, "not_read with a document", asJSON(t, spec["not_read"]), said)
	// What is not found may be in what was not read, and its refusal says so.
	f.fails(t, f.std, "plan_templates", Args{"name": "zz-own"}, "plan_templates failed: no template 'zz-own': there are "+
		strings.Join(append(read, builtInTemplates...), ", ")+". Not everything was read: "+notRead)
	f.fails(t, f.std, "plan_templates", Args{"name": "software-light", "document": "notes.md"},
		"plan_templates failed: template 'software-light' (built_in) has no documents. Not everything was read: "+notRead)
	f.fails(t, f.std, "plan_templates", Args{"name": "software-full", "document": "notes.md"},
		"plan_templates failed: template 'software-full' (built_in) has no document 'notes.md': it has "+
			"plan-template.md, spec-kit-LICENSE.txt, spec-template.md, tasks-template.md. Not everything was read: "+notRead)
}

// A template that cannot be read, is too big or whose skeleton is not
// steps as create_plan takes them is in the list with why, is not served
// by halves, and takes nothing from the others.
func TestPlanTemplatesListsWhatItCannotServeWithWhy(t *testing.T) {
	f := newPlanFixture(t)
	project, engine := templatePlaces(t, f)
	good := templateOf("the project")
	templateFolder(t, project, "good", good)
	// A review that holds steps: create_plan refuses it.
	templateFolder(t, project, "bad-skeleton", map[string]string{
		plantemplates.HeadFile:  `{"when": "Never.", "steps": [{"title": "Review", "kind": "review", "steps": [{"title": "Inside"}]}]}`,
		plantemplates.GuideFile: good[plantemplates.GuideFile],
	})
	// Steps that are not a list of steps.
	templateFolder(t, project, "no-list", map[string]string{
		plantemplates.HeadFile:  `{"when": "Never.", "steps": {"title": "One"}}`,
		plantemplates.GuideFile: good[plantemplates.GuideFile],
	})
	templateFolder(t, project, "too-big", map[string]string{
		plantemplates.HeadFile:  good[plantemplates.HeadFile],
		plantemplates.GuideFile: good[plantemplates.GuideFile],
		"book.md":               strings.Repeat("a", plantemplates.MaxTemplateBytes),
	})
	templateFolder(t, project, "unreadable", good)
	closed := filepath.Join(project, "unreadable", plantemplates.GuideFile)
	denied.Reads(t, closed)
	_, readErr := os.ReadFile(closed)
	// A broken one of the project stands for its name: the engine's good
	// one of that name is not served in its place.
	templateFolder(t, project, "research", map[string]string{plantemplates.GuideFile: good[plantemplates.GuideFile]})
	templateFolder(t, engine, "research", templateOf("the engine"))

	names, by := listed(t, f.ok(t, "plan_templates", nil))
	if want := []string{"bad-skeleton", "document", "good", "no-list", "research", "software-full", "software-light", "too-big", "unreadable"}; !slices.Equal(names, want) {
		t.Fatalf("templates %q, want %q", names, want)
	}
	problems := map[string]string{
		"bad-skeleton": "`steps` of template.json are not steps as create_plan takes them: step #1 «Review» is a review step, which one agent does: it cannot hold other steps",
		"no-list":      "`steps` of template.json are not steps as create_plan takes them: " + string(stepsShape),
		"too-big":      "its files take more than 256 KiB together, the most a template may",
		"research":     "it has no template.json",
	}
	// Whoever runs the tests as root reads any file. The reason is the
	// system's own words (permission denied, Access is denied.).
	if pe := (*fs.PathError)(nil); errors.As(readErr, &pe) {
		problems["unreadable"] = "GUIDE.md cannot be read: open unreadable/GUIDE.md: " + pe.Err.Error()
	}
	for name, want := range problems {
		tpl := by[name]
		if tpl["problem"] != want || tpl["when"] != nil || tpl["origin"] != "project" {
			t.Errorf("%s: %v\nwant the problem %q", name, tpl, want)
		}
		f.fails(t, f.std, "plan_templates", Args{"name": name}, "plan_templates failed: template '"+name+"' (project) cannot be served: "+want)
	}
	eq(t, "the broken one stands for the engine's", asJSON(t, by["research"]["also_in"]), `["engine","built_in"]`)
	for _, name := range []string{"good", "document", "software-full", "software-light"} {
		if by[name]["problem"] != nil || by[name]["when"] == nil {
			t.Errorf("%s: %v, want it served", name, by[name])
		}
		if _, failure := f.call(t, f.std, "plan_templates", Args{"name": name}); failure != "" {
			t.Errorf("%s: %s", name, failure)
		}
	}
}

// plan_templates only reads: it asks no session in any mode, it writes
// nothing where it reads from, and it does not make the folders it finds
// missing. Whoever plans has it: the user's sessions, Koe, and the agent of
// a step, which reads the templates of its plan's project. Reviewers have no access.
func TestPlanTemplatesIsReadOnlyAndForWhoeverPlans(t *testing.T) {
	tool, ok := catalog.Lookup("plan_templates")
	if !ok || !tool.Permission.ReadOnly {
		t.Fatalf("plan_templates in the catalogue: %v, read only %v", ok, tool.Permission.ReadOnly)
	}
	for role, want := range map[catalog.Role]bool{
		catalog.RoleStandard: true, catalog.RoleOrchestrator: true,
		catalog.RoleWorker: true, catalog.RoleContractWriter: true, catalog.RoleReviewer: false,
	} {
		if _, ok := catalog.LookupForRole(role, "plan_templates"); ok != want {
			t.Errorf("%s and plan_templates: %v, want %v", role, ok, want)
		}
	}

	f := newPlanFixture(t)
	project, engine := templatePlaces(t, f)
	names, _ := listed(t, f.ok(t, "plan_templates", nil))
	if !slices.Equal(names, builtInTemplates) {
		t.Errorf("with no folder of templates: %q, want %q", names, builtInTemplates)
	}
	for _, dir := range []string{project, engine} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s was made by a reading: %v", dir, err)
		}
	}

	// The agent of a step reads the templates of its plan's project,
	// whatever project it names; Koe names the project.
	templateFolder(t, project, "house", templateOf("the project"))
	created := f.ok(t, "create_plan", Args{"title": "Steps", "steps": []any{map[string]any{"title": "Plan it", "planner": true, "brief": "Plan."}}})
	id := at(t, created, "plan", "id").(string)
	f.tl.deps.Jobs = fakeJobs{"j-1": {ID: "j-1", Role: plans.AgentWorker, PlanID: id}}
	planner := Call{Job: "j-1", Role: catalog.RoleWorker}
	out, failure := f.call(t, planner, "plan_templates", Args{"project": "Beta"})
	if failure != "" {
		t.Fatal(failure)
	}
	if names, _ := listed(t, out); !slices.Contains(names, "house") {
		t.Errorf("a planner's list %q lacks its project's template", names)
	}
	if out, failure := f.call(t, planner, "plan_templates", Args{"name": "house"}); failure != "" || out["guide"] != "The guide of the project.\n" {
		t.Errorf("a planner's template: %v %s", out, failure)
	}
	out, failure = f.call(t, f.koe, "plan_templates", Args{"project": "Beta"})
	if failure != "" {
		t.Fatal(failure)
	}
	if names, _ := listed(t, out); !slices.Equal(names, builtInTemplates) {
		t.Errorf("Koe's list for a project with no folder: %q", names)
	}
	f.fails(t, f.koe, "plan_templates", nil, "plan_templates failed: this session has no project; pass `project` (UUID or exact name)")

	entries, err := os.ReadDir(filepath.Join(project, "house"))
	if err != nil || len(entries) != 2 {
		t.Errorf("the template's folder after the readings: %v %v", entries, err)
	}
}
