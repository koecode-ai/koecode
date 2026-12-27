// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/domain/files"
	"koecode.ai/engine/internal/localpages"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/wire/koewire"
)

// editorDevices answers editor.state with a fixed file; the other device
// calls are not used.
type editorDevices struct{ path string }

func (d editorDevices) Call(_ context.Context, _, method string, _ any) (any, devices.Target, error) {
	return &koewire.EditorStateResult{Open: true, Path: &d.path}, devices.Target{}, nil
}
func (editorDevices) Resolve(string, string, devices.Where) (devices.Target, error) {
	return devices.Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "none")
}
func (editorDevices) Able(string) []devices.Target { return nil }
func (editorDevices) CallOn(context.Context, string, string, string, any) (any, devices.Target, error) {
	return nil, devices.Target{}, nil
}

// get_editor_state without the client's relative path makes one against
// the session's folder: a file inside it (also one whose name starts with
// "..") is relative; one outside it is its base name.
func TestEditorStateRelativePath(t *testing.T) {
	sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: testutil.Path("/work/app")}}}
	for path, want := range map[string]string{
		"/work/app/src/main.go": "src/main.go",
		"/work/app/..notes.md":  "..notes.md",
		"/work/app/..d/x.go":    "..d/x.go",
		"/work/other/x.go":      "x.go",
		"/work/x.go":            "x.go",
	} {
		path, want := testutil.Path(path), testutil.Path(want)
		tl := New(Deps{Sessions: sessions, Devices: editorDevices{path: path}})
		res := tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "get_editor_state", Args{})
		if len(res.Content) != 1 || res.Content[0].Text == nil {
			t.Fatalf("%s: %+v", path, res)
		}
		var st editorState
		if err := json.Unmarshal([]byte(*res.Content[0].Text), &st); err != nil {
			t.Fatal(err)
		}
		if st.RelativePath != want {
			t.Errorf("%s: relative_path %q, want %q", path, st.RelativePath, want)
		}
	}
}

// fakeClient is a connected client of routedDevices: its target and the
// device methods it serves.
type fakeClient struct {
	target  devices.Target
	methods []string
}

// routedDevices is a Devices over fixed clients: the first one that serves
// a method and fits is the client where the user is (Resolve, Call); a
// Where asks for this computer's app or a client by name. Able lists all
// of them. It records every call made, as "method client".
type routedDevices struct {
	mu      sync.Mutex
	clients []fakeClient
	calls   []string
}

func (d *routedDevices) able(method string) []devices.Target {
	var out []devices.Target
	for _, c := range d.clients {
		if slices.Contains(c.methods, method) {
			out = append(out, c.target)
		}
	}
	return out
}

func (d *routedDevices) Resolve(_, method string, w devices.Where) (devices.Target, error) {
	for _, tg := range d.able(method) {
		switch {
		case w.Computer && !tg.Computer(), w.Name != "" && !strings.EqualFold(w.Name, tg.Name):
			continue
		case w.Fits != nil && !w.Fits(tg):
			if w.Asked() {
				return devices.Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "%s cannot take this call", tg.Name)
			}
			continue
		}
		return tg, nil
	}
	return devices.Target{}, fmt.Errorf("%w for %s", devices.ErrNoCapability, method)
}

func (d *routedDevices) Able(method string) []devices.Target { return d.able(method) }

func (d *routedDevices) Call(ctx context.Context, sessionID, method string, params any) (any, devices.Target, error) {
	tg, err := d.Resolve(sessionID, method, devices.Where{})
	if err != nil {
		return nil, devices.Target{}, err
	}
	return d.CallOn(ctx, sessionID, method, tg.ClientID, params)
}

func (d *routedDevices) CallOn(_ context.Context, _, method, clientID string, _ any) (any, devices.Target, error) {
	d.mu.Lock()
	d.calls = append(d.calls, method+" "+clientID)
	d.mu.Unlock()
	for _, tg := range d.able(method) {
		if tg.ClientID != clientID {
			continue
		}
		switch method {
		case koewire.MethodClipboardCopy:
			return &koewire.ClipboardCopyResult{Copied: true}, tg, nil
		case koewire.MethodBrowserOpenURL:
			return &koewire.BrowserOpenURLResult{}, tg, nil
		}
		return nil, tg, nil
	}
	return nil, devices.Target{}, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "client %s is not connected", clientID)
}

// madeCalls are the calls made, sorted (copy_to_clipboard makes them at
// once).
func (d *routedDevices) madeCalls() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := slices.Clone(d.calls)
	slices.Sort(out)
	return out
}

