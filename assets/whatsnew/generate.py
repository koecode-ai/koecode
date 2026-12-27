"""Generate bundled notes from bilingual Markdown, preserving older releases."""
import argparse
from pathlib import Path
import re

source = Path(__file__).resolve().parent
root = source.parents[1]
targets = {
    "apple": "apple/Shared/Resources/WhatsNew",
    "android": "android/app/src/main/assets/whatsnew",
    "desktop": "desktop/packages/distribution/whatsnew",
}


def outputs():
    for english in sorted(source.glob("[0-9]*.en.md")):
        version = english.name.removesuffix(".en.md")
        for lang in ("en", "es"):
            name = f"{version}.{lang}.md"
            original = (source / name).read_text(encoding="utf-8")
            _, metadata, body = original.split("---\n", 2)
            if f"version: {version}" not in metadata.splitlines():
                raise ValueError(name)
            plain = re.sub(r"^(## .+?) \{#.*\}$", r"\1", body.lstrip(), flags=re.M)
            for platform, directory in targets.items():
                text = original if platform == "apple" else plain
                if platform == "android":
                    text = text.split("\n", 1)[1].lstrip()
                extra = source / f"{platform}-{name}"
                if extra.exists():
                    text += "\n" + extra.read_text(encoding="utf-8")
                yield root / directory / ("whatsnew-" + name), text


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    for path, text in outputs():
        if args.check:
            if not path.exists() or path.read_text(encoding="utf-8") != text:
                raise SystemExit(f"Regenerate {path.relative_to(root)}")
        else:
            path.write_text(text, encoding="utf-8")
