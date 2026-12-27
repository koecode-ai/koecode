#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
"""Leave a signed bundle in Google Play as a draft of the internal test, which nobody receives.

    upload-play.py <aab> <version code> <version name>

KOECODE_PLAY_TOKEN is an access token of the androidpublisher scope, never printed. All the changes go in one edit, which
Google applies whole when it is committed or not at all.
https://developers.google.com/android-publisher/edits
"""
import json
import os
from pathlib import Path
import sys
import urllib.error
import urllib.request

API = os.environ.get("KOECODE_PLAY_API", "https://androidpublisher.googleapis.com")
APP = "androidpublisher/v3/applications/ai.koecode.android/edits"
# Google's guide calls the internal test «qa», and its answers have called it both.
INTERNAL = ("qa", "internal")


def call(method, path, body=None, content="application/json"):
    data = body if body is None or isinstance(body, bytes) else json.dumps(body).encode()
    request = urllib.request.Request(f"{API}/{path}", data=data, method=method, headers={
        "Authorization": f"Bearer {os.environ['KOECODE_PLAY_TOKEN']}", "Content-Type": content})
    try:
        # A bundle takes Google more than two minutes to process.
        with urllib.request.urlopen(request, timeout=600) as response:
            return json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as error:
        sys.exit(f"::error::Google Play answered {error.code} to {method} {path}: {error.read().decode(errors='replace')}")


def main():
    bundle, code, name = Path(sys.argv[1]), int(sys.argv[2]), sys.argv[3]
    edit = f"{APP}/{call('POST', APP, {})['id']}"
    uploaded = call("POST", f"upload/{edit}/bundles?uploadType=media", bundle.read_bytes(), "application/octet-stream")
    if uploaded["versionCode"] != code:
        sys.exit(f"::error::Google Play read version code {uploaded['versionCode']}, not {code}: nothing was left there")
    tracks = [track["track"] for track in call("GET", f"{edit}/tracks").get("tracks", [])]
    track = next((track for track in tracks if track in INTERNAL), INTERNAL[0])
    call("PUT", f"{edit}/tracks/{track}", {"track": track, "releases": [
        {"name": f"{name} ({code})", "versionCodes": [str(code)], "status": "draft"}]})
    call("POST", f"{edit}:commit")
    print(f"KoeCode {name} ({code}) is a draft of the internal test in Google Play")


if __name__ == "__main__":
    main()
