// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/localpages"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// The device tools.
//
// They call the device rpcs through internal/devices, which alone decides
// the client: the one the agent named in `target`, else where the user last
// wrote or spoke to the session from, else this computer's app; they know
// neither the connections nor the protocol. The engine has no screen,
// clipboard, browser or editor of its own: a client with the capability does
// it, or the tool fails naming the capability. Every text result that did
// something names its target.

// Devices makes the device rpcs of a session (*devices.Service).
type Devices interface {
	Call(ctx context.Context, sessionID, method string, params any) (any, devices.Target, error)
	Resolve(sessionID, method string, w devices.Where) (devices.Target, error)
	Able(method string) []devices.Target
	CallOn(ctx context.Context, sessionID, method, clientID string, params any) (any, devices.Target, error)
}

// LocalPages serves the sessions' local pages (*localpages.Pages).
type LocalPages interface {
	Serve(sessionID, abs string) (localpages.Served, error)
	StopUnless(sessionID, raw string)
	StopPage(sessionID, raw string)
}

// OpenedFiles gives the clients of a session the file its agent opens
// (*files.Opened).
type OpenedFiles interface {
	// Open checks that the file at path can be read and returns the path the
	// clients open it by.
	Open(sessionID, path string) (string, error)
}

// WebViews clears or sets a session's web view (the session Manager); every
// client sees it through session.patch.
type WebViews interface {
	SetWebView(id string, w *koewire.WebView) error
}

// cannotReachLoopback is the failure of open_webview and webview_navigate
// when the target is a paired device whose app did not announce
// localhost_tunnel: it cannot reach this computer's localhost through the
// engine, and nothing else would take it there.
func cannotReachLoopback(tg devices.Target) error {
	return toolFailure("the KoeCode app on " + targetLabel(tg) + " cannot preview this computer's localhost until it is updated; nothing was opened")
}

// A paired device mirrors only advertised ports. A rejected page can
// therefore stop before CONNECT, leaving no tunnel log. Never log the URL.
func (t *Tools) checkPreviewPort(tg devices.Target, raw string) error {
	if tg.Role != koewire.RoleDevice || t.deps.Loopback == nil {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || !loopback.IsLiteral(u.Hostname()) {
		return nil
	}
	port := 80
	if u.Scheme == "https" {
		port = 443
	}
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			return nil
		}
	}
	why := t.deps.Loopback.PreviewPort(port)
	if why == loopback.ReasonAdmitted {
		return nil
	}
	t.log.Info("loopback preview port unavailable", "device", tg.ClientID, "port", port, "why", why)
	// Keep serving a pending page when the server could still start.
	if why == loopback.ReasonEngine || why == loopback.ReasonBelowMin {
		return toolFailure(fmt.Sprintf("Port %d is reserved for this computer and cannot be mirrored to the device. Use an unreserved localhost port above 1023.", port))
	}
	return nil
}

// reachesLoopback tells whether target tg can load raw: a URL that is not
// a loopback literal always; a loopback one when tg is on this computer
// (the Mac app or the desktop app with this engine) or announced
// localhost_tunnel, which carries it to this computer's loopback.
func reachesLoopback(tg devices.Target, raw string) bool {
	return tg.Role != koewire.RoleDevice || tg.Announced(koewire.CapabilityLocalhostTunnel) || !loopback.IsLiteralURL(raw)
}

// browserNote is the note when open_webview opened the URL in a browser
// instead (where: the device).
func browserNote(where string) string {
	return "Opened in the user's default browser on " + where + ". The webview_* tools cannot inspect it; they only work when the preview opens on an iPhone/iPad."
}

func (t *Tools) addDeviceTools() {
	reachable := unless(noDevices, t.devicesReady)
	t.funcs["copy_to_clipboard"] = tool("copy_to_clipboard", toolSpec{failed: heading("Failed to copy to clipboard: ")}, t.copyToClipboard)
	t.funcs["open_webview"] = tool("open_webview", toolSpec{required: []string{"url"}, failed: heading("Failed to open web view: ")}, t.openWebview)
	t.funcs["webview_navigate"] = tool("webview_navigate", toolSpec{failed: heading("Failed to navigate: ")}, t.webviewNavigate)
	t.funcs["webview_screenshot"] = tool("webview_screenshot", toolSpec{unavailable: reachable, failed: heading("Failed to capture screenshot: ")}, t.webviewScreenshot)
	t.funcs["webview_console_logs"] = tool("webview_console_logs", toolSpec{unavailable: reachable, failed: heading("Failed to read console logs: ")}, t.webviewConsoleLogs)
	t.funcs["open_file"] = tool("open_file", toolSpec{required: []string{"path"}, failed: heading("Failed to open file: ")}, t.openFile)
	t.funcs["get_editor_state"] = tool("get_editor_state", toolSpec{unavailable: reachable, failed: heading("Failed to read editor state: ")}, t.getEditorState)
}

