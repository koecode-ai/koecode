// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command generate writes every platform's agent icon resources from the common source, assets/agents/icons, or
// with -check compares them with the source and fails naming the platform, the id and the file that is missing,
// stale or extra. Run it from assets/agents: `go -C assets/agents run ./cmd/generate [-check apple,android,desktop]`.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/agenticons"
)

func main() {
	root := flag.String("root", "../..", "the root of the repository")
	check := flag.String("check", "", "comma-separated platforms to check instead of writing ("+platformNames()+")")
	only := flag.String("platforms", "", "comma-separated platforms to write (default: all)")
	flag.Parse()
	if err := run(*root, *check, *only); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func platformNames() string {
	var names []string
	for _, p := range agenticons.Platforms {
		names = append(names, string(p))
	}
	return strings.Join(names, ", ")
}

func parsePlatforms(list string) ([]agenticons.Platform, error) {
	if list == "" {
		return agenticons.Platforms, nil
	}
	var out []agenticons.Platform
	for _, name := range strings.Split(list, ",") {
		p, ok := agenticons.ParsePlatform(strings.TrimSpace(name))
		if !ok {
			return nil, fmt.Errorf("unknown platform %q: the platforms are %s", name, platformNames())
		}
		out = append(out, p)
	}
	return out, nil
}

func run(root, check, only string) error {
	source := filepath.Join(root, "assets", "agents", "icons")
	src, err := agenticons.Load(os.DirFS(source))
	if err != nil {
		return fmt.Errorf("the agent icons source is not valid:\n%w", err)
	}
	checking := check != ""
	list := only
	if checking {
		list = check
	}
	platforms, err := parsePlatforms(list)
	if err != nil {
		return err
	}
	failed := false
	for _, p := range platforms {
		out, err := agenticons.Generate(src, p)
		if err != nil {
			return err
		}
		if !checking {
			if err := agenticons.Write(root, out); err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			fmt.Printf("%s: %d files\n", p, len(out.Files))
			continue
		}
		problems, err := agenticons.Check(root, out)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		for _, problem := range problems {
			fmt.Fprintln(os.Stderr, problem)
		}
		if len(problems) > 0 {
			failed = true
		} else {
			fmt.Printf("%s: %d files, up to date with the source\n", p, len(out.Files))
		}
	}
	if failed {
		return fmt.Errorf("the agent icon resources are out of date with assets/agents/icons: regenerate them with `go -C assets/agents run ./cmd/generate`")
	}
	return nil
}
