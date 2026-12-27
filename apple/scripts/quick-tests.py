#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
"""Prints the macOSTests suites a change reaches, one `-only-testing:macOSTests/<Suite>` per line, for
scripts/check.sh --quick.

    scripts/quick-tests.py [--root APP_DIR] < changed-files

It reads the changed files on stdin, relative to the repository's root (scripts/changed-files.sh at the root), and
picks the test files of macOSTests/ that the change reaches:
  - a test file that changed (a helper without suites, such as a test double, reaches the files that name it);
  - a test file that names, as a whole word, a Swift file of apple/ that changed: its name without `.swift` (and
    without what follows a `+`: `AppState+Plans.swift` is `AppState`), or a type the file declares (a class,
    struct, enum, protocol or actor; not what it extends).
Their suites are the XCTestCase classes and the Swift Testing structs (after `@Suite`, or named `…Tests`) they
declare. Nothing printed means no suite: the caller builds the tests without running any.
"""

import argparse
import pathlib
import re
import sys

CLASS = re.compile(r"^\s*(?:final\s+)?class\s+(\w+)\s*:\s*XCTestCase\b", re.M)
DECLARED = re.compile(r"^\s*(?:(?:public|internal|fileprivate|private|final|open|indirect)\s+)*"
                      r"(?:class|struct|enum|protocol|actor)\s+(\w+)", re.M)
STRUCT = re.compile(r"^\s*(?:@Suite\b[^\n]*\n\s*)?(?:@\w+[^\n]*\n\s*)*struct\s+(\w+)", re.M)


def suites(text):
    names = CLASS.findall(text)
    for match in STRUCT.finditer(text):
        name = match.group(1)
        if "@Suite" in match.group(0) or name.endswith("Tests"):
            names.append(name)
    return names


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", default=str(pathlib.Path(__file__).resolve().parent.parent))
    root = pathlib.Path(parser.parse_args().root)
    tests_dir = root / "macOSTests"
    tests = {p: p.read_text(encoding="utf-8", errors="replace") for p in sorted(tests_dir.glob("*.swift"))}

    names = set()
    picked = set()
    for line in sys.stdin:
        path = line.strip()
        if not path.startswith("apple/") or not path.endswith(".swift"):
            continue
        file = root / path[len("apple/"):]
        if file.parent == tests_dir and file in tests and suites(tests[file]):
            picked.add(file)
            continue
        names.add(file.stem.split("+")[0])
        if file.exists():
            names.update(DECLARED.findall(file.read_text(encoding="utf-8", errors="replace")))
    if names:
        word = re.compile(r"\b(?:" + "|".join(re.escape(n) for n in sorted(names)) + r")\b")
        picked.update(p for p, text in tests.items() if word.search(text))

    for name in sorted({s for p in picked for s in suites(tests[p])}):
        print(f"-only-testing:macOSTests/{name}")


if __name__ == "__main__":
    main()