// The clients of the fakes. The iPhone is a paired device whose app
// reaches this computer's loopback through the engine (localhost_tunnel);
// oldIPhone's app cannot. The Mac app and the desktop app run on this
// computer, with this engine.
var (
	iPhone = devices.Target{ClientID: "c-iphone", Role: koewire.RoleDevice, Kind: koewire.ClientKindIos, Name: "iPhone",
		Capabilities: []koewire.Capability{koewire.CapabilityDeviceRPC, koewire.CapabilityLocalhostTunnel}}
	oldIPhone = devices.Target{ClientID: "c-old-iphone", Role: koewire.RoleDevice, Kind: koewire.ClientKindIos, Name: "old iPhone",
		Capabilities: []koewire.Capability{koewire.CapabilityDeviceRPC}}
	theMac     = devices.Target{ClientID: "c-mac", Role: koewire.RoleMacApp, Kind: koewire.ClientKindMacApp, Name: "Mac"}
	theDesktop = devices.Target{ClientID: "c-desktop", Role: koewire.RoleDesktopApp, Kind: koewire.ClientKindDesktopApp, Name: "linux-box"}
)

// The user's computer is the Mac app and the desktop app, no other kind.
func TestIsUsersComputer(t *testing.T) {
	for _, k := range []koewire.ClientKind{koewire.ClientKindMacApp, koewire.ClientKindIos, koewire.ClientKindIpad, koewire.ClientKindAndroid,
		koewire.ClientKindWeb, koewire.ClientKindCLI, koewire.ClientKindDesktopApp, "toaster"} {
		want := k == koewire.ClientKindMacApp || k == koewire.ClientKindDesktopApp
		if got := isUsersComputer(k); got != want {
			t.Errorf("%s: %t, want %t", k, got, want)
		}
	}
}

// copy_to_clipboard writes to the client where the user is and to every Mac
// app and desktop app with the clipboard, once per client; a desktop app
// without the clipboard gets nothing.
func TestCopyToClipboardReachesTheUsersComputers(t *testing.T) {
	clip := []string{koewire.MethodClipboardCopy}
	for _, tc := range []struct {
		name    string
		clients []fakeClient
		calls   []string
		on      string
	}{
		{
			// The iPhone where the user is, and the desktop app.
			name:    "iPhone and desktop app",
			clients: []fakeClient{{iPhone, clip}, {theDesktop, clip}},
			calls:   []string{"clipboard.copy c-desktop", "clipboard.copy c-iphone"},
			on:      "iPhone (ios), linux-box (desktop_app)",
		},
		{
			// The Mac app and the desktop app, each once, the chosen one too.
			name:    "Mac app chosen and desktop app",
			clients: []fakeClient{{theMac, clip}, {theDesktop, clip}},
			calls:   []string{"clipboard.copy c-desktop", "clipboard.copy c-mac"},
			on:      "Mac (mac_app), linux-box (desktop_app)",
		},
		{
			name:    "desktop app chosen and Mac app",
			clients: []fakeClient{{theDesktop, clip}, {theMac, clip}},
			calls:   []string{"clipboard.copy c-desktop", "clipboard.copy c-mac"},
			on:      "linux-box (desktop_app), Mac (mac_app)",
		},
		{
			name:    "iPhone, Mac app and desktop app",
			clients: []fakeClient{{iPhone, clip}, {theMac, clip}, {theDesktop, clip}},
			calls:   []string{"clipboard.copy c-desktop", "clipboard.copy c-iphone", "clipboard.copy c-mac"},
			on:      "iPhone (ios), Mac (mac_app), linux-box (desktop_app)",
		},
		{
			// The desktop app without the clipboard; only the iPhone, as
			// before.
			name:    "desktop app without the clipboard",
			clients: []fakeClient{{theDesktop, []string{koewire.MethodBrowserOpenURL}}, {iPhone, clip}},
			calls:   []string{"clipboard.copy c-iphone"},
			on:      "iPhone (ios)",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &routedDevices{clients: tc.clients}
			tl := New(Deps{Devices: d})
			text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "copy_to_clipboard", Args{"text": "héllo"}))
			if failed {
				t.Fatalf("failed: %s", text)
			}
			if got := d.madeCalls(); !slices.Equal(got, tc.calls) {
				t.Errorf("calls %q, want %q", got, tc.calls)
			}
			if want := "Copied 5 characters to clipboard on: " + tc.on; text != want {
				t.Errorf("result %q, want %q", text, want)
			}
		})
	}
}

