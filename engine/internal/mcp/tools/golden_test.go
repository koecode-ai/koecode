// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/textedit"
	"koecode.ai/engine/internal/wire/koewire"
)

// What the agent reads from the tools, word for word: each tool of the
// session, task, process, knowledge, device and organisation areas with one
// valid call, a missing required parameter, a reference that is not there
// (by UUID and by name) and the engine failing or lacking the area. Fixed
// fakes stand in for the engine; the folders, the made ids and the dates
// are replaced by placeholders.

// goldenCall is one call of a golden case.
type goldenCall struct {
	name    string
	tool    string
	args    Args
	session string // the caller; sessCaller when empty
}

// goldenRun runs calls on tl and writes each result.
func goldenRun(b *strings.Builder, group string, tl *Tools, calls []goldenCall) {
	for _, c := range calls {
		caller := c.session
		if caller == "" {
			caller = sessCaller
		}
		res := tl.Run(Call{Ctx: context.Background(), Session: caller}, c.tool, c.args)
		args, _ := json.Marshal(c.args)
		fmt.Fprintf(b, "== %s/%s: %s %s\n", group, c.name, c.tool, args)
		b.WriteString(goldenResult(res))
		b.WriteString("\n")
	}
}

// goldenResult is a result as text: error or ok, then each block.
func goldenResult(r *koewire.McpCallResult) string {
	if r == nil {
		return "<nil>\n"
	}
	var b strings.Builder
	if r.IsError != nil && *r.IsError {
		b.WriteString("error:\n")
	} else {
		b.WriteString("ok:\n")
	}
	for _, c := range r.Content {
		switch {
		case c.Text != nil:
			b.WriteString(*c.Text)
		case c.Data != nil:
			mime := ""
			if c.MimeType != nil {
				mime = *c.MimeType
			}
			fmt.Fprintf(&b, "[%s %s %s]", c.Type, mime, *c.Data)
		}
		b.WriteString("\n")
	}
	return b.String()
}

var (
	goldenUUID = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	goldenTime = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
)

// goldenNormalize replaces what changes from run to run: the test's
// temporary folder tmp, the ids the stores make (not the fixtures' own) and
// the dates.
func goldenNormalize(s, tmp string) string {
	s = testutil.UnderDir(s, tmp, "$TMP")
	fixed := map[string]bool{}
	for _, id := range []string{projShop, projDocs, sesWeb, sesAPI, sesLoose, sessKoe, sessCaller, sessMain, sessPerm,
		sessReplied, sessStopped, sessBusy, projApp, missingUUID, "0b000000-0000-4000-8000-0000000000ff", "0a000000-0000-4000-8000-0000000000ff"} {
		fixed[strings.ToLower(id)] = true
	}
	made := map[string]string{}
	s = goldenUUID.ReplaceAllStringFunc(s, func(id string) string {
		if fixed[strings.ToLower(id)] {
			return id
		}
		if _, ok := made[strings.ToLower(id)]; !ok {
			made[strings.ToLower(id)] = fmt.Sprintf("<id%d>", len(made)+1)
		}
		return made[strings.ToLower(id)]
	})
	return goldenTime.ReplaceAllString(s, "<time>")
}

// missingUUID names nothing in any fixture.
const missingUUID = "0c000000-0000-4000-8000-0000000000cc"

// scriptedDevices answers each device method with a fixed result from one
// client, or fails every call with err.
type scriptedDevices struct {
	target  devices.Target
	results map[string]any
	err     error
}

func (d scriptedDevices) Resolve(_, method string, w devices.Where) (devices.Target, error) {
	if d.err != nil {
		return devices.Target{}, d.err
	}
	if _, ok := d.results[method]; !ok || (w.Fits != nil && !w.Fits(d.target)) {
		return devices.Target{}, fmt.Errorf("%w for %s", devices.ErrNoCapability, method)
	}
	return d.target, nil
}

func (d scriptedDevices) Able(method string) []devices.Target {
	if _, ok := d.results[method]; ok && d.err == nil {
		return []devices.Target{d.target}
	}
	return nil
}

func (d scriptedDevices) Call(ctx context.Context, sessionID, method string, params any) (any, devices.Target, error) {
	return d.CallOn(ctx, sessionID, method, d.target.ClientID, params)
}

