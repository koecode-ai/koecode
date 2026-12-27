// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// issueLabel marks the watch's issues.
const issueLabel = "agent-watch"

// issue is an open issue of the watch.
type issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// issueTracker is the repository's issues (gh; a fake in the tests).
type issueTracker interface {
	ensureLabel(ctx context.Context) error
	open(ctx context.Context) ([]issue, error)
	create(ctx context.Context, title, body string) error
	edit(ctx context.Context, number int, body string) error
	comment(ctx context.Context, number int, body string) error
}

// issueTitle is the title of a report's issue: the check's, or for a
// check that could not run, its own.
func issueTitle(r report) string {
	if r.err != nil {
		return r.check.title + " (could not run)"
	}
	return r.check.title
}

// issueBody is a report's issue body. It only changes when the report
// does, so an unchanged issue is left alone.
func issueBody(r report) string {
	if r.err != nil {
		return fmt.Sprintf("The check `%s` of the agent watch could not run:\n\n```\n%s\n```\n\nIt runs again every night (`engine-agent-watch.yml`); close this issue once it runs.\n",
			r.check.id, truncate(r.err.Error(), 8000))
	}
	return r.body + "\n---\nOpened by the agent watch (`engine/tools/agentwatch`, `docs/agent-tests.md` of the engine). It updates this issue while it is open, and never closes it.\n"
}

// fileIssues opens an issue per finding, or updates the open one when it
// says something else (with a comment, unless the check is quiet). An
// open issue that says the same is left alone.
func fileIssues(ctx context.Context, t issueTracker, reports []report, log io.Writer) error {
	var todo []report
	for _, r := range reports {
		if r.finding || r.err != nil {
			todo = append(todo, r)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	if err := t.ensureLabel(ctx); err != nil {
		return err
	}
	open, err := t.open(ctx)
	if err != nil {
		return err
	}
	for _, r := range todo {
		title, body := issueTitle(r), issueBody(r)
		var found *issue
		for i := range open {
			if open[i].Title == title {
				found = &open[i]
				break
			}
		}
		switch {
		case found == nil:
			if err := t.create(ctx, title, body); err != nil {
				return err
			}
			fmt.Fprintf(log, "opened: %s\n", title)
		case strings.TrimSpace(found.Body) == strings.TrimSpace(body):
			fmt.Fprintf(log, "unchanged: #%d %s\n", found.Number, title)
		default:
			if err := t.edit(ctx, found.Number, body); err != nil {
				return err
			}
			if !r.check.quiet && r.err == nil {
				if err := t.comment(ctx, found.Number, "Updated: "+r.summary+"."); err != nil {
					return err
				}
			}
			fmt.Fprintf(log, "updated: #%d %s\n", found.Number, title)
		}
	}
	return nil
}

// ghIssues is issueTracker through the gh CLI's REST calls (gh api, which
// every version of gh has; GH_TOKEN in a workflow). repo is owner/name;
// empty is the repository of the current folder.
type ghIssues struct {
	repo string
}

// api runs gh api on the repository's path, with in as the request's JSON
// body when not nil.
func (g *ghIssues) api(ctx context.Context, method, path string, in any) ([]byte, error) {
	repo := g.repo
	if repo == "" {
		repo = "{owner}/{repo}"
	}
	args := []string{"api", "--method", method, "repos/" + repo + path}
	cmd := exec.CommandContext(ctx, "gh", args...)
	if in != nil {
		body, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		cmd.Args = append(cmd.Args, "--input", "-")
		cmd.Stdin = bytes.NewReader(body)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("gh api %s %s: %v: %s", method, path, err, strings.TrimSpace(stderr.String()+" "+string(out)))
	}
	return out, nil
}

func (g *ghIssues) ensureLabel(ctx context.Context) error {
	if _, err := g.api(ctx, "GET", "/labels/"+issueLabel, nil); err == nil {
		return nil
	}
	_, err := g.api(ctx, "POST", "/labels", map[string]string{
		"name": issueLabel, "color": "C5DEF5",
		"description": "Opened by the agent watch: an agent changed under the engine",
	})
	return err
}

func (g *ghIssues) open(ctx context.Context) ([]issue, error) {
	out, err := g.api(ctx, "GET", "/issues?state=open&per_page=100&labels="+issueLabel, nil)
	if err != nil {
		return nil, err
	}
	var all []struct {
		issue
		PullRequest json.RawMessage `json:"pull_request"`
	}
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, err
	}
	var is []issue
	for _, i := range all {
		if i.PullRequest == nil {
			is = append(is, i.issue)
		}
	}
	return is, nil
}

func (g *ghIssues) create(ctx context.Context, title, body string) error {
	_, err := g.api(ctx, "POST", "/issues", map[string]any{"title": title, "body": body, "labels": []string{issueLabel}})
	return err
}

func (g *ghIssues) edit(ctx context.Context, number int, body string) error {
	_, err := g.api(ctx, "PATCH", "/issues/"+strconv.Itoa(number), map[string]string{"body": body})
	return err
}

func (g *ghIssues) comment(ctx context.Context, number int, body string) error {
	_, err := g.api(ctx, "POST", "/issues/"+strconv.Itoa(number)+"/comments", map[string]string{"body": body})
	return err
}
