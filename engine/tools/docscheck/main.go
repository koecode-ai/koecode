// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Command docscheck checks the engine's public documents against the
// repository and the binary (scripts/docs-check.sh runs it):
//
//   - links: every relative link of the -links files resolves to a file or
//     folder inside the repository, and its #anchor, when it points to a
//     Markdown file, to one of that file's headings (as GitHub makes them);
//   - commands: every `koecode …` command of the -commands files, in code
//     blocks and code spans, names a command and subcommand of the binary
//     (-koecode), and every flag it uses is in that command's --help; every
//     URL of get.koecode.ai is one of the published installers;
//   - internal data: the -public files carry no local path, Apple team ID,
//     AWS resource, CloudFront distribution ID nor plan branch;
//   - process data: the -public files and every file of the repository the
//     -scan git pathspecs name (git ls-files, tracked or new) carry no macOS
//     home path, KoeCode plan number, requirement, user story, development
//     task or root cause id (FR-, US, H, E-, RC- and a number), task id nor
//     email address outside the project's and the test domains.
//     -private adds the terms of a file, for names that cannot be written
//     here. -keys leaves only some kinds of process data to look for in the
//     -scan files, where the rest looks like their data. -allow lets a file or folder carry one kind: path:key, with key
//     local-path, plan, requirement, task, email, private or * (any); an
//     allowance that matches nothing is a problem too.
//
// It prints one line per problem (file:line: what) and exits with 1 when
// there is any.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

func main() {
	root := flag.String("root", ".", "repository root")
	bin := flag.String("koecode", "", "koecode binary whose --help the commands are checked against")
	links := flag.String("links", "", "comma-separated Markdown files whose relative links are checked")
	commands := flag.String("commands", "", "comma-separated Markdown files whose koecode commands and install URLs are checked")
	public := flag.String("public", "", "comma-separated files that must carry no internal data")
	var scan []string
	flag.Func("scan", "a git pathspec of files that must carry no process data (repeatable)", func(s string) error {
		scan = append(scan, s)
		return nil
	})
	keys := flag.String("keys", "", "comma-separated kinds of process data the -scan files are checked for (default: all)")
	allow := flag.String("allow", "", "comma-separated path:key exceptions to the internal and process data checks")
	privateFile := flag.String("private", "", "file with more terms no checked file may carry, one per line (a literal, or re:<regular expression>)")
	flag.Parse()

	c := &checker{root: *root, keys: split(*keys)}
	for _, k := range c.keys {
		if !slices.ContainsFunc(processPatterns, func(p pattern) bool { return p.key == k }) {
			fmt.Fprintf(os.Stderr, "docscheck: -keys: unknown kind %q\n", k)
			os.Exit(2)
		}
	}
	var err error
	if c.allow, err = parseAllow(*allow); err != nil {
		fmt.Fprintln(os.Stderr, "docscheck:", err)
		os.Exit(2)
	}
	if *privateFile != "" {
		data, err := os.ReadFile(*privateFile)
		if err == nil {
			c.private, err = parsePrivate(string(data))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "docscheck: -private:", err)
			os.Exit(2)
		}
	}
	if *bin != "" {
		c.help = binaryHelp(*bin)
	}
	for _, f := range split(*links) {
		c.checkLinks(f)
	}
	for _, f := range split(*commands) {
		if c.help == nil {
			fmt.Fprintln(os.Stderr, "docscheck: -commands needs -koecode")
			os.Exit(2)
		}
		c.checkCommands(f)
		c.checkInstallURLs(f)
	}
	isPublic := map[string]bool{}
	for _, f := range split(*public) {
		isPublic[filepath.Clean(f)] = true
		c.checkInternal(f)
	}
	if len(scan) > 0 {
		files, err := scanned(*root, scan)
		if err != nil {
			fmt.Fprintln(os.Stderr, "docscheck:", err)
			os.Exit(2)
		}
		for _, f := range files {
			if !isPublic[filepath.Clean(f)] {
				c.checkScanned(f)
			}
		}
	}
	c.checkAllowances()
	for _, p := range c.problems {
		fmt.Println(p)
	}
	fmt.Printf("docscheck: %d links, %d commands, %d install URLs, %d public files, %d scanned files checked; %d problems\n",
		c.nLinks, c.nCommands, c.nURLs, c.nPublic, c.nScanned, len(c.problems))
	if len(c.problems) > 0 {
		os.Exit(1)
	}
}

