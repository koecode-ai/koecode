// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// The device tools of koecode mcp on the real server:
// internal/mcp/tools calls internal/devices, which reaches the clients
// through the registry. The clients that answer are KoeWire clients: a paired
// Android device, a Mac app on the local socket and a paired iPhone.

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/files"
	mcptools "koecode.ai/engine/internal/mcp/tools"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// toolFixture is a device fixture with the tools of its session.
type toolFixture struct {
	*deviceFixture
	tools *mcptools.Tools
}

func newToolFixture(t *testing.T) *toolFixture {
	t.Helper()
	f := newDeviceFixture(t, 2)
	opened := files.NewOpened(f.m)
	files.Register(f.srv.Registry(), files.Deps{Resolver: f.m, Opened: opened})
	return &toolFixture{deviceFixture: f, tools: mcptools.New(mcptools.Deps{
		Sessions: f.m, Lifecycle: f.m, Devices: f.svc, WebViews: f.m, Files: opened,
	})}
}

// goTool runs a tool for the fixture's session on its own goroutine.
func (f *toolFixture) goTool(name string, args mcptools.Args) <-chan *koewire.McpCallResult {
	done := make(chan *koewire.McpCallResult, 1)
	go func() { done <- f.tools.Run(mcptools.Call{Ctx: context.Background(), Session: f.id}, name, args) }()
	return done
}

func awaitTool(t *testing.T, ch <-chan *koewire.McpCallResult) *koewire.McpCallResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("the tool did not return")
		return nil
	}
}

// toolText is the text of a result's first block; failed says is_error.
func toolText(r *koewire.McpCallResult) (text string, failed bool) {
	if r.IsError != nil && *r.IsError {
		failed = true
	}
	if len(r.Content) > 0 && r.Content[0].Text != nil {
		text = *r.Content[0].Text
	}
	return text, failed
}

func wantToolOK(t *testing.T, r *koewire.McpCallResult, parts ...string) string {
	t.Helper()
	text, failed := toolText(r)
	if failed {
		t.Fatalf("tool failed: %s", text)
	}
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("result %q does not say %q", text, p)
		}
	}
	return text
}

func wantToolError(t *testing.T, r *koewire.McpCallResult, parts ...string) {
	t.Helper()
	text, failed := toolText(r)
	if !failed {
		t.Fatalf("result %q, want an error", text)
	}
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("error %q does not say %q", text, p)
		}
	}
}

// macApp connects a Mac app on the local socket (KoeWire, kind mac_app) with
// caps.
func (f *toolFixture) macApp(t *testing.T, caps ...koewire.DeviceCapability) *testclient.KoeWire {
	t.Helper()
	c := testclient.NewKoeWire(t, f.dialLocal(t), true)
	if _, _, err := c.Frame(ctxT(t)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindMacApp, DeviceName: "Mac", AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: caps})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	f.listed(t, c.Welcome.ClientID)
	return c
}

// threeClients are an Android device X with every capability of a phone,
// the Mac app (clipboard, open_url, editor) and the iPhone.
func (f *toolFixture) threeClients(t *testing.T) (x *testclient.KoeWire, xID string, mac *testclient.KoeWire, phone *testclient.KoeWire, phoneID string) {
	t.Helper()
	x, xID = f.koewireDevice(t, "Pixel X", koewire.DeviceCapabilityWebview, koewire.DeviceCapabilityScreenshot, koewire.DeviceCapabilityConsoleLogs,
		koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilitySelectSession)
	mac = f.macApp(t, koewire.DeviceCapabilityClipboard, koewire.DeviceCapabilityOpenURL, koewire.DeviceCapabilityEditor)
	phone, phoneID = f.koewirePhone(t, "iPhone")
	return x, xID, mac, phone, phoneID
}