// With no client with a web view, open_webview opens the URL with
// browser.open_url and the note names the desktop app "the computer" and the
// Mac app "the Mac"; any other client by its label.
func TestOpenWebviewInTheComputersBrowser(t *testing.T) {
	open := []string{koewire.MethodBrowserOpenURL}
	for _, tc := range []struct {
		client devices.Target
		where  string
	}{
		{theDesktop, "the computer"},
		{theMac, "the Mac"},
		{iPhone, "iPhone (ios)"},
	} {
		t.Run(string(tc.client.Kind), func(t *testing.T) {
			// An iPhone without the web view is there too: only the
			// browser of the client that opens URLs is used.
			d := &routedDevices{clients: []fakeClient{{iPhone, []string{koewire.MethodClipboardCopy}}, {tc.client, open}}}
			tl := New(Deps{Devices: d})
			url := "https://example.com/docs"
			text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": url}))
			if failed {
				t.Fatalf("failed: %s", text)
			}
			if got, want := d.madeCalls(), []string{"browser.open_url " + tc.client.ClientID}; !slices.Equal(got, want) {
				t.Errorf("calls %q, want %q", got, want)
			}
			want := "Web view opened: " + url + "\n" + browserNote(tc.where) + "\nTarget: " + targetLabel(tc.client)
			if text != want {
				t.Errorf("result %q, want %q", text, want)
			}
			if !strings.Contains(text, "on "+tc.where+".") {
				t.Errorf("result %q does not name %q", text, tc.where)
			}
		})
	}
}

// callOnly is routedDevices that fails the test when a call goes through
// Call: open_webview and webview_navigate check the client Resolve chose and
// call that same one with CallOn.
type callOnly struct {
	*routedDevices
	t *testing.T
}

func (d callOnly) Call(ctx context.Context, sessionID, method string, params any) (any, devices.Target, error) {
	d.t.Errorf("%s made with Call, not CallOn on the picked client", method)
	return d.routedDevices.Call(ctx, sessionID, method, params)
}

// A loopback URL goes as it is to a paired device whose app reaches this
// computer's loopback (localhost_tunnel) and to the Mac app or the desktop
// app on this computer, with no hint to expose the server; a paired device
// whose app cannot gets a failure and no rpc. Any other URL goes to every
// client.
func TestWebviewLoopbackByTarget(t *testing.T) {
	web := []string{koewire.MethodWebviewOpen, koewire.MethodWebviewNavigate}
	loopbacks := []string{"http://localhost:5173", "http://LOCALHOST:5173/x", "http://127.0.0.1:5173/", "http://[::1]:5173", "http://0.0.0.0:5173"}
	others := []string{"https://koecode.ai", "http://192.168.1.10:5173", "http://mac.local:5173", "http://localhost.evil.com:5173"}
	exposing := []string{"--host", "allowedHosts", "disableHostCheck", "allowedDevOrigins", "resolves localhost", "rewrite"}
	tools := map[string]string{"open_webview": koewire.MethodWebviewOpen, "webview_navigate": koewire.MethodWebviewNavigate}

	for _, client := range []devices.Target{iPhone, oldIPhone, theMac, theDesktop} {
		t.Run(client.Name, func(t *testing.T) {
			refuses := client.ClientID == oldIPhone.ClientID
			for tool, method := range tools {
				for _, url := range append(slices.Clone(loopbacks), others...) {
					d := &routedDevices{clients: []fakeClient{{client, web}}}
					tl := New(Deps{Devices: callOnly{d, t}})
					text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, tool, Args{"url": url}))
					if refuses && slices.Contains(loopbacks, url) {
						if !failed || !strings.Contains(text, "the KoeCode app on old iPhone (ios) cannot preview this computer's localhost until it is updated") {
							t.Errorf("%s %s: %q (failed %v), want the update failure", tool, url, text, failed)
						}
						if got := d.madeCalls(); len(got) != 0 {
							t.Errorf("%s %s: calls %q, want none", tool, url, got)
						}
						continue
					}
					if failed {
						t.Errorf("%s %s: failed: %s", tool, url, text)
						continue
					}
					if got, want := d.madeCalls(), []string{method + " " + client.ClientID}; !slices.Equal(got, want) {
						t.Errorf("%s %s: calls %q, want %q", tool, url, got, want)
					}
					if !strings.Contains(text, url) || !strings.HasSuffix(text, "\nTarget: "+targetLabel(client)) {
						t.Errorf("%s %s: result %q", tool, url, text)
					}
					for _, w := range exposing {
						if strings.Contains(text, w) {
							t.Errorf("%s %s: result %q says %q", tool, url, text, w)
						}
					}
				}
			}
		})
	}
}

