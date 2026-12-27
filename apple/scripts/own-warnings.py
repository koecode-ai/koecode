#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
"""Lists the compile warnings of this folder's own code in a build, and fails when there are any.

Usage: own-warnings.py --root <apple/> <results.json>

The input is what `xcrun xcresulttool get build-results` prints for the build's result bundle.
A warning is ours when its file is under the root and outside third_party/, and also when the
compiler names no file, as it does for code it generates itself (a synthesized conformance): the
packages' own are not shown. Those of third_party/, the packages and the build system, whose type
is plain "Warning", are counted apart.
"""
import argparse
import json
from pathlib import Path
import sys
from urllib.parse import unquote, urlparse


def location(root, issue):
    """The issue's `path:line:column` when it is ours, None when it is not."""
    if not issue.get("sourceURL"):
        return "(no file)" if issue.get("issueType") != "Warning" else None
    url = urlparse(issue["sourceURL"])
    path = Path(unquote(url.path))
    if url.scheme != "file" or not path.is_relative_to(root) or path.is_relative_to(root / "third_party"):
        return None
    place = dict(field.split("=", 1) for field in url.fragment.split("&") if "=" in field)
    # The result bundle counts lines and columns from 0.
    line = int(place.get("StartingLineNumber", 0)) + 1
    column = int(place.get("StartingColumnNumber", 0)) + 1
    return f"{path.relative_to(root)}:{line}:{column}"


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--root", required=True, type=lambda value: Path(value).resolve())
    parser.add_argument("results", type=Path)
    args = parser.parse_args()
    results = json.loads(args.results.read_text())
    if results.get("status") != "succeeded":
        sys.exit(f"the build did not succeed: {results.get('status')}")
    ours, others = set(), 0
    for issue in results["warnings"]:
        place = location(args.root, issue)
        if place:
            ours.add(f"{place}: {issue['message']}")
        else:
            others += 1
    for line in sorted(ours):
        print(line)
    print(f"{len(ours)} warnings in our code, {others} in others'")
    return 1 if ours else 0


if __name__ == "__main__":
    sys.exit(main())
