// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command thirdparty writes THIRD_PARTY_LICENSES, the licences of the code
// the koecode binary links besides its own: every Go module ./cmd/koecode
// depends on (except the repository's own modules, which the repository's
// LICENSE covers: ownCode), for every platform it is built for, the Go
// standard library and the third-party sources kept in the repository (vendored). Each
// licence is recognised from its text and must be one the GPLv3 accepts
// (allowed); a module without a licence file, or with a text it does not
// recognise, is an error, so a new dependency cannot slip in unreviewed.
//
// scripts/third-party-licenses.sh runs it from the module root:
//
//	go run ./tools/thirdparty          # rewrite THIRD_PARTY_LICENSES
//	go run ./tools/thirdparty -check   # exit 1 if it is out of date
//
// The module texts come from the module cache (go mod download).
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// platforms are the GOOS/GOARCH pairs the binary is built for (the releases
// of scripts/build.sh, and Windows): the modules of every one are listed.
var platforms = []string{
	"darwin/amd64", "darwin/arm64",
	"linux/amd64", "linux/arm64",
	"windows/amd64", "windows/arm64",
}

// vendored are the third-party sources kept in this repository that the
// binary is built from, with their licence files in Dir (relative to the
// module root).
var vendored = []module{{
	Path: "Microsoft.Windows.Console.ConPTY",
	Dir:  "internal/platform/conpty",
}, {
	// The Codex protocol schema; its version is in the folder's README.
	Path: "github.com/openai/codex protocol schema",
	Dir:  "internal/provider/codex/protocol/schema",
}, {
	// The ACP v1 schema; its version is in the folder's README.
	Path: "github.com/agentclientprotocol/agent-client-protocol schema",
	Dir:  "internal/provider/acp/protocol/schema",
}, {
	// The spec, plan and tasks templates, embedded as they are.
	Path:    "github.com/github/spec-kit templates",
	Version: "v1.1.0",
	Dir:     "internal/plantemplates/builtin/software-full",
	Files:   []string{"spec-kit-LICENSE.txt"},
}}

// mainPackage is the binary whose dependencies are listed.
const mainPackage = "./cmd/koecode"

// allowed are the licences the binary may link: permissive ones the GPLv3
// is compatible with.
var allowed = map[string]bool{
	"MIT":          true,
	"ISC":          true,
	"BSD-2-Clause": true,
	"BSD-3-Clause": true,
	"Apache-2.0":   true,
}

