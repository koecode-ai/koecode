#!/usr/bin/env python3
"""Fail when an app or extension of a built app has no debug symbols among the ones kept.

    check-symbols.py PATH/KoeCode.app FOLDER_WITH_DSYMS

A crash report names each binary by its UUID, and only the dSYM with that UUID turns its addresses into lines.
What is in a Frameworks folder comes built by others, who may publish no symbols, so it is kept but not checked.
"""
import plistlib
import subprocess as sp
import sys
from pathlib import Path


def uuids(path):
    """One UUID per architecture of a binary or a dSYM."""
    out = sp.run(["dwarfdump", "--uuid", path], stdout=sp.PIPE, stderr=sp.DEVNULL, text=True).stdout
    return {line.split()[1] for line in out.splitlines() if line.startswith("UUID: ")}


def problems(app, symbols):
    kept = set().union(*(uuids(dsym) for dsym in Path(symbols).rglob("*.dSYM")))
    found = []
    for bundle in [app, *sorted(app.rglob("*.app")), *sorted(app.rglob("*.appex"))]:
        if "Frameworks" in bundle.relative_to(app).parts:
            continue
        contents = bundle / "Contents"
        folder, plist = (contents / "MacOS", contents / "Info.plist") if contents.is_dir() else (bundle, bundle / "Info.plist")
        binary = folder / plistlib.loads(plist.read_bytes())["CFBundleExecutable"]
        own = uuids(binary)
        if not own or own - kept:
            found.append(f"{bundle.name}: no debug symbols for {', '.join(sorted(own - kept)) or binary.name}")
    return found


if __name__ == "__main__":
    found = problems(Path(sys.argv[1]), Path(sys.argv[2]))
    sys.exit("\n".join(found) if found else 0)
