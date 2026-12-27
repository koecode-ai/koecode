#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
"""Configure this checkout to sign the official app with the given certificate and provisioning profiles.

    publisher-config.py <certificate> <folder of profiles> <export options to write>

For a build machine without an Apple account: Xcode signs by hand, with nothing but what it is given. Writes
Config/Local.xcconfig, which must not exist, with the profile of each bundle id and the publisher's settings of the
environment (SETTINGS), and puts the profiles where Xcode looks for them.
"""
from datetime import datetime, timezone
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess as sp
import sys

SETTINGS = ("KOECODE_TELEMETRYDECK_APP_ID_MACOS", "KOECODE_TELEMETRYDECK_APP_ID_IOS",
            "KOECODE_SPARKLE_FEED_URL", "KOECODE_SPARKLE_PUBLIC_KEY")
METHODS = {"Developer ID Application": "developer-id", "Apple Distribution": "app-store-connect"}
INSTALLED = Path("Library/Developer/Xcode/UserData/Provisioning Profiles")
FILTERING = "com.apple.developer.usernotifications.filtering"


def profiles(folder, now):
    """The profile of each bundle id, once they are all for distribution and in date."""
    found = {}
    for path in sorted(p for p in folder.rglob("*") if p.suffix in (".mobileprovision", ".provisionprofile")):
        profile = plistlib.loads(sp.check_output(["security", "cms", "-D", "-i", path]))
        entitlements = profile["Entitlements"]
        identifier = entitlements.get("application-identifier") or entitlements["com.apple.application-identifier"]
        bundle = identifier.split(".", 1)[1]
        if "ProvisionedDevices" in profile or entitlements.get("get-task-allow"):
            raise ValueError(f"{path.name}: a profile for development or for given devices")
        if profile["ExpirationDate"].replace(tzinfo=timezone.utc) <= now:
            raise ValueError(f"{path.name}: expired on {profile['ExpirationDate']:%Y-%m-%d}")
        if bundle in found:
            raise ValueError(f"{path.name}: a second profile for {bundle}")
        found[bundle] = path, profile
    if not found:
        raise ValueError(f"no provisioning profiles in {folder}")
    return found


def xcconfig(found, environment):
    """Local.xcconfig: `//` starts a comment there, and a build setting's name takes no dots."""
    lines = [f"{name} = {environment[name].strip().replace('//', '/$()/')}" for name in SETTINGS if environment.get(name)]
    filtering = any(profile["Entitlements"].get(FILTERING) for _, profile in found.values())
    lines.append(f"KOECODE_NOTIFICATION_FILTERING = {'YES' if filtering else 'NO'}")
    lines += [f"KOECODE_PROFILE_{re.sub('[^A-Za-z0-9]', '_', bundle)} = {profile['UUID']}"
              for bundle, (_, profile) in found.items()]
    lines.append("PROVISIONING_PROFILE_SPECIFIER = $(KOECODE_PROFILE_$(PRODUCT_BUNDLE_IDENTIFIER:c99extidentifier))")
    lines.append('#include "ThinkBigLabs.xcconfig"')
    return "\n".join(lines) + "\n"


def main():
    certificate, folder, export = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3])
    found = profiles(folder, datetime.now(timezone.utc))
    config = Path(__file__).resolve().parents[1] / "Config/Local.xcconfig"
    with config.open("x") as file:
        file.write(xcconfig(found, os.environ))
    installed = Path.home() / INSTALLED
    installed.mkdir(parents=True, exist_ok=True)
    for path, profile in found.values():
        shutil.copyfile(path, installed / (profile["UUID"] + path.suffix))
    export.write_bytes(plistlib.dumps({
        "method": METHODS[certificate], "destination": "export", "signingStyle": "manual",
        "signingCertificate": certificate, "teamID": next(iter(found.values()))[1]["TeamIdentifier"][0],
        "provisioningProfiles": {bundle: profile["UUID"] for bundle, (_, profile) in found.items()},
        "iCloudContainerEnvironment": "Production", "manageAppVersionAndBuildNumber": False}))
    print("signing by hand:", ", ".join(found))


if __name__ == "__main__":
    try:
        main()
    except (KeyError, ValueError, FileExistsError, sp.CalledProcessError) as error:
        sys.exit(f"::error::publisher-config.py: {error}")
