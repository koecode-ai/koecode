// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// The proxy refuses a request and lists it; its variables leave this
// machine out.
func TestOffline(t *testing.T) {
	o := NewOffline(t)
	var proxy string
	for _, kv := range o.Env() {
		if v, ok := strings.CutPrefix(kv, "HTTP_PROXY="); ok {
			proxy = v
		}
	}
	u, err := url.Parse(proxy)
	if err != nil || proxy == "" {
		t.Fatalf("HTTP_PROXY %q: %v", proxy, err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	res, err := client.Get("http://example.invalid/model")
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusForbidden || !slices.Equal(o.Refused(), []string{"GET example.invalid"}) {
		t.Errorf("status %d, refused %q", res.StatusCode, o.Refused())
	}
	if !slices.Contains(o.Env(), "NO_PROXY=127.0.0.1,localhost") {
		t.Errorf("env %q", o.Env())
	}
}