// Each tool reaches the client with the capability (the one of the last
// prompt when it has it) and its result names it.
func TestMcpDeviceToolsReachTheirTarget(t *testing.T) {
	f := newToolFixture(t)
	x, xID, mac, _, _ := f.threeClients(t)

	// X sent the last prompt: the screenshot comes back from X as an image.
	f.promptKoeWire(t, x, xID)
	png := []byte("\x89PNG\r\n\x1a\n")
	call := f.goTool("webview_screenshot", nil)
	r := deviceRPC(t, x, koewire.MethodWebviewScreenshot)
	answer(x, r, map[string]any{"image": png, "mime_type": "image/png"})
	res := awaitTool(t, call)
	if len(res.Content) != 1 || res.Content[0].Type != koewire.McpContentTypeImage || res.Content[0].Data == nil ||
		*res.Content[0].Data != base64.StdEncoding.EncodeToString(png) || *res.Content[0].MimeType != "image/png" {
		t.Errorf("screenshot %+v", res)
	}

	// Console logs.
	call = f.goTool("webview_console_logs", mcptools.Args{"level": "error", "limit": float64(5)})
	r = deviceRPC(t, x, koewire.MethodWebviewConsoleLogs)
	if r.Params["level"] != "error" || r.Params["limit"] == nil {
		t.Errorf("webview.console_logs %v", r.Params)
	}
	ts := time.Date(2026, 11, 11, 10, 0, 0, 123e6, time.UTC).UnixMilli()
	answer(x, r, map[string]any{"logs": []any{map[string]any{"level": "error", "message": "Uncaught TypeError", "timestamp": ts}}})
	if text := wantToolOK(t, awaitTool(t, call)); text != "[2026-11-11T10:00:00.123Z] [ERROR] Uncaught TypeError" {
		t.Errorf("console logs %q", text)
	}

	// The editor is only the Mac's: open_file resolves the path from the
	// session's folder.
	s, _ := f.m.Session(f.id)
	file := filepath.Join(s.FullPath, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	call = f.goTool("open_file", mcptools.Args{"path": "main.go", "line": float64(3)})
	r = deviceRPC(t, mac, koewire.MethodEditorOpenFile)
	if r.Params["path"] != file {
		t.Errorf("editor.open_file %v, want path %s", r.Params, file)
	}
	answer(mac, r, map[string]any{"resolved_path": file})
	wantToolOK(t, awaitTool(t, call), "Opened "+file+" at line 3", "Target: Mac (mac_app)")

	// A file outside the session's folder: the client reads and saves it as
	// one of the folder's once open_file opened it, and not before.
	outside := filepath.Join(t.TempDir(), "notes.md")
	if err := os.WriteFile(outside, []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := mac.Call(koewire.MethodFilesRead, &koewire.FilesReadParams{SessionID: &f.id, Path: outside}); res.Error == nil {
		t.Errorf("files.read before open_file: %+v", res)
	}
	call = f.goTool("open_file", mcptools.Args{"path": outside})
	r = deviceRPC(t, mac, koewire.MethodEditorOpenFile)
	path, _ := r.Params["path"].(string)
	if res := mac.Call(koewire.MethodFilesWrite, &koewire.FilesWriteParams{SessionID: &f.id, Path: path, Content: "edited"}); res.Error != nil {
		t.Errorf("files.write of the opened file: %+v", res.Error)
	}
	if b, err := os.ReadFile(outside); err != nil || string(b) != "edited" {
		t.Errorf("the opened file = %q, %v", b, err)
	}
	answer(mac, r, map[string]any{"resolved_path": path})
	wantToolOK(t, awaitTool(t, call), "Opened "+path)

	call = f.goTool("get_editor_state", nil)
	r = deviceRPC(t, mac, koewire.MethodEditorState)
	answer(mac, r, map[string]any{"open": true, "path": file, "cursor": map[string]any{"line": 3, "column": 1}})
	wantToolOK(t, awaitTool(t, call), `"open":true`, `"relative_path":"main.go"`, `"cursor":{"line":3,"column":1}`)

	call = f.goTool("get_editor_state", nil)
	r = deviceRPC(t, mac, koewire.MethodEditorState)
	answer(mac, r, map[string]any{"open": false})
	if text := wantToolOK(t, awaitTool(t, call)); text != `{"open": false}` {
		t.Errorf("closed editor %q", text)
	}
}

// With no client with the capability the tool fails naming it; with
// no web view but a client that opens URLs, open_webview opens it there with
// browserNote.
func TestMcpDeviceToolsWithoutTheCapability(t *testing.T) {
	f := newToolFixture(t)
	s, _ := f.m.Session(f.id)
	if err := os.WriteFile(filepath.Join(s.FullPath, "a.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	// No client at all.
	wantToolError(t, awaitTool(t, f.goTool("copy_to_clipboard", mcptools.Args{"text": "x"})), "Failed to copy to clipboard", "clipboard")
	wantToolError(t, awaitTool(t, f.goTool("open_webview", mcptools.Args{"url": "https://koecode.ai"})), "Failed to open web view", "webview")

	// The iPhone has neither the editor nor open_url.
	phone, phoneID := f.koewirePhone(t, "iPhone")
	f.promptKoeWire(t, phone, phoneID)
	wantToolError(t, awaitTool(t, f.goTool("open_file", mcptools.Args{"path": "a.txt"})), "Failed to open file", "editor")
	wantToolError(t, awaitTool(t, f.goTool("get_editor_state", nil)), "Failed to read editor state", "editor")
	noRPC(t, phone, 100*time.Millisecond)

	// A Mac with open_url but no web view: the browser, with the note.
	phone.Close()
	f.gone(t, phone.Welcome.ClientID)
	mac := f.macApp(t, koewire.DeviceCapabilityOpenURL)
	call := f.goTool("open_webview", mcptools.Args{"url": "https://koecode.ai/docs"})
	r := deviceRPC(t, mac, koewire.MethodBrowserOpenURL)
	if r.Params["url"] != "https://koecode.ai/docs" {
		t.Errorf("browser.open_url %v", r.Params)
	}
	answer(mac, r, map[string]any{})
	wantToolOK(t, awaitTool(t, call), "Web view opened: https://koecode.ai/docs",
		"Opened in the user's default browser on the Mac. The webview_* tools cannot inspect it", "Target: Mac (mac_app)")
	// webview_* need the web view.
	wantToolError(t, awaitTool(t, f.goTool("webview_screenshot", nil)), "Failed to capture screenshot", "screenshot")
	wantToolError(t, awaitTool(t, f.goTool("webview_navigate", mcptools.Args{"action": "reload"})), "Failed to navigate", "webview")
}

// tunnelDevice connects a paired Android device whose app reaches this
// computer's loopback through the engine: it announces localhost_tunnel in
// its hello, with the web view.
func (f *toolFixture) tunnelDevice(t *testing.T, name string) (*testclient.KoeWire, string) {
	t.Helper()
	cert, id := pairedCert(t, f.fixture, name)
	c := testclient.NewKoeWire(t, f.dialTLS(t, &cert), true)
	if _, _, err := c.Frame(ctxT(t)); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: name, AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC, koewire.CapabilityLocalhostTunnel},
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityWebview}})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	f.listed(t, c.Welcome.ClientID)
	f.certs[id] = cert
	return c, id
}