// licenceFile matches the files of a module's root folder that go into the
// notice: the licence and, when there is one, its NOTICE or PATENTS grant.
var licenceFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying|notice|patents)([.-].*)?$`)

// module is one entry of the notice.
type module struct {
	Path, Version, Dir string
	Licence            string
	Files              []string // names in Dir, sorted, the licence first; identify finds them when empty
}

func main() {
	out := flag.String("out", "THIRD_PARTY_LICENSES", "file to write, relative to the module root")
	check := flag.Bool("check", false, "do not write: fail if the file differs from what the modules give")
	flag.Parse()
	if err := run(*out, *check, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "thirdparty:", err)
		os.Exit(1)
	}
}

func run(out string, check bool, stdout io.Writer) error {
	mods, err := modules()
	if err != nil {
		return err
	}
	std, err := standardLibrary()
	if err != nil {
		return err
	}
	mods = append(mods, std)
	mods = append(mods, vendored...)
	for i := range mods {
		if err := identify(&mods[i]); err != nil {
			return err
		}
	}
	notice, err := render(mods)
	if err != nil {
		return err
	}
	if check {
		got, err := os.ReadFile(out)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, notice) {
			return fmt.Errorf("%s is out of date; run scripts/third-party-licenses.sh", out)
		}
		fmt.Fprintf(stdout, "thirdparty: %s is up to date (%d entries)\n", out, len(mods))
		return nil
	}
	if err := os.WriteFile(out, notice, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "thirdparty: wrote %s (%d entries)\n", out, len(mods))
	return nil
}

// modules lists the modules mainPackage depends on, on every platform,
// without the main module, sorted by path.
func modules() ([]module, error) {
	seen := map[string]module{}
	for _, p := range platforms {
		goos, goarch, _ := strings.Cut(p, "/")
		cmd := exec.Command("go", "list", "-deps",
			"-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}",
			mainPackage)
		cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0", "GOFLAGS=-mod=readonly")
		cmd.Stderr = os.Stderr
		b, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("go list for %s: %w", p, err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			f := strings.Split(line, "\t")
			if len(f) != 3 {
				continue
			}
			if f[2] == "" {
				return nil, fmt.Errorf("module %s %s is not in the module cache; run go mod download", f[0], f[1])
			}
			seen[f[0]] = module{Path: f[0], Version: f[1], Dir: f[2]}
		}
	}
	repo, err := repositoryRoot()
	if err != nil {
		return nil, err
	}
	mods := make([]module, 0, len(seen))
	for _, m := range seen {
		own, err := ownCode(m.Dir, repo)
		if err != nil {
			return nil, err
		}
		if !own {
			mods = append(mods, m)
		}
	}
	sort.Slice(mods, func(i, j int) bool { return mods[i].Path < mods[j].Path })
	return mods, nil
}

// repositoryRoot is the folder of the repository the engine's module is in:
// the parent of the module root, where the tool runs, with the repository's
// LICENSE.
func repositoryRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	repo := filepath.Dir(wd)
	if _, err := os.Stat(filepath.Join(repo, "LICENSE")); err != nil {
		return "", fmt.Errorf("the repository's LICENSE: %w", err)
	}
	return repo, nil
}

// ownCode reports whether the module in dir is part of KoeCode itself: a
// module of this repository (a replace to a folder of it, such as
// ../assets/guide) with no licence file of its own, so the repository's
// LICENSE covers it, like the engine. It is not third-party code and gets
// no entry. A module of the repository with a licence of its own (the MIT
// ../assets/signed) is still listed.
func ownCode(dir, repo string) (bool, error) {
	rel, err := filepath.Rel(repo, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		upper := strings.ToUpper(e.Name())
		if !e.IsDir() && licenceFile.MatchString(e.Name()) && (strings.HasPrefix(upper, "LICEN") || strings.HasPrefix(upper, "COPYING")) {
			return false, nil
		}
	}
	return true, nil
}

// standardLibrary is the Go distribution that builds the binary, whose
// standard library and runtime every Go program links.
func standardLibrary() (module, error) {
	b, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return module{}, fmt.Errorf("go env GOROOT: %w", err)
	}
	return module{Path: "Go standard library", Dir: strings.TrimSpace(string(b))}, nil
}

// identify finds m's licence files and recognises its licence.
func identify(m *module) error {
	var licence string
	var others []string
	var entries []os.DirEntry
	if len(m.Files) > 0 {
		licence, others = m.Files[0], m.Files[1:]
	} else {
		var err error
		if entries, err = os.ReadDir(m.Dir); err != nil {
			return err
		}
	}
	for _, e := range entries {
		if e.IsDir() || !licenceFile.MatchString(e.Name()) {
			continue
		}
		upper := strings.ToUpper(e.Name())
		if strings.HasPrefix(upper, "LICEN") || strings.HasPrefix(upper, "COPYING") {
			if licence != "" {
				return fmt.Errorf("%s: more than one licence file (%s, %s)", m.Path, licence, e.Name())
			}
			licence = e.Name()
		} else {
			others = append(others, e.Name())
		}
	}
	if licence == "" {
		return fmt.Errorf("%s: no licence file in %s", m.Path, m.Dir)
	}
	text, err := os.ReadFile(filepath.Join(m.Dir, licence))
	if err != nil {
		return err
	}
	id := classify(string(text))
	if id == "" {
		return fmt.Errorf("%s: the licence in %s is not one this tool recognises; review it and add it to classify if the GPLv3 allows it", m.Path, licence)
	}
	if !allowed[id] {
		return fmt.Errorf("%s: %s is not an allowed licence", m.Path, id)
	}
	sort.Strings(others)
	m.Licence = id
	m.Files = append([]string{licence}, others...)
	return nil
}

var space = regexp.MustCompile(`\s+`)

// normalize lowercases text and collapses its white space, so that
// re-wrapped licences still match.
func normalize(text string) string {
	return space.ReplaceAllString(strings.ToLower(text), " ")
}

// classify recognises a licence text by the clauses that define it, and
// returns its SPDX identifier, or "" when it is none of the known ones.
func classify(text string) string {
	t := normalize(text)
	has := func(s ...string) bool {
		for _, p := range s {
			if !strings.Contains(t, p) {
				return false
			}
		}
		return true
	}
	switch {
	case has("gnu general public license") || has("gnu lesser general public license") ||
		has("gnu affero general public license") || has("mozilla public license"):
		// Named outright so that a copyleft text quoting a permissive one
		// is never taken for it.
		return ""
	case has("apache license", "version 2.0", "terms and conditions for use, reproduction, and distribution"):
		return "Apache-2.0"
	case has("permission is hereby granted, free of charge, to any person obtaining a copy",
		"the above copyright notice and this permission notice shall be included"):
		return "MIT"
	case has("permission to use, copy, modify, and distribute this software for any purpose with or without fee is hereby granted") ||
		has("permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted"):
		return "ISC"
	case has("redistribution and use in source and binary forms, with or without modification, are permitted provided that the following conditions are met"):
		if has("advertising materials") {
			return "" // BSD-4-Clause: not compatible with the GPL.
		}
		if has("endorse or promote products derived from this software") {
			return "BSD-3-Clause"
		}
		return "BSD-2-Clause"
	}
	return ""
}

const rule = "--------------------------------------------------------------------------------\n"

// render writes the notice: a header, the summary and every text in full.
func render(mods []module) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`Third-party licences of the koecode binary
==========================================

The koecode engine is free software under the GNU General Public License,
version 3 or later (see LICENSE). Its binary also contains the code below:
the Go modules it depends on, on every platform it is built for, the Go
standard library, and the agent protocol schemas (Codex's and ACP's) its
protocol types are generated from. Each one keeps its own licence, given
here in full.

Generated by scripts/third-party-licenses.sh from go.mod. Do not edit.

`)
	width, vwidth := 0, 0
	for _, m := range mods {
		width = max(width, len(m.Path))
		vwidth = max(vwidth, len(versionOr(m.Version)))
	}
	for _, m := range mods {
		fmt.Fprintf(&b, "%-*s  %-*s  %s\n", width, m.Path, vwidth, versionOr(m.Version), m.Licence)
	}
	for _, m := range mods {
		b.WriteString("\n" + rule)
		fmt.Fprintf(&b, "%s", m.Path)
		if m.Version != "" {
			fmt.Fprintf(&b, " %s", m.Version)
		}
		fmt.Fprintf(&b, " (%s)\n", m.Licence)
		b.WriteString(rule)
		for i, f := range m.Files {
			text, err := os.ReadFile(filepath.Join(m.Dir, f))
			if err != nil {
				return nil, err
			}
			if i > 0 {
				fmt.Fprintf(&b, "\n%s:\n\n", f)
			} else {
				b.WriteString("\n")
			}
			b.WriteString(strings.TrimRight(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n") + "\n")
		}
	}
	return b.Bytes(), nil
}

func versionOr(v string) string {
	if v == "" {
		return "-"
	}
	return v
}
