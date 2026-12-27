// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// network reads the public sources: the npm registry, GitHub's API and
// raw files, without credentials (a run makes a handful of API calls, well
// under the anonymous limit).
type network struct {
	client *http.Client
	// Base URLs, which the tests point at a local server; grok is xAI's
	// installer's (install.sh and its stable channel).
	npm, api, raw, grok string
}

func newNet() *network {
	return &network{
		client: &http.Client{Timeout: 2 * time.Minute},
		npm:    "https://registry.npmjs.org",
		api:    "https://api.github.com",
		raw:    "https://raw.githubusercontent.com",
		grok:   "https://x.ai/cli",
	}
}

// get is the body of url, tried three times.
func (n *network) get(ctx context.Context, u string) ([]byte, error) {
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 5 * time.Second):
			}
		}
		body, retry, err := n.getOnce(ctx, u)
		if err == nil {
			return body, nil
		}
		last = err
		if !retry {
			break
		}
	}
	return nil, last
}

func (n *network) getOnce(ctx context.Context, u string) (body []byte, retry bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", "koecode-agentwatch")
	if strings.HasPrefix(u, n.api) {
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return nil, true, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests,
			fmt.Errorf("GET %s: %s", u, resp.Status)
	}
	return body, false, nil
}

func (n *network) getJSON(ctx context.Context, u string, v any) error {
	body, err := n.get(ctx, u)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("%s: %w", u, err)
	}
	return nil
}

// npmPackage is what the registry says of a package's version.
type npmPackage struct {
	Version string `json:"version"`
	Dist    struct {
		Tarball string `json:"tarball"`
	} `json:"dist"`
	ClaudeCodeVersion string `json:"claudeCodeVersion"`
}

// npmLatest is the package's version under the dist-tag latest.
func (n *network) npmLatest(ctx context.Context, pkg string) (npmPackage, error) {
	return n.npmVersion(ctx, pkg, "latest")
}

// npmVersion is a version of the package, or the one under a dist-tag.
func (n *network) npmVersion(ctx context.Context, pkg, version string) (npmPackage, error) {
	var p npmPackage
	err := n.getJSON(ctx, n.npm+"/"+pkg+"/"+version, &p)
	if err == nil && p.Version == "" {
		err = fmt.Errorf("npm %s: no version %s", pkg, version)
	}
	return p, err
}

// npmFile is the file name (its path inside the package, without the
// package/ folder) of the tarball at u.
func (n *network) npmFile(ctx context.Context, u, name string) ([]byte, error) {
	body, err := n.get(ctx, u)
	if err != nil {
		return nil, err
	}
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: no %s", u, name)
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimPrefix(h.Name, "package/") == name {
			return io.ReadAll(io.LimitReader(tr, 64<<20))
		}
	}
}

// release is a GitHub release.
type release struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	URL        string `json:"html_url"`
}

// latestTag is the release of repo (owner/name) with the highest version
// whose tag matches re, whose first group is that version; drafts and
// prereleases are skipped. GitHub's latest release is taken when it
// matches; otherwise the newest fifty releases are read (a hundred of a
// repository with long release notes can time out).
func (n *network) latestTag(ctx context.Context, repo string, re *regexp.Regexp) (release, string, error) {
	var latest release
	if err := n.getJSON(ctx, n.api+"/repos/"+repo+"/releases/latest", &latest); err == nil {
		if m := re.FindStringSubmatch(latest.Tag); m != nil && !latest.Draft && !latest.Prerelease {
			return latest, m[1], nil
		}
	}
	var rs []release
	if err := n.getJSON(ctx, n.api+"/repos/"+repo+"/releases?per_page=50", &rs); err != nil {
		return release{}, "", err
	}
	var best release
	bestV := ""
	for _, r := range rs {
		m := re.FindStringSubmatch(r.Tag)
		if r.Draft || r.Prerelease || m == nil {
			continue
		}
		if bestV == "" || compareVersions(m[1], bestV) > 0 {
			best, bestV = r, m[1]
		}
	}
	if bestV == "" {
		return release{}, "", fmt.Errorf("%s: no release matches %s", repo, re)
	}
	return best, bestV, nil
}

// rawFile is the file path of repo at ref.
func (n *network) rawFile(ctx context.Context, repo, ref, path string) ([]byte, error) {
	return n.get(ctx, n.raw+"/"+repo+"/"+ref+"/"+path)
}

// compareVersions compares two dotted versions number by number (a
// suffix after - is a prerelease, below the same numbers without one).
func compareVersions(a, b string) int {
	an, apre, _ := strings.Cut(strings.TrimPrefix(a, "v"), "-")
	bn, bpre, _ := strings.Cut(strings.TrimPrefix(b, "v"), "-")
	as, bs := strings.Split(an, "."), strings.Split(bn, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		x, y := 0, 0
		if i < len(as) {
			x = atoi(as[i])
		}
		if i < len(bs) {
			y = atoi(bs[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	switch {
	case apre == bpre:
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	}
	return strings.Compare(apre, bpre)
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}
