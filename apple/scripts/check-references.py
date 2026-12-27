#!/usr/bin/env python3
"""Fails when a file of apple/ names something that only makes sense inside the team that builds it.

    scripts/check-references.py [--root APP_DIR] [--private FILE]

It reads every file git lists in the folder (tracked, and new ones it does not ignore), skips binaries and the
vendored code in SKIPPED, and reports each line that matches one of PATTERNS once the text ALLOWED permits for
that file is taken out of it: work-tracking ids (plans, requirements, scenarios, task UUIDs), commits of a history
the public repository does not have, and home folders of real people. COMMENT_PATTERNS (task numbers) and
CODE_COMMENT_PATTERNS («(#N)») only look at the comment part of a line, so test data such as a notification's
«Task #2 “Sink”» stays legal. Comments must explain the code without them.

Names that must not be written down in a public repository (people, customers, signing and bundle ids) cannot
live here either, so they come from a private list, read when it exists: --private, else $KOECODE_PRIVATE_REFERENCES. One rule per line, fields separated by tabs, `#` starts
a comment:

    deny   <name>   <regular expression>
    allow  <glob>   <regular expression>     the text a file matching <glob> may contain

Exit code 1 when something matches, 2 on bad usage. It only reads files.
"""

import argparse
import fnmatch
import os
import re
import subprocess
import sys

# Written so that the patterns do not match themselves when someone greps the repository for the same text.
PATTERNS = [
    ("home folder", r"/User[s]/"),
    ("plan number", r"(?i)\bplan [0-9]+"),
    ("requirement id", r"\bN?FR-[0-9]"),
    ("success criterion id", r"\bSC-[0-9]"),
    ("user story id", r"\bUS[0-9]+(\.[0-9]+)?\b"),
    ("user story number", r"(?i)\b(story|stories) [0-9]"),
    ("scenario id", r"\bH[0-9]+-[0-9]"),
    # Not «3.0.0-RC-1», a version.
    ("root cause id", r"(?<![\w.-])RC-[0-9]"),
    # Also inside identifiers such as test_A13_04_name, where \b would not see it.
    ("scenario id", r"(?<![A-Za-z0-9])A[0-9]{2}[-_][0-9]{2}(?![0-9])"),
    ("task UUID", r"(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b"),
    # «engine 1a2b3c4», «commit 5d6e7f8», «since 9a0b1c2»: a hash with at least one letter and one digit.
    ("commit hash", r"(?i)\b(commits?|merge|engine|daemon|since|reverting)\s+`?"
                    r"(?=[0-9a-f]{0,39}[a-f])(?=[0-9a-f]{0,39}[0-9])[0-9a-f]{7,40}\b"),
]

# Only matched against comments (see comment_part): in code and test data the same text can be legitimate.
COMMENT_PATTERNS = [
    # «task #2», «task B1», «tasks 1a2b3c4d, 5e6f7a8b».
    ("task number", r"(?i)\btasks? #?[A-Z]?[0-9]+\b"),
    ("task id", r"(?i)\btasks? `?(?=[0-9a-f]{0,7}[0-9])[0-9a-f]{8}\b"),
]

# Only matched against comments in code: docs number their own lists and cite other projects' issues.
CODE_COMMENT_PATTERNS = [
    # «(#3)», «#6's single point»; «owner/repo#12» (an issue of another project) is not one.
    ("tracker number", r"(?<![A-Za-z0-9&/_#-])#[0-9]{1,4}(?![0-9A-Za-z_])"),
]

# Whole lines are prose in these; elsewhere a comment starts at `//`, `/*`, `*` or `#`.
PROSE_SUFFIXES = (".md", ".txt")
HASH_COMMENT_SUFFIXES = (".sh", ".py", ".rb", ".yml", ".yaml", ".toml", ".gitignore")
SLASH_COMMENT = re.compile(r"(?<![:/])//")
HASH_COMMENT = re.compile(r"(?:^|\s)#(?![!#]*[0-9])")

ALLOWED = [
    # Placeholder homes of previews, demo content and tests.
    ("*", r"/User[s]/(demo|dev)\b"),
    # How plans are named in the app.
    ("Shared/Plans/Plan.swift", r'"Plan [0-9]", "Plan [0-9]"'),
    # Fixed ids of the demo content, not random ones.
    ("*", r"(?i)D3E0C0DE-0000-4000-8000-[0-9]{12}"),
    # The GUID of the WebSocket handshake (RFC 6455).
    ("*", r"258EAFA5-E914-47DA-95CA-C5AB0DC85B11"),
]

