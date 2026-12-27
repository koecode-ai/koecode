#!/usr/bin/env python3
"""Fails when App Store Connect or iOS would refuse part of a built iPhone app.

    scripts/check-ios-app.py [--store] KoeCode.app

They judge every bundle inside the app (its extensions, the watch app and its widget), so each one is read:
  - it carries the app's own version and build number;
  - its privacy manifest declares each required reason API its executable calls;
  - an extension runs on every iOS the app runs on.

With --store, for an app signed to go there, also that its signature asks for Apple's production push service: with the
development one it is accepted, and no alert ever arrives.
"""
from pathlib import Path
import plistlib
import re
import subprocess as sp
import sys

# https://developer.apple.com/documentation/bundleresources/describing-use-of-required-reason-api
REQUIRED_REASON = {
    "UserDefaults": r"_OBJC_CLASS_\$_NSUserDefaults",
    "FileTimestamp": r"_(f|l)?stat|_fstatat|_NSFile(Creation|Modification)Date"
                     r"|_NSURL(Creation|ContentModification)DateKey",
    "SystemBootTime": r"_mach_absolute_time",
    "DiskSpace": r"_f?stat(v)?fs|_NSFileSystem(Free)?Size|_NSURLVolume(Available|Total)Capacity\w*Key",
}


def info(bundle):
    return plistlib.loads((bundle / "Info.plist").read_bytes())


def imported(bundle):
    return sp.check_output(["nm", "-u", "-j", bundle / info(bundle)["CFBundleExecutable"]], text=True).split()


def undeclared(bundle, symbols):
    manifest = bundle / "PrivacyInfo.xcprivacy"
    entries = plistlib.loads(manifest.read_bytes())["NSPrivacyAccessedAPITypes"] if manifest.exists() else []
    declared = {entry["NSPrivacyAccessedAPIType"] for entry in entries}
    return [name for name, pattern in REQUIRED_REASON.items()
            if "NSPrivacyAccessedAPICategory" + name not in declared
            and any(re.fullmatch(pattern, symbol) for symbol in symbols)]


def number(version):
    return tuple(int(part) for part in version.split("."))


def problems(app, symbols=imported):
    main = info(app)
    found = []
    for bundle in [app, *sorted(p for p in app.rglob("*") if p.suffix in (".app", ".appex"))]:
        plist = info(bundle)
        for key in ("CFBundleShortVersionString", "CFBundleVersion"):
            if plist[key] != main[key]:
                found.append(f"{bundle.name}: {key} is {plist[key]}, the app's is {main[key]}")
        for name in undeclared(bundle, symbols(bundle)):
            found.append(f"{bundle.name}: uses {name} APIs that its PrivacyInfo.xcprivacy does not declare")
        if (plist["CFBundleSupportedPlatforms"] == main["CFBundleSupportedPlatforms"]
                and number(plist["MinimumOSVersion"]) > number(main["MinimumOSVersion"])):
            found.append(f"{bundle.name}: needs iOS {plist['MinimumOSVersion']}, the app {main['MinimumOSVersion']}")
    return found


def store_problems(app):
    signed = sp.run(["codesign", "-d", "--entitlements", "-", "--xml", app], stdout=sp.PIPE, stderr=sp.DEVNULL).stdout
    push = plistlib.loads(signed).get("aps-environment") if signed else None
    return [] if push == "production" else [f"{app.name}: signed for push alerts of «{push}», not production"]


if __name__ == "__main__":
    store = sys.argv[1:2] == ["--store"]
    if len(sys.argv) != 2 + store:
        sys.exit(__doc__)
    app = Path(sys.argv[-1])
    sys.exit("\n".join(problems(app) + (store_problems(app) if store else [])) or 0)
