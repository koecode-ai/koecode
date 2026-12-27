// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

// The real app-server with and without network.
// No model account and no model call:
//
//	go test -tags codex_real -run RealNetwork -v ./internal/provider/codex/
//
// "No network" is simulated without touching the machine's: every HTTP(S)
// request of the server goes through a proxy that refuses connections
// (refused), whose name does not resolve (dns) or whose address drops the
// packets (blackhole, TEST-NET-1); for a turn the model's base_url is the
// unreachable one, with Codex's default retries. The times are logged as
// MEASURED lines. Only explicit retries can stop a turn.

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/providertest"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakecodex/scriptedmodel"
	"koecode.ai/engine/internal/testutil/realtests"
	"koecode.ai/engine/internal/wire/koewire"
)

// network is one way of reaching (or not) the outside.
type network struct {
	name string
	// url is an address that answers like that network: "" is the real
	// network.
	url string
}

// closedPort is a local port nobody listens on.
func closedPort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

func networks(t *testing.T) []network {
	return []network{
		{"network", ""},
		{"refused", "http://" + closedPort(t)},
		{"dns", "http://no-network.invalid:9"},
		{"blackhole", "http://192.0.2.1:9"},
	}
}

// netSession opens a session on its own real server with config.toml
// and extra environment; it returns the session and how long Open took.
func netSession(t *testing.T, config string, env []string, model string) (*session, time.Duration, error) {
	t.Helper()
	bin, err := testutil.CodexBinary()
	if err != nil {
		t.Skipf("no Codex: %v", err)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "codex-home")
	for _, d := range []string{"state", "work", "codex-home"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	h := host.New(host.Config{Grace: time.Second})
	owner := host.SessionOwner("N1")
	if err := h.Open(owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.CloseOwner(context.Background(), owner) })
	p := New(Options{Executable: bin, Shell: "/bin/sh", StartTimeout: realWait,
		Env: append([]string{"CODEX_HOME=" + home, "OPENAI_API_KEY=", "CODEX_API_KEY="}, env...)})
	start := time.Now()
	ps, err := p.Open(testutil.Context(t, 2*realWait), provider.SessionConfig{SessionID: "N1", Name: "Net", Cwd: filepath.Join(root, "work"),
		StateDir: filepath.Join(root, "state"), Spawner: h.For(owner), Model: model, PermissionMode: koewire.PermissionModeDefault}, nil)
	took := time.Since(start)
	if err != nil {
		return nil, took, err
	}
	s := ps.(*session)
	t.Cleanup(func() { _ = s.Close() })
	return s, took, nil
}

func proxyEnv(url string) []string {
	if url == "" {
		return nil
	}
	var env []string
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		env = append(env, k+"="+url)
	}
	return append(env, "NO_PROXY=", "no_proxy=")
}

// The server's start and a new thread (initialize, thread/start, the
// thread's name) with Codex's own provider (OpenAI) and no credential: no
// model call. With no network they must not wait on it.
func TestRealNetworkStart(t *testing.T) {
	for _, n := range networks(t) {
		t.Run(n.name, func(t *testing.T) {
			_, took, err := netSession(t, "", proxyEnv(n.url), "gpt-6-luna")
			t.Logf("MEASURED start %s: app-server start + thread/start %s, err %v", n.name, took.Round(time.Millisecond), err)
			if err != nil {
				t.Fatal(err)
			}
			if took > 15*time.Second {
				t.Errorf("the start took %s with %s", took, n.name)
			}
		})
	}
}

// A refusal or DNS failure produces retries and ultimately a failure.
// A dropped connection may remain silent for the entire test budget.
func TestRealNetworkTurn(t *testing.T) {
	realtests.Start(t)
	for _, n := range networks(t) {
		if n.name == "blackhole" {
			continue
		}
		t.Run(n.name, func(t *testing.T) {
			url := n.url
			if url == "" {
				_, url = scriptedmodel.New(t)
				url = url[:len(url)-len("/v1")]
			}
			config := fmt.Sprintf("model = %q\nmodel_provider = %q\n\n[model_providers.%s]\nname = \"Scripted\"\nbase_url = %q\nwire_api = \"responses\"\n",
				scriptedmodel.Name, scriptedmodel.Provider, scriptedmodel.Provider, url+"/v1")
			s, took, err := netSession(t, config, nil, scriptedmodel.Name)
			if err != nil {
				t.Fatalf("start %s: %v", took, err)
			}
			t.Logf("MEASURED turn %s: start %s", n.name, took.Round(time.Millisecond))
			// The turn must end within bound.
			bound := 3 * time.Minute
			r := providertest.NewDriver(t, s, "", bound)
			r.Budget = realtests.Start(t)
			r.Next(provider.EvStarted)
			start := time.Now()
			r.Prompt("[text] Say hello.")
			var failed, notices []provider.Event
			r.NextOf(func(ev provider.Event) bool {
				switch ev.Kind {
				case provider.EvFailed:
					failed = append(failed, ev)
					t.Logf("MEASURED turn %s: error after %s: %q", n.name, time.Since(start).Round(time.Millisecond), ev.Error)
				case provider.EvNotification, provider.EvRetrying:
					notices = append(notices, ev)
					t.Logf("MEASURED turn %s: notice after %s: %s %q", n.name, time.Since(start).Round(time.Millisecond), ev.Source, ev.Message)
				case provider.EvProcessingFinished:
					return true
				}
				return false
			})
			took = time.Since(start)
			t.Logf("MEASURED turn %s: ended after %s, %d errors, %d retry notices", n.name, took.Round(time.Millisecond), len(failed), len(notices))
			if n.url == "" {
				if len(failed) != 0 {
					t.Errorf("errors with network: %+v", failed)
				}
				return
			}
			if len(failed) != 1 || failed[0].Error.Code != "codex_model_unreachable" {
				t.Errorf("errors without network %+v: %s", failed, r.Kinds())
			}
		})
	}
}
