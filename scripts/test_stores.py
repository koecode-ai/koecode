# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
"""What reaches Google Play, against a server that answers like it, and App Store Connect, with altool replaced."""
import http.server
import json
import os
from pathlib import Path
import subprocess as sp
import sys
import tempfile
import threading
import unittest

ROOT = Path(__file__).resolve().parents[1]


class GooglePlayTest(unittest.TestCase):
    def upload(self, code=30, tracks=(), refuse=None):
        """Uploads version code 30 to a store that reads `code`: the exit, the output and the calls it got."""
        calls = []

        class Store(http.server.BaseHTTPRequestHandler):
            def answer(self):
                body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
                calls.append((self.command, self.path, self.headers["Authorization"], body))
                name = self.path.split("/edits")[-1]
                answer = {"": {"id": "E"}, "/E/bundles?uploadType=media": {"versionCode": code},
                          "/E/tracks": {"tracks": [{"track": t} for t in tracks]}}.get(name, {})
                self.send_response(403 if refuse and name.startswith(refuse) else 200)
                self.end_headers()
                self.wfile.write(json.dumps(answer).encode())
            do_GET = do_POST = do_PUT = answer

            def log_message(self, *_):
                pass

        with http.server.HTTPServer(("127.0.0.1", 0), Store) as server, tempfile.TemporaryDirectory() as folder:
            threading.Thread(target=server.serve_forever, daemon=True).start()
            bundle = Path(folder) / "KoeCode.aab"
            bundle.write_bytes(b"bundle")
            found = sp.run([sys.executable, ROOT / "android/scripts/upload-play.py", bundle, "30", "3.0.0"], text=True,
                           stdout=sp.PIPE, stderr=sp.STDOUT, env=dict(
                               os.environ, KOECODE_PLAY_TOKEN="a-token", KOECODE_PLAY_API=f"http://127.0.0.1:{server.server_port}"))
            server.shutdown()
        return found, calls

    def test_the_bundle_is_left_as_a_draft_of_the_internal_test(self):
        for tracks, track in (((), "qa"), (("production", "internal"), "internal")):
            with self.subTest(track):
                found, calls = self.upload(tracks=tracks)
                self.assertEqual(found.returncode, 0, found.stdout)
                self.assertNotIn("a-token", found.stdout)
                self.assertEqual({call[2] for call in calls}, {"Bearer a-token"})
                app = "/androidpublisher/v3/applications/ai.koecode.android/edits"
                self.assertEqual([call[:2] for call in calls], [
                    ("POST", app), ("POST", f"/upload{app}/E/bundles?uploadType=media"), ("GET", f"{app}/E/tracks"),
                    ("PUT", f"{app}/E/tracks/{track}"), ("POST", f"{app}/E:commit")])
                self.assertEqual(calls[1][3], b"bundle")
                self.assertEqual(json.loads(calls[3][3]), {"track": track, "releases": [
                    {"name": "3.0.0 (30)", "versionCodes": ["30"], "status": "draft"}]})

    def test_nothing_is_committed_when_something_fails(self):
        for options, reason in ((dict(code=29), "version code 29, not 30"), (dict(refuse="/E/tracks/"), "answered 403 to PUT")):
            with self.subTest(reason):
                found, calls = self.upload(**options)
                self.assertNotEqual(found.returncode, 0)
                self.assertIn(reason, found.stdout)
                self.assertFalse(any(path.endswith(":commit") for _, path, *_ in calls))


class AppStoreTest(unittest.TestCase):
    def upload(self, code=0, **changed):
        """Uploads an app: the exit, the arguments altool got, the key it could read and the folder of that key."""
        with tempfile.TemporaryDirectory() as folder:
            xcrun = Path(folder) / "xcrun"
            xcrun.write_text(f"""#!/bin/bash
printf '%s\\n' "$@" > "{folder}/args"
cp "${{@: -1}}" "{folder}/key"
exit {code}
""")
            xcrun.chmod(0o755)
            environment = dict(KOECODE_NOTARY_KEY_ID="ID", KOECODE_NOTARY_ISSUER_ID="ISSUER", KOECODE_NOTARY_KEY="a-key") | changed
            found = sp.run(["bash", ROOT / "apple/scripts/upload-ios.sh", "KoeCode.ipa"], text=True, stdout=sp.PIPE,
                           stderr=sp.STDOUT, env=environment | {"PATH": f"{folder}:{os.environ['PATH']}"})
            args = Path(folder, "args").read_text().splitlines() if Path(folder, "args").exists() else []
            key = Path(folder, "key").read_text() if args else ""
        return found, args, key

    def test_the_app_is_uploaded_with_a_key_that_does_not_stay(self):
        for code in (0, 1):
            with self.subTest(code):
                found, args, key = self.upload(code)
                self.assertEqual(found.returncode, code, found.stdout)
                self.assertEqual(args[:-1], ["altool", "--upload-package", "KoeCode.ipa", "--api-key", "ID",
                                             "--api-issuer", "ISSUER", "--p8-file-path"])
                self.assertEqual(key, "a-key\n")
                self.assertFalse(Path(args[-1]).exists())
                self.assertNotIn("a-key", found.stdout)

    def test_nothing_is_uploaded_without_credentials(self):
        for name in ("KOECODE_NOTARY_KEY_ID", "KOECODE_NOTARY_ISSUER_ID", "KOECODE_NOTARY_KEY"):
            with self.subTest(name):
                found, args, _ = self.upload(**{name: ""})
                self.assertNotEqual(found.returncode, 0)
                self.assertEqual(args, [])


if __name__ == "__main__":
    unittest.main()
