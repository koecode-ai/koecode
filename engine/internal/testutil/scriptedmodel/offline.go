// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
)

// Offline is a proxy that refuses every request, for an agent pointed at
// the scripted model: through its variables (Env) whatever the agent
// tries to reach off this machine fails, and Refused lists it.
type Offline struct {
	url     string
	mu      sync.Mutex
	refused []string
}

// NewOffline serves the proxy until the test ends.
func NewOffline(t testing.TB) *Offline {
	o := &Offline{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		o.mu.Lock()
		o.refused = append(o.refused, req.Method+" "+req.Host)
		o.mu.Unlock()
		http.Error(w, "the scripted model's agents get no connection off this machine", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	o.url = srv.URL
	return o
}

// Env are the proxy variables that send the agent's connections to it,
// all but those to this machine.
func (o *Offline) Env() []string {
	return []string{
		"HTTPS_PROXY=" + o.url, "HTTP_PROXY=" + o.url, "https_proxy=" + o.url, "http_proxy=" + o.url,
		"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost",
	}
}

// Refused are the requests it refused ("METHOD host"), in order.
func (o *Offline) Refused() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.refused)
}
