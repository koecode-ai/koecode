// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command generate writes what the Apple apps take from the common source, assets/project-icons: the Swift
// `ProjectIcon` and the strings tables of the icons' names. With -check it compares them with the source instead and
// fails naming every file that is missing, stale or extra. Run it from the root of the repository:
// `go -C assets/project-icons run ./cmd/generate [-check]`.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"koecode.ai/projecticons"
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
	// The file on disk, not the one built into the package: the generator reads the source as it is now.
	data, err := os.ReadFile(filepath.Join(root, "assets", "project-icons", "icons.json"))
	if err != nil {
		return err
	}
	icons, err := projecticons.Parse(data)
	if err != nil {
		return fmt.Errorf("the project icons' source is not valid:\n%w", err)
	}
	out := projecticons.GenerateMac(icons)
	if !check {
		if err := projecticons.Write(root, out); err != nil {
			return err
		}
		fmt.Printf("apple: %d files\n", len(out.Files))
		return nil
	}
	problems, err := projecticons.Check(root, out)
	if err != nil {
		return err
	}
	for _, problem := range problems {
		fmt.Fprintln(os.Stderr, problem)
	}
	if len(problems) > 0 {
		return fmt.Errorf("the Apple apps' project icons are out of date with assets/project-icons: regenerate them with `%s`", projecticons.Regenerate)
	}
	fmt.Printf("apple: %d files, up to date with the source\n", len(out.Files))
	return nil
}
