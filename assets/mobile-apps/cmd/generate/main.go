// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command generate writes the macOS store badge image sets and Swift store listings.
// With -check it reports missing, stale or extra files.
// Run from the repository root with go -C assets/mobile-apps run ./cmd/generate [-check].
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"koecode.ai/mobileapps"
)

func main() {
	root := flag.String("root", "../..", "the root of the repository")
	check := flag.Bool("check", false, "compare the generated files with the source instead of writing them")
	flag.Parse()
	if err := run(*root, *check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(root string, check bool) error {
	sourceDir := filepath.Join(root, "assets", "mobile-apps")
	fsys := os.DirFS(sourceDir)
	src, err := mobileapps.Load(fsys)
	if err != nil {
		return fmt.Errorf("the source of «Link your phone» is not valid:\n%w", err)
	}
	out, err := mobileapps.GenerateMac(src, fsys)
	if err != nil {
		return err
	}
	if !check {
		if err := mobileapps.Write(root, out); err != nil {
			return err
		}
		fmt.Printf("mac: %d files\n", len(out.Files))
		return nil
	}
	problems, err := mobileapps.Check(root, out)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) > 0 {
		return fmt.Errorf("the Mac's files of «Link your phone» are out of date with assets/mobile-apps: regenerate them with `%s`", mobileapps.Regenerate)
	}
	fmt.Printf("mac: %d files, up to date with the source\n", len(out.Files))
	return nil
}