// whereArg is the place the agent asked for in a tool's `target`: omitted,
// "" or "auto" the default (internal/devices); "computer" (or "this
// computer", "engine") the app of the engine's computer; anything else a
// connected device by its name, a part of it, or its kind.
func whereArg(args Args) devices.Where {
	t := strings.TrimSpace(args.str("target"))
	switch strings.ToLower(t) {
	case "", "auto", "default":
		return devices.Where{}
	case "computer", "this computer", "this_computer", "engine", "host":
		return devices.Where{Computer: true}
	}
	return devices.Where{Name: t}
}

// devicesReady reports whether the tools can make device rpcs.
func (t *Tools) devicesReady() bool { return t.deps.Devices != nil }

// noDevices is the failure when the engine runs without device rpcs (a
// test, or an engine still starting).
const noDevices = "no client can be reached for device calls"

// targetLabel names a target for the agent: its device's name and kind.
func targetLabel(tg devices.Target) string {
	kind := string(tg.Kind)
	switch {
	case tg.Name != "" && kind != "":
		return tg.Name + " (" + kind + ")"
	case tg.Name != "":
		return tg.Name
	case kind != "":
		return kind
	}
	return "client " + tg.ClientID
}

// missedNote is the line a result adds when the call went to this computer
// instead of the device the user last wrote or spoke from (Target.Missed):
// the user may not be looking at this computer.
func missedNote(tg devices.Target) string {
	m := tg.Missed
	switch {
	case m == nil:
		return ""
	case m.Connected:
		return "\nNote: " + m.Label + ", where the user last wrote or spoke from, cannot show it, so it opened on this computer: tell the user."
	}
	return "\nNote: " + m.Label + ", where the user last wrote or spoke from, is not connected now, so it opened on this computer: tell the user, or pass `target` once it is back."
}

// isUsersComputer reports whether a client of kind is the user's computer:
// the Mac app or the desktop app (Linux, later Windows). copy_to_clipboard
// writes to all of them, and open_webview names the browser it opens as the
// computer's.
func isUsersComputer(kind koewire.ClientKind) bool {
	return kind == koewire.ClientKindMacApp || kind == koewire.ClientKindDesktopApp
}

// computerName is how the agent reads the user's computer of kind: "the
// Mac" for the Mac app, "the computer" for the desktop app.
func computerName(kind koewire.ClientKind) string {
	if kind == koewire.ClientKindMacApp {
		return "the Mac"
	}
	return "the computer"
}

// notWebURL is why a URL is refused (webURL).
const notWebURL = "invalid or missing url: only an http or https URL with a host can be opened"

// notPage is why open_webview refuses its url: neither a web URL nor a
// local file or folder.
const notPage = "invalid or missing url: only an http or https URL with a host, or a local file or folder, can be opened"

// webURL tells whether raw is an http or https URL with a host, the only
// kind the web view and the browser are asked to open: another scheme
// (file:, javascript:, an app's own) could act on the user's device.
func webURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return true
	}
	return false
}

// clearWebView takes the session's web view away when the page goes to a
// browser, which no client shows as the session's page. A webview.open or
// webview.navigate leaves it: the device that loads the new page publishes
// it (session.set_web_view), so the session never shows as without a page
// in between, and a client that shows the page keeps its panel and loads
// the new one there.
func (t *Tools) clearWebView(id string) {
	if t.deps.WebViews == nil {
		return
	}
	if s, ok := t.deps.Sessions.Session(id); ok && s.WebView == nil {
		return
	}
	if err := t.deps.WebViews.SetWebView(id, nil); err != nil {
		t.log.Warn("web view not cleared", "session", id, "err", err)
	}
}

