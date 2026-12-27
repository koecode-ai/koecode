// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command generate writes what the apps take from the common source, assets/home: the Apple apps' image sets of the
// shared asset catalogue, one per drawing with its light and dark files. With -check it compares them with the source
// and fails naming every file that is missing, stale or extra. -platforms limits it to some apps (all by default).
// Run it from the root of the repository: `go -C assets/home run ./cmd/generate [-check] [-platforms apple]`.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/homeart"
)

func main() {
	root := flag.String("root", "../..", "the root of the repository")
	check := flag.Bool("check", false, "compare the generated files with the source instead of writing them")
	platforms := flag.String("platforms", "", "the apps to write or check, separated by commas (apple); all by default")
	flag.Parse()
	if err := run(*root, *check, *platforms); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, check bool, platforms string) error {
	chosen := homeart.Platforms
	if platforms != "" {
		chosen = nil
		for _, name := range strings.Split(platforms, ",") {
			chosen = append(chosen, homeart.Platform(strings.TrimSpace(name)))
		}
	}
	fsys := os.DirFS(filepath.Join(root, "assets", "home"))
	src, err := homeart.Load(fsys)
	if err != nil {
		return fmt.Errorf("the drawings of the empty home are not valid:\n%w", err)
	}
	stale := false
	for _, platform := range chosen {
		out, err := homeart.Generate(src, fsys, platform)
		if err != nil {
			return err
		}
		if !check {
			if err := homeart.Write(root, out); err != nil {
				return err
			}
			fmt.Printf("%s: %d files\n", platform, len(out.Files))
			continue
		}
		problems, err := homeart.Check(root, out)
		if err != nil {
			return err
		}
		for _, problem := range problems {
			fmt.Fprintf(os.Stderr, "%s: %s\n", platform, problem)
		}
		if len(problems) > 0 {
			stale = true
			continue
		}
		fmt.Printf("%s: %d files, up to date with the source\n", platform, len(out.Files))
	}
	if stale {
		return fmt.Errorf("the apps' drawings of the empty home are out of date with assets/home: regenerate them with `%s`", homeart.Regenerate)
	}
	return nil
}
