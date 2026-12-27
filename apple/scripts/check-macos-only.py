#!/usr/bin/env python3
"""Fails when the store badges of «Link your phone» reach a target other than the Mac app (../assets/mobile-apps/README.md,
«The badges»).

    scripts/check-macos-only.py [--root APP_DIR]

The App Store Review Guidelines (2.3.10) forbid images of other mobile platforms in an app that goes through App Store
review. The Mac app is distributed outside the App Store and shows the App Store and Google Play badges on its
welcome; the iPhone, iPad and Watch apps, their extensions and their tests never have them, nor the code that names
them. So their files live only in macOS/: the image sets in macOS/Assets.xcassets/StoreBadges/ and the generated
macOS/Generated/MobileApps.swift.

It reads KoeCode.xcodeproj/project.pbxproj for the folders every target is built from (its synchronized folders),
and in every folder of a target other than the Mac app and its tests (Shared/ included, which the iOS app is built
from too) it reports each file whose path or text names Google Play, the badges' image sets (StoreBadges) or their
generated source (MobileApps). Before that it checks that the same rule finds them in macOS/, so that a renamed file
cannot make it pass by matching nothing. Exit code 1 when something matches, 2 on bad usage. It only reads files.
"""

import argparse
import os
import re
import sys

# What only the Mac app may name.
PATTERN = re.compile(r"google[ _-]?play|StoreBadges|MobileApps", re.IGNORECASE)
# The targets that may have them: the Mac app and its tests.
MAC_TARGETS = {"macOS", "macOSTests"}


def target_folders(pbxproj):
    """The synchronized folders of every target, by target name."""
    text = open(pbxproj, encoding="utf-8").read()
    groups = dict(re.findall(r"(\w+) /\* [^*]+ \*/ = \{\s*isa = PBXFileSystemSynchronizedRootGroup;.*?path = ([^;]+);",
                             text, re.S))
    targets = {}
    for body in re.findall(r"isa = PBXNativeTarget;(.*?)\n\t\t\};", text, re.S):
        name = re.search(r"\n\t\t\tname = ([^;]+);", body)
        synced = re.search(r"fileSystemSynchronizedGroups = \((.*?)\);", body, re.S)
        if not name:
            continue
        ids = re.findall(r"(\w+) /\*", synced.group(1)) if synced else []
        targets[name.group(1).strip('"')] = [groups[i].strip('"') for i in ids if i in groups]
    return targets


def matches(folder):
    """Each file under folder whose path or text names what only the Mac may: (path, line number or 0, line)."""
    found = []
    for directory, _, files in os.walk(folder):
        for name in sorted(files):
            path = os.path.join(directory, name)
            if PATTERN.search(path[len(folder):]):
                found.append((path, 0, "(its path)"))
                continue
            try:
                with open(path, encoding="utf-8") as f:
                    for number, line in enumerate(f, 1):
                        if PATTERN.search(line):
                            found.append((path, number, line.strip()))
            except (UnicodeDecodeError, OSError):
                pass  # an image or another binary: its path was checked
    return found


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--root", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."))
    args = parser.parse_args()
    root = os.path.abspath(args.root)
    targets = target_folders(os.path.join(root, "KoeCode.xcodeproj", "project.pbxproj"))
    if "iOS" not in targets or "macOS" not in targets or "Shared" not in targets["iOS"]:
        print(f"check-macos-only: no iOS and macOS targets with their folders in project.pbxproj: {targets}",
              file=sys.stderr)
        return 1
    # The rule must find the Mac's own files: the image sets and the generated Swift.
    mac = {p for folder in targets["macOS"] if folder not in {f for t, fs in targets.items()
                                                              if t not in MAC_TARGETS for f in fs}
           for p, _, _ in matches(os.path.join(root, folder))}
    for expected in ("Assets.xcassets/StoreBadges/", "Generated/MobileApps.swift"):
        if not any(expected in p for p in mac):
            print(f"check-macos-only: the rule finds no {expected} in the macOS target's folders: it would catch "
                  "nothing (the badges moved, or the pattern no longer names them)", file=sys.stderr)
            return 1
    shared = sorted({f for t, fs in targets.items() if t not in MAC_TARGETS for f in fs})
    failed = False
    for folder in shared:
        for path, number, line in matches(os.path.join(root, folder)):
            where = os.path.relpath(path, root) + (f":{number}" if number else "")
            users = ", ".join(sorted(t for t, fs in targets.items() if folder in fs))
            print(f"{where}: {line}  (built into {users})", file=sys.stderr)
            failed = True
    if failed:
        print("check-macos-only: the store badges of «Link your phone» go only into the Mac app (macOS/), never into "
              "a target the App Store reviews", file=sys.stderr)
        return 1
    print(f"the store badges are only in the Mac app; read {', '.join(shared)}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