// open_webview and webview_navigate leave the session's web view while the
// device loads the new page, which it then publishes: a client showing the
// page never sees the session without one, and keeps its panel. A page that
// goes to a browser takes it away. A loopback URL goes as it is, with no
// hint to expose the server, to a device whose hello announced
// localhost_tunnel; one whose app did not gets a failure and no rpc, and
// keeps the page.
func TestMcpWebviewKeepsTheSessionsPageUntilTheDevicePublishesTheNewOne(t *testing.T) {
	f := newToolFixture(t)
	x, xID, mac, phone, phoneID := f.threeClients(t)
	f.promptKoeWire(t, x, xID)

	setPage := func() {
		t.Helper()
		if err := f.m.SetWebView(f.id, &koewire.WebView{URL: "https://old.example"}); err != nil {
			t.Fatal(err)
		}
	}
	noPage := func(when string) {
		t.Helper()
		if s, _ := f.m.Session(f.id); s.WebView != nil {
			t.Errorf("%s: the session still has its web view %+v", when, s.WebView)
		}
	}
	oldPage := func(when string) {
		t.Helper()
		if s, _ := f.m.Session(f.id); s.WebView == nil || s.WebView.URL != "https://old.example" {
			t.Errorf("%s: the session's page went before the device published the new one: %+v", when, s.WebView)
		}
	}
	exposing := []string{"--host", "allowedHosts", "disableHostCheck", "allowedDevOrigins", "resolves localhost"}

	// X's app has no tunnel: a loopback URL opens on this computer instead
	// (the Mac's browser), and webview_navigate fails; X gets no rpc.
	setPage()
	call := f.goTool("open_webview", mcptools.Args{"url": "http://localhost:5173/"})
	r := deviceRPC(t, mac, koewire.MethodBrowserOpenURL)
	answer(mac, r, map[string]any{})
	wantToolOK(t, awaitTool(t, call), "Opened in the user's default browser on the Mac", "Target: Mac (mac_app)")
	noPage("browser.open_url")
	setPage()
	wantToolError(t, awaitTool(t, f.goTool("webview_navigate", mcptools.Args{"url": "http://[::1]:3000/"})),
		"Failed to navigate", "until it is updated")
	// Asked for on X, it fails: X cannot reach it.
	wantToolError(t, awaitTool(t, f.goTool("open_webview", mcptools.Args{"url": "http://localhost:5173/", "target": "Pixel"})),
		"Failed to open web view", "Pixel (android) cannot preview this computer's localhost until it is updated")
	noRPC(t, x, 100*time.Millisecond)
	if s, _ := f.m.Session(f.id); s.WebView == nil {
		t.Error("a refused loopback URL took the session's web view away")
	}

	// A public URL still opens on X, with no hint.
	call = f.goTool("open_webview", mcptools.Args{"url": "https://koecode.ai"})
	r = deviceRPC(t, x, koewire.MethodWebviewOpen)
	oldPage("webview.open")
	if r.Params["url"] != "https://koecode.ai" {
		t.Errorf("webview.open %v", r.Params)
	}
	answer(x, r, map[string]any{"url": "https://koecode.ai"})
	if text := wantToolOK(t, awaitTool(t, call), "Target: Pixel (android)"); strings.Contains(text, "localhost") {
		t.Errorf("hint on a public URL: %q", text)
	}

	// T's app reaches this computer's loopback: the URL goes as it is.
	tun, tunID := f.tunnelDevice(t, "Pixel T")
	f.promptKoeWire(t, tun, tunID)
	setPage()
	call = f.goTool("open_webview", mcptools.Args{"url": "http://localhost:5173/", "title": "Vite", "presentation": "fullscreen"})
	r = deviceRPC(t, tun, koewire.MethodWebviewOpen)
	oldPage("webview.open")
	if r.Params["url"] != "http://localhost:5173/" || r.Params["title"] != "Vite" || r.Params["presentation"] != "fullscreen" {
		t.Errorf("webview.open %v", r.Params)
	}
	answer(tun, r, map[string]any{"url": "http://localhost:5173/"})
	text := wantToolOK(t, awaitTool(t, call), "Web view opened: http://localhost:5173/", "Target: Pixel T (android)")
	for _, w := range exposing {
		if strings.Contains(text, w) {
			t.Errorf("result %q says %q", text, w)
		}
	}

	setPage()
	call = f.goTool("webview_navigate", mcptools.Args{"url": "http://127.0.0.1:3000/a"})
	r = deviceRPC(t, tun, koewire.MethodWebviewNavigate)
	oldPage("webview.navigate")
	if r.Params["url"] != "http://127.0.0.1:3000/a" {
		t.Errorf("webview.navigate %v", r.Params)
	}
	answer(tun, r, map[string]any{"url": "http://127.0.0.1:3000/a"})
	text = wantToolOK(t, awaitTool(t, call), "Navigated to http://127.0.0.1:3000/a", "Target: Pixel T (android)")
	for _, w := range exposing {
		if strings.Contains(text, w) {
			t.Errorf("result %q says %q", text, w)
		}
	}

	// A move of the web view (nav_action) goes where the page is, T, even
	// after the user wrote from the iPhone.
	f.promptKoeWire(t, phone, phoneID)
	setPage()
	call = f.goTool("webview_navigate", mcptools.Args{"action": "back"})
	req := deviceRPC(t, tun, koewire.MethodWebviewNavigate)
	oldPage("webview.navigate")
	if req.Params["nav_action"] != "back" || req.Params["session_id"] != f.id {
		t.Errorf("webview.navigate %v", req.Params)
	}
	answer(tun, req, map[string]any{"nav_action": "back"})
	wantToolOK(t, awaitTool(t, call), "Navigation action 'back' dispatched.", "Target: Pixel T (android)")
	noRPC(t, phone, 100*time.Millisecond)

	wantToolError(t, awaitTool(t, f.goTool("webview_navigate", nil)), "Provide either 'url' or 'action'")
}

