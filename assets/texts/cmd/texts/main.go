// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command texts generates each app's tables from the single catalog of interface texts and checks the
// catalog. See ../../README.md.
//
//	texts generate -target <target> -out <dir> [-repo <dir>] [-schema <texts.yaml>]
//	texts engine -target <target> -out <dir> [-repo <dir>] [-schema <texts.yaml>]
//	texts spoken -target <target> -out <dir> [-repo <dir>]
//	texts check [-target <target>] [-repo <dir>] [-schema <texts.yaml>]
//	texts cli [-check] [-repo <dir>]
//	texts swift [-check] [-repo <dir>]
//	texts typescript [-check] [-repo <dir>]
//
// Targets: apple, android, desktop.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"koecode.ai/texts"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = `usage:
  texts generate -target <target> -out <dir> [-repo <dir>] [-schema <texts.yaml>]
      Writes the target's tables of interface texts in dir, removing what was there.
  texts engine -target <target> -out <dir> [-repo <dir>] [-schema <texts.yaml>]
      Writes the target's engine table in dir, removing what was there: every code of texts.yaml, with
      its English from texts.yaml and its translations from source/engine.<lang>.arb.
  texts spoken -target <target> -out <dir> [-repo <dir>]
      Writes the target's table of the voice in dir, removing what was there: spoken.json, with every
      phrase of source/spoken.<lang>.arb in every voice language, the fallback table for any other
      language, and the words the voice understands.
  texts check [-target <target>] [-repo <dir>] [-schema <texts.yaml>]
      Checks every rule of the catalog, the engine's included, that apple/, desktop/packages and android/ hold no table of texts of their own,
      that the code each app ships names every key (a common key by some app, a key with x-platforms by each of its apps)
      and, with a target, that its tables can be written; of the unused keys, a target judges only its app. The glossary is one of the rules: a forbidden term of
      source/glossary.json in a text of an area or of engine.<lang>.arb is a problem, naming the file, the key,
      the term and the preferred one, unless glossary.json gives that key an exception with its reason.
      Lists the groups of keys whose English is the same text (same text: …), with each key's
      x-same-text-reason, and apart those without one; a group without a reason does not fail, a reason on a
      key in no group does.
  texts cli [-check] [-repo <dir>]
      Writes or checks the terminal messages in engine/cmd/koecode/cli_texts_gen.go.
  texts swift [-check] [-repo <dir>]
      Writes the Apple apps' accessors, apple/Shared/Generated/L10n.swift and apple/macOS/Generated/L10n+Mac.swift.
      With -check it writes nothing and fails, naming the file, when one is not what the catalog generates.
  texts typescript [-check] [-repo <dir>]
      Writes the desktop app's keys, desktop/packages/texts/src/generated/keys.ts. With -check it writes
      nothing and fails, naming the file, when it is not what the catalog generates.
