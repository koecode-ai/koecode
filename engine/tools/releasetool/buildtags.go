// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"debug/buildinfo"
	"debug/macho"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// TestTagPrefix starts every build tag that makes a test build
// (koecode_testkey, koecode_testapp): such a binary trusts a test key or a
// test host and must never be published.
const TestTagPrefix = "koecode_test"

// CheckBuildTags fails when a binary was built with a tag that starts with
// TestTagPrefix and is not in allow. It reads the build information Go
// stamps in the binary (what `go version -m` prints) from every
// architecture of a universal Mach-O, where `go version -m` reads only the
// first one. A file without Go build information is refused too: what it
// was built with cannot be told.
func CheckBuildTags(file string, allow []string) error {
	f, err := os.Open(file)
	if err != nil {
		return fmt.Errorf("buildtags: %w", err)
	}
	defer f.Close()
	fat, err := macho.NewFatFile(f)
	if err != nil {
		// Not a universal Mach-O (a thin one, an ELF, or no binary at all,
		// which buildinfo refuses).
		return checkSlice(f, file, allow)
	}
	for _, a := range fat.Arches {
		slice := io.NewSectionReader(f, int64(a.Offset), int64(a.Size))
		if err := checkSlice(slice, fmt.Sprintf("%s (%s)", file, a.Cpu), allow); err != nil {
			return err
		}
	}
	return nil
}

func checkSlice(r io.ReaderAt, name string, allow []string) error {
	info, err := buildinfo.Read(r)
	if err != nil {
		return fmt.Errorf("buildtags: %s has no Go build information: %w", name, err)
	}
	for _, s := range info.Settings {
		if s.Key != "-tags" {
			continue
		}
		for _, tag := range strings.Split(s.Value, ",") {
			if strings.HasPrefix(tag, TestTagPrefix) && !slices.Contains(allow, tag) {
				return fmt.Errorf("buildtags: %s was built with -tags %s: %s makes a test build, which is never published", name, s.Value, tag)
			}
		}
	}
	return nil
}

// listFlag is a flag that can be given several times.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

func cmdBuildTags(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("buildtags", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var allow listFlag
	fs.Var(&allow, "allow", "a test tag the binaries may carry (a test publication's koecode_testkey); repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("buildtags: want at least one binary")
	}
	for _, file := range fs.Args() {
		if err := CheckBuildTags(file, allow); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "ok %s\n", file)
	}
	return nil
}
