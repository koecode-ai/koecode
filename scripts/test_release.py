"""Release numbering and generator integration checks."""
import hashlib
import importlib.machinery
import importlib.util
import io
import json
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess as sp
import sys
import tempfile
import unittest
from unittest import mock
import zipfile

from versions import ROOT, check_build, sync, versions


RELEASE_SCRIPT = ROOT / "apple/scripts/release.sh"


def executable(path, text):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("#!/bin/bash\nset -e\n" + text)
    path.chmod(0o755)


def load_release():
    loader = importlib.machinery.SourceFileLoader("release", str(ROOT / "scripts/release"))
    release = importlib.util.module_from_spec(importlib.util.spec_from_loader("release", loader))
    loader.exec_module(release)
    return release


class ReleaseTest(unittest.TestCase):
    def test_patch_is_local_and_generated_settings_are_checked(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            for name in ("android/gradle.properties", "desktop/src-tauri/tauri.conf.json",
                         "desktop/src-tauri/tauri.windows.conf.json",
                         "apple/KoeCode.xcodeproj/project.pbxproj"):
                (root / name).parent.mkdir(parents=True, exist_ok=True)
                shutil.copyfile(ROOT / name, root / name)
            config = json.loads((ROOT / "release.json").read_text())
            before = versions(config)
            for piece in ("mac", "ios", "android", "windows", "linux"):
                config["patch"][piece] += 1
                (root / "release.json").write_text(json.dumps(config))
                with self.assertRaises(ValueError):
                    sync(root=root)
                sync(True, root)
                current, _ = sync(root=root)
                self.assertEqual([k for k in current if before[k] != current[k]], [piece])
                before = current

    def test_store_counter(self):
        for previous in (-1, 120, 121):
            with self.assertRaises(ValueError):
                check_build("120", previous)
        check_build("120", 119)


    @unittest.skipUnless(sys.platform == "darwin", "disk images need macOS")
    def test_disk_image_has_the_app_and_applications(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / "KoeCode.app/Contents").mkdir(parents=True)
            (root / "KoeCode.app/Contents/Info.plist").write_text("x")
            sp.run([ROOT / "apple/scripts/make-dmg.sh", root / "KoeCode.app", root / "KoeCode.dmg"],
                   check=True, stdout=sp.DEVNULL)
            mount = root / "mount"
            mount.mkdir()
            sp.run(["hdiutil", "attach", "-quiet", "-nobrowse", "-readonly", "-mountpoint", mount,
                    root / "KoeCode.dmg"], check=True)
            try:
                self.assertEqual((mount / "Applications").readlink(), Path("/Applications"))
                self.assertTrue((mount / "KoeCode.app/Contents/Info.plist").is_file())
            finally:
                sp.run(["hdiutil", "detach", "-quiet", mount], check=True)

    def built_app(self, root):
        """A Mac app with an extension in an archive, each with its debug symbols."""
        archive = root / "built.xcarchive"
        app = archive / "Products/Applications/KoeCode.app"
        config = json.loads((ROOT / "release.json").read_text())
        source = root / "main.c"
        source.write_text("int main(void) { return 0; }\n")
        for bundle in (app, app / "Contents/PlugIns/Widget.appex"):
            binary = bundle / "Contents/MacOS" / bundle.stem
            binary.parent.mkdir(parents=True)
            sp.run(["clang", "-g", "-c", source, "-o", root / "main.o"], check=True)
            sp.run(["clang", root / "main.o", "-o", binary], check=True)
            sp.run(["dsymutil", binary, "-o", archive / f"dSYMs/{bundle.name}.dSYM"], check=True)
            (bundle / "Contents/Info.plist").write_bytes(plistlib.dumps({
                "CFBundleExecutable": bundle.stem, "CFBundleVersion": str(config["build"]),
                "CFBundleShortVersionString": versions(config)["mac"]}))
        report = json.dumps(dict(version="v" + versions(config)["mac"], build=config["build"]))
        executable(app / "Contents/Helpers/koecode", f"echo '{report}'\n")
        return archive

    def apple_release(self, root, *modes, telemetry="an-id", export={}, **changed):
        """What release.sh leaves for the Mac app, with Xcode, signing and Apple's services replaced."""
        archive, tools, out = self.built_app(root), root / "tools", root / "out"
        executable(tools / "xcodebuild", f"""
if [[ $1 == -showBuildSettings ]]; then echo "    KOECODE_TELEMETRYDECK_APP_ID_MACOS = {telemetry}"; exit; fi
echo "xcodebuild $*" >> "{root}/log"
env | sed -n 's/^KOECODE_NOTARY_/xcodebuild sees &/p' >> "{root}/log"
while (( $# )); do case $1 in
    -archivePath) archive=$2 ;; -exportPath) export=$2 ;;
esac; shift; done
if [[ -n ${{export:-}} ]]; then ditto "$archive/Products/Applications" "$export"
else ditto "{archive}" "$archive"; fi
""")
        executable(tools / "codesign", f'echo "codesign $*" >> "{root}/log"\n')
        executable(tools / "xcrun", f'echo "$*" >> "{root}/log"\n')
        executable(tools / "plutil", 'echo Accepted\n')
        # The image itself has a test of its own.
        executable(tools / "hdiutil", '[[ $1 != create ]] || touch "${@: -1}"\n')
        (root / "export.plist").write_bytes(plistlib.dumps({"destination": "export"} | export))
        env = dict(os.environ, PATH=f"{tools}:{os.environ['PATH']}", KOE_TEAM="T", KOE_EXPORT_OPTIONS=str(root / "export.plist"),
                   KOECODE_NOTARY_PROFILE="p", KOECODE_NOTARY_KEY="k", KOECODE_SIGN_IDENTITY="i") | changed
        config = json.loads((ROOT / "release.json").read_text())
        version, build = versions(config)["mac"], str(config["build"])
        release, cwd = load_release(), os.getcwd()
        out.mkdir()
        try:
            os.chdir(ROOT)
            with mock.patch.dict(os.environ, env), \
                    mock.patch.object(release, "run", lambda *c, **k: sp.run(c, check=True, stdout=sp.DEVNULL, **k)):
                for mode in modes:
                    if mode == "package":
                        release.package(version, out, build)
                    elif mode == "sign":
                        release.sign_one("mac", root / "build", out, version, build)
                    else:
                        folder = root / mode if len(modes) > 1 else out
                        folder.mkdir(exist_ok=True)
                        release.build_one("mac", folder, mode, version, build)
        finally:
            os.chdir(cwd)
        log = (root / "log").read_text() if (root / "log").exists() else ""
        return {p.relative_to(out).as_posix() for p in out.rglob("*") if p.is_file()}, log

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_mac_app_is_notarized_and_keeps_its_symbols(self):
        config = json.loads((ROOT / "release.json").read_text())
        version, build = versions(config)["mac"], config["build"]
        name = f"KoeCode-mac-{version}-{build}-symbols"
        symbols = {f"symbols/{name}.zip", "symbols/mac.json", "mac.json"}
        files = {f"KoeCode-{version}.dmg", f"KoeCode-{version}.zip"}
        for modes, made, submissions in ((["build"], {f"KoeCode-{version}.app.zip"} | symbols, 0),
                                         (["build", "sign"], files | {"mac.json"}, 2),
                                         (["package"], {f"KoeCode-{version}-{build}.dmg"} | symbols, 2)):
            with self.subTest(modes), tempfile.TemporaryDirectory() as folder:
                root = Path(folder)
                found, log = self.apple_release(root, *modes)
                self.assertEqual(found, made)
                self.assertEqual(log.count("notarytool submit"), submissions, "the app and its disk image")
                self.assertEqual(log.count("stapler validate"), submissions)
                self.assertNotIn("xcodebuild sees", log, "what notarizes is not for the code that a build runs")
                self.assertEqual(json.loads((root / "out/mac.json").read_text())["mode"], modes[-1])
                if modes != ["build", "sign"]:
                    sp.run(["ditto", "-x", "-k", root / f"out/symbols/{name}.zip", root / "kept"], check=True)
                    self.assertEqual({p.name for p in (root / "kept" / name / "dSYMs").iterdir()},
                                     {"KoeCode.app.dSYM", "Widget.appex.dSYM"})
                    self.assertTrue((root / "kept" / name / "koecode").is_file())

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_mac_app_is_not_built_without_what_signs_it(self):
        for mode, names in (("build", ("KOE_TEAM", "KOE_EXPORT_OPTIONS")),
                            ("package", ("KOE_TEAM", "KOE_EXPORT_OPTIONS", "KOECODE_SIGN_IDENTITY", "KOECODE_NOTARY_PROFILE"))):
            for name in names:
                with self.subTest(mode, name=name), tempfile.TemporaryDirectory() as folder:
                    with self.assertRaises((ValueError, sp.CalledProcessError)):
                        self.apple_release(Path(folder), mode, **{name: ""})
                    self.assertFalse((Path(folder) / "log").exists(), "it stops before building")

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_what_is_notarized_is_the_app_that_was_built(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            self.apple_release(root, "build", "sign")
            app = next((root / "build").glob("*.app.zip"))
            app.write_bytes(app.read_bytes() + b"x")
            release = load_release()
            with mock.patch.object(release, "run") as run, self.assertRaisesRegex(ValueError, "checksum"):
                config = json.loads((ROOT / "release.json").read_text())
                release.sign_one("mac", root / "build", root / "out", versions(config)["mac"], str(config["build"]))
            run.assert_not_called()

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_mac_app_is_archived_by_hand_only_with_profiles_given(self):
        manual = {"signingStyle": "manual", "signingCertificate": "Developer ID Application"}
        for export, by_hand in ((manual, True), ({}, False)):
            with self.subTest(export), tempfile.TemporaryDirectory() as folder:
                archive = self.apple_release(Path(folder), "build", export=export)[1].splitlines()[0]
                self.assertEqual("CODE_SIGN_STYLE=Manual CODE_SIGN_IDENTITY=Developer ID Application" in archive, by_hand)

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_official_mac_app_needs_its_telemetry_id(self):
        for mode, fails in (("package", True), ("build", True), ("rehearse", False)):
            with self.subTest(mode), tempfile.TemporaryDirectory() as folder:
                root = Path(folder)
                if fails:
                    with self.assertRaises(sp.CalledProcessError):
                        self.apple_release(root, mode, telemetry="")
                    self.assertFalse((root / "log").exists(), "nothing was built")
                else:
                    self.apple_release(root, mode, telemetry="")

    def android_release(self, root, mode, signed=False, **changed):
        """Runs Android's release.sh with Gradle replaced, and the JDK's tools too: what they were called with."""
        log = root / "log"
        executable(root / "android/gradlew", f"""
echo "gradlew $*" >> "{log}"
mkdir -p "$KOECODE_BUILD_DIR/app/outputs/bundle/release"
echo bundle > "$KOECODE_BUILD_DIR/app/outputs/bundle/release/app-release.aab"
""")
        executable(root / "tools/keytool", "")
        executable(root / "tools/jarsigner", f"""
if [[ $* == *-verify* ]]; then
    [[ $(cat "${{@: -1}}") == signed || {int(signed)} == 1 ]] && echo "jar verified." || echo "jar is unsigned."
else
    echo "jarsigner $*" >> "{log}"
    while [[ $1 != -signedjar ]]; do shift; done
    echo signed > "$2"
fi
""")
        (root / "out").mkdir()
        (root / "unsigned.aab").write_text("bundle\n")
        env = dict(os.environ, PATH=f"{root / 'tools'}:{os.environ['PATH']}", KOECODE_UPLOAD_STORE_FILE="store",
                   KOECODE_UPLOAD_STORE_PASSWORD="a-password", KOECODE_UPLOAD_KEY_ALIAS="upload",
                   KOECODE_UPLOAD_KEY_PASSWORD="a-password") | changed
        found = sp.run(["bash", ROOT / "android/scripts/release.sh", "3.0.0", root / "out", mode,
                        root / "unsigned.aab" if mode == "sign" else "1"], cwd=root, env=env, stdout=sp.DEVNULL, stderr=sp.DEVNULL)
        return found.returncode, {p.name for p in (root / "out").iterdir()}, log.read_text() if log.exists() else ""

    def test_android_is_signed_apart_from_gradle(self):
        unsigned, bundle = {"KoeCode-3.0.0.unsigned.aab"}, {"KoeCode-3.0.0.aab"}
        for mode, made, tools in (("build", unsigned, ["gradlew"]), ("sign", bundle, ["jarsigner"]),
                                  ("rehearse", bundle, ["gradlew", "jarsigner"])):
            with self.subTest(mode), tempfile.TemporaryDirectory() as folder:
                code, found, log = self.android_release(Path(folder), mode)
                self.assertEqual((code, found, [line.split()[0] for line in log.splitlines()]), (0, made, tools))
                self.assertNotIn("a-password", log)
                self.assertEqual("-Pkoecode.requireTelemetry=true" in log, mode == "build")
                self.assertEqual("-Pkoecode.signedApart=true" in log, mode != "sign")
        for mode, options in (("build", dict(signed=True)), ("sign", dict(signed=True)), ("sign", dict(KOECODE_UPLOAD_KEY_ALIAS=""))):
            with self.subTest(mode, options=options), tempfile.TemporaryDirectory() as folder:
                code, found, log = self.android_release(Path(folder), mode, **options)
                self.assertNotEqual(code, 0)
                self.assertEqual((found, "jarsigner" in log), (set(), False))

    def test_linux_build_is_official_and_leaves_unsigned_packages(self):
        release = load_release()

        def package(*command, env):
            self.assertEqual((command[-2:], env["KOE_REQUIRE_TELEMETRY"]), (("amd64", "3.0.0"), "1"))
            folder = Path(env["KOECODE_BUILD_DIR"]) / "packages/amd64"
            folder.mkdir(parents=True)
            for name in ("koecode_3.0.0_amd64.deb", "koecode_3.0.0_amd64.AppImage", "other"):
                (folder / name).write_text(name)

        with tempfile.TemporaryDirectory() as folder, mock.patch.object(release, "run", package):
            release.linux("3.0.0", Path(folder), "build")
            self.assertEqual({p.name for p in Path(folder).iterdir()}, {"koecode_3.0.0_amd64.deb", "koecode_3.0.0_amd64.AppImage"})
            with mock.patch.dict(os.environ, TAURI_SIGNING_PRIVATE_KEY="key"), self.assertRaisesRegex(ValueError, "not for a build"):
                release.linux("3.0.0", Path(folder), "build")

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_every_component_of_an_app_needs_its_symbols(self):
        with tempfile.TemporaryDirectory() as folder:
            archive = self.built_app(Path(folder))
            check = [ROOT / "apple/scripts/check-symbols.py", archive / "Products/Applications/KoeCode.app", archive / "dSYMs"]
            self.assertEqual(sp.run(check).returncode, 0)
            shutil.rmtree(archive / "dSYMs/Widget.appex.dSYM")
            found = sp.run(check, stderr=sp.PIPE, text=True)
            self.assertEqual(found.returncode, 1)
            self.assertIn("Widget.appex: no debug symbols for", found.stderr)

    def release(self, output, *args, notes="reviewed"):
        """Runs scripts/release with a build that leaves a disk image and its symbols.

        `notes` is the status of the version's release notes, None for a version without them."""
        resources = output.parent / "resources"
        (resources / "WhatsNew").mkdir(parents=True)
        version = versions(json.loads((ROOT / "release.json").read_text()))["mac"]
        for lang in ("en", "es") if notes else ():
            name = f"WhatsNew/whatsnew-{version}.{lang}.md"
            text = (ROOT / "apple/Shared/Resources" / name).read_text(encoding="utf-8")
            (resources / name).write_text(re.sub(r"(?m)^status: .*$", f"status: {notes}", text), encoding="utf-8")
        release = load_release()

        def run(*command, **_):
            if command[0] == "engine/packaging/notarize.sh":
                return
            self.assertEqual(command[1], "apple/scripts/release.sh")
            out = command[5]
            if command[6] == "notarize":
                (out / f"KoeCode-{version}.dmg").write_text("image")
                (out / f"KoeCode-{version}.zip").write_text("app")
                return
            (out / "symbols").mkdir()
            (out / f"KoeCode-{version}.app.zip").write_text("app")
            (out / "symbols/KoeCode-symbols.zip").write_text("symbols")

        real = sp.check_output
        with mock.patch.object(release, "run", run), \
                mock.patch.object(release.sp, "check_output", lambda c, **k: b"" if c[0] == "git" else real(c, **k)), \
                mock.patch.dict(os.environ, KOE_LAST_BUILD="1", KOECODE_SIGN_IDENTITY="i", WHATSNEW_RESOURCES=str(resources)), \
                mock.patch.object(sys, "argv", ["release", *args, "--out", str(output)]):
            self.addCleanup(os.chdir, os.getcwd())
            release.main()

    def test_symbols_are_kept_apart(self):
        config = json.loads((ROOT / "release.json").read_text())
        version = versions(config)["mac"]
        for action, folder, name in (("build", "mac", f"KoeCode-{version}.app.zip"),
                                     ("package", "package", f"KoeCode-{version}-{config['build']}.dmg")):
            with self.subTest(action), tempfile.TemporaryDirectory() as tmp:
                output = Path(tmp) / "out"
                self.release(output, action, "mac")
                self.assertEqual({p.name for p in (output / folder).iterdir()}, {name, "mac.json"})
                self.assertNotIn("symbols", (output / folder / "mac.json").read_text())
                self.assertEqual({p.name for p in (output / "symbols/mac").iterdir()}, {"KoeCode-symbols.zip", "mac.json"})

    def test_nothing_is_handed_out_with_unfinished_release_notes(self):
        for action in ("build", "package", "publish"):
            for notes in ("draft", None):
                with self.subTest(action, notes=notes), tempfile.TemporaryDirectory() as tmp:
                    output = Path(tmp) / "out"
                    with mock.patch("sys.stderr", io.StringIO()) as errors, self.assertRaises(SystemExit) as stopped:
                        self.release(output, action, "mac", notes=notes)
                    self.assertEqual(stopped.exception.code, 2)
                    self.assertIn("release notes", errors.getvalue())
                    self.assertFalse(output.exists(), "it stops before building")


NAMES = {"engine": ["koecode-linux-amd64", "koecode-linux-arm64", "koecode-darwin-universal",
                    "koecode-windows-amd64.exe", "koecode-windows-arm64.exe"],
         "mac": ["KoeCode-3.0.0.dmg", "KoeCode-3.0.0.zip"], "ios": ["KoeCode-3.0.0.ipa"], "android": ["KoeCode-3.0.0.aab"],
         "linux": ["koecode_3.0.0_amd64.deb", "koecode_3.0.0_amd64.AppImage"], "windows": ["KoeCode_3.0.0_x64-setup.exe"]}
GIT = ["git", "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"]


@unittest.skipUnless((ROOT / "desktop/node_modules/.bin/tauri").exists(), "needs desktop's npm ci")
class PublishTest(unittest.TestCase):
    """A release from what GitHub built, with real signatures of throwaway keys. GitHub, AWS and the engine's
    publish.sh, which has tests of its own, are replaced."""

    @classmethod
    def setUpClass(cls):
        folder = tempfile.TemporaryDirectory()
        cls.addClassCleanup(folder.cleanup)
        cls.keys = Path(folder.name)
        for key in ("right", "wrong"):
            sp.run(["npx", "--no-install", "tauri", "signer", "generate", "--ci", "-p", "secret", "-w", cls.keys / key],
                   cwd=ROOT / "desktop", check=True, stdout=sp.DEVNULL)
        cls.sparkle = json.loads(sp.check_output(["node", "-e", """
            const { generateKeyPairSync, sign } = require("node:crypto");
            const { privateKey, publicKey } = generateKeyPairSync("ed25519");
            console.log(JSON.stringify({ private: privateKey.export({ format: "pem", type: "pkcs8" }),
                public: publicKey.export({ format: "der", type: "spki" }).subarray(12).toString("base64") }))"""]))
        # Sparkle's generate_appcast: signs the archive of the folder.
        (cls.keys / "sparkle.pem").write_text(cls.sparkle["private"])
        executable(cls.keys / "generate_appcast", f"""node -e '
            const [out] = process.argv.slice(-1), fs = require("node:fs"), {{ sign }} = require("node:crypto");
            const signature = sign(null, fs.readFileSync(out + "/KoeCode-3.0.0-30.zip"), fs.readFileSync("{cls.keys}/sparkle.pem")).toString("base64");
            fs.writeFileSync(out + "/appcast.xml", `<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle">
                <channel><item><sparkle:shortVersionString>3.0.0</sparkle:shortVersionString><sparkle:version>30</sparkle:version>
                <enclosure url="${{process.argv[2]}}KoeCode-3.0.0-30.zip" sparkle:edSignature="${{signature}}"/></item></channel></rss>`)' -- "$@"
""")

    def setUp(self):
        self.addCleanup(os.chdir, os.getcwd())
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        self.release = load_release()
        # A checkout at the tag v3.0.0 whose app trusts the right key, with this one's tools.
        tree = self.root / "tree"
        (tree / "desktop/src-tauri").mkdir(parents=True)
        (tree / "apple").mkdir()
        for name in ("desktop/scripts", "desktop/node_modules", "apple/scripts", "engine"):
            (tree / name).symlink_to(ROOT / name)
        (tree / "desktop/src-tauri/tauri.conf.json").write_text(json.dumps(
            {"plugins": {"updater": {"pubkey": (self.keys / "right.pub").read_text()}}}))
        os.chdir(tree)
        sp.run([*GIT, "init", "-q"], check=True)
        self.tag("v2.9.0", 29)
        self.commit = self.tag("v3.0.0", 30)
        self.uploads, self.artifacts, self.jobs = [], {}, []
        for piece in ("mac", "ios", "android", "linux", "windows"):
            self.add(piece)
        for system in ("linux", "darwin", "windows"):
            self.artifact(f"engine-{system}", {n: n.encode() for n in NAMES["engine"] if f"-{system}-" in n})

    def tag(self, name, build):
        Path("release.json").write_text(json.dumps({"build": build}))
        for command in (["add", "release.json"], ["commit", "-q", "--allow-empty", "-m", name], ["tag", name]):
            sp.run([*GIT, *command], check=True)
        return sp.check_output(["git", "rev-parse", "HEAD"], text=True).strip()

    def artifact(self, name, files, run=1, **changed):
        archive = io.BytesIO()
        with zipfile.ZipFile(archive, "w") as z:
            for file, content in files.items():
                z.writestr(file, content)
        data = archive.getvalue()
        number = max(self.artifacts, default=0) + 1
        self.artifacts[number] = data, run, dict(
            id=number, name=f"KoeCode-{name}-3.0.0", expired=False, created_at=f"2026-01-{number:02}",
            digest="sha256:" + hashlib.sha256(data).hexdigest()) | changed

    def add(self, piece, files=None, build="30", mode=None, feed="https://get.koecode.ai/desktop/mac/appcast.xml", **changed):
        """What the workflow leaves of a piece, with its inventory."""
        files = files or {name: name.encode() for name in NAMES[piece]}
        mode = mode or ("sign" if piece in ("mac", "android") else "build")
        if piece == "mac":
            app = io.BytesIO()
            with zipfile.ZipFile(app, "w") as z:
                z.writestr("KoeCode.app/Contents/Info.plist", plistlib.dumps(
                    {"SUPublicEDKey": self.sparkle["public"], "SUFeedURL": feed}))
            files["KoeCode-3.0.0.zip"] = app.getvalue()

        def inventoried(files, mode="build"):
            sums = {name: hashlib.sha256(content).hexdigest() for name, content in files.items()}
            return files | {f"{piece}.json": json.dumps(dict(piece=piece, version="3.0.0", build=build, mode=mode, sha256=sums))}
        self.artifact(piece, files if piece == "windows" else inventoried(files, mode), **changed)
        if piece in ("mac", "ios"):
            self.artifact(f"{piece}-symbols", inventoried({f"{piece}.zip": b"symbols"}), **changed)

    def gh(self, path, **query):
        """GitHub's answers about one good run on v3.0.0, with the facts of self.run_facts changed."""
        if path == "actions/workflows/release.yml/runs":
            facts = dict(path=".github/workflows/release.yml", head_branch="v3.0.0", head_sha=self.commit,
                         event="workflow_dispatch", status="completed", conclusion="success",
                         actor={"login": "ana"}, triggering_actor={"login": "ana"}) | self.run_facts
            return json.dumps({"workflow_runs": [
                facts | dict(id=n, html_url=f"run-{n}", run_started_at=f"2026-01-0{n}") for n in (1, 2)]})
        kind, number, what = path.removeprefix("actions/").split("/")
        if what == "jobs":
            return json.dumps({"total_count": len(self.jobs), "jobs": [
                dict(name=name, conclusion=conclusion, run_attempt=attempt) for name, conclusion, attempt in self.jobs]})
        if kind == "runs":
            return json.dumps({"artifacts": [facts for _, run, facts in self.artifacts.values()
                                             if run == int(number) and facts["name"] == query["name"]]})
        return self.artifacts[int(number)][0]

    run_facts = {}

    def publish(self, *pieces, tag="v3.0.0", answer="v3.0.0", rehearsal=False, fails=None, badly_signed=None, published={},
                run_id=None, tried=None, download=False, **environment):
        """Publishes and returns what was shown. What was uploaded, in order, stays in self.uploads.

        `published` has the versions of the desktop apps' feeds. With `download` it only brings the build."""
        self.uploads, self.checked = [], []
        real, real_output = self.release.run, sp.check_output

        def run(*command, **options):
            if command[0] == "engine/packaging/publish.sh":
                if "--publish" in command:
                    self.uploads.append("engine")
            elif command[0] == "engine/scripts/testapp-check.sh":
                pass
            elif command[0] in ("codesign", "xcrun"):
                self.checked.append((command[2] if command[0] == "xcrun" else command[0], command[-1].name))
                if badly_signed == self.checked[-1]:
                    raise sp.CalledProcessError(3, command[0])
                if command[0] == "codesign":
                    self.assertIn('-R=anchor apple generic and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate '
                                  'leaf[field.1.2.840.113635.100.6.1.13] exists and certificate leaf[subject.OU] = "QS9964F28L"', command)
            elif command[0] == "ditto":
                with zipfile.ZipFile(command[-2]) as z:
                    z.extractall(command[-1])
            elif command[0] == "aws":
                if command[1] == "s3api":
                    self.assertEqual(command[2:6], ("put-object", "--bucket", "bucket", "--key"))
                    self.assertEqual(command[9:11], ("--if-none-match", "*"))
                    self.uploads.append(command[6])
                    return
                if command[4].endswith("appcast.xml"):
                    self.assertEqual(command[5:], ("--cache-control", "max-age=300", "--content-type", "application/xml"))
                if fails and fails in command[4]:
                    raise sp.CalledProcessError(1, "aws")
                site = "s3://web/" if command[4].endswith("/downloads/appcast.xml") else "s3://bucket/"
                self.assertTrue(command[4].startswith(site))
                self.uploads.append(command[4].removeprefix(site))
            else:
                real(*command, **options)

        def output(command, **options):
            if command[0] != "aws":
                return real_output(command, **options)
            path = command[6] if command[1] == "s3api" else command[3].removeprefix("s3://bucket/")
            if path.endswith(".sig"):
                if command[1] == "s3api":
                    return json.dumps([path] if path in published else [])
                return published[path]
            piece = {"desktop/mac/appcast.xml": "mac", "desktop/linux/latest.json": "linux", "desktop/windows/latest.json": "windows"}[path]
            if command[1] == "s3api":
                return json.dumps([path] if piece in published else [])
            if piece == "mac":
                version, build = published[piece].split("+")
                return (f'<rss xmlns:sparkle="http://www.andymatuschak.org/xml-namespaces/sparkle"><channel><item>'
                        f'<sparkle:shortVersionString>{version}</sparkle:shortVersionString>'
                        f'<sparkle:version>{build}</sparkle:version></item></channel></rss>').encode()
            return json.dumps({"version": published[piece]}).encode()

        (self.root / "engine.key").write_text("key")
        environment = dict(
            TAURI_SIGNING_PRIVATE_KEY_PATH=str(self.keys / "right"), TAURI_SIGNING_PRIVATE_KEY_PASSWORD="secret",
            GENERATE_APPCAST=str(self.keys / "generate_appcast"), KOECODE_RELEASE_KEY_FILE=str(self.root / "engine.key"),
            KOECODE_RELEASE_BUCKET="bucket", KOECODE_RELEASE_DISTRIBUTION="E1", DEPLOY_S3_BUCKET="web", AWS_REGION="r"
        ) | environment
        self.output = Path(tempfile.mkdtemp(dir=self.root))
        with mock.patch.object(self.release, "run", run), mock.patch.object(self.release.github_build, "gh", self.gh), \
                mock.patch.object(self.release.sp, "check_output", output), \
                mock.patch.dict(os.environ, environment), mock.patch("builtins.input", side_effect=[answer]), \
                mock.patch("sys.stdout", io.StringIO()) as shown:
            build = pieces or list(NAMES), tag, dict.fromkeys(NAMES, "3.0.0"), "30", self.output
            if download:
                self.release.download(*build, run_id)
            else:
                self.release.publish(*build, rehearsal, run_id, tried)
        return shown.getvalue()

    def test_a_release_is_signed_and_uploaded(self):
        shown = self.publish()
        for text in ("run-1", self.commit[:12], *NAMES["mac"], "crash reports", "run by ana"):
            self.assertIn(text, shown)
        self.assertNotIn(NAMES["ios"][0], shown, "GitHub sends it to its store")
        self.assertEqual(self.uploads, [
            "engine", "desktop/mac/KoeCode-3.0.0-30.dmg", "desktop/mac/KoeCode-3.0.0-30.zip", "desktop/mac/KoeCode.dmg", "desktop/mac/mac.json",
            "desktop/mac/appcast.xml", "downloads/appcast.xml", "desktop/linux/KoeCode-linux-x64.AppImage", "desktop/linux/KoeCode-linux-x64.deb",
            "desktop/linux/koecode_3.0.0-30_amd64.AppImage", "desktop/linux/koecode_3.0.0-30_amd64.AppImage.sig",
            "desktop/linux/koecode_3.0.0-30_amd64.deb", "desktop/linux/koecode_3.0.0-30_amd64.deb.sig", "desktop/linux/linux.json", "desktop/linux/latest.json",
            "desktop/windows/KoeCode-windows-x64.exe", "desktop/windows/KoeCode_3.0.0-30_x64-setup.exe",
            "desktop/windows/KoeCode_3.0.0-30_x64-setup.exe.sig", "desktop/windows/windows.json", "desktop/windows/latest.json"])
        self.assertEqual(self.checked, [
            ("codesign", "koecode-darwin-universal"), ("codesign", "KoeCode.app"), ("codesign", "KoeCode-3.0.0.dmg"),
            ("validate", "KoeCode.app"), ("validate", "KoeCode-3.0.0.dmg")])
        feed = json.loads((self.output / "ready/windows/latest.json").read_text())
        name = "KoeCode_3.0.0-30_x64-setup.exe"
        self.assertEqual(feed["version"], "3.0.0+30")
        self.assertEqual(feed["platforms"]["windows-x86_64"], {
            "url": f"https://get.koecode.ai/desktop/windows/{name}",
            "signature": (self.output / f"ready/windows/{name}.sig").read_text()})

    def test_retry_reuses_a_verified_timestamped_signature(self):
        self.publish("windows")
        name = "KoeCode_3.0.0-30_x64-setup.exe.sig"
        signature = (self.output / "ready/windows" / name).read_bytes()
        path = f"desktop/windows/{name}"
        self.publish("windows", published={path: signature})
        self.assertEqual((self.output / "ready/windows" / name).read_bytes(), signature)
        with self.assertRaises(sp.CalledProcessError):
            self.publish("windows", published={path: b"bad"})
        self.assertEqual(self.uploads, [])

    def test_retry_after_a_partial_mac_upload_requires_identical_files(self):
        out = self.root / "ready"
        out.mkdir()
        (out / "KoeCode-3.0.1-31.zip").write_bytes(b"release")
        (out / "appcast.xml").touch()
        for contents in (b"release", b"different"):
            uploaded = []

            def run(*command):
                if command[1] == "s3api":
                    raise sp.CalledProcessError(1, command)
                if command[3] == "s3://bucket/desktop/mac/KoeCode-3.0.1-31.zip":
                    command[4].write_bytes(contents)
                else:
                    uploaded.append(command[4])

            with self.subTest(contents), mock.patch.object(self.release, "run", run), \
                    mock.patch.dict(os.environ, KOECODE_RELEASE_BUCKET="bucket", DEPLOY_S3_BUCKET=""):
                if contents == b"release":
                    self.release.upload("mac", "3.0.1", None, out)
                    self.assertEqual(uploaded, ["s3://bucket/desktop/mac/appcast.xml"])
                else:
                    with self.assertRaisesRegex(ValueError, "different contents"):
                        self.release.upload("mac", "3.0.1", None, out)
                    self.assertEqual(uploaded, [])

    def test_only_the_bridge_release_needs_the_website(self):
        with mock.patch.object(self.release, "BRIDGE_VERSION", "2.9.0"):
            self.publish("mac", DEPLOY_S3_BUCKET="")
        self.assertEqual(self.uploads[-1], "desktop/mac/appcast.xml")
        self.assertNotIn("downloads/appcast.xml", self.uploads)

    def test_every_app_looks_where_its_updates_are_published(self):
        self.publish()
        served = {("https://koecode.ai/" if name.startswith("downloads/") else "https://get.koecode.ai/") + name
                  for name in self.uploads}
        shared = json.loads((ROOT / "desktop/src-tauri/tauri.conf.json").read_text())["plugins"]["updater"]["endpoints"]
        windows = json.loads((ROOT / "desktop/src-tauri/tauri.windows.conf.json").read_text())["plugins"]["updater"]["endpoints"]
        for piece, endpoints in (("linux", shared), ("windows", windows)):
            with self.subTest(piece):
                self.assertEqual(endpoints, [f"https://get.koecode.ai/desktop/{piece}/latest.json"])
                self.assertLessEqual(set(endpoints), served)
                feed = json.loads((self.output / "ready" / piece / "latest.json").read_text())
                self.assertLessEqual({entry["url"] for entry in feed["platforms"].values()}, served)
                self.assertIn(f"https://get.koecode.ai/desktop/{piece}/KoeCode-{piece}-x64" +
                              (".deb" if piece == "linux" else ".exe"), served)
        # publish refuses a Mac app with another feed. Its button to download the app by hand is in its code.
        self.assertIn("https://get.koecode.ai/desktop/mac/appcast.xml", served)
        self.assertIn("https://koecode.ai/downloads/appcast.xml", served)
        by_hand = {url for file in (ROOT / "apple/macOS").rglob("*.swift")
                   for url in re.findall(r'https://get\.koecode\.ai/desktop/mac/[^"]+', file.read_text())}
        self.assertEqual(by_hand, {"https://get.koecode.ai/desktop/mac/KoeCode.dmg"})
        self.assertLessEqual(by_hand, served)
        # The engine's own publication, whose tests are its own, uploads to the root of the same site.
        self.assertEqual((self.release.SITE, self.release.destination("engine")), ("https://get.koecode.ai/", "."))
        for file, name in (("internal/updater/updater.go", "DefaultBase = "), ("packaging/install.sh", "DEFAULT_BASE="),
                           ("packaging/install.ps1", "$DefaultBase = ")):
            self.assertRegex((ROOT / "engine" / file).read_text(), re.escape(name) + """["']https://get\\.koecode\\.ai["']""")
        # The guide's table has every address, and no other.
        guide = (ROOT / "docs/release.md").read_text().split("## Every public address\n")[1].split("\n## ")[0]
        written = {url for row in guide.splitlines() if row.startswith("| `") for url in re.findall(r"`([^`]+)`", row.split("|")[1])}
        self.assertEqual({url for url in written if "/desktop/" in url or "/downloads/" in url},
                         {url.replace("3.0.0-30", "VERSION-BUILD") for url in served if not url.endswith("/engine")})

    def test_only_the_pieces_asked_for_are_published(self):
        # Nothing else is needed for them: neither its settings nor its build.
        self.artifacts = {n: a for n, a in self.artifacts.items() if "linux" in a[2]["name"]}
        self.publish("linux", GENERATE_APPCAST="", KOECODE_RELEASE_KEY_FILE="")
        self.assertEqual({name.split("/")[0] for name in self.uploads}, {"desktop"})

    def test_what_was_tried_is_what_is_published(self):
        self.publish(download=True, answer=AssertionError, GENERATE_APPCAST="", KOECODE_RELEASE_BUCKET="")
        tried, name = self.output, NAMES["windows"][0]
        self.assertEqual((self.uploads, len(self.checked)), ([], 5))
        self.assertEqual({p.name for p in tried.iterdir()}, {*NAMES, "builds.json"})
        self.assertTrue((tried / "ios/symbols/ios.zip").exists())
        # Then somebody runs the workflow again, on its own or whole.
        for run in (2, 1):
            with self.subTest(run=run):
                self.add("windows", files={name: b"another"}, run=run)
                with self.assertRaisesRegex(ValueError, "builds of KoeCode-windows-3.0.0: say with --from"):
                    self.publish("windows", answer=AssertionError)
                self.assertEqual(self.uploads, [])
                self.publish(tried=tried)
                for piece in ("mac", "linux", "windows"):
                    for file in NAMES[piece]:
                        self.assertEqual((self.output / "ready" / piece / file.replace("3.0.0", "3.0.0-30")).read_bytes(), (tried / piece / file).read_bytes())
                self.publish("windows", download=True)
                self.assertEqual((self.output / "windows" / name).read_bytes(), b"another", "a download brings the last one")
        ids = json.loads((tried / "builds.json").read_text())["artifacts"]
        self.artifacts[ids["KoeCode-windows-3.0.0"]][2]["expired"] = True
        with self.assertRaisesRegex(ValueError, "still has KoeCode-windows"):
            self.publish("windows", tried=tried, answer=AssertionError)
        (tried / "builds.json").write_text(json.dumps({"tag": "v2.9.0", "artifacts": {}}))
        with self.assertRaisesRegex(ValueError, "has the build of v2.9.0"):
            self.publish("linux", tried=tried, answer=AssertionError)

    def test_the_run_chooses_between_two_builds(self):
        self.add("linux", run=2)
        self.publish("linux", run_id=2)
        self.assertIn("desktop/linux/latest.json", self.uploads)

    def test_a_store_that_failed_does_not_spoil_the_build(self):
        self.run_facts = {"conclusion": "failure"}
        good = [("Linux app", "success", 1), ("Engine tests / Linux", "skipped", 1)]
        for jobs, taken in (([*good, ("Google Play", "failure", 1)], True),
                            ([*good, ("Mac app", "failure", 1), ("Mac app", "success", 2), ("Google Play", "failure", 2)], True),
                            ([*good, ("Mac app", "failure", 1)], False),
                            ([*good, ("Mac app", "cancelled", 1), ("Google Play", "failure", 1)], False)):
            with self.subTest(jobs):
                self.jobs = jobs
                if taken:
                    self.publish("linux")
                else:
                    with self.assertRaisesRegex(ValueError, "no successful run"):
                        self.publish("linux")
        workflow = (ROOT / ".github/workflows/release.yml").read_text()
        for job in self.release.STORE_JOBS:
            self.assertIn(f"\n    name: {job}\n", workflow)

    def test_the_engine_comes_from_a_single_run(self):
        self.artifact("engine-linux", {n: b"another" for n in NAMES["engine"] if "-linux-" in n}, run=2)
        # The second run has not the rest.
        with self.assertRaisesRegex(ValueError, "KoeCode-engine-darwin"):
            self.publish("engine", download=True)

    def test_it_says_who_ran_the_build_and_who_ran_it_again(self):
        self.run_facts = {"triggering_actor": {"login": "eva"}}
        self.assertIn("run by ana, and run again by eva", self.publish("linux"))

    def test_a_rehearsal_signs_with_another_key_and_uploads_nothing(self):
        self.run_facts = {"head_branch": "v3.0.0-rehearsal.1"}
        sp.run([*GIT, "tag", "v3.0.0-rehearsal.1"], check=True)
        self.publish(tag="v3.0.0-rehearsal.1", answer=AssertionError, rehearsal=True, TAURI_SIGNING_PRIVATE_KEY_PATH="",
                     GENERATE_APPCAST="", KOECODE_RELEASE_BUCKET="")
        self.assertEqual(self.uploads, [])
        self.assertTrue((self.output / "ready/windows/latest.json").exists())
        self.assertFalse((self.output / "ready/mac/appcast.xml").exists())
        self.assertEqual(len(self.checked), 5, "Apple's signatures are looked at in a rehearsal too")

    def test_nothing_is_published_when_something_does_not_match(self):
        def refused(what, reason, **options):
            with self.subTest(what):
                with self.assertRaisesRegex((ValueError, OSError, sp.CalledProcessError), reason):
                    self.publish(**options)
                self.assertEqual(self.uploads, [])

        for answer in ("yes", "", EOFError):
            refused(f"answer {answer}", "not confirmed", answer=answer)
        refused("another updater key", "verify-signature", TAURI_SIGNING_PRIVATE_KEY_PATH=str(self.keys / "wrong"))
        refused("another password", "signer", TAURI_SIGNING_PRIVATE_KEY_PASSWORD="other")
        refused("a missing setting", "set DEPLOY_S3_BUCKET in", DEPLOY_S3_BUCKET="")
        refused("a tag that is not here", "no tag v3.0.1", tag="v3.0.1", answer="v3.0.1")
        for tag in ("v3.0.0-rehearsal.1", "v3.0.0-Rehearsal.1", "v3.0.0-REHEARSAL"):
            refused(tag, "is a rehearsal", tag=tag, answer=tag)
        for check in (("codesign", "koecode-darwin-universal"), ("codesign", "KoeCode.app"), ("codesign", "KoeCode-3.0.0.dmg"),
                      ("validate", "KoeCode.app"), ("validate", "KoeCode-3.0.0.dmg")):
            refused(f"{check} fails", "returned non-zero", badly_signed=check, answer=AssertionError)
        for piece, version in (("linux", "3.0.0+30"), ("windows", "3.0.0+31"), ("windows", "3.0.10"),
                               ("mac", "3.0.0+30"), ("mac", "3.0.1+1")):
            refused(f"{piece} {version} is out", f"{piece} 3.0.0 build 30 is not newer", published={piece: version})
        for facts in ({"path": ".github/workflows/other.yml"}, {"head_branch": "v3.0.0-rehearsal.1"}, {"head_sha": "0" * 40},
                      {"status": "in_progress"}, {"event": "push"}):
            self.run_facts = facts
            refused(facts, "no successful run on v3.0.0")
        self.run_facts = {}
        good = dict(self.artifacts)
        for what, reason, change in (
                ("another content", "not the file that GitHub recorded", dict(digest="sha256:" + "0" * 64)),
                ("an expired artifact", "still has KoeCode-linux-", dict(expired=True)),
                ("another build", "unexpected build", dict(build="29")),
                ("a build that is a rehearsal", "unexpected build", dict(mode="rehearse")),
                ("another version", "left .*2.9.9", dict(files={"koecode_2.9.9_amd64.deb": b"x"})),
                ("a file more", "left .*other", dict(files={name: b"x" for name in (*NAMES["linux"], "other")})),
                ("a path", "unexpected ../", dict(files={"../koecode_3.0.0_amd64.deb": b"x"}))):
            self.artifacts = {n: a for n, a in good.items() if "KoeCode-linux-" not in a[2]["name"]}
            self.add("linux", **change)
            refused(what, reason)
        self.artifacts = good
        sp.run(["git", "checkout", "-q", "v2.9.0"], check=True)
        self.tag("v2.9.1", 30)
        sp.run(["git", "checkout", "-q", "v3.0.0"], check=True)
        refused("a build number already used", "increase build")
        sp.run(["git", "tag", "-d", "v2.9.1"], check=True, stdout=sp.DEVNULL)
        sp.run([*GIT, "commit", "-q", "--allow-empty", "-m", "later"], check=True)
        refused("another checkout", "is not v3.0.0")

    def test_the_mac_feed_must_be_signed_with_the_key_the_app_trusts(self):
        with mock.patch.dict(self.sparkle, public="A" * 43 + "="):
            self.artifacts = {}
            self.add("mac")
        with self.assertRaises(sp.CalledProcessError):
            self.publish("mac")
        self.assertEqual(self.uploads, [])

    def test_the_mac_app_must_look_for_updates_where_they_are(self):
        self.artifacts = {}
        self.add("mac", feed="https://koecode.ai/downloads/appcast.xml")
        with self.assertRaisesRegex(ValueError, "looks for its updates in https://koecode.ai/downloads/appcast.xml"):
            self.publish("mac", answer=AssertionError)
        self.assertEqual(self.uploads, [])

    def test_same_version_replaces_legacy_and_older_builds(self):
        self.publish("mac", "windows", "linux", published={"mac": "3.0.0+29", "windows": "3.0.0", "linux": "3.0.0+9"})
        for piece in ("windows", "linux"):
            feed = json.loads((self.output / "ready" / piece / "latest.json").read_text())
            self.assertEqual(feed["version"], "3.0.0+30")
            for platform in feed["platforms"].values():
                self.assertIn("3.0.0-30", platform["url"])

    def test_an_older_desktop_app_is_replaced(self):
        self.publish("linux", "windows", published={"linux": "2.10.0", "windows": "2.9.0"})
        self.assertIn("desktop/windows/latest.json", self.uploads)

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_a_test_signature_is_never_ours(self):
        binary = self.root / "koecode-darwin-universal"
        shutil.copy("/usr/bin/true", binary)
        sp.run(["codesign", "--force", "--sign", "-", binary], check=True, stderr=sp.DEVNULL)
        sp.run(["codesign", "--verify", "--strict", binary], check=True)
        with mock.patch.object(self.release, "run", lambda *c: sp.run(c, check=True, stderr=sp.DEVNULL)), \
                self.assertRaises(sp.CalledProcessError):
            self.release.check_apple("engine", "3.0.0", self.root)

    def test_a_version_waits_for_the_stores_while_others_are_tagged(self):
        self.tag("v3.0.1", 30)
        sp.run(["git", "checkout", "-q", "v3.0.0"], check=True)
        self.publish("mac")
        self.assertIn("downloads/appcast.xml", self.uploads)

    def test_a_cut_publication_says_what_is_left(self):
        with self.assertRaisesRegex(ValueError, "(?s)published: engine mac. .*publish linux windows --tag v3.0.0 --run 1$"):
            self.publish(fails="linux-x64.deb", run_id=1)

    def test_a_store_gets_the_build_of_its_version(self):
        self.publish(download=True)
        with mock.patch.object(self.release, "run") as run:
            for piece, script in (("ios", "apple/scripts/upload-ios.sh"), ("android", "android/scripts/upload-play.py")):
                folder, file = self.output / piece, NAMES[piece][0]
                sums = {file: hashlib.sha256((folder / file).read_bytes()).hexdigest()}
                record = dict(version="3.0.0", build="30", mode="sign" if piece == "android" else "build", sha256=sums)
                (folder / f"{piece}.json").write_text(json.dumps(record))
                run.reset_mock()
                self.release.store(piece, "v3.0.0", "3.0.0", "30", folder)
                self.assertEqual((run.call_args.args[1], run.call_args.args[2]), (script, folder / file))
                run.reset_mock()
                for tag, change in (("v3.0.0-Rehearsal.1", {}), ("v3.0.0", dict(build="29")), ("v3.0.0", dict(mode="rehearse")),
                                    ("v3.0.0", dict(sha256={file: "0" * 64}))):
                    (folder / f"{piece}.json").write_text(json.dumps(record | change))
                    with self.subTest(piece, tag=tag, change=change), self.assertRaises(ValueError):
                        self.release.store(piece, tag, "3.0.0", "30", folder)
                run.assert_not_called()


class IosAppTest(unittest.TestCase):
    def ios_app(self, folder, watch=None, extension=None, symbols=(), declared=()):
        """Problems found in an app with a watch app and an extension, the given keys changed."""
        app = Path(folder) / "KoeCode.app"
        shared = {"CFBundleShortVersionString": "3.0.0", "CFBundleVersion": "30001",
                  "CFBundleSupportedPlatforms": ["iPhoneOS"], "MinimumOSVersion": "26.0"}
        for path, own in ((app, {}), (app / "PlugIns/Widget.appex", extension or {}),
                          (app / "Watch/watchOS.app", watch or {})):
            path.mkdir(parents=True, exist_ok=True)
            (path / "Info.plist").write_bytes(plistlib.dumps(shared | own))
        (app / "PrivacyInfo.xcprivacy").write_bytes(plistlib.dumps({"NSPrivacyAccessedAPITypes": [
            {"NSPrivacyAccessedAPIType": "NSPrivacyAccessedAPICategory" + name} for name in declared]}))
        spec = importlib.util.spec_from_file_location("check_ios_app", ROOT / "apple/scripts/check-ios-app.py")
        check = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(check)
        return check.problems(app, lambda bundle: symbols if bundle == app else ())

    def test_every_bundle_of_the_ios_app_has_its_build_number(self):
        with tempfile.TemporaryDirectory() as folder:
            self.assertEqual(self.ios_app(folder), [])
            found = self.ios_app(folder, watch={"CFBundleVersion": "7486"})
            self.assertEqual(found, ["watchOS.app: CFBundleVersion is 7486, the app's is 30001"])

    def test_required_reason_apis_are_declared(self):
        with tempfile.TemporaryDirectory() as folder:
            for symbol, name in (("_fstat", "FileTimestamp"), ("_NSFileModificationDate", "FileTimestamp"),
                                 ("_mach_absolute_time", "SystemBootTime"), ("_statfs", "DiskSpace"),
                                 ("_OBJC_CLASS_$_NSUserDefaults", "UserDefaults")):
                with self.subTest(symbol):
                    self.assertEqual(self.ios_app(folder, symbols=["_printf", symbol], declared=[name]), [])
                    self.assertEqual(self.ios_app(folder, symbols=[symbol]), [
                        f"KoeCode.app: uses {name} APIs that its PrivacyInfo.xcprivacy does not declare"])

    @unittest.skipUnless(sys.platform == "darwin", "Apple tools")
    def test_an_app_for_the_store_asks_for_production_push(self):
        spec = importlib.util.spec_from_file_location("check_ios_app", ROOT / "apple/scripts/check-ios-app.py")
        check = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(check)
        for push in ("production", "development", None):
            with self.subTest(push), tempfile.TemporaryDirectory() as folder:
                app = Path(folder) / "KoeCode.app"
                app.mkdir()
                shutil.copy("/usr/bin/true", app / "KoeCode")
                (app / "Info.plist").write_bytes(plistlib.dumps({"CFBundleExecutable": "KoeCode", "CFBundleIdentifier": "a.b"}))
                (Path(folder) / "e.plist").write_bytes(plistlib.dumps({"aps-environment": push} if push else {"x": True}))
                sp.run(["codesign", "--force", "--sign", "-", "--entitlements", Path(folder) / "e.plist", app], check=True,
                       stderr=sp.DEVNULL)
                self.assertEqual(check.store_problems(app), [] if push == "production" else [
                    f"KoeCode.app: signed for push alerts of «{push}», not production"])

    def test_extensions_run_wherever_the_ios_app_does(self):
        with tempfile.TemporaryDirectory() as folder:
            watch = {"CFBundleSupportedPlatforms": ["WatchOS"], "MinimumOSVersion": "27.0"}
            self.assertEqual(self.ios_app(folder, watch=watch, extension={"MinimumOSVersion": "18.0"}), [])
            self.assertEqual(self.ios_app(folder, extension={"MinimumOSVersion": "26.1"}),
                             ["Widget.appex: needs iOS 26.1, the app 26.0"])


class CommandTest(unittest.TestCase):
    def command(self, *args, tags=()):
        """What scripts/release answers, with those other version tags of this same build."""
        release = load_release()
        with mock.patch.object(sys, "argv", ["release", *args]), mock.patch("sys.stdout", io.StringIO()) as out, \
                mock.patch("sys.stderr", out), mock.patch.object(release, "last_build", return_value=10**9 if tags else 0):
            try:
                release.main()
            except SystemExit as error:
                return error.code, out.getvalue()
        return 0, out.getvalue()

    def setUp(self):
        self.addCleanup(os.chdir, os.getcwd())

    def test_the_stores_have_no_order_here(self):
        for pieces in (["ios"], ["mac", "android"]):
            code, said = self.command("publish", *pieces, "--tag", "v3.0.0")
            self.assertEqual(code, 2)
            self.assertIn("GitHub sends iOS and Android to their stores", said)

    def test_a_build_number_is_checked_before_building(self):
        for pieces, tag, code in ((["ios"], "v3.0.0", 2), (["mac"], "v3.0.0", 2), (["engine"], "v3.0.0", 0),
                                  (["ios"], "v3.0.0-rehearsal.1", 0)):
            with self.subTest(pieces, tag=tag):
                self.assertEqual(self.command("check", *pieces, "--tag", tag, "--json", tags=["v2.9.0"])[0], code)
        self.assertEqual(self.command("check", "ios", "--tag", "v3.0.0")[0], 0)


class GitHubTest(unittest.TestCase):
    def test_every_request_says_its_version_of_the_api(self):
        github_build = load_release().github_build
        with mock.patch.object(github_build.sp, "check_output") as gh:
            github_build.gh("actions/runs")
        self.assertEqual(gh.call_args.args[0][:4], ["gh", "api", "-H", "X-GitHub-Api-Version: 2026-03-10"])


if __name__ == "__main__":
    unittest.main()
