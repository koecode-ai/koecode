# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
"""The scripts that sign and check what ships on Windows, with Windows' own commands replaced. Needs pwsh."""
from pathlib import Path
import shutil
import subprocess as sp
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SIGNING = ROOT / "scripts/windows-signing.ps1"
INSTALLER = ROOT / "desktop/scripts/check-windows-installer.ps1"

# A file's content says how it is signed. Functions win over the commands of the same name.
STAND_INS = r"""
function Get-AuthenticodeSignature($LiteralPath) {
    $text = Get-Content -Raw -LiteralPath $LiteralPath
    $subject = if ($text -match 'other') { 'CN=Think Big Labs, O=Somebody Else' }
        elseif ($text -match 'microsoft') { 'CN=Microsoft Corporation, O=Microsoft Corporation, L=Redmond, S=Washington, C=US' }
        else { 'CN=THINK BIG LABS S.L., O=THINK BIG LABS S.L., L=Madrid, C=ES' }
    $certificate = [pscustomobject]@{ Subject = $subject }
    $certificate | Add-Member ScriptMethod GetNameInfo { $this.Subject -replace '^CN=([^,]+),.*', '$1' }
    [pscustomobject]@{
        Status = if ($text -match 'unsigned') { 'NotSigned' } else { 'Valid' }
        StatusMessage = 'as the file says'
        SignerCertificate = $certificate
        TimeStamperCertificate = if ($text -match 'untimed') { $null } else { 'yes' }
    }
}
function signtool { Write-Output "signtool $args"; $global:LASTEXITCODE = [int]$env:SIGNTOOL_EXIT }
function 7z { Copy-Item -Recurse $env:CARRIED ($args[2] -replace '^-o'); $global:LASTEXITCODE = 0 }
function Start-Process($FilePath, $ArgumentList, [switch]$Wait, [switch]$PassThru) {
    Copy-Item -Recurse $env:LEFT ($ArgumentList -replace '^/S /D=')
    [pscustomobject]@{ ExitCode = 0 }
}
"""


@unittest.skipUnless(shutil.which("pwsh"), "needs PowerShell")
class WindowsSigningTest(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)

    def file(self, name, content="signed"):
        path = self.root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(content)
        return path

    def pwsh(self, script, *args, **env):
        call = " ".join("'" + str(a) + "'" for a in (script, *args))
        found = sp.run(["pwsh", "-NoProfile", "-Command", STAND_INS + "& " + call], text=True,
                       stdout=sp.PIPE, stderr=sp.STDOUT,
                       env={"PATH": "/usr/bin:/bin:" + str(Path(shutil.which("pwsh")).parent), "HOME": str(self.root),
                            "TMPDIR": str(self.root / "tmp"), "NO_COLOR": "1", **env})
        return found.returncode, found.stdout

    def test_one_bad_signature_fails_and_is_named(self):
        good = self.file("good.exe")
        self.assertEqual(self.pwsh(SIGNING, "verify", good, good)[0], 0)
        for content, reason in (("unsigned", "NotSigned"), ("other", "signed by"), ("untimed", "no timestamp")):
            with self.subTest(content):
                status, output = self.pwsh(SIGNING, "verify", self.file("bad.dll", content), good)
                self.assertEqual(status, 1)
                self.assertRegex(output, f"::error::.*bad.dll: .*{reason}")
        for files in ((), (self.root / "missing.exe",)):
            self.assertEqual(self.pwsh(SIGNING, "verify", *files)[0], 1)

    def test_signing_timestamps_and_fails_with_signtool(self):
        env = dict(KOECODE_SIGN_DLIB="client.dll", KOECODE_SIGN_METADATA="metadata.json")
        status, output = self.pwsh(SIGNING, "sign", "a.exe", "b c.exe", **env)
        self.assertEqual(status, 0, output)
        for part in ("/tr http://timestamp.acs.microsoft.com /td SHA256", "/dlib client.dll /dmdf metadata.json a.exe b c.exe"):
            self.assertIn(part, output)
        self.assertEqual(self.pwsh(SIGNING, "sign", "a.exe", SIGNTOOL_EXIT="1", **env)[0], 1)
        self.assertEqual(self.pwsh(SIGNING, "sign", "a.exe")[0], 1, "without setup")

    def test_an_installer_is_checked_with_all_it_carries_and_leaves(self):
        carried = ("$PLUGINSDIR/System.dll", "koecode.exe")
        console = ("conpty.dll", "OpenConsole.exe")  # Microsoft's own, with its signature
        left = ("koecode-desktop.exe", "koecode.exe", "uninstall.exe", *console)

        def check(bad=None, missing=None, content="unsigned"):
            for folder, names in (("carried", carried), ("left", left)):
                shutil.rmtree(self.root / folder, ignore_errors=True)
                for name in names:
                    if name != missing:
                        self.file(f"{folder}/{name}", content if name == bad else "microsoft" if name in console else "signed")
            (self.root / "carried/uninstall.exe").write_text("unsigned")  # 7z's copy, not the real one
            (self.root / "tmp").mkdir(exist_ok=True)
            return self.pwsh(INSTALLER, self.file("setup.exe", "unsigned" if bad == "setup.exe" else "signed"),
                             CARRIED=str(self.root / "carried"), LEFT=str(self.root / "left"))

        status, output = check()
        self.assertEqual(status, 0, output)
        for name in ("setup.exe", *carried, *left):
            with self.subTest(name):
                status, output = check(bad=name)
                self.assertEqual(status, 1, output)
                self.assertRegex(output, "::error::.*" + name.split("/")[-1].replace(".", r"\."))
        for name in console:
            status, output = check(bad=name, content="signed")
            self.assertEqual(status, 1, output)
            self.assertRegex(output, "::error::.*" + name.replace(".", r"\.") + ": expected Microsoft Corporation")
        for name in ("$PLUGINSDIR/System.dll", *left[2:]):
            self.assertEqual(check(missing=name)[0], 1)


if __name__ == "__main__":
    unittest.main()