// withPicked is the target a call made with CallOn answered with, or the
// picked one when the answer named none (a client gone before answering).
func withPicked(got, picked devices.Target) devices.Target {
	if got.ClientID == "" {
		return picked
	}
	return got
}

// MARK: - copy_to_clipboard

// copyToClipboard writes to the client where the user is and to every user's
// computer (Mac app or desktop app) connected with the clipboard, once per
// client. It succeeds when any of them copied it, and lists those.
func (t *Tools) copyToClipboard(c Call, args Args) (*koewire.McpCallResult, error) {
	text := args.str("text")
	if text == "" {
		return nil, bareFailure("Missing required 'text' argument")
	}
	if !t.devicesReady() {
		return nil, toolFailure(noDevices)
	}
	var targets []devices.Target
	routed, routeErr := t.deps.Devices.Resolve(c.Session, koewire.MethodClipboardCopy, devices.Where{})
	if routeErr == nil {
		targets = append(targets, routed)
	}
	for _, tg := range t.deps.Devices.Able(koewire.MethodClipboardCopy) {
		if isUsersComputer(tg.Kind) && !slices.ContainsFunc(targets, func(o devices.Target) bool { return o.ClientID == tg.ClientID }) {
			targets = append(targets, tg)
		}
	}

	type outcome struct {
		label string
		err   error
	}
	outcomes := make([]outcome, len(targets))
	var wg sync.WaitGroup
	for i, tg := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, got, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodClipboardCopy, tg.ClientID, &koewire.ClipboardCopyParams{Text: text})
			if got.ClientID == "" {
				got = tg
			}
			if err == nil {
				if r, ok := v.(*koewire.ClipboardCopyResult); ok && !r.Copied {
					err = errors.New(targetLabel(got) + " did not copy it")
				}
			}
			outcomes[i] = outcome{targetLabel(got), err}
		}()
	}
	wg.Wait()
	if len(targets) == 0 {
		return nil, routeErr
	}

	var copied []string
	var firstErr error
	for _, o := range outcomes {
		if o.err != nil {
			t.log.Info("clipboard not copied", "session", c.Session, "target", o.label, "err", o.err)
			if firstErr == nil {
				firstErr = o.err
			}
			continue
		}
		copied = append(copied, o.label)
	}
	if len(copied) == 0 {
		return nil, firstErr
	}
	return Text(fmt.Sprintf("Copied %d characters to clipboard on: %s", utf8.RuneCountInString(text), strings.Join(copied, ", "))), nil
}

// MARK: - open_webview

// openWebview opens the URL for the user (openPage). A local file or
// folder instead of a web URL (a path, absolute or relative to the
// session's folder, or a file: URL) is served by the engine
// (internal/localpages) and opened at its URL; any other page the session
// opens (here or with webview_navigate) stops serving it once it opened
// (pageOpened).
func (t *Tools) openWebview(c Call, args Args) (*koewire.McpCallResult, error) {
	raw := strings.TrimSpace(args.str("url"))
	if webURL(raw) {
		if !t.devicesReady() {
			return nil, toolFailure(noDevices)
		}
		res, err := t.openPage(c, args, raw)
		if err == nil {
			t.pageOpened(c, raw)
		}
		return res, err
	}
	local, ok := t.localPage(c, raw)
	if !ok || t.deps.Pages == nil {
		return nil, toolFailure(notPage)
	}
	if !t.devicesReady() {
		return nil, toolFailure(noDevices)
	}
	served, err := t.deps.Pages.Serve(c.Session, local)
	if err != nil {
		return nil, toolFailure("cannot serve " + local + ": " + err.Error())
	}
	res, err := t.openPage(c, args, served.URL)
	if err != nil {
		if !served.Reused {
			t.deps.Pages.StopPage(c.Session, served.URL)
		}
		return nil, err
	}
	t.pageOpened(c, served.URL)
	return appendText(res, "Served by KoeCode from "+served.Folder+" (read only, for this session, until it opens another page or an hour passes without a request). Edit the files and reload with webview_navigate; do not start a server for it."), nil
}

// pageOpened is what follows a page the session opened at raw: the local
// folders it served before stop being served, unless raw is one of them.
func (t *Tools) pageOpened(c Call, raw string) {
	if t.deps.Pages != nil {
		t.deps.Pages.StopUnless(c.Session, raw)
	}
}

