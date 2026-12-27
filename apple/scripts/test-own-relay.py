#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.

"""Exercise Custom with the loopback testrelay, without installing a root."""
import json
import os
from pathlib import Path
import subprocess
import tempfile


# Same trust boundary as engine/cmd/koecode/serve_relay_test.go. Only this
# disposable test engine sees the httptest certificate used by testrelay.
ROOTS = """//go:build koecode_testapp && koecode_testkey

package main

import (
    "crypto/x509"
    "net/http"
    "net/http/httptest"
    "os"
)

func init() {
    os.Setenv("GODEBUG", "x509usefallbackroots=1")
    srv := httptest.NewTLSServer(http.NotFoundHandler())
    roots := x509.NewCertPool()
    roots.AddCert(srv.Certificate())
    srv.Close()
    x509.SetFallbackRoots(roots)
}
"""


def main():
    app = Path(__file__).resolve().parents[1]
    engine = app.parent / "engine"
    with tempfile.TemporaryDirectory(dir=os.environ["KOECODE_BUILD_DIR"]) as work:
        source = Path(work) / "roots.go"
        source.write_text(ROOTS)
        overlay = Path(work) / "overlay.json"
        target = engine / "cmd/koecode/oracle_roots.go"
        overlay.write_text(json.dumps({"Replace": {str(target): str(source)}}))
        env = dict(os.environ, GOFLAGS=f'-overlay={overlay}', KOE_DAEMON_DIR=str(engine),
                   TEST_RUNNER_KOE_TEST_OWN_RELAY="1",
                   KOE_ORACLE_TESTS="macOSTests/IOSClientScenarios/testConnectionSettingsOverSocketAndPairedDevice")
        env.pop("KOE_ORACLE_BIN_DIR", None)
        with subprocess.Popen(["scripts/engine-scenarios.sh", "3"], cwd=app, env=env,
                              stdout=subprocess.PIPE, text=True) as tests:
            verified = False
            for line in tests.stdout:
                print(line, end="")
                if "settings-test verified custom relay" in line:
                    verified = True
            if tests.wait() or not verified:
                raise SystemExit("Custom relay scenario did not pass")


if __name__ == "__main__":
    main()