// A move of the web view without a URL (back, forward, reload) needs no
// loopback: it goes to a device whose app has no tunnel too.
func TestWebviewNavigateActionOnAnOldApp(t *testing.T) {
	d := &routedDevices{clients: []fakeClient{{oldIPhone, []string{koewire.MethodWebviewNavigate}}}}
	tl := New(Deps{Devices: callOnly{d, t}})
	text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "webview_navigate", Args{"action": "reload"}))
	if failed || text != "Navigation action 'reload' dispatched.\nTarget: old iPhone (ios)" {
		t.Errorf("result %q (failed %v)", text, failed)
	}
	if got, want := d.madeCalls(), []string{"webview.navigate " + oldIPhone.ClientID}; !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// `target` asks for a place: "computer" for this computer's app, else a
// device by its name; open_webview and open_file call that client, and a
// name that names no client fails without calling any.
func TestTargetArgument(t *testing.T) {
	file := t.TempDir() + "/a.txt"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	web := []string{koewire.MethodWebviewOpen, koewire.MethodEditorOpenFile}
	for _, tc := range []struct {
		target string
		want   devices.Target
	}{
		{"", iPhone},
		{"auto", iPhone},
		{"computer", theMac},
		{"This Computer", theMac},
		{"mac", theMac},
		{"iPhone", iPhone},
	} {
		t.Run(tc.target, func(t *testing.T) {
			d := &routedDevices{clients: []fakeClient{{iPhone, web}, {theMac, web}}}
			sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: t.TempDir()}}}
			tl := New(Deps{Devices: d, Sessions: sessions, Files: files.NewOpened(sessions)})
			for _, call := range []struct {
				tool   string
				args   Args
				method string
			}{
				{"open_webview", Args{"url": "https://example.com", "target": tc.target}, koewire.MethodWebviewOpen},
				{"open_file", Args{"path": file, "target": tc.target}, koewire.MethodEditorOpenFile},
			} {
				text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, call.tool, call.args))
				if failed || !strings.Contains(text, "Target: "+targetLabel(tc.want)) {
					t.Errorf("%s: %q (failed %v), want target %s", call.tool, text, failed, targetLabel(tc.want))
				}
			}
		})
	}
	d := &routedDevices{clients: []fakeClient{{iPhone, web}}}
	sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: t.TempDir()}}}
	tl := New(Deps{Devices: d, Sessions: sessions, Files: files.NewOpened(sessions)})
	if text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": "https://example.com", "target": "Watch"})); !failed {
		t.Errorf("open_webview on a client that is not there: %q", text)
	}
	if calls := d.madeCalls(); len(calls) != 0 {
		t.Errorf("calls %q, want none", calls)
	}
}

// When the rule passed over the device the user last wrote or spoke from
// and opened on this computer, open_webview (in its web view or in the
// computer's browser) and open_file say so, naming that device, so the
// agent tells the user instead of leaving them looking at their iPad.
func TestOpenSaysItMissedTheUsersDevice(t *testing.T) {
	file := t.TempDir() + "/a.txt"
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gone := theMac
	gone.Missed = &devices.Missed{Label: "iPad (ipad)"}
	unable := theMac
	unable.Missed = &devices.Missed{Label: "iPad (ipad)", Connected: true}
	for _, tc := range []struct {
		name    string
		mac     devices.Target
		methods []string
		tool    string
		args    Args
		want    string
	}{
		{"web view, gone", gone, []string{koewire.MethodWebviewOpen}, "open_webview", Args{"url": "https://example.com"},
			"Note: iPad (ipad), where the user last wrote or spoke from, is not connected now, so it opened on this computer"},
		{"browser, gone", gone, []string{koewire.MethodBrowserOpenURL}, "open_webview", Args{"url": "https://example.com"},
			"Note: iPad (ipad), where the user last wrote or spoke from, is not connected now"},
		{"file, cannot", unable, []string{koewire.MethodEditorOpenFile}, "open_file", Args{"path": file},
			"Note: iPad (ipad), where the user last wrote or spoke from, cannot show it, so it opened on this computer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &routedDevices{clients: []fakeClient{{tc.mac, tc.methods}}}
			sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: t.TempDir()}}}
			tl := New(Deps{Devices: d, Sessions: sessions, Files: files.NewOpened(sessions)})
			text, failed := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, tc.tool, tc.args))
			if failed || !strings.Contains(text, tc.want) || !strings.Contains(text, "Target: "+targetLabel(theMac)) {
				t.Errorf("%q (failed %v), want %q", text, failed, tc.want)
			}
		})
	}
	// Where the user is, nothing more is said.
	d := &routedDevices{clients: []fakeClient{{iPhone, []string{koewire.MethodEditorOpenFile}}}}
	sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: t.TempDir()}}}
	tl := New(Deps{Devices: d, Sessions: sessions, Files: files.NewOpened(sessions)})
	if text, _ := resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_file", Args{"path": file})); strings.Contains(text, "Note:") {
		t.Errorf("%q: a note with no device missed", text)
	}
}

