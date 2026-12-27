// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"koecode.ai/engine/internal/domain/plans"
	"koecode.ai/engine/internal/plantemplates"
	"koecode.ai/engine/internal/platform"
)

// plan_templates: the templates of the plans made of steps, read from
// their three places by the one reader (plantemplates.Read). It only
// reads: a template is written as files, by whoever edits its folder.
// Whoever plans calls it, which is the plan's owner and the agent of a
// step: the project is the caller's, or the one of the agent's plan.

// templateNote says what to do with a template, wherever one is given: the
// engine fills in nothing of a skeleton, so what whoever plans leaves as
// the template wrote it, a text that asks to be replaced too, is what the
// agent of the step is given. It goes with a template (`note`), and the
// list of them says first how one is asked for (templatesNote).
const templateNote = "A template is a starting point: copy its skeleton and adapt it as its guide says. Nothing fills it in for you: " +
	"what you leave as the template wrote it is what the agent of the step reads. Keep the `template` of its steps: what the plan " +
	"spent is told by it."

const templatesNote = "plan_templates with `name` gives a template's guide, its skeleton (`steps`, as create_plan and add_steps take " +
	"them) and the name and size of each document that goes with it; with `document` too, the text of that one. " + templateNote

// skeletonIssue is why a template's skeleton is not steps as create_plan
// takes them, nil when it is: read as `steps` is (stepsArg) and checked as
// the steps of a new plan are (plans.SkeletonIssue).
func skeletonIssue(steps json.RawMessage) error {
	var raw any
	if err := json.Unmarshal(steps, &raw); err != nil {
		return err
	}
	in, err := stepsArg(raw)
	if err == nil {
		err = plans.SkeletonIssue(in)
	}
	if err != nil {
		return errors.New(errorText(err))
	}
	return nil
}

// templateSources are the places the templates of the call's project are
// read from, the most own first, and the folders of those on disk, for
// whoever writes one.
func (t *Tools) templateSources(pc *planCall) ([]plantemplates.Source, map[string]any) {
	project := ""
	if root := pc.project.RootDirectory; root != nil && *root != "" {
		project = filepath.Join(platform.ExpandHome(*root), filepath.FromSlash(plantemplates.ProjectDir))
	}
	onDisk := []plantemplates.Source{
		plantemplates.Dir(plantemplates.Project, project),
		plantemplates.Dir(plantemplates.Engine, t.deps.TemplatesDir),
	}
	folders := map[string]any{}
	for i, dir := range []string{project, t.deps.TemplatesDir} {
		if dir != "" {
			folders[string(onDisk[i].Origin)] = dir
		}
	}
	return append(onDisk, plantemplates.BuiltIn()), folders
}

// templateHead is what a template says of itself wherever it is named.
func templateHead(tpl *plantemplates.Template) map[string]any {
	item := map[string]any{"name": tpl.Name, "origin": string(tpl.Origin)}
	if len(tpl.AlsoIn) > 0 {
		item["also_in"] = tpl.AlsoIn
	}
	if tpl.Problem != "" {
		item["problem"] = tpl.Problem
	} else {
		item["when"] = tpl.When
	}
	return item
}

func (t *Tools) planTemplates(pc *planCall) (map[string]any, error) {
	sources, folders := t.templateSources(pc)
	list, notes := plantemplates.Read(skeletonIssue, sources...)
	// What was not read of a whole place (a folder past its limit of
	// templates, one that cannot be read) goes with every answer, the one
	// of a name too: the template of that name in a more own place may be
	// in what was not read. And with the refusal of what was not found,
	// which may be there.
	answer := func(out map[string]any) (map[string]any, error) {
		if len(notes) > 0 {
			out["not_read"] = notes
		}
		return out, nil
	}
	notFound := func(why string) error {
		if len(notes) > 0 {
			why += ". Not everything was read: " + strings.Join(notes, "; ")
		}
		return toolFailure(why)
	}
	name, doc := strings.TrimSpace(pc.args.str("name")), strings.TrimSpace(pc.args.str("document"))
	if name == "" {
		if doc != "" {
			return nil, toolFailure("`document` names a document of a template: give the template's `name` too")
		}
		items := make([]any, len(list))
		for i := range list {
			items[i] = templateHead(&list[i])
		}
		return answer(map[string]any{"templates": items, "folders": folders, "note": templatesNote})
	}
	var tpl *plantemplates.Template
	names := make([]string, len(list))
	for i := range list {
		if names[i] = list[i].Name; list[i].Name == name {
			tpl = &list[i]
		}
	}
	switch {
	case tpl == nil:
		return nil, notFound("no template '" + name + "': there are " + strings.Join(names, ", "))
	case tpl.Problem != "":
		return nil, toolFailure("template '" + name + "' (" + string(tpl.Origin) + ") cannot be served: " + tpl.Problem)
	}
	// A template is given without the text of its documents, which may be
	// most of it and is not needed to plan: each by its name and its size,
	// and the text of one when `document` names it. That name is looked for
	// among the documents read, and opens no file.
	docs := make([]string, len(tpl.Documents))
	documents := make([]any, len(tpl.Documents))
	for i, d := range tpl.Documents {
		if d.Name == doc {
			return answer(map[string]any{"template": tpl.Name, "origin": string(tpl.Origin), "document": d.Name, "text": d.Text})
		}
		docs[i], documents[i] = d.Name, map[string]any{"name": d.Name, "bytes": len(d.Text)}
	}
	switch {
	case doc != "" && len(docs) == 0:
		return nil, notFound("template '" + name + "' (" + string(tpl.Origin) + ") has no documents")
	case doc != "":
		return nil, notFound("template '" + name + "' (" + string(tpl.Origin) + ") has no document '" + doc + "': it has " + strings.Join(docs, ", "))
	}
	out := templateHead(tpl)
	out["guide"], out["steps"], out["documents"], out["note"] = tpl.Guide, tpl.Steps, documents, templateNote
	return answer(out)
}