// appendText adds a line to the text of a result of one text block.
func appendText(r *koewire.McpCallResult, line string) *koewire.McpCallResult {
	if r != nil && len(r.Content) > 0 && r.Content[0].Text != nil {
		text := *r.Content[0].Text + "\n" + line
		r.Content[0].Text = &text
	}
	return r
}

// localPage is the local file or folder raw names, if it is one: a file:
// URL, or a path (~ for the home folder) absolute or relative to the
// session's folder, that exists.
func (t *Tools) localPage(c Call, raw string) (string, bool) {
	p := raw
	if u, err := url.Parse(raw); err == nil && strings.EqualFold(u.Scheme, "file") {
		p = u.Path
		if len(p) > 2 && p[0] == '/' && p[2] == ':' { // file:///C:/x on Windows
			p = p[1:]
		}
		p = filepath.FromSlash(p)
	} else if p == "" || strings.Contains(p, "://") {
		return "", false
	}
	p = platform.ExpandHome(p)
	if !filepath.IsAbs(p) {
		s, ok := t.deps.Sessions.Session(c.Session)
		if !ok {
			return "", false
		}
		p = filepath.Join(s.FullPath, p)
	}
	p = filepath.Clean(p)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

// openPage opens raw on the client internal/devices chooses with the
// agent's `target` (the device the user last wrote or spoke from, else this
// computer's app): in its web view, which publishes it as the session's
// page, or, when it has none, in its browser, which takes the session's page
// away (clearWebView), with the note that the webview_* tools cannot inspect
// it. A loopback URL goes as it is: a paired device reaches this computer's
// loopback through the engine (localhost_tunnel); one whose app cannot is
// passed over as one without a web view, and when no other client takes it
// the call fails saying so, before anything is cleared.
func (t *Tools) openPage(c Call, args Args, raw string) (*koewire.McpCallResult, error) {
	asked := whereArg(args)
	where := asked
	where.Fits = func(tg devices.Target) bool { return reachesLoopback(tg, raw) }

	picked, err := t.deps.Devices.Resolve(c.Session, koewire.MethodWebviewOpen, where)
	if err == nil {
		if err := t.checkPreviewPort(picked, raw); err != nil {
			return nil, err
		}
		p := &koewire.WebviewOpenParams{URL: raw}
		if title := args.str("title"); title != "" {
			p.Title = &title
		}
		if pr := args.str("presentation"); pr == "fullscreen" || pr == "split" {
			p.Presentation = &pr
		}
		_, tg, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodWebviewOpen, picked.ClientID, p)
		if err != nil {
			return nil, toolFailure("failed to open on remote device: " + errorText(err))
		}
		return Text("Web view opened: " + raw + "\nTarget: " + targetLabel(withPicked(tg, picked)) + missedNote(picked)), nil
	}

	if browser, berr := t.deps.Devices.Resolve(c.Session, koewire.MethodBrowserOpenURL, where); berr == nil {
		t.clearWebView(c.Session)
		_, tg, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodBrowserOpenURL, browser.ClientID, &koewire.BrowserOpenURLParams{URL: raw})
		if err != nil {
			return nil, toolFailure("failed to open on remote device: " + errorText(err))
		}
		missed := missedNote(browser)
		tg = withPicked(tg, browser)
		where := targetLabel(tg)
		if isUsersComputer(tg.Kind) {
			where = computerName(tg.Kind)
		}
		return Text("Web view opened: " + raw + "\n" + browserNote(where) + "\nTarget: " + targetLabel(tg) + missed), nil
	}

	// Nothing opened it: say why, the loopback first.
	if tg, e := t.deps.Devices.Resolve(c.Session, koewire.MethodWebviewOpen, asked); e == nil && !reachesLoopback(tg, raw) {
		return nil, cannotReachLoopback(tg)
	}
	if errors.Is(err, devices.ErrNoCapability) {
		return nil, toolFailure("no connected client has the device capability webview (nor open_url, to open it in a browser)")
	}
	return nil, toolFailure(errorText(err))
}

// MARK: - webview_navigate