func (d scriptedDevices) CallOn(_ context.Context, _, method, _ string, _ any) (any, devices.Target, error) {
	if d.err != nil {
		return nil, devices.Target{}, d.err
	}
	v, ok := d.results[method]
	if !ok {
		return nil, devices.Target{}, fmt.Errorf("%w for %s", devices.ErrNoCapability, method)
	}
	return v, d.target, nil
}

// goldenOrganizer changes liveSessions' projects and sessions, or fails
// every change with err.
type goldenOrganizer struct {
	live *liveSessions
	err  error
}

func (o *goldenOrganizer) NewProject(ctx context.Context, req session.NewProjectRequest) (koewire.Project, session.Record, error) {
	if o.err != nil {
		return koewire.Project{}, session.Record{}, o.err
	}
	return o.live.NewProject(ctx, req)
}

func (o *goldenOrganizer) UpdateProject(id string, fn func(*koewire.Project)) error {
	if o.err != nil {
		return o.err
	}
	o.live.mu.Lock()
	defer o.live.mu.Unlock()
	for i := range o.live.projects {
		if o.live.projects[i].ID == id {
			fn(&o.live.projects[i])
		}
	}
	return nil
}

func (o *goldenOrganizer) SetProjectContext(id, text, _, _ string) (koewire.Project, error) {
	if o.err != nil {
		return koewire.Project{}, o.err
	}
	_ = o.UpdateProject(id, func(p *koewire.Project) { p.Context = &text })
	p, _ := o.live.Project(id)
	return p, nil
}

func (o *goldenOrganizer) EditProjectContext(id string, edits []textedit.Edit, _, _ string) (koewire.Project, error) {
	if o.err != nil {
		return koewire.Project{}, o.err
	}
	p, _ := o.live.Project(id)
	text, err := textedit.ApplyAll(contextText(p), edits, 0)
	if err != nil {
		return koewire.Project{}, err
	}
	return o.SetProjectContext(id, text, "", "")
}

func (o *goldenOrganizer) SetProjectImage(id string, _ []byte) (koewire.Project, error) {
	p, _ := o.live.Project(id)
	return p, o.err
}

func (o *goldenOrganizer) DeleteProject(id string) error {
	if o.err != nil {
		return o.err
	}
	o.live.mu.Lock()
	defer o.live.mu.Unlock()
	o.live.projects = slices.DeleteFunc(o.live.projects, func(p koewire.Project) bool { return p.ID == id })
	return nil
}

func (o *goldenOrganizer) RenameSession(id, name string) error {
	if o.err != nil {
		return o.err
	}
	o.live.update(id, func(s *koewire.Session) { s.Name = name })
	return nil
}

func (o *goldenOrganizer) MoveSession(id, projectID string) error {
	if o.err != nil {
		return o.err
	}
	o.live.update(id, func(s *koewire.Session) {
		if projectID == "" {
			s.ProjectID = nil
		} else {
			s.ProjectID = &projectID
		}
	})
	return nil
}

// failingLifecycle fails every change of a session's life.
type failingLifecycle struct{ err error }

func (f failingLifecycle) Create(context.Context, session.CreateRequest) (session.Record, error) {
	return session.Record{}, f.err
}
func (f failingLifecycle) Resume(context.Context, string) error                     { return f.err }
func (f failingLifecycle) Close(context.Context, string) error                      { return f.err }
func (f failingLifecycle) Delete(context.Context, string) error                     { return f.err }
func (f failingLifecycle) SendPrompt(context.Context, string, session.Prompt) error { return f.err }
func (f failingLifecycle) DeliverMessage(context.Context, string, session.Delivery) (session.NotNow, error) {
	return "", f.err
}
func (f failingLifecycle) RequestClear(context.Context, string, string) (bool, error) {
	return false, f.err
}
func (f failingLifecycle) NewSessionAgent(context.Context, string) (string, error) { return "", f.err }
func (f failingLifecycle) NewProject(context.Context, session.NewProjectRequest) (koewire.Project, session.Record, error) {
	return koewire.Project{}, session.Record{}, f.err
}

var errEngine = errors.New("the engine failed")