// open_webview of a local folder, a file relative to the session's folder
// or a file: URL serves it with the engine and opens its URL on the client
// of the rule, which reaches this computer's loopback; a path that does not
// exist is refused with no call, and another page stops serving it.
func TestOpenWebviewOfALocalPage(t *testing.T) {
	work := t.TempDir()
	mock := filepath.Join(work, "mockup")
	if err := os.MkdirAll(mock, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mock, "index.html"), []byte("<h1>Hola</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	pages := localpages.New(localpages.Config{})
	t.Cleanup(pages.Close)
	d := &routedDevices{clients: []fakeClient{{oldIPhone, []string{koewire.MethodWebviewOpen}}, {iPhone, []string{koewire.MethodWebviewOpen}}}}
	tl := New(Deps{Devices: d, Pages: pages, Sessions: &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: work}}}})
	run := func(url string) (string, bool) {
		return resultText(t, tl.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": url}))
	}

	fileURL := (&neturl.URL{Scheme: "file", Path: filepath.ToSlash(filepath.Join(mock, "index.html"))}).String()
	if runtime.GOOS == "windows" {
		fileURL = "file:///" + filepath.ToSlash(filepath.Join(mock, "index.html"))
	}
	for _, in := range []string{mock, "mockup/index.html", fileURL} {
		text, failed := run(in)
		if failed || !strings.Contains(text, "Web view opened: http://127.0.0.1:") || !strings.Contains(text, "Served by KoeCode from "+mock) ||
			!strings.Contains(text, "Target: "+targetLabel(iPhone)) {
			t.Fatalf("open_webview %s: %q (failed %v)", in, text, failed)
		}
		page := strings.TrimPrefix(strings.SplitN(text, "\n", 2)[0], "Web view opened: ")
		res, err := http.Get(page)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if !strings.Contains(string(body), "Hola") {
			t.Fatalf("GET %s: %q", page, body)
		}
	}
	calls := len(d.madeCalls())
	if text, failed := run(filepath.Join(work, "nope.html")); !failed || !strings.Contains(text, notPage) {
		t.Errorf("a missing file: %q", text)
	}
	if text, failed := run("localhost:5173"); !failed || !strings.Contains(text, notPage) {
		t.Errorf("a URL without a scheme: %q", text)
	}
	if len(d.madeCalls()) != calls {
		t.Error("a refused page made a call")
	}
	if _, ok := pages.Serving(sesWeb); !ok {
		t.Fatal("the folder is not served")
	}
	if text, failed := run("https://example.com"); failed {
		t.Fatalf("open_webview: %q", text)
	}
	if _, ok := pages.Serving(sesWeb); ok {
		t.Error("the folder is still served after another page")
	}

	// Opened nowhere, a new folder is not served.
	none := New(Deps{Devices: &routedDevices{}, Pages: pages, Sessions: &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: work}}}})
	if text, failed := resultText(t, none.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": mock})); !failed {
		t.Fatalf("open_webview with no client: %q", text)
	}
	if _, ok := pages.Serving(sesWeb); ok {
		t.Error("a folder opened nowhere is still served")
	}

	// Without the engine's pages server, only web URLs.
	bare := New(Deps{Devices: d, Sessions: &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: work}}}})
	if text, failed := resultText(t, bare.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": mock})); !failed || !strings.Contains(text, notPage) {
		t.Errorf("no pages server: %q", text)
	}
}

