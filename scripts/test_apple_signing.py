# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
"""How a job of GitHub gets ready to sign for Apple, with the system's `security` replaced."""
import base64
from datetime import datetime, timedelta
import io
import os
from pathlib import Path
import plistlib
import shutil
import subprocess as sp
import tarfile
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
# The keychain is a file with what was done to it, and a profile is its property list, unsigned.
SECURITY = r"""#!/bin/bash
echo "$1 ${*: -1}" >> "$HOME/log"
case $1 in
create-keychain) touch "${@: -1}" ;;
delete-keychain) rm "$2" ;;
import) grep -q "a certificate" "$2" && [[ $* == *"-P secret -x "* ]] ;;
list-keychains) [[ $* == *-s* ]] || echo '    "/login.keychain-db"' ;;
find-identity) echo '  1) ABC123 "Apple Distribution: Think Big Labs (TEAM)"' ;;
cms) cat "${@: -1}" ;;
esac
"""


class AppleSigningTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for name in ("scripts/apple-signing.sh", "apple/scripts/publisher-config.py", "apple/Config/ThinkBigLabs.xcconfig"):
            (self.root / name).parent.mkdir(parents=True, exist_ok=True)
            shutil.copy(ROOT / name, self.root / name)
        for name in ("bin", "temp"):
            (self.root / name).mkdir()
        (self.root / "bin/security").write_text(SECURITY)
        (self.root / "bin/security").chmod(0o755)

    def signing(self, *args, profiles=(), **environment):
        archive = io.BytesIO()
        with tarfile.open(fileobj=archive, mode="w:gz") as tar:
            for number, profile in enumerate(profiles):
                data = plistlib.dumps(profile)
                member = tarfile.TarInfo(f"{number}.mobileprovision")
                member.size = len(data)
                tar.addfile(member, io.BytesIO(data))
        environment = {"KOECODE_SIGN_P12": base64.b64encode(b"a certificate").decode(), "KOECODE_SIGN_P12_PASSWORD": "secret",
                       "KOECODE_TEAM_ID": "TEAM", "KOECODE_PROFILES": base64.b64encode(archive.getvalue()).decode() if profiles else "",
                       "RUNNER_TEMP": str(self.root / "temp"), "GITHUB_ENV": str(self.root / "env"), "HOME": str(self.root),
                       "PATH": f"{self.root}/bin:{os.environ['PATH']}"} | environment
        return sp.run(["bash", self.root / "scripts/apple-signing.sh", *args], env=environment, stdout=sp.PIPE,
                      stderr=sp.STDOUT, text=True)

    def profile(self, bundle, uuid, days=30, entitlements={}, **changed):
        return {"UUID": uuid, "TeamIdentifier": ["TEAM"], "ExpirationDate": datetime.now() + timedelta(days=days),
                "Entitlements": {"application-identifier": f"TEAM.{bundle}"} | entitlements} | changed

    def test_an_app_is_signed_with_the_profile_of_each_bundle(self):
        filtering = {"com.apple.developer.usernotifications.filtering": True}
        found = self.signing("setup", "Apple Distribution", profiles=[
            self.profile("ai.koecode.ios", "U-1"), self.profile("ai.koecode.ios.watchkitapp", "U-2", entitlements=filtering)],
            KOECODE_SPARKLE_FEED_URL="https://koecode.ai/appcast.xml", KOECODE_TELEMETRYDECK_APP_ID_IOS="")
        self.assertEqual(found.returncode, 0, found.stdout)
        config = (self.root / "apple/Config/Local.xcconfig").read_text().splitlines()
        for line in ("KOECODE_PROFILE_ai_koecode_ios = U-1", "KOECODE_PROFILE_ai_koecode_ios_watchkitapp = U-2",
                     "KOECODE_NOTIFICATION_FILTERING = YES", "KOECODE_SPARKLE_FEED_URL = https:/$()/koecode.ai/appcast.xml",
                     '#include "ThinkBigLabs.xcconfig"'):
            self.assertIn(line, config)
        self.assertNotIn("KOECODE_TELEMETRYDECK_APP_ID_IOS = ", config)
        options = plistlib.loads((self.root / "temp/export-options.plist").read_bytes())
        self.assertEqual((options["method"], options["signingStyle"], options["teamID"], options["provisioningProfiles"]),
                         ("app-store-connect", "manual", "TEAM", {"ai.koecode.ios": "U-1", "ai.koecode.ios.watchkitapp": "U-2"}))
        installed = self.root / "Library/Developer/Xcode/UserData/Provisioning Profiles"
        self.assertEqual({p.name for p in installed.iterdir()}, {"U-1.mobileprovision", "U-2.mobileprovision"})
        exported = (self.root / "env").read_text()
        for name in ("KOECODE_SIGN_IDENTITY=ABC123", "KOECODE_SIGN_KEYCHAIN=", "KOE_EXPORT_OPTIONS="):
            self.assertIn(name, exported)
        self.assertFalse((self.root / "temp/koecode-release.p12").exists())
        self.assertNotIn("secret", found.stdout)

    def test_the_engine_needs_no_profile(self):
        self.assertEqual(self.signing("setup", "Apple Distribution").returncode, 0)
        self.assertFalse((self.root / "apple/Config/Local.xcconfig").exists())

    def test_what_cannot_sign_stops_the_job_and_cleanup_leaves_nothing(self):
        development = self.profile("a.b", "U", ProvisionedDevices=["x"])
        for what, reason, args, options in (
                ("no certificate", "KOECODE_SIGN_P12 is not set", ["Apple Distribution"], dict(KOECODE_SIGN_P12="")),
                ("another password", "wrong password", ["Apple Distribution"], dict(KOECODE_SIGN_P12_PASSWORD="other")),
                ("another kind", "not a valid «Developer ID Application»", ["Developer ID Application"], {}),
                ("another team", "of team OTHER", ["Apple Distribution"], dict(KOECODE_TEAM_ID="OTHER")),
                ("an expired profile", "expired on", ["Apple Distribution"], dict(profiles=[self.profile("a.b", "U", days=-1)])),
                ("a development profile", "for development", ["Apple Distribution"], dict(profiles=[development])),
                ("two of one bundle", "a second profile for a.b", ["Apple Distribution"], dict(profiles=[self.profile("a.b", "U")] * 2))):
            with self.subTest(what):
                found = self.signing("setup", *args, **options)
                self.assertNotEqual(found.returncode, 0)
                self.assertRegex(found.stdout, f"::error::.*{reason}")
                self.assertEqual(self.signing("cleanup").returncode, 0)
                self.assertEqual(list((self.root / "temp").iterdir()), [])


if __name__ == "__main__":
    unittest.main()