func split(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

type checker struct {
	root     string
	help     func(args ...string) string
	problems []string

	allow   []*allowance
	keys    []string      // the kinds of process data checkScanned looks for (none: all)
	private []privateTerm // the -private file's

	nLinks, nCommands, nURLs, nPublic, nScanned int
	topCommands                                 map[string]bool
	anchors                                     map[string]map[string]bool
}

func (c *checker) fail(file string, line int, format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf("%s:%d: %s", file, line, fmt.Sprintf(format, args...)))
}

func (c *checker) read(file string) []string {
	data, err := os.ReadFile(filepath.Join(c.root, file))
	if err != nil {
		c.fail(file, 0, "cannot read: %v", err)
		return nil
	}
	return strings.Split(string(data), "\n")
}

// --- Markdown -----------------------------------------------------------

// mdLine is a line of a Markdown file with its code marked.
type mdLine struct {
	n      int    // 1-based line number
	text   string // the line
	inCode bool   // inside a fenced code block (fences included)
}

func markdown(lines []string) []mdLine {
	var out []mdLine
	fence := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if fence == "" && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")) {
			fence = t[:3]
			out = append(out, mdLine{i + 1, l, true})
			continue
		}
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			out = append(out, mdLine{i + 1, l, true})
			continue
		}
		out = append(out, mdLine{i + 1, l, false})
	}
	return out
}

var codeSpan = regexp.MustCompile("`+[^`]*`+")

// stripCode removes the code spans of a line of prose.
func stripCode(s string) string { return codeSpan.ReplaceAllString(s, "") }

// codeSpans are the contents of the code spans of a line of prose.
func codeSpans(s string) []string {
	var out []string
	for _, m := range codeSpan.FindAllString(s, -1) {
		out = append(out, strings.Trim(m, "`"))
	}
	return out
}

// inlineLink matches the destination of an inline link, "](dest)", without
// its text: a link whose text wraps onto the next line is still found.
var inlineLink = regexp.MustCompile(`\]\(\s*<?([^)\s>]+)>?(?:\s+"[^"]*")?\s*\)`)
var refLink = regexp.MustCompile(`^\s*\[[^\]]+\]:\s*<?(\S+?)>?(\s|$)`)
var htmlAnchor = regexp.MustCompile(`<a\s+(?:id|name)="([^"]+)"`)

// links are the link destinations of a Markdown file, outside code.
func links(lines []mdLine) []struct {
	n    int
	dest string
} {
	var out []struct {
		n    int
		dest string
	}
	for _, l := range lines {
		if l.inCode {
			continue
		}
		prose := stripCode(l.text)
		for _, m := range inlineLink.FindAllStringSubmatch(prose, -1) {
			out = append(out, struct {
				n    int
				dest string
			}{l.n, m[1]})
		}
		if m := refLink.FindStringSubmatch(prose); m != nil {
			out = append(out, struct {
				n    int
				dest string
			}{l.n, m[1]})
		}
	}
	return out
}

var heading = regexp.MustCompile(`^#{1,6}\s+(.*?)\s*#*\s*$`)
var linkText = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)

// slug is GitHub's anchor of a heading: lower case, letters, digits, "-"
// and "_" kept, spaces made "-", everything else dropped.
func slug(h string) string {
	h = linkText.ReplaceAllString(h, "$1")
	var b strings.Builder
	for _, r := range strings.ToLower(h) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

// anchorsOf are the anchors of a Markdown file: its headings' slugs (a
// repeated one gets -1, -2…) and its <a id|name>.
func anchorsOf(lines []mdLine) map[string]bool {
	out := map[string]bool{}
	seen := map[string]int{}
	for _, l := range lines {
		if l.inCode {
			continue
		}
		for _, m := range htmlAnchor.FindAllStringSubmatch(l.text, -1) {
			out[m[1]] = true
		}
		m := heading.FindStringSubmatch(l.text)
		if m == nil {
			continue
		}
		s := slug(m[1])
		if k := seen[s]; k > 0 {
			out[fmt.Sprintf("%s-%d", s, k)] = true
		} else {
			out[s] = true
		}
		seen[s]++
	}
	return out
}

func (c *checker) anchorsOfFile(file string) map[string]bool {
	if c.anchors == nil {
		c.anchors = map[string]map[string]bool{}
	}
	if a, ok := c.anchors[file]; ok {
		return a
	}
	data, err := os.ReadFile(filepath.Join(c.root, file))
	a := map[string]bool{}
	if err == nil {
		a = anchorsOf(markdown(strings.Split(string(data), "\n")))
	}
	c.anchors[file] = a
	return a
}

var scheme = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)