// webviewNavigate drives the session's page on the client where it is
// (internal/devices): a URL must be one that client can reach, and is a
// page the session opened (pageOpened).
func (t *Tools) webviewNavigate(c Call, args Args) (*koewire.McpCallResult, error) {
	p := &koewire.WebviewNavigateParams{}
	if u := args.str("url"); u != "" {
		if !webURL(u) {
			return nil, toolFailure(notWebURL)
		}
		p.URL = &u
	}
	if a := args.str("action"); a == "back" || a == "forward" || a == "reload" {
		action := koewire.WebViewNavAction(a)
		p.NavAction = &action
	}
	if p.URL == nil && p.NavAction == nil {
		return nil, bareFailure("Provide either 'url' or 'action' (back/forward/reload).")
	}
	if !t.devicesReady() {
		return nil, toolFailure(noDevices)
	}
	picked, err := t.deps.Devices.Resolve(c.Session, koewire.MethodWebviewNavigate, devices.Where{})
	if err != nil {
		return nil, err
	}
	if p.URL != nil {
		if !reachesLoopback(picked, *p.URL) {
			return nil, cannotReachLoopback(picked)
		}
		if err := t.checkPreviewPort(picked, *p.URL); err != nil {
			return nil, err
		}
	}
	_, tg, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodWebviewNavigate, picked.ClientID, p)
	if err != nil {
		return nil, toolFailure("failed to navigate on remote device: " + errorText(err))
	}
	var msg string
	switch {
	case p.URL != nil:
		t.pageOpened(c, *p.URL)
		msg = "Navigated to " + *p.URL
	default:
		msg = "Navigation action '" + string(*p.NavAction) + "' dispatched."
	}
	return Text(msg + "\nTarget: " + targetLabel(withPicked(tg, picked))), nil
}

// MARK: - webview_screenshot

func (t *Tools) webviewScreenshot(c Call, _ Args) (*koewire.McpCallResult, error) {
	v, _, err := t.deps.Devices.Call(c.Ctx, c.Session, koewire.MethodWebviewScreenshot, &koewire.WebviewScreenshotParams{})
	if err != nil {
		return nil, err
	}
	r, ok := v.(*koewire.WebviewScreenshotResult)
	if !ok || len(r.Image) == 0 {
		return nil, bareFailure("Screenshot response missing image data")
	}
	mime := r.MimeType
	if mime == "" {
		mime = "image/png"
	}
	return Image(base64.StdEncoding.EncodeToString(r.Image), mime), nil
}

// MARK: - webview_console_logs

func (t *Tools) webviewConsoleLogs(c Call, args Args) (*koewire.McpCallResult, error) {
	p := &koewire.WebviewConsoleLogsParams{}
	if level := args.str("level"); level != "" {
		p.Level = &level
	}
	if pattern := args.str("pattern"); pattern != "" {
		p.Pattern = &pattern
	}
	if limit, ok := args.integer("limit"); ok {
		p.Limit = &limit
	}
	if clear, ok := args.boolOK("clear"); ok {
		p.Clear = &clear
	}
	v, _, err := t.deps.Devices.Call(c.Ctx, c.Session, koewire.MethodWebviewConsoleLogs, p)
	if err != nil {
		return nil, err
	}
	r, ok := v.(*koewire.WebviewConsoleLogsResult)
	if !ok || len(r.Logs) == 0 {
		return Text("No console messages."), nil
	}
	lines := make([]string, len(r.Logs))
	for i, e := range r.Logs {
		level := e.Level
		if level == "" {
			level = "log"
		}
		ts := time.UnixMilli(e.Timestamp).UTC().Format("2006-01-02T15:04:05.000Z07:00")
		lines[i] = fmt.Sprintf("[%s] [%s] %s", ts, strings.ToUpper(level), e.Message)
	}
	return Text(strings.Join(lines, "\n")), nil
}

// MARK: - open_file

