// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// session.set_web_view: a client shows or clears the page next to a
// session's chat and every client sees it in Session.web_view through
// session.patch.

import (
	"context"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// webViewPatch waits for the session.patch of id that touches web_view and
// returns it.
func webViewPatch(t *testing.T, c *testclient.KoeWire, id string) *koewire.SessionPatch {
	t.Helper()
	m, _ := testclient.ExpectKoeWire(t, c, func(m *koewire.SessionPatch) bool {
		if m.SessionID != id {
			return false
		}
		return m.Changes.WebView != nil || containsString(m.Unset, "web_view")
	})
	return m
}

// setWebView calls session.set_web_view on c and returns its result and,
// when it succeeds, the session.patch of id that c gets for it. The patch
// goes out through the event pump, so it may reach the caller before the
// rpc_result: c.Call would drop it.
func setWebView(t *testing.T, c *testclient.KoeWire, id, callID string, params *koewire.SessionSetWebViewParams) (*koewire.RPCResult, *koewire.SessionPatch) {
	t.Helper()
	m, ok := koewire.ToMap(params)
	if !ok {
		t.Fatalf("params %T", params)
	}
	c.SendKoeWire(&koewire.RPC{ID: callID, Method: koewire.MethodSessionSetWebView, Params: m})
	var (
		res   *koewire.RPCResult
		patch *koewire.SessionPatch
	)
	for res == nil || (res.Error == nil && patch == nil) {
		f, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("waiting for session.set_web_view's result and patch: %v", err)
		}
		switch msg := f.Msg.(type) {
		case *koewire.RPCResult:
			if msg.ID == callID {
				res = msg
			}
		case *koewire.SessionPatch:
			if msg.SessionID == id && (msg.Changes.WebView != nil || containsString(msg.Unset, "web_view")) {
				patch = msg
			}
		}
	}
	return res, patch
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// A client sets and clears the web view; both clients get session.patch; an
// unknown session is not_found and a page without url invalid_params.
func TestKoeWireSetWebView(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	id := f.createSessionKoeWire(t, a, koewireCreateProject(t, a, f.cwd))

	title, sheet := "Vista previa", "sheet"
	page := koewire.WebView{URL: "http://localhost:5173/", Title: &title, Presentation: &sheet}
	res, aPatch := setWebView(t, a, id, "wv1", &koewire.SessionSetWebViewParams{SessionID: strings.ToUpper(id), WebView: &page})
	if res.Error != nil {
		t.Fatalf("session.set_web_view: %+v", res.Error)
	}
	for name, p := range map[string]*koewire.SessionPatch{"a": aPatch, "b": webViewPatch(t, b, id)} {
		w := p.Changes.WebView
		if w == nil || w.URL != page.URL || w.Title == nil || *w.Title != title || w.Presentation == nil || *w.Presentation != sheet {
			t.Errorf("%s: session.patch web_view %+v", name, w)
		}
	}
	if s, ok := f.m.Session(id); !ok || s.WebView == nil || s.WebView.URL != page.URL {
		t.Errorf("Session.web_view %+v", s.WebView)
	}

	// session.list carries it to a client that comes later.
	list, err := koewire.RPCSessionList.ParseResult(b.Call(koewire.MethodSessionList, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list.Sessions {
		if s.ID == id && (s.WebView == nil || s.WebView.URL != page.URL) {
			t.Errorf("session.list web_view %+v", s.WebView)
		}
	}

	// web_view absent: unset.
	res, bPatch := setWebView(t, b, id, "wv2", &koewire.SessionSetWebViewParams{SessionID: id})
	if res.Error != nil {
		t.Fatalf("session.set_web_view without web_view: %+v", res.Error)
	}
	for name, p := range map[string]*koewire.SessionPatch{"a": webViewPatch(t, a, id), "b": bPatch} {
		if p.Changes.WebView != nil || !containsString(p.Unset, "web_view") {
			t.Errorf("%s: session.patch %+v, want web_view unset", name, p)
		}
	}
	if s, _ := f.m.Session(id); s.WebView != nil {
		t.Errorf("Session.web_view %+v after clearing it", s.WebView)
	}

	// Clearing it again changes nothing: no patch.
	if res := a.Call(koewire.MethodSessionSetWebView, &koewire.SessionSetWebViewParams{SessionID: id}); res.Error != nil {
		t.Fatalf("second clear: %+v", res.Error)
	}

	// An unknown session.
	res = a.Call(koewire.MethodSessionSetWebView, &koewire.SessionSetWebViewParams{SessionID: sessionB, WebView: &page})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Errorf("unknown session answered %+v", res)
	}
	res = a.Call(koewire.MethodSessionSetWebView, &koewire.SessionSetWebViewParams{SessionID: id, WebView: &koewire.WebView{URL: " "}})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInvalidParams {
		t.Errorf("a page without url answered %+v", res)
	}

	// None of the last three reached anybody.
	ctx, cancel := context.WithTimeout(ctxT(t), 300*time.Millisecond)
	defer cancel()
	for {
		fr, _, err := b.Frame(ctx)
		if err != nil {
			break
		}
		if m, ok := fr.Msg.(*koewire.SessionPatch); ok && m.SessionID == id && (m.Changes.WebView != nil || containsString(m.Unset, "web_view")) {
			t.Fatalf("unexpected session.patch %+v", m)
		}
	}
}