func (c *checker) checkLinks(file string) {
	lines := markdown(c.read(file))
	for _, l := range links(lines) {
		dest := l.dest
		if scheme.MatchString(dest) {
			continue // http(s), mailto, koecode://…
		}
		c.nLinks++
		rel, frag, _ := strings.Cut(dest, "#")
		// A link is a path with slashes on every system; so is target,
		// as the messages name it.
		target := filepath.ToSlash(file)
		if rel != "" {
			if strings.HasPrefix(rel, "/") {
				c.fail(file, l.n, "link %q is absolute; use a path relative to the file", dest)
				continue
			}
			target = path.Clean(path.Join(path.Dir(target), rel))
			if target == ".." || strings.HasPrefix(target, "../") {
				c.fail(file, l.n, "link %q leaves the repository", dest)
				continue
			}
			st, err := os.Stat(filepath.Join(c.root, target))
			if err != nil {
				c.fail(file, l.n, "link %q: %s does not exist", dest, target)
				continue
			}
			if st.IsDir() {
				if frag != "" {
					c.fail(file, l.n, "link %q: an anchor on a folder", dest)
				}
				continue
			}
		}
		if frag != "" && strings.HasSuffix(strings.ToLower(target), ".md") && !c.anchorsOfFile(target)[frag] {
			c.fail(file, l.n, "link %q: %s has no heading with anchor #%s", dest, target, frag)
		}
	}
}

// --- Commands -----------------------------------------------------------

// binaryHelp runs bin with args and --help in an empty home, in English,
// and returns what it printed (both streams).
func binaryHelp(bin string) func(args ...string) string {
	home, err := os.MkdirTemp("", "docscheck-home-")
	if err != nil {
		panic(err)
	}
	cache := map[string]string{}
	return func(args ...string) string {
		key := strings.Join(args, "\x00")
		if out, ok := cache[key]; ok {
			return out
		}
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{
			"HOME=" + home, "LANG=en_US.UTF-8", "PATH=/usr/bin:/bin",
			"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
			"XDG_STATE_HOME=" + filepath.Join(home, ".local/state"),
			"KOECODE_CLIENT_DIR=" + filepath.Join(home, "client"),
		}
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		cmd.Stdin = strings.NewReader("")
		if err := cmd.Run(); err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				buf.WriteString("\ndocscheck: " + err.Error())
			}
		}
		cache[key] = buf.String()
		return cache[key]
	}
}

// token is a word of a command line.
type token struct {
	text   string
	quoted bool
}

// tokenize splits a shell command line into words, honouring quotes, and
// cuts it at a comment. "|", "&&", "||" and ";" are words of their own.
func tokenize(s string) []token {
	var out []token
	var cur strings.Builder
	quoted, have := false, false
	flush := func() {
		if have {
			out = append(out, token{cur.String(), quoted})
		}
		cur.Reset()
		quoted, have = false, false
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\'' || r == '"':
			end := i + 1
			for end < len(rs) && rs[end] != r {
				end++
			}
			cur.WriteString(string(rs[i+1 : min(end, len(rs))]))
			quoted, have = true, true
			i = end
		case r == '#' && !have:
			flush()
			return out
		case unicode.IsSpace(r):
			flush()
		case r == ';':
			flush()
			out = append(out, token{";", false})
		default:
			cur.WriteRune(r)
			have = true
		}
	}
	flush()
	return out
}