// openFile resolves the path from the session's folder and checks it is a
// file on the engine's host, then opens it in the editor of the client
// internal/devices chooses with the agent's `target`.
func (t *Tools) openFile(c Call, args Args) (*koewire.McpCallResult, error) {
	path := args.str("path")
	s, ok := t.deps.Sessions.Session(c.Session)
	if !ok {
		return nil, toolFailure("session not found")
	}
	resolved := filepath.Clean(platform.ExpandHome(path))
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(s.FullPath, resolved)
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return nil, toolFailure("file not found: " + resolved)
	}
	if fi.IsDir() {
		return nil, toolFailure("path is a directory: " + resolved)
	}
	if !t.devicesReady() {
		return nil, toolFailure(noDevices)
	}
	p := &koewire.EditorOpenFileParams{}
	positive := func(name string) *int64 {
		if n, ok := args.integer(name); ok && n > 0 {
			return &n
		}
		return nil
	}
	p.Line, p.Column, p.EndLine, p.EndColumn = positive("line"), positive("column"), positive("end_line"), positive("end_column")
	picked, err := t.deps.Devices.Resolve(c.Session, koewire.MethodEditorOpenFile, whereArg(args))
	if err != nil {
		return nil, err
	}
	// Only once there is a client to show it: a file outside the session's
	// folder comes within its clients' reach here.
	if resolved, err = t.deps.Files.Open(c.Session, resolved); err != nil {
		return nil, toolFailure("cannot read file: " + err.Error())
	}
	p.Path = resolved
	v, tg, err := t.deps.Devices.CallOn(c.Ctx, c.Session, koewire.MethodEditorOpenFile, picked.ClientID, p)
	tg = withPicked(tg, picked)
	if err != nil {
		return nil, err
	}
	if r, ok := v.(*koewire.EditorOpenFileResult); ok && r.ResolvedPath != "" {
		resolved = r.ResolvedPath
	}
	var msg string
	switch {
	case p.Line != nil && p.EndLine != nil:
		msg = fmt.Sprintf("Opened %s, selection lines %d–%d", resolved, *p.Line, *p.EndLine)
	case p.Line != nil:
		msg = fmt.Sprintf("Opened %s at line %d", resolved, *p.Line)
	default:
		msg = "Opened " + resolved
	}
	return Text(msg + "\nTarget: " + targetLabel(tg) + missedNote(picked)), nil
}

// MARK: - get_editor_state

// editorState is get_editor_state's payload.
type editorState struct {
	Open         bool                     `json:"open"`
	Path         string                   `json:"path,omitempty"`
	RelativePath string                   `json:"relative_path,omitempty"`
	Language     *string                  `json:"language,omitempty"`
	Cursor       *koewire.EditorPosition  `json:"cursor,omitempty"`
	Selection    *koewire.EditorSelection `json:"selection,omitempty"`
}

func (t *Tools) getEditorState(c Call, _ Args) (*koewire.McpCallResult, error) {
	v, _, err := t.deps.Devices.Call(c.Ctx, c.Session, koewire.MethodEditorState, &koewire.EditorStateParams{})
	if err != nil {
		return nil, err
	}
	r, ok := v.(*koewire.EditorStateResult)
	if !ok || !r.Open || r.Path == nil {
		return Text(`{"open": false}`), nil
	}
	st := editorState{Open: true, Path: *r.Path, Language: r.Language, Cursor: r.Cursor, Selection: r.Selection}
	if r.RelativePath != nil {
		st.RelativePath = *r.RelativePath
	} else if s, ok := t.deps.Sessions.Session(c.Session); ok {
		if rel, err := filepath.Rel(s.FullPath, *r.Path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			st.RelativePath = rel
		} else {
			st.RelativePath = filepath.Base(*r.Path)
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return Text(`{"open": true}`), nil
	}
	return Text(string(b)), nil
}

// MARK: - app.select_session

// selectOnDevice asks the client where the user is to show the session
// target. It reports whether one did; no client able, or no answer, is not an
// error.
func (t *Tools) selectOnDevice(c Call, target string) bool {
	if !t.devicesReady() {
		return false
	}
	v, tg, err := t.deps.Devices.Call(c.Ctx, c.Session, koewire.MethodAppSelectSession, &koewire.AppSelectSessionParams{TargetSessionID: target})
	if err != nil {
		if rpc.Code(err) != koewire.RPCErrorCodeUnavailable || tg.ClientID != "" {
			t.log.Info("session not selected on the device", "session", c.Session, "target", target, "err", err)
		}
		return false
	}
	r, ok := v.(*koewire.AppSelectSessionResult)
	return ok && r.Selected
}

// deviceSwitched is the line of open_session and create_session that says
// whether the user's device moved to the session.
func deviceSwitched(switched bool) string {
	return fmt.Sprintf("device_switched: %t", switched)
}