// A session's folder stops being served only when another page of the
// session opened: a new folder that opens nowhere leaves the one before
// served, and webview_navigate to another URL stops it as open_webview
// does, while a URL of the folder itself keeps it.
func TestLocalPageStopsOnlyForAnotherPage(t *testing.T) {
	work := t.TempDir()
	mock, other := filepath.Join(work, "mockup"), filepath.Join(work, "other")
	for _, dir := range []string{mock, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Hola</h1>"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pages := localpages.New(localpages.Config{})
	t.Cleanup(pages.Close)
	sessions := &fakeSessions{sessions: []koewire.Session{{ID: sesWeb, FullPath: work}}}
	d := &routedDevices{clients: []fakeClient{{iPhone, []string{koewire.MethodWebviewOpen, koewire.MethodWebviewNavigate}}}}
	tl := New(Deps{Devices: d, Pages: pages, Sessions: sessions})
	none := New(Deps{Devices: &routedDevices{}, Pages: pages, Sessions: sessions})
	run := func(on *Tools, tool string, args Args) (string, bool) {
		return resultText(t, on.Run(Call{Ctx: context.Background(), Session: sesWeb}, tool, args))
	}
	serving := func() string {
		folder, _ := pages.Serving(sesWeb)
		return folder
	}

	text, failed := run(tl, "open_webview", Args{"url": mock})
	if failed {
		t.Fatalf("open_webview: %q", text)
	}
	page := strings.TrimPrefix(strings.SplitN(text, "\n", 2)[0], "Web view opened: ")
	if text, failed := run(none, "open_webview", Args{"url": other}); !failed {
		t.Fatalf("open_webview with no client: %q", text)
	}
	if got := serving(); got != mock {
		t.Fatalf("after a folder that opened nowhere, serving %q, want %q", got, mock)
	}
	if res, err := http.Get(page); err != nil || res.StatusCode != 200 {
		t.Fatalf("GET %s: %v %v", page, res, err)
	} else {
		res.Body.Close()
	}

	if text, failed := run(tl, "webview_navigate", Args{"url": page + "index.html"}); failed {
		t.Fatalf("webview_navigate: %q", text)
	}
	if got := serving(); got != mock {
		t.Fatalf("after a navigation in the folder, serving %q", got)
	}
	if text, failed := run(tl, "webview_navigate", Args{"url": "https://example.com"}); failed {
		t.Fatalf("webview_navigate: %q", text)
	}
	if got := serving(); got != "" {
		t.Fatalf("after a navigation to another page, still serving %q", got)
	}
}

func TestProjectlessPreview(t *testing.T) {
	// The device has already requested its list when the second server starts.
	first := make(chan struct{})
	changes := make(chan []int, 1)
	listeners := loopback.NewListeners(loopback.ListenersConfig{
		TTL: time.Hour,
		Read: func() ([]platform.ListenSocket, bool) {
			rows := []platform.ListenSocket{{Family: platform.FamilyV4, Addr: platform.AddrLoopback, Owner: platform.OwnerSelf, Port: 8765}}
			select {
			case <-first:
				rows = append(rows, platform.ListenSocket{Family: platform.FamilyV4, Addr: platform.AddrLoopback, Owner: platform.OwnerSelf, Port: 5173})
			default:
				close(first)
			}
			return rows, true
		},
		OnChange: func(ports []int) { changes <- ports },
	})
	listeners.SetWatching(true)
	defer listeners.Close()
	<-first
	var log bytes.Buffer
	d := &routedDevices{clients: []fakeClient{{iPhone, []string{koewire.MethodWebviewOpen}}}}
	tools := New(Deps{Devices: d, Loopback: listeners, Log: slog.New(slog.NewTextHandler(&log, nil))})
	defer tools.Close()
	open := func(raw string) (string, bool) {
		return resultText(t, tools.Run(Call{Ctx: context.Background(), Session: sesWeb}, "open_webview", Args{"url": raw}))
	}
	text, failed := open("http://localhost:8765/private?token=secret")
	if !failed || !strings.Contains(text, "8765") || len(d.madeCalls()) != 0 {
		t.Errorf("reserved port reached device: %q, calls %v", text, d.madeCalls())
	}
	if got := log.String(); !strings.Contains(got, "port=8765") || !strings.Contains(got, "why=engine") || strings.Contains(got, "secret") {
		t.Errorf("unexpected refusal log %q", got)
	}
	if text, failed := open("http://127.0.0.1:5173/"); failed {
		t.Fatal(text)
	}
	select {
	case ports := <-changes:
		if !slices.Equal(ports, []int{5173}) {
			t.Fatalf("published %v", ports)
		}
	default:
		t.Fatal("new listener missing from the device mirror at presentation")
	}
}