// invocations are the koecode commands of a command line: each simple
// command whose first word is koecode (or a path ending in /koecode), up to
// a separator.
func invocations(line string) [][]token {
	var out [][]token
	var cur []token
	in, start := false, true
	for _, t := range tokenize(line) {
		if !t.quoted && (t.text == "|" || t.text == "&&" || t.text == "||" || t.text == ";") {
			if in {
				out = append(out, cur)
			}
			cur, in, start = nil, false, true
			continue
		}
		if start {
			start = false
			if !t.quoted && (t.text == "koecode" || strings.HasSuffix(t.text, "/koecode")) {
				in = true
				cur = nil
			}
			continue
		}
		if in {
			cur = append(cur, t)
		}
	}
	if in {
		out = append(out, cur)
	}
	return out
}

func (c *checker) commandsOf(file string) []struct {
	n    int
	args []token
	text string
} {
	var out []struct {
		n    int
		args []token
		text string
	}
	for _, l := range markdown(c.read(file)) {
		var sources []string
		if l.inCode {
			t := strings.TrimSpace(l.text)
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				continue
			}
			sources = []string{strings.TrimPrefix(t, "$ ")}
		} else {
			for _, s := range codeSpans(l.text) {
				if strings.HasPrefix(s, "koecode ") {
					sources = append(sources, s)
				}
			}
		}
		for _, s := range sources {
			for _, args := range invocations(s) {
				out = append(out, struct {
					n    int
					args []token
					text string
				}{l.n, args, s})
			}
		}
	}
	return out
}

var commandRow = regexp.MustCompile(`^\s{2}([a-z][a-z0-9-]*)\s`)

func (c *checker) topLevel() map[string]bool {
	if c.topCommands == nil {
		c.topCommands = map[string]bool{}
		for _, l := range strings.Split(c.help("help"), "\n") {
			if m := commandRow.FindStringSubmatch(l); m != nil {
				c.topCommands[m[1]] = true
			}
		}
	}
	return c.topCommands
}

// subcommands are the subcommands a command's help names: the rows of its
// "Commands:" list and every "koecode <cmd> <word>".
func subcommands(cmd, help string) map[string]bool {
	out := map[string]bool{}
	inList := false
	for _, l := range strings.Split(help, "\n") {
		switch {
		case strings.TrimSpace(l) == "Commands:":
			inList = true
		case strings.TrimSpace(l) == "":
			inList = false
		case inList:
			if m := commandRow.FindStringSubmatch(l); m != nil {
				out[m[1]] = true
			}
		}
	}
	re := regexp.MustCompile(`koecode ` + regexp.QuoteMeta(cmd) + ` ([a-z][a-z0-9-]*)`)
	for _, m := range re.FindAllStringSubmatch(help, -1) {
		out[m[1]] = true
	}
	return out
}

func flagName(t string) string {
	name := strings.TrimLeft(t, "-")
	name, _, _ = strings.Cut(name, "=")
	return name
}

func flagRE(name string) *regexp.Regexp {
	return regexp.MustCompile(`(^|[\s\[|(,])--?` + regexp.QuoteMeta(name) + `([\s=\]|),]|$)`)
}

// takesValue: the help shows the flag with a value ("-name string" from
// package flag, "--name <value>" or "--name value" in a usage line).
func takesValue(name, help string) bool {
	re := regexp.MustCompile(`(^|[\s\[|(,])--?` + regexp.QuoteMeta(name) + `[ =](string|int|duration|float|uint|value|<|[a-z]+[:|])`)
	return re.MatchString(help)
}

func isPlaceholder(t token) bool {
	return !t.quoted && (strings.HasPrefix(t.text, "<") || t.text == "…" || t.text == "...")
}

func (c *checker) checkCommands(file string) {
	for _, inv := range c.commandsOf(file) {
		c.nCommands++
		c.checkInvocation(file, inv.n, inv.text, inv.args)
	}
}

