#!/usr/bin/env python3
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
"""Exercise the actual installer and updater with one temporary trust root."""
import functools
import http.server
import os
from pathlib import Path
import subprocess as sp
import sys
import tempfile
import threading
import urllib.request

os.chdir(Path(__file__).resolve().parents[1])
site = Path(sys.argv[1]).resolve()
version = os.environ["KOE_VERSION"]
base, patch = version.rsplit(".", 1)
with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp)
    tool = root / "releasetool"
    sp.run(["go", "build", "-o", tool, "./tools/releasetool"], check=True)
    sp.run([tool, "keygen", "-out", root], check=True, stdout=sp.DEVNULL)
    key = root / "release.key"
    pub = sp.check_output([tool, "pubkey", "-key", key], text=True).strip()
    home = root / "home"
    home.mkdir()
    engine = home / ".local/bin/koecode"
    for tag, folder in [(version, site), (f"{base}.{int(patch)+1}", root / "next")]:
        sp.run(["packaging/publish.sh", "--dry-run", "--test-key", "--key", key,
                "--site", folder, tag], check=True)
        handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(folder))
        with http.server.HTTPServer(("127.0.0.1", 0), handler) as server:
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            url = f"http://127.0.0.1:{server.server_port}"
            env = dict(HOME=str(home), PATH=os.environ["PATH"], KOECODE_INSTALL_BASE=url,
                       KOECODE_INSTALL_PUBKEY=pub, KOECODE_UPDATE_BASE=url)
            try:
                if tag == version:
                    with urllib.request.urlopen(url + "/install.sh") as response:
                        sp.run(["sh", "-s", "--", "--no-service"], env=env,
                               input=response.read(), check=True)
                else:
                    sp.run([engine, "update", "--data-dir", home / "data"], env=env, check=True)
                result = sp.check_output([engine, "version"], env=env, text=True)
                if not result.startswith(f"koecode {tag} "):
                    raise RuntimeError(f"expected {tag}")
                print(f"Verified installed engine {tag}", flush=True)
            finally:
                server.shutdown()
                thread.join()
