"""Generate native build settings and reject drift before packaging."""
import json
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
PIECES = ("engine", "mac", "ios", "android", "linux", "windows")


def versions(config):
    series, build, patch = (config[k] for k in ("series", "build", "patch"))
    if not re.fullmatch(r"[1-9][0-9]*\.(0|[1-9][0-9]*)", series):
        raise ValueError("invalid series")
    if type(build) != int or not 1 <= build <= 2100000000:
        raise ValueError("invalid build")
    if set(patch) != set(PIECES) or any(type(p) != int or p < 0 for p in patch.values()):
        raise ValueError("invalid patches")
    return {k: f"{series}.{v}" for k, v in patch.items()}


def sync(write=False, root=ROOT):
    config = json.loads((root / "release.json").read_text())
    v = versions(config)
    build = str(config["build"])

    def update(name, transform):
        path = root / name
        old = path.read_text()
        new = transform(old)
        if old != new:
            if not write:
                raise ValueError(f"{name} differs from release.json; run scripts/release sync")
            path.write_text(new)

    def replace(pattern, value, text):
        result, count = re.subn(pattern, lambda m: m[1] + value, text, flags=re.M)
        if not count:
            raise ValueError(f"missing version setting {pattern}")
        return result

    update("android/gradle.properties", lambda s: replace(r"^(koecode\.versionCode=).*", build,
           replace(r"^(koecode\.versionName=).*", v["android"], s)))
    for piece, suffix in (("linux", ""), ("windows", ".windows")):
        update(f"desktop/src-tauri/tauri{suffix}.conf.json", lambda s:
               replace(r'^(  "version": ")[^"]+', v[piece], s))

    def apple(s):
        def settings(m):
            block = m[0]
            if "MARKETING_VERSION" not in block and "CURRENT_PROJECT_VERSION" not in block:
                return block
            piece = "ios" if re.search(r"SDKROOT = (iphoneos|watchos);", block) else "mac"
            return replace(r"(CURRENT_PROJECT_VERSION = )[^;]+", build,
                           replace(r"(MARKETING_VERSION = )[^;]+", v[piece], block))
        if not re.search(r"MARKETING_VERSION = ", s):
            raise ValueError("missing Apple version")
        return re.sub(r"buildSettings = \{.*?\n\t\t\t\};", settings, s, flags=re.S)
    update("apple/KoeCode.xcodeproj/project.pbxproj", apple)
    return v, build


def check_build(build, previous):
    if previous < 0 or int(build) <= previous:
        raise ValueError("increase build above the last assigned number")


if __name__ == "__main__":
    print("v" + versions(json.loads((ROOT / "release.json").read_text()))["engine"])