func (c *checker) checkInvocation(file string, n int, text string, args []token) {
	if len(args) == 0 {
		return
	}
	first := args[0]
	if strings.HasPrefix(first.text, "-") {
		if name := flagName(first.text); name != "version" && name != "v" && name != "help" && name != "h" {
			c.fail(file, n, "%q: koecode has no top-level flag -%s", text, name)
		}
		return
	}
	top := first.text
	if first.quoted || isPlaceholder(first) || !c.topLevel()[top] {
		c.fail(file, n, "%q: %q is not a command of koecode (koecode help)", text, top)
		return
	}
	helps := c.help(top, "--help")
	if strings.Contains(helps, "unknown command") {
		c.fail(file, n, "%q: koecode %s --help does not know it", text, top)
		return
	}
	subs := subcommands(top, helps)
	sub := ""
	positional := false
	var flags []string
	for i := 1; i < len(args); i++ {
		t := args[i]
		if !t.quoted && strings.HasPrefix(t.text, "-") && len(t.text) > 1 {
			name := flagName(t.text)
			flags = append(flags, name)
			if !strings.Contains(t.text, "=") && takesValue(name, helps) {
				i++
			}
			continue
		}
		if sub != "" || positional {
			continue
		}
		if len(subs) == 0 {
			positional = true
			continue
		}
		if t.quoted || isPlaceholder(t) || !subs[t.text] {
			c.fail(file, n, "%q: %q is not a subcommand of koecode %s", text, t.text, top)
			return
		}
		sub = t.text
		h := c.help(top, sub, "--help")
		if strings.Contains(h, "unknown") {
			c.fail(file, n, "%q: koecode %s %s --help does not know it", text, top, sub)
			return
		}
		helps += "\n" + h
	}
	if len(subs) > 0 && sub == "" && top != "client" {
		c.fail(file, n, "%q: koecode %s needs a subcommand", text, top)
	}
	for _, f := range flags {
		if f == "help" || f == "h" {
			continue
		}
		if !flagRE(f).MatchString(helps) {
			c.fail(file, n, "%q: koecode %s %s has no flag --%s", text, top, sub, f)
		}
	}
}

var getURL = regexp.MustCompile(`https?://get\.koecode\.ai[^\s)'"\x60>\]]*`)

// installBase is the base URL of the installer's template.
func (c *checker) installBase() string {
	data, err := os.ReadFile(filepath.Join(c.root, "packaging/install.sh.in"))
	if err != nil {
		return ""
	}
	m := regexp.MustCompile(`https://get\.koecode\.ai`).Find(data)
	return string(m)
}

func (c *checker) checkInstallURLs(file string) {
	base := c.installBase()
	if base == "" {
		c.fail("packaging/install.sh.in", 0, "no https://get.koecode.ai base URL found")
		return
	}
	allowed := map[string]bool{base: true, base + "/": true, base + "/install.sh": true}
	if _, err := os.Stat(filepath.Join(c.root, "packaging/install.sh")); err != nil {
		c.fail("packaging/install.sh", 0, "the installer is missing")
	}
	sc := bufio.NewScanner(strings.NewReader(strings.Join(c.read(file), "\n")))
	n := 0
	for sc.Scan() {
		n++
		for _, u := range getURL.FindAllString(sc.Text(), -1) {
			c.nURLs++
			u = strings.TrimRight(u, ".,;:")
			if !allowed[u] {
				c.fail(file, n, "%s is not the published installer (%s/install.sh)", u, base)
			}
		}
	}
}

// --- Internal data ------------------------------------------------------

// pattern is a kind of internal data a file must not carry.
type pattern struct {
	key  string // its name in -allow
	what string
	re   *regexp.Regexp
	// not, when set, tells a match that is not that data (the line and the
	// match's bounds).
	not func(line string, at []int) bool
}

// processPatterns are the traces of how the project is run and of the
// people and machines it runs on: every scanned file is checked for them.
var processPatterns = []pattern{
	{key: "local-path", what: "a local macOS path", re: regexp.MustCompile(`/Users/[\w.-]`)},
	{key: "plan", what: "a KoeCode plan number", re: regexp.MustCompile(`(?i)\bplan\s+\d+\b`), not: productPlan},
	{key: "requirement", what: "a requirement or user story id", re: regexp.MustCompile(`\b(?:FR|NFR|SC)-\d+|\bUS\d+\b|\bH\d+-\d+\b|\b(?i:user )?(?i:story|stories) \d+`)},
	{key: "requirement", what: "a development task or root cause id", re: regexp.MustCompile(`(?:^|[^\w.-])(?:E-\d[ab]?|RC-\d+)\b`)},
	{key: "task", what: "a task id", re: regexp.MustCompile(`(?i)\btasks?\s+\(?#?[0-9a-f]{8}\b`), not: notTaskID},
	{key: "email", what: "an email address outside the project's and the test domains", re: email, not: publicEmail},
}