SKIPPED = [
    "Shared/Monaco/*",       # the vendored Monaco editor
    # The upstream code of the tailcat-swift fork; its VENDORED.md, Package.swift and scripts are ours and checked.
    "third_party/tailcat-swift/Sources/*",
    "third_party/tailcat-swift/Tests/*",
    "third_party/tailcat-swift/Documentation/*",
    "third_party/tailcat-swift/README.md",
    "third_party/tailcat-swift/LICENSE",
    "scripts/check-references.py",
]


def comment_part(rel, line):
    """The part of `line` that is a comment in the language of `rel`, or "" when it has none."""
    if rel.endswith(PROSE_SUFFIXES):
        return line
    if rel.endswith(HASH_COMMENT_SUFFIXES):
        m = HASH_COMMENT.search(line)
        return line[m.start():] if m else ""
    if line.lstrip().startswith(("/*", "*")):
        return line
    m = SLASH_COMMENT.search(line)
    return line[m.start():] if m else ""


def git_files(root):
    out = subprocess.run(
        ["git", "-C", root, "ls-files", "-z", "--cached", "--others", "--exclude-standard"],
        check=True, capture_output=True,
    ).stdout
    return sorted({p for p in out.decode("utf-8").split("\0") if p})


def read_private(path):
    deny, allow = [], []
    with open(path, encoding="utf-8") as f:
        for number, raw in enumerate(f, 1):
            line = raw.rstrip("\n")
            if not line.strip() or line.lstrip().startswith("#"):
                continue
            fields = [x for x in line.split("\t") if x != ""]
            if len(fields) != 3 or fields[0] not in ("deny", "allow"):
                sys.exit(f"check-references: {path}:{number}: expected «deny|allow<TAB>name|glob<TAB>regex»")
            (deny if fields[0] == "deny" else allow).append((fields[1], fields[2]))
    return deny, allow


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    here = os.path.dirname(os.path.abspath(__file__))
    parser.add_argument("--root", default=os.path.dirname(here))
    parser.add_argument("--private")
    args = parser.parse_args()
    root = os.path.abspath(args.root)

    private = args.private or os.environ.get("KOECODE_PRIVATE_REFERENCES")
    if private and not os.path.isfile(private):
        sys.exit(f"check-references: no private list at {private}")

    patterns = list(PATTERNS)
    allowed = list(ALLOWED)
    if private:
        deny, allow = read_private(private)
        patterns += deny
        allowed += allow
    try:
        compiled = [(name, re.compile(rx)) for name, rx in patterns]
        comment_compiled = [(name, re.compile(rx)) for name, rx in COMMENT_PATTERNS]
        code_comment_compiled = [(name, re.compile(rx)) for name, rx in CODE_COMMENT_PATTERNS]
        allowed_compiled = [(glob, re.compile(rx)) for glob, rx in allowed]
    except re.error as e:
        sys.exit(f"check-references: bad regular expression: {e}")

    hits = []
    scanned = 0
    for rel in git_files(root):
        if any(fnmatch.fnmatch(rel, g) for g in SKIPPED):
            continue
        path = os.path.join(root, rel)
        if not os.path.isfile(path):
            continue
        with open(path, "rb") as f:
            data = f.read()
        if b"\0" in data[:8192]:
            continue
        scanned += 1
        text = data.decode("utf-8", errors="replace")
        allow_here = [rx for glob, rx in allowed_compiled if fnmatch.fnmatch(rel, glob)]
        for number, line in enumerate(text.splitlines(), 1):
            for rx in allow_here:
                line = rx.sub("", line)
            for name, rx in compiled:
                if rx.search(line):
                    hits.append(f"{rel}:{number}: {name}: {line.strip()[:160]}")
            comment = comment_part(rel, line)
            in_code = not rel.endswith(PROSE_SUFFIXES)
            for name, rx in comment_compiled + (code_comment_compiled if in_code else []):
                if comment and rx.search(comment):
                    hits.append(f"{rel}:{number}: {name}: {line.strip()[:160]}")

    for hit in hits:
        print(hit, file=sys.stderr)
    source = f"{len(patterns) - len(PATTERNS)} private patterns" if private else "no private list"
    print(f"{scanned} files, {len(patterns) + len(COMMENT_PATTERNS) + len(CODE_COMMENT_PATTERNS)} patterns ({source}), {len(hits)} matches")
    return 1 if hits else 0


if __name__ == "__main__":
    sys.exit(main())