targets: %s
exit status: 0 when it worked, 1 when a rule breaks or a file cannot be read or written, 2 when the
arguments are wrong. -schema reads the engine's codes from another texts.yaml (default: the
repository's protocol/schema/koewire/texts.yaml).
`

// errUsage marks a mistake in the arguments: exit status 2.
var errUsage = errors.New("usage")

func run(args []string, stdout, stderr io.Writer) int {
	printUsage := func() { fmt.Fprintf(stderr, usage, strings.Join(texts.Targets(), ", ")) }
	if len(args) == 0 {
		printUsage()
		return 2
	}
	modes := map[string]func([]string, io.Writer, io.Writer) error{
		"generate": generate, "engine": engine, "spoken": spoken, "check": check,
		"swift":      committed("swift", texts.SwiftCommand, texts.GenerateSwift),
		"typescript": committed("typescript", texts.TypeScriptCommand, single(texts.GenerateTypeScript)),
		"cli":        committed("cli", texts.CLICommand, single(texts.GenerateCLI)),
	}
	var err error
	switch mode, ok := modes[args[0]]; {
	case ok:
		err = mode(args[1:], stdout, stderr)
	case args[0] == "-h" || args[0] == "-help" || args[0] == "--help" || args[0] == "help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(stderr, "texts: unknown mode %q\n", args[0])
		printUsage()
		return 2
	}
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		printUsage()
		return 2
	case errors.Is(err, flag.ErrHelp):
		return 0
	default:
		fmt.Fprintln(stderr, err)
		return 1
	}
}

type options struct {
	target, out, repo, schema string
	check                     bool
}

func parseFlags(mode string, args []string, stderr io.Writer, names ...string) (*options, error) {
	fs := flag.NewFlagSet("texts "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	o := &options{}
	fs.StringVar(&o.repo, "repo", "", "the root of the repository (default: found from the current folder)")
	for _, n := range names {
		switch n {
		case "target":
			fs.StringVar(&o.target, "target", "", "the target: "+strings.Join(texts.Targets(), ", "))
		case "out":
			fs.StringVar(&o.out, "out", "", "the output folder")
		case "schema":
			fs.StringVar(&o.schema, "schema", "", "the engine's texts.yaml (default: protocol/schema/koewire/texts.yaml of the repository)")
		case "check":
			fs.BoolVar(&o.check, "check", false, "write nothing: fail when a generated file is out of date")
		}
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "texts %s: unexpected argument %q\n", mode, fs.Arg(0))
		return nil, errUsage
	}
	if o.target != "" {
		if _, ok := texts.LookupTarget(o.target); !ok {
			fmt.Fprintf(stderr, "texts %s: unknown target %q\n", mode, o.target)
			return nil, errUsage
		}
	}
	if o.repo == "" {
		wd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		if o.repo, err = texts.FindRepo(wd); err != nil {
			return nil, err
		}
	}
	return o, nil
}

func generate(args []string, stdout, stderr io.Writer) error {
	return write("generate", texts.Generate, args, stdout, stderr)
}

func engine(args []string, stdout, stderr io.Writer) error {
	return write("engine", texts.GenerateEngine, args, stdout, stderr)
}

func spoken(args []string, stdout, stderr io.Writer) error {
	return write("spoken", texts.GenerateSpoken, args, stdout, stderr)
}

// write runs a generator of a target and writes its output.
func write(mode string, gen func(*texts.Catalog, texts.Problems, string) (texts.Output, error), args []string, stdout, stderr io.Writer) error {
	o, err := parseFlags(mode, args, stderr, "target", "out", "schema")
	if err != nil {
		return err
	}
	if o.target == "" || o.out == "" {
		fmt.Fprintf(stderr, "texts %s: -target and -out are required\n", mode)
		return errUsage
	}
	cat, probs, err := texts.LoadRepoSchema(o.repo, o.schema)
	if err != nil {
		return err
	}
	out, err := gen(cat, probs, o.target)
	if err != nil {
		return fmt.Errorf("%v\ntexts %s: the catalog of assets/texts breaks its rules", err, mode)
	}
	if err := texts.WriteDir(o.out, out); err != nil {
		return fmt.Errorf("texts %s: writing %s: %w", mode, o.out, err)
	}
	what := "target " + o.target
	switch mode {
	case "engine":
		what = "engine table of " + o.target
	case "spoken":
		what = "spoken table of " + o.target
	}
	fmt.Fprintf(stdout, "texts: %s, %d files in %s\n", what, len(out), o.out)
	return nil
}

func check(args []string, stdout, stderr io.Writer) error {
	o, err := parseFlags("check", args, stderr, "target", "schema")
	if err != nil {
		return err
	}
	cat, probs, err := texts.LoadRepoSchema(o.repo, o.schema)
	if err != nil {
		return err
	}
	copies, err := texts.CheckAppCopies(o.repo)
	if err != nil {
		return err
	}
	probs = append(probs, copies...)
	if copies, err = texts.CheckDesktopCopies(o.repo); err != nil {
		return err
	}
	probs = append(probs, copies...)
	if copies, err = texts.CheckAndroidCopies(o.repo); err != nil {
		return err
	}
	probs = append(probs, copies...)
	unused, err := texts.CheckRepoUses(o.repo, cat, o.target)
	if err != nil {
		return err
	}
	probs = append(probs, unused...)
	groups := texts.SameTextGroups(cat)
	unreasoned := 0
	for _, g := range groups {
		if !g.Reasoned() {
			unreasoned++
		}
	}
	for _, line := range texts.SameTextReport(groups) {
		fmt.Fprintln(stdout, line)
	}
	if len(probs) == 0 && o.target != "" {
		for _, gen := range []func(*texts.Catalog, texts.Problems, string) (texts.Output, error){texts.Generate, texts.GenerateEngine, texts.GenerateSpoken} {
			if _, err := gen(cat, nil, o.target); err != nil {
				var ps texts.Problems
				if !errors.As(err, &ps) {
					return err
				}
				probs = append(probs, ps...)
			}
		}
	}
	if len(probs) > 0 {
		return fmt.Errorf("%s\ntexts check: assets/texts: %d problems", probs.Error(), len(probs))
	}
	what := "the catalog"
	if o.target != "" {
		what += ", target " + o.target
	}
	fmt.Fprintf(stdout, "texts check: %s: ok (%d keys, %d spoken phrases in %d voice languages, %d engine codes; %d groups of keys with the same English, %d without a reason)\n",
		what, len(cat.Entries), len(cat.Spoken.Entries), len(cat.Spoken.Languages), len(cat.EngineCodes), len(groups), unreasoned)
	return nil
}

func single(generate func(*texts.Catalog, texts.Problems) (texts.GeneratedFile, error)) func(*texts.Catalog, texts.Problems) ([]texts.GeneratedFile, error) {
	return func(cat *texts.Catalog, probs texts.Problems) ([]texts.GeneratedFile, error) {
		file, err := generate(cat, probs)
		return []texts.GeneratedFile{file}, err
	}
}

// All checked-in outputs use the same read-only comparison and writer.
func committed(mode, command string, generate func(*texts.Catalog, texts.Problems) ([]texts.GeneratedFile, error)) func([]string, io.Writer, io.Writer) error {
	return func(args []string, stdout, stderr io.Writer) error {
		o, err := parseFlags(mode, args, stderr, "check")
		if err != nil {
			return err
		}
		cat, probs, err := texts.LoadRepo(o.repo)
		if err != nil {
			return err
		}
		files, err := generate(cat, probs)
		if err != nil {
			return fmt.Errorf("texts %s: %w", mode, err)
		}
		if o.check {
			if stale := texts.StaleFiles(o.repo, files); len(stale) > 0 {
				return fmt.Errorf("texts %s: %s: out of date with assets/texts: run %s", mode, strings.Join(stale, ", "), command)
			}
			for _, f := range files {
				fmt.Fprintf(stdout, "texts %s: %s up to date\n", mode, f.Path)
			}
			return nil
		}
		if err := texts.WriteFiles(o.repo, files); err != nil {
			return fmt.Errorf("texts %s: %w", mode, err)
		}
		for _, f := range files {
			fmt.Fprintf(stdout, "texts %s: %s\n", mode, f.Path)
		}
		return nil
	}
}