// open_session and create_session that open send app.select_session
// to the client where the user is and say device_switched; with no client
// able it is false, not an error; `open: false` sends nothing.
func TestMcpOpenSessionSelectsItOnTheDevice(t *testing.T) {
	f := newToolFixture(t)
	x, xID, _, phone, phoneID := f.threeClients(t)
	f.promptKoeWire(t, x, xID)

	call := f.goTool("open_session", mcptools.Args{"session": f.id})
	r := deviceRPC(t, x, koewire.MethodAppSelectSession)
	if r.Params["target_session_id"] != f.id || r.Params["session_id"] != f.id {
		t.Errorf("app.select_session %v", r.Params)
	}
	answer(x, r, map[string]any{"selected": true})
	wantToolOK(t, awaitTool(t, call), "Switched to session: ", "device_switched: true")

	// The iPhone is where the user is now.
	f.promptKoeWire(t, phone, phoneID)
	dir := filepath.Join(t.TempDir(), "nueva")
	call = f.goTool("create_session", mcptools.Args{"path": dir})
	req := deviceRPC(t, phone, koewire.MethodAppSelectSession)
	if req.Params["session_id"] != f.id {
		t.Errorf("app.select_session %v", req.Params)
	}
	target, _ := req.Params["target_session_id"].(string)
	answer(phone, req, map[string]any{"selected": true})
	text := wantToolOK(t, awaitTool(t, call), "Session created and launched", "device_switched: true")
	if target == "" || !strings.Contains(text, "ID: "+strings.ToLower(target)) {
		t.Errorf("select_session target %q, result %q", target, text)
	}

	// open: false moves nobody.
	call = f.goTool("create_session", mcptools.Args{"path": filepath.Join(t.TempDir(), "otra"), "open": false})
	wantToolOK(t, awaitTool(t, call), "device_switched: false")
	noRPC(t, phone, 100*time.Millisecond)
	noRPC(t, x, 100*time.Millisecond)

	// A client that cannot: false, not an error.
	call = f.goTool("open_session", mcptools.Args{"session": f.id})
	req = deviceRPC(t, phone, koewire.MethodAppSelectSession)
	phone.SendKoeWire(koewire.NewRPCError(req.ID, koewire.RPCErrorCodeUnknownMethod, "app.select_session is not served"))
	wantToolOK(t, awaitTool(t, call), "the user's screen did not change", "device_switched: false")
}

