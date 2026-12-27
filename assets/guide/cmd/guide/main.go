// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command guide generates the KoeCode user guide for a target from its single source, and checks the source,
// an app's folder and a written output. See ../../README.md.
//
//	guide generate -target <target> -out <dir> [-source <dir>]
//	guide check [-target <target>] [-out <dir>] [-repo <dir>]
//
// Targets: apple, android, desktop, full (the whole guide, every platform labelled) and motor (full without
// purchase content).
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"koecode.ai/guide"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = `usage:
  guide generate -target <target> -out <dir> [-source <dir>] [-repo <dir>]
      Writes the target's guide (guide-index.json and guide-<page>.<lang>.md) in dir, removing what was there.
  guide check [-target <target>] [-out <dir>] [-repo <dir>]
      Checks every rule of the source. With an app target (apple, android, desktop), also the app's folder
      (no guide page or index outside its build folders) and its version history (guide= links, amounts,
      web addresses, purchase content). With -out, compares a written output with what the source generates.

targets: %s
`

// errUsage marks a mistake in the arguments: exit status 2.
var errUsage = errors.New("usage")

// run runs the command and returns its exit status: 0 when it worked, 1 when the guide breaks a rule or a
// file cannot be read or written, 2 when the arguments are wrong.
func run(args []string, stdout, stderr io.Writer) int {
	printUsage := func() { fmt.Fprintf(stderr, usage, strings.Join(guide.Targets(), ", ")) }
	if len(args) == 0 {
		printUsage()
		return 2
	}
	var err error
	switch args[0] {
	case "generate":
		err = generate(args[1:], stdout, stderr)
	case "check":
		err = check(args[1:], stdout, stderr)
	case "-h", "-help", "--help", "help":
		printUsage()
		return 0
	default:
		fmt.Fprintf(stderr, "guide: unknown mode %q\n", args[0])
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

// common are the flags of both modes.
type common struct {
	target, out, repo, source string
}

func parseFlags(mode string, args []string, stderr io.Writer, withSource bool) (*common, error) {
	fs := flag.NewFlagSet("guide "+mode, flag.ContinueOnError)
	fs.SetOutput(stderr)
	c := &common{}
	fs.StringVar(&c.target, "target", "", "the target: "+strings.Join(guide.Targets(), ", "))
	fs.StringVar(&c.out, "out", "", "the output folder")
	fs.StringVar(&c.repo, "repo", "", "the root of the repository (default: found from the current folder)")
	if withSource {
		fs.StringVar(&c.source, "source", "", "the source folder (default: assets/guide/source of the repository)")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, err
		}
		return nil, errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "guide %s: unexpected argument %q\n", mode, fs.Arg(0))
		return nil, errUsage
	}
	if c.target != "" {
		if _, ok := guide.LookupTarget(c.target); !ok {
			fmt.Fprintf(stderr, "guide %s: unknown target %q\n", mode, c.target)
			return nil, errUsage
		}
	}
	return c, nil
}

// resolveRepo finds the root of the repository when -repo is not given.
func (c *common) resolveRepo() error {
	if c.repo != "" {
		return nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	c.repo, err = guide.FindRepo(wd)
	return err
}

func generate(args []string, stdout, stderr io.Writer) error {
	c, err := parseFlags("generate", args, stderr, true)
	if err != nil {
		return err
	}
	if c.target == "" || c.out == "" {
		fmt.Fprintln(stderr, "guide generate: -target and -out are required")
		return errUsage
	}
	if c.source == "" {
		if err := c.resolveRepo(); err != nil {
			return err
		}
		c.source = filepath.Join(c.repo, filepath.FromSlash(guide.SourceDir))
	}
	src, err := guide.Load(os.DirFS(c.source))
	if err != nil {
		return err
	}
	out, err := guide.Generate(src, c.target)
	if err != nil {
		return fmt.Errorf("guide generate: the source in %s breaks the guide's rules:\n%w", c.source, err)
	}
	if err := guide.WriteDir(c.out, out); err != nil {
		return fmt.Errorf("guide generate: writing %s: %w", c.out, err)
	}
	fmt.Fprintf(stdout, "guide: target %s, %d files in %s\n", c.target, len(out), c.out)
	return nil
}

func check(args []string, stdout, stderr io.Writer) error {
	c, err := parseFlags("check", args, stderr, false)
	if err != nil {
		return err
	}
	if c.out != "" && c.target == "" {
		fmt.Fprintln(stderr, "guide check: -out needs -target")
		return errUsage
	}
	if err := c.resolveRepo(); err != nil {
		return err
	}
	src, err := guide.Load(os.DirFS(filepath.Join(c.repo, filepath.FromSlash(guide.SourceDir))))
	if err != nil {
		return err
	}
	problems := guide.Validate(src, guide.Options{Assets: filepath.Join(c.repo, filepath.FromSlash(guide.AssetCatalog))})
	if len(problems) == 0 && c.target != "" {
		out, err := guide.Generate(src, c.target)
		if err != nil {
			return err
		}
		if guide.AppTree(c.target) != "" {
			tree, err := guide.CheckTree(c.repo, c.target)
			if err != nil {
				return err
			}
			news, err := guide.CheckWhatsNew(c.repo, c.target, out)
			if err != nil {
				return err
			}
			problems = append(append(problems, tree...), news...)
		}
		if c.out != "" {
			stale, err := guide.CompareDir(c.out, c.target, out)
			if err != nil {
				return err
			}
			problems = append(problems, stale...)
		}
	}
	if len(problems) > 0 {
		msgs := make([]string, len(problems))
		for i, p := range problems {
			msgs[i] = p.String()
		}
		return fmt.Errorf("%s\nguide check: %d problems", strings.Join(msgs, "\n"), len(problems))
	}
	what := "the source"
	if c.target != "" {
		what += ", target " + c.target
	}
	fmt.Fprintf(stdout, "guide check: %s: ok\n", what)
	return nil
}