// infraPatterns are the release infrastructure's identifiers and the local
// paths a user guide has no reason to name. Only the -public files are
// checked for them: tests and scripts use /home paths as neutral data, and
// the release guide sets that infrastructure up.
var infraPatterns = []pattern{
	{key: "local-path", what: "a local Linux path", re: regexp.MustCompile(`/home/[a-z][a-z0-9_-]*/`)},
	{key: "plan", what: "a KoeCode plan branch", re: regexp.MustCompile(`\bplan/\d+`)},
	{key: "infra", what: "the Apple team ID", re: regexp.MustCompile(`QS9964F28L`)},
	{key: "infra", what: "an AWS ARN", re: regexp.MustCompile(`arn:aws:`)},
	{key: "infra", what: "what looks like an AWS account ID", re: regexp.MustCompile(`\b[0-9]{12}\b`)},
	{key: "infra", what: "what looks like a CloudFront distribution ID", re: regexp.MustCompile(`\bE[0-9A-Z]{12,13}\b`),
		not: func(line string, at []int) bool { return !strings.ContainsAny(line[at[0]:at[1]], "0123456789") }},
}

// productPlan: "Plan 3 «Login»" and "plan 1 is running" are how the
// product's notices and errors name a user's plan, which the tests check;
// they are not references to one of KoeCode's own.
func productPlan(line string, at []int) bool {
	rest := line[at[1]:]
	return strings.HasPrefix(strings.TrimLeft(rest, " "), "«") || strings.HasPrefix(rest, " is ")
}

// notTaskID: a full UUID after "task" is an id the product prints (the
// tests use made-up ones), and eight letters without a digit are a word.
func notTaskID(line string, at []int) bool {
	if at[1] < len(line) && line[at[1]] == '-' {
		return true
	}
	return !strings.ContainsAny(line[at[0]:at[1]], "0123456789")
}

var email = regexp.MustCompile(`[A-Za-z0-9._%+-]+@([A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,})\b`)

// publicDomains may appear in addresses: the project's and the reserved
// example ones.
var publicDomains = []string{"koecode.ai", "example.com", "example.org", "example.net"}

// publicTLDs are the reserved test domains, and the suffixes of names that
// look like an address and are not one (systemd's user@1000.service, the
// schema's fixtures, rpc@identity.import.json).
var publicTLDs = []string{"invalid", "test", "example", "localhost", "service", "socket", "target", "json", "msgpack"}

func publicEmail(line string, at []int) bool {
	m := email.FindStringSubmatch(line[at[0]:at[1]])
	domain := strings.ToLower(m[1])
	for _, d := range publicDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	tld := domain[strings.LastIndex(domain, ".")+1:]
	for _, t := range publicTLDs {
		if tld == t {
			return true
		}
	}
	return false
}

// privateTerm is one entry of the -private file.
type privateTerm struct {
	re *regexp.Regexp
	// joins are the characters that, next to a match, make it part of a
	// longer name, besides letters and digits. nil: any match counts.
	joins *string
}

// parsePrivate reads the terms that must not appear in any file, one per
// line: a literal or, after "re:", a regular expression, both ignoring case.
// A literal of letters and digits also counts inside a hyphenated name; one
// with punctuation, such as a machine's name, only on its own. Empty lines and those that start with # are skipped.
func parsePrivate(data string) ([]privateTerm, error) {
	var out []privateTerm
	for i, l := range strings.Split(data, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		expr, isRE := strings.CutPrefix(l, "re:")
		var joins *string
		if !isRE {
			expr, joins = regexp.QuoteMeta(l), new("")
			if strings.ContainsFunc(l, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
				joins = new("_-")
			}
		}
		re, err := regexp.Compile("(?i)" + expr)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		out = append(out, privateTerm{re: re, joins: joins})
	}
	if len(out) == 0 {
		return nil, errors.New("no terms")
	}
	return out, nil
}