// The tools whose area the engine lacks (Deps{}), with and without their
// required parameters.
func TestToolsGoldenWithoutEngine(t *testing.T) {
	var b strings.Builder
	tl := New(Deps{})
	calls := []goldenCall{}
	for _, c := range []struct {
		tool     string
		required Args
	}{
		{"list_tasks", Args{}}, {"create_task", Args{"title": "t"}}, {"update_task", Args{"task_id": missingUUID}},
		{"delete_task", Args{"task_id": missingUUID}},
		{"list_sessions", Args{}}, {"open_session", Args{"session": "x"}}, {"create_session", Args{"path": "/tmp"}},
		{"delete_session", Args{"session": "x"}}, {"stop_session", Args{"session": "x"}}, {"clear_session", Args{}},
		{"list_processes", Args{}}, {"define_process", Args{"name": "x"}}, {"start_process", Args{"process": "x"}},
		{"get_process_output", Args{"process": "x"}},
		{"knowledge", Args{"action": "list"}},
		{"copy_to_clipboard", Args{"text": "t"}},
		{"open_webview", Args{"url": "https://example.com"}}, {"webview_navigate", Args{"url": "https://example.com"}},
		{"webview_screenshot", Args{}}, {"webview_console_logs", Args{}}, {"get_editor_state", Args{}},
		{"list_projects", Args{}}, {"create_project", Args{"name": "n", "root": "/tmp"}},
		{"update_project", Args{"project": "x"}}, {"delete_project", Args{"project": "x"}},
		{"update_session", Args{"session": "x"}},
	} {
		calls = append(calls, goldenCall{name: "no-args", tool: c.tool, args: Args{}},
			goldenCall{name: "required", tool: c.tool, args: c.required})
	}
	goldenRun(&b, "absent", tl, calls)
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_absent.golden"), b.String())
}