// No client: device_switched is false, the session opens and the call does
// not say it switched.
func TestMcpOpenSessionWithoutADevice(t *testing.T) {
	f := newToolFixture(t)
	text := wantToolOK(t, awaitTool(t, f.goTool("open_session", mcptools.Args{"session": f.id})),
		"is running, but the user's screen did not change", "device_switched: false")
	if strings.Contains(text, "Switched") {
		t.Errorf("open_session without a device says it switched: %q", text)
	}
}

// copy_to_clipboard writes where the user is and also to every Mac
// app with the clipboard, and lists them all; a target that fails is left
// out, and only all failing is an error.
func TestMcpClipboardAlsoReachesTheMac(t *testing.T) {
	f := newToolFixture(t)
	x, xID, mac, phone, phoneID := f.threeClients(t)

	f.promptKoeWire(t, x, xID)
	call := f.goTool("copy_to_clipboard", mcptools.Args{"text": "año 1"})
	rx := deviceRPC(t, x, koewire.MethodClipboardCopy)
	rm := deviceRPC(t, mac, koewire.MethodClipboardCopy)
	for _, r := range []*koewire.RPC{rx, rm} {
		if r.Params["text"] != "año 1" || r.Params["session_id"] != f.id {
			t.Errorf("clipboard.copy %v", r.Params)
		}
	}
	answer(x, rx, map[string]any{"copied": true})
	answer(mac, rm, map[string]any{"copied": true})
	if text := wantToolOK(t, awaitTool(t, call)); text != "Copied 5 characters to clipboard on: Pixel (android), Mac (mac_app)" {
		t.Errorf("result %q", text)
	}
	noRPC(t, phone, 100*time.Millisecond)

	// The iPhone is where the user is; its failure leaves the Mac's copy.
	f.promptKoeWire(t, phone, phoneID)
	call = f.goTool("copy_to_clipboard", mcptools.Args{"text": "hola"})
	req := deviceRPC(t, phone, koewire.MethodClipboardCopy)
	if req.Params["text"] != "hola" {
		t.Errorf("clipboard.copy %v", req.Params)
	}
	rm = deviceRPC(t, mac, koewire.MethodClipboardCopy)
	broken := &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: "pasteboard unavailable"}
	phone.SendKoeWire(&koewire.RPCResult{ID: req.ID, Error: broken})
	answer(mac, rm, map[string]any{"copied": true})
	if text := wantToolOK(t, awaitTool(t, call)); text != "Copied 4 characters to clipboard on: Mac (mac_app)" {
		t.Errorf("result %q", text)
	}
	noRPC(t, x, 100*time.Millisecond)

	// All failing is the error.
	call = f.goTool("copy_to_clipboard", mcptools.Args{"text": "hola"})
	req = deviceRPC(t, phone, koewire.MethodClipboardCopy)
	rm = deviceRPC(t, mac, koewire.MethodClipboardCopy)
	phone.SendKoeWire(&koewire.RPCResult{ID: req.ID, Error: broken})
	mac.SendKoeWire(&koewire.RPCResult{ID: rm.ID, Error: &koewire.RPCError{Code: koewire.RPCErrorCodeInternal, Message: "no pasteboard"}})
	wantToolError(t, awaitTool(t, call), "Failed to copy to clipboard:")
}