// private is the first private term in line.
func private(line string, terms []privateTerm) string {
	for _, t := range terms {
		inWord := func(r rune) bool {
			return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(*t.joins, r)
		}
		for _, at := range t.re.FindAllStringIndex(line, -1) {
			before, _ := utf8.DecodeLastRuneInString(line[:at[0]])
			after, _ := utf8.DecodeRuneInString(line[at[1]:])
			if t.joins == nil || !inWord(before) && !inWord(after) {
				return line[at[0]:at[1]]
			}
		}
	}
	return ""
}

// allowance lets a file, or every file under a folder (a path ending in
// "/"), carry the data of one pattern key ("*": any): the product's own
// formats that look like it, and this check's own patterns and tests.
type allowance struct {
	path, key string
	used      bool
}

func parseAllow(s string) ([]*allowance, error) {
	var out []*allowance
	for _, e := range split(s) {
		path, key, ok := strings.Cut(e, ":")
		if !ok || path == "" || key == "" {
			return nil, fmt.Errorf("-allow %q: want path:key", e)
		}
		out = append(out, &allowance{path: path, key: key})
	}
	return out, nil
}

// allowed tells whether file may carry the data of key, and marks the
// allowance that lets it as used.
func (c *checker) allowed(file, key string) bool {
	for _, a := range c.allow {
		if (a.key == key || a.key == "*") && (file == a.path || strings.HasSuffix(a.path, "/") && strings.HasPrefix(file, a.path)) {
			a.used = true
			return true
		}
	}
	return false
}

// checkAllowances reports the allowances no match used: stale ones would
// let the data back in unnoticed.
func (c *checker) checkAllowances() {
	for _, a := range c.allow {
		if !a.used {
			c.fail(a.path, 0, "-allow %s:%s matches nothing; drop it", a.path, a.key)
		}
	}
}

// checkLine reports the matches of patterns, and the private terms, in a
// line of file that no allowance lets it carry.
func (c *checker) checkLine(file string, n int, line string, patterns []pattern) {
	for _, p := range patterns {
		for _, at := range p.re.FindAllStringIndex(line, -1) {
			if p.not != nil && p.not(line, at) {
				continue
			}
			if !c.allowed(file, p.key) {
				c.fail(file, n, "%s (%q)", p.what, line[at[0]:at[1]])
			}
			break
		}
	}
	if w := private(line, c.private); w != "" && !c.allowed(file, "private") {
		c.fail(file, n, "a private name (%q)", w)
	}
}

// checkInternal checks a public document for every pattern.
func (c *checker) checkInternal(file string) {
	c.nPublic++
	for i, l := range c.read(file) {
		c.checkLine(file, i+1, l, infraPatterns)
		c.checkLine(file, i+1, l, processPatterns)
	}
}

// checkScanned checks a file for the process patterns. A binary file is
// skipped.
func (c *checker) checkScanned(file string) {
	data, err := os.ReadFile(filepath.Join(c.root, file))
	if errors.Is(err, os.ErrNotExist) {
		return // deleted from the work tree, not yet from the index
	}
	if err != nil {
		c.fail(file, 0, "cannot read: %v", err)
		return
	}
	if bytes.IndexByte(data[:min(len(data), 8000)], 0) >= 0 {
		return
	}
	c.nScanned++
	patterns := processPatterns
	if len(c.keys) > 0 {
		patterns = slices.DeleteFunc(slices.Clone(patterns), func(p pattern) bool { return !slices.Contains(c.keys, p.key) })
	}
	for i, l := range strings.Split(string(data), "\n") {
		c.checkLine(file, i+1, l, patterns)
	}
}

// scanned are the files of the repository the pathspecs name, tracked or
// new and not ignored, relative to root.
func scanned(root string, pathspecs []string) ([]string, error) {
	args := append([]string{"-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--deduplicate", "--"}, pathspecs...)
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	var files []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}