func TestToolsGoldenDevices(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sessions := &fakeSessions{sessions: []koewire.Session{{ID: sessCaller, Name: "caller", FullPath: root}}}
	lang := "go"
	works := scriptedDevices{target: iPhone, results: map[string]any{
		koewire.MethodClipboardCopy:      &koewire.ClipboardCopyResult{Copied: true},
		koewire.MethodWebviewOpen:        &koewire.WebviewOpenResult{},
		koewire.MethodWebviewNavigate:    &koewire.WebviewNavigateResult{},
		koewire.MethodWebviewScreenshot:  &koewire.WebviewScreenshotResult{Image: []byte("png"), MimeType: "image/png"},
		koewire.MethodWebviewConsoleLogs: &koewire.WebviewConsoleLogsResult{Logs: []koewire.ConsoleLogEntry{{Level: "warn", Message: "slow", Timestamp: 1_700_000_000_000}, {Message: "hi", Timestamp: 1_700_000_000_500}}},
		koewire.MethodEditorOpenFile:     &koewire.EditorOpenFileResult{},
		koewire.MethodEditorState:        &koewire.EditorStateResult{Open: true, Path: &file, Language: &lang},
	}}
	declines := scriptedDevices{target: theMac, results: map[string]any{
		koewire.MethodClipboardCopy:      &koewire.ClipboardCopyResult{},
		koewire.MethodWebviewScreenshot:  &koewire.WebviewScreenshotResult{},
		koewire.MethodWebviewConsoleLogs: &koewire.WebviewConsoleLogsResult{},
		koewire.MethodEditorState:        &koewire.EditorStateResult{},
		koewire.MethodBrowserOpenURL:     &koewire.BrowserOpenURLResult{},
	}}
	fails := scriptedDevices{target: iPhone, err: rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the client went away")}
	none := scriptedDevices{target: iPhone}
	calls := []goldenCall{
		{name: "valid", tool: "copy_to_clipboard", args: Args{"text": "héllo"}},
		{name: "missing", tool: "copy_to_clipboard", args: Args{}},
		{name: "valid", tool: "open_webview", args: Args{"url": "http://localhost:5173", "title": "App", "presentation": "split"}},
		{name: "missing", tool: "open_webview", args: Args{}},
		{name: "invalid", tool: "open_webview", args: Args{"url": "http://[::1"}},
		{name: "url", tool: "webview_navigate", args: Args{"url": "http://127.0.0.1:3000"}},
		{name: "action", tool: "webview_navigate", args: Args{"action": "reload"}},
		{name: "missing", tool: "webview_navigate", args: Args{"action": "sideways"}},
		{name: "valid", tool: "webview_screenshot", args: Args{}},
		{name: "valid", tool: "webview_console_logs", args: Args{"level": "warn", "pattern": "s", "limit": float64(5), "clear": true}},
		{name: "valid", tool: "open_file", args: Args{"path": "main.go", "line": float64(3), "end_line": "7"}},
		{name: "line", tool: "open_file", args: Args{"path": file, "line": float64(3)}},
		{name: "missing", tool: "open_file", args: Args{}},
		{name: "not-found", tool: "open_file", args: Args{"path": "nope.go"}},
		{name: "directory", tool: "open_file", args: Args{"path": root}},
		{name: "outside", tool: "open_file", args: Args{"path": "main.go"}, session: missingUUID},
		{name: "valid", tool: "get_editor_state", args: Args{}},
	}
	var b strings.Builder
	goldenRun(&b, "works", New(Deps{Sessions: sessions, Devices: works, Files: files.NewOpened(sessions)}), calls)
	goldenRun(&b, "declines", New(Deps{Sessions: sessions, Devices: declines, Files: files.NewOpened(sessions)}), calls)
	goldenRun(&b, "fails", New(Deps{Sessions: sessions, Devices: fails, Files: files.NewOpened(sessions)}), calls)
	goldenRun(&b, "none", New(Deps{Sessions: sessions, Devices: none, Files: files.NewOpened(sessions)}), calls)
	oldApp := scriptedDevices{target: oldIPhone, results: works.results}
	goldenRun(&b, "old-app", New(Deps{Sessions: sessions, Devices: oldApp, Files: files.NewOpened(sessions)}), []goldenCall{
		{name: "loopback", tool: "open_webview", args: Args{"url": "http://localhost:5173"}},
		{name: "public", tool: "open_webview", args: Args{"url": "https://koecode.ai"}},
		{name: "loopback", tool: "webview_navigate", args: Args{"url": "http://[::1]:3000"}},
		{name: "action", tool: "webview_navigate", args: Args{"action": "reload"}},
	})
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_devices.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}

func TestToolsGoldenOrganization(t *testing.T) {
	calls := func(root string) []goldenCall {
		other := filepath.Join(root, "other")
		return []goldenCall{
			{name: "valid", tool: "list_projects", args: Args{}},
			{name: "valid", tool: "create_project", args: Args{"name": "Docs", "root": root, "color": "Blue", "icon": "leaf", "context": "notes"}},
			{name: "missing", tool: "create_project", args: Args{"name": "Docs"}},
			{name: "exists", tool: "create_project", args: Args{"name": "app", "root": root}},
			{name: "bad-color", tool: "create_project", args: Args{"name": "New", "root": root, "color": "mauve"}},
			{name: "bad-root", tool: "create_project", args: Args{"name": "New", "root": other}},
			{name: "valid", tool: "update_project", args: Args{"project": "App", "color": "green", "context": "none"}},
			{name: "missing", tool: "update_project", args: Args{}},
			{name: "not-found-uuid", tool: "update_project", args: Args{"project": missingUUID}},
			{name: "not-found-name", tool: "update_project", args: Args{"project": "Nope"}},
			{name: "move-root", tool: "update_project", args: Args{"project": projApp, "root": root + "/x"}},
			{name: "valid", tool: "update_session", args: Args{"session": "busy", "name": "Busy one", "project": "none"}},
			{name: "missing", tool: "update_session", args: Args{}},
			{name: "not-found-uuid", tool: "update_session", args: Args{"session": missingUUID}},
			{name: "not-found-name", tool: "update_session", args: Args{"session": "nope"}},
			{name: "main", tool: "update_session", args: Args{"session": sessMain, "project": "none"}},
			{name: "path", tool: "update_session", args: Args{"session": "perm", "path": "/elsewhere"}},
			{name: "unknown-project", tool: "update_session", args: Args{"session": "perm", "project": "Nope"}},
			{name: "missing", tool: "delete_project", args: Args{}},
			{name: "not-found-uuid", tool: "delete_project", args: Args{"project": missingUUID}},
			{name: "not-found-name", tool: "delete_project", args: Args{"project": "Nope"}},
			{name: "valid", tool: "delete_project", args: Args{"project": "app"}},
		}
	}
	var b strings.Builder
	tl, live, root := newSessionTools(t)
	tl.deps.Organizer = &goldenOrganizer{live: live}
	goldenRun(&b, "works", tl, calls(root))
	failing, flive, froot := newSessionTools(t)
	failing.deps.Organizer = &goldenOrganizer{live: flive, err: errEngine}
	failing.deps.Lifecycle = failingLifecycle{err: errEngine}
	goldenRun(&b, "fails", failing, calls(froot))
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_organization.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}

func TestToolsGoldenSessions(t *testing.T) {
	calls := func(root string) []goldenCall {
		return []goldenCall{
			{name: "valid", tool: "list_sessions", args: Args{}},
			{name: "valid", tool: "open_session", args: Args{"session": "repl"}},
			{name: "background", tool: "open_session", args: Args{"session": sessCaller, "open": false}},
			{name: "missing", tool: "open_session", args: Args{}},
			{name: "not-found-uuid", tool: "open_session", args: Args{"session": missingUUID}},
			{name: "not-found-name", tool: "open_session", args: Args{"session": "nope", "open": false}},
			{name: "missing", tool: "create_session", args: Args{}},
			{name: "relative", tool: "create_session", args: Args{"path": "sub"}},
			{name: "file", tool: "create_session", args: Args{"path": filepath.Join(root, "f.txt")}},
			{name: "valid", tool: "create_session", args: Args{"path": filepath.Join(root, "new"), "name": "new", "project": "App", "open": false}},
			{name: "missing", tool: "delete_session", args: Args{}},
			{name: "not-found-uuid", tool: "delete_session", args: Args{"session": missingUUID}},
			{name: "not-found-name", tool: "delete_session", args: Args{"session": "nope"}},
			{name: "candidates", tool: "delete_session", args: Args{"session": "re"}},
			{name: "self", tool: "delete_session", args: Args{"session": "caller"}},
			{name: "main", tool: "delete_session", args: Args{"session": "App"}},
			{name: "valid", tool: "delete_session", args: Args{"session": "replied"}},
			{name: "missing", tool: "stop_session", args: Args{}},
			{name: "not-found-uuid", tool: "stop_session", args: Args{"session": missingUUID}},
			{name: "not-found-name", tool: "stop_session", args: Args{"session": "nope"}},
			{name: "self", tool: "stop_session", args: Args{"session": sessCaller}},
			{name: "stopped", tool: "stop_session", args: Args{"session": "stopped"}},
			{name: "busy", tool: "stop_session", args: Args{"session": "busy"}},
			{name: "valid", tool: "stop_session", args: Args{"session": "perm", "force": true}},
			{name: "valid", tool: "clear_session", args: Args{}},
			{name: "outside", tool: "clear_session", args: Args{}, session: missingUUID},
		}
	}
	var b strings.Builder
	tl, _, root := newSessionTools(t)
	if err := os.WriteFile(filepath.Join(root, "f.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	goldenRun(&b, "works", tl, calls(root))
	failing, _, froot := newSessionTools(t)
	failing.deps.Lifecycle = failingLifecycle{err: errEngine}
	if err := os.WriteFile(filepath.Join(froot, "f.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	goldenRun(&b, "fails", failing, calls(froot))
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_sessions.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}

func TestToolsGoldenTasks(t *testing.T) {
	tl, store := newTaskTools(t)
	_ = store
	var b strings.Builder
	created := tl.Run(Call{Session: sesWeb}, "create_task", Args{"title": "Fix it", "priority": "high", "notes": "n"})
	id := goldenUUID.FindString(text(created))
	goldenRun(&b, "tasks", tl, []goldenCall{
		{name: "valid", tool: "list_tasks", args: Args{}, session: sesWeb},
		{name: "all", tool: "list_tasks", args: Args{"all": true, "status": "pending"}, session: sesAPI},
		{name: "not-found-name", tool: "list_tasks", args: Args{"project": "Nope"}, session: sesWeb},
		{name: "not-found-uuid", tool: "list_tasks", args: Args{"project": missingUUID}, session: sesWeb},
		{name: "partial-name", tool: "list_tasks", args: Args{"project": "docs"}, session: sesWeb},
		{name: "outside", tool: "list_tasks", args: Args{}, session: missingUUID},
		{name: "valid", tool: "create_task", args: Args{"title": "Ship", "project": projDocs, "area": "x"}, session: sesWeb},
		{name: "missing", tool: "create_task", args: Args{}, session: sesWeb},
		{name: "not-found", tool: "create_task", args: Args{"title": "x", "project": "Nope"}, session: sesWeb},
		{name: "valid", tool: "update_task", args: Args{"task_id": id, "resolution": "done it", "title": "Fixed"}, session: sesWeb},
		{name: "missing", tool: "update_task", args: Args{}, session: sesWeb},
		{name: "invalid", tool: "update_task", args: Args{"task_id": "abc"}, session: sesWeb},
		{name: "not-found", tool: "update_task", args: Args{"task_id": missingUUID, "status": "done"}, session: sesWeb},
		{name: "missing", tool: "delete_task", args: Args{}, session: sesWeb},
		{name: "invalid", tool: "delete_task", args: Args{"task_id": "abc"}, session: sesWeb},
		{name: "not-found", tool: "delete_task", args: Args{"task_id": missingUUID}, session: sesWeb},
		{name: "valid", tool: "delete_task", args: Args{"task_id": id}, session: sesWeb},
	})
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_tasks.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}

func TestToolsGoldenProcesses(t *testing.T) {
	tl, _, _ := newProcessTools(t)
	var b strings.Builder
	goldenRun(&b, "processes", tl, []goldenCall{
		{name: "empty", tool: "list_processes", args: Args{}, session: sesWeb},
		{name: "valid", tool: "define_process", args: Args{"name": "dev", "command": "echo hi", "url": "http://localhost:1"}, session: sesWeb},
		{name: "change", tool: "define_process", args: Args{"process": "DEV", "folder": "sub"}, session: sesWeb},
		{name: "not-found", tool: "define_process", args: Args{"process": "nope", "command": "x"}, session: sesWeb},
		{name: "valid", tool: "list_processes", args: Args{"project": "shop"}, session: sesLoose},
		{name: "project-not-found-name", tool: "list_processes", args: Args{"project": "Nope"}, session: sesWeb},
		{name: "project-not-found-uuid", tool: "list_processes", args: Args{"project": missingUUID}, session: sesWeb},
		{name: "no-project", tool: "list_processes", args: Args{}, session: sesLoose},
		{name: "missing", tool: "stop_process", args: Args{}, session: sesWeb},
		{name: "not-found-name", tool: "stop_process", args: Args{"process": "nope"}, session: sesWeb},
		{name: "not-found-uuid", tool: "get_process_output", args: Args{"process": missingUUID}, session: sesWeb},
		{name: "valid", tool: "get_process_output", args: Args{"process": "dev", "lines": "5"}, session: sesWeb},
		{name: "valid", tool: "stop_process", args: Args{"process": "dev"}, session: sesWeb},
		{name: "valid", tool: "remove_process", args: Args{"process": "dev"}, session: sesWeb},
		{name: "gone", tool: "remove_process", args: Args{"process": "dev"}, session: sesWeb},
	})
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_processes.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}

func TestToolsGoldenKnowledge(t *testing.T) {
	tl, _, _ := newKnowledgeTools(t)
	var b strings.Builder
	goldenRun(&b, "knowledge", tl, []goldenCall{
		{name: "no-action", tool: "knowledge", args: Args{}, session: sesWeb},
		{name: "bad-action", tool: "knowledge", args: Args{"action": "burn"}, session: sesWeb},
		{name: "valid", tool: "knowledge", args: Args{"action": "save", "title": "Deploy", "description": "How", "body": "Run it", "kind": "procedure", "tags": "ops,web"}, session: sesWeb},
		{name: "bad-kind", tool: "knowledge", args: Args{"action": "save", "title": "x", "kind": "poem"}, session: sesWeb},
		{name: "global", tool: "knowledge", args: Args{"action": "save", "scope": "global", "title": "x"}, session: sesWeb},
		{name: "valid", tool: "knowledge", args: Args{"action": "list", "tag": "OPS"}, session: sesWeb},
		{name: "valid", tool: "knowledge", args: Args{"action": "read", "entry": "project:deploy"}, session: sesWeb},
		{name: "not-found-name", tool: "knowledge", args: Args{"action": "read", "entry": "nope"}, session: sesWeb},
		{name: "not-found-uuid", tool: "knowledge", args: Args{"action": "delete", "entry": missingUUID}, session: sesWeb},
		{name: "missing", tool: "knowledge", args: Args{"action": "search"}, session: sesWeb},
		{name: "valid", tool: "knowledge", args: Args{"action": "search", "query": "deploy"}, session: sesWeb},
		{name: "bad-scope", tool: "knowledge", args: Args{"action": "list", "scope": "team"}, session: sesWeb},
		{name: "project-not-found", tool: "knowledge", args: Args{"action": "list", "project": "Nope"}, session: sesWeb},
		{name: "valid", tool: "knowledge", args: Args{"action": "delete", "entry": "deploy"}, session: sesWeb},
	})
	testutil.Golden(t, filepath.Join("testdata", "golden", "tools_knowledge.golden"), goldenNormalize(b.String(), filepath.Dir(t.TempDir())))
}
