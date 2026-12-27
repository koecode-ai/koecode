#!/usr/bin/env python3
"""What's-new files: validate them and turn them into the
Sparkle release notes and the App Store "What's New" text.

    whatsnew.py status   VERSION              missing | draft | reviewed
    whatsnew.py check    VERSION [--allow-draft]
    whatsnew.py sparkle  VERSION [--lang en]  HTML fragment (Mac features)
    whatsnew.py appstore VERSION [--lang es]  plain text (iPad/iPhone features)
    whatsnew.py set-date VERSION YYYY-MM-DD   rewrites `date:` in every language

`check` exits 0 when valid and reviewed, 3 when valid but still a draft, 1 on
errors. The parser mirrors Shared/WhatsNew/WhatsNewRelease.swift: keep them in
step.
"""
import html
import json
import os
import re
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GUIDE_RESOURCES = os.path.join(ROOT, "Shared", "Resources")
# The guide's source (assets/guide/README.md); its index lists every page.
GUIDE_INDEX = os.path.join(ROOT, "..", "assets", "guide", "source", "index.json")
# Set to another folder to validate a draft written outside the repo.
RESOURCES = os.environ.get("WHATSNEW_RESOURCES", GUIDE_RESOURCES)
ASSETS = os.path.join(ROOT, "Shared", "Assets.xcassets")
LANGS = ("es", "en")
PLATFORMS = ("mac", "ipad", "iphone")
KNOWN_KEYS = {"platforms", "image", "symbol", "guide"}
APP_STORE_LIMIT = 4000
SPARKLE_STYLE = "<style>body{font-family:-apple-system,sans-serif;font-size:13px;padding:8px;}</style>"


def path_for(version, lang):
    # Outside the .lproj folders: Xcode does not bundle .md files inside them.
    return os.path.join(RESOURCES, "WhatsNew", f"whatsnew-{version}.{lang}.md")


def attributed(text):
    text = text.strip()
    m = re.match(r"^(.*?)\s*\{([^{}]*)\}$", text)
    if not m:
        return text, {}
    attrs = {}
    for token in m.group(2).split():
        if token.startswith("#"):
            attrs["#"] = token[1:]
        elif "=" in token:
            key, value = token.split("=", 1)
            attrs[key.lower()] = value
        else:
            attrs.setdefault("?", []).append(token)
    return m.group(1).strip(), attrs


def platforms_of(value):
    if value is None:
        return list(PLATFORMS)
    found = [p.strip().lower() for p in value.split(",") if p.strip()]
    return [p for p in PLATFORMS if p in found] or list(PLATFORMS)


def parse(text):
    text = re.sub(r"<!--.*?-->", "", text.replace("\r\n", "\n"), flags=re.S)
    lines = text.split("\n")
    meta = {}
    if lines and lines[0].strip() == "---":
        for i in range(1, len(lines)):
            if lines[i].strip() == "---":
                for line in lines[1:i]:
                    if ":" in line:
                        key, value = line.split(":", 1)
                        meta[key.strip().lower()] = value.strip()
                lines = lines[i + 1:]
                break
    features, items, sections = [], [], []
    heading, body = None, []

    def flush():
        if heading is None:
            return
        title, attrs = heading
        sections.append((title, attrs))
        fid = attrs.get("#", "")
        if fid == "more":
            for line in body:
                s = line.strip()
                if s.startswith("- ") or s.startswith("* "):
                    item_text, item_attrs = attributed(s[2:])
                    if item_text:
                        items.append({"text": item_text, "attrs": item_attrs,
                                      "platforms": platforms_of(item_attrs.get("platforms"))})
        elif fid:
            rest = list(body)
            while rest and not rest[0].strip():
                rest.pop(0)
            summary = []
            while rest and rest[0].strip():
                summary.append(rest.pop(0).strip())
            features.append({
                "id": fid, "title": title, "attrs": attrs,
                "summary": " ".join(summary),
                "details": "\n".join(rest).strip(),
                "platforms": platforms_of(attrs.get("platforms")),
            })

    for line in lines:
        if line.startswith("## "):
            flush()
            heading, body = attributed(line[3:]), []
        elif heading is not None:
            body.append(line)
    flush()
    more_title = next((t for t, a in sections if a.get("#") == "more"), "")
    return {"meta": meta, "features": features, "items": items, "more_title": more_title,
            "untagged": [t for t, a in sections if not a.get("#")]}


def load(version, lang):
    path = path_for(version, lang)
    if not os.path.exists(path):
        return None
    with open(path, encoding="utf-8") as f:
        return parse(f.read())


def status(version):
    docs = [load(version, lang) for lang in LANGS]
    if any(d is None for d in docs):
        return "missing"
    if any(d["meta"].get("status", "").lower() != "reviewed" for d in docs):
        return "draft"
    return "reviewed"


def asset_exists(name):
    for _dirpath, dirnames, _files in os.walk(ASSETS):
        if f"{name}.imageset" in dirnames:
            return True
    return False


def guide_page_exists(page):
    # The source's index, not the Apple target's: `guide check -target apple` checks the target's pages.
    with open(GUIDE_INDEX, encoding="utf-8") as f:
        index = json.load(f)
    return any(p["id"] == page for section in index["sections"] for p in section["pages"])


def check(version):
    errors = []
    docs = {}
    for lang in LANGS:
        doc = load(version, lang)
        if doc is None:
            errors.append(f"{lang}: missing {os.path.relpath(path_for(version, lang), ROOT)}")
            continue
        docs[lang] = doc
        meta = doc["meta"]
        if meta.get("version") != version:
            errors.append(f"{lang}: front matter version is {meta.get('version')!r}, expected {version!r}")
        if not re.fullmatch(r"\d{4}-\d{2}-\d{2}", meta.get("date", "")):
            errors.append(f"{lang}: front matter date must be YYYY-MM-DD")
        if meta.get("status", "").lower() not in ("draft", "reviewed"):
            errors.append(f"{lang}: front matter status must be draft or reviewed")
        if not doc["features"] and not doc["items"]:
            errors.append(f"{lang}: no entries")
        for title in doc["untagged"]:
            errors.append(f"{lang}: section {title!r} has no {{#id}} (use {{#more}} for the minor changes)")
        seen = set()
        for feat in doc["features"]:
            where = f"{lang} #{feat['id']}"
            if feat["id"] in seen:
                errors.append(f"{where}: duplicate id")
            seen.add(feat["id"])
            if not feat["title"]:
                errors.append(f"{where}: empty title")
            if not feat["summary"]:
                errors.append(f"{where}: missing summary paragraph")
            unknown = set(feat["attrs"]) - KNOWN_KEYS - {"#"}
            if unknown:
                errors.append(f"{where}: unknown attributes {sorted(unknown)}")
            for p in (feat["attrs"].get("platforms") or "").split(","):
                if p and p.strip().lower() not in PLATFORMS:
                    errors.append(f"{where}: unknown platform {p!r}")
            image = feat["attrs"].get("image")
            if image and not asset_exists(image):
                errors.append(f"{where}: image {image!r} not in the asset catalog")
            page = feat["attrs"].get("guide")
            if page and not guide_page_exists(page):
                errors.append(f"{where}: guide page {page!r} does not exist")
        for item in doc["items"]:
            unknown = set(item["attrs"]) - {"platforms"}
            if unknown:
                errors.append(f"{lang} #more: unknown attributes {sorted(unknown)} in {item['text']!r}")
        text = appstore_text(doc)
        if len(text) > APP_STORE_LIMIT:
            errors.append(f"{lang}: App Store text is {len(text)} characters (limit {APP_STORE_LIMIT})")
    if len(docs) == len(LANGS):
        first, *others = LANGS
        for lang in others:
            a, b = docs[first], docs[lang]
            ids_a = [(f["id"], f["attrs"].get("platforms"), f["attrs"].get("image"), f["attrs"].get("symbol"), f["attrs"].get("guide")) for f in a["features"]]
            ids_b = [(f["id"], f["attrs"].get("platforms"), f["attrs"].get("image"), f["attrs"].get("symbol"), f["attrs"].get("guide")) for f in b["features"]]
            if ids_a != ids_b:
                errors.append(f"{first}/{lang}: features differ in ids, order or attributes")
            if [i["platforms"] for i in a["items"]] != [i["platforms"] for i in b["items"]]:
                errors.append(f"{first}/{lang}: minor changes differ in count or platforms")
            for key in ("version", "date", "status"):
                if a["meta"].get(key) != b["meta"].get(key):
                    errors.append(f"{first}/{lang}: front matter {key} differs")
    return errors


# In-app SF Symbols (`![](sf:name)`, see InlineSymbol in MarkdownDocumentView)
# can't be drawn outside the app: the text around them must read well alone.
SF_SYMBOL = re.compile(r" ?!\[[a-z]*\]\(sf:[A-Za-z0-9.]+\)")


def without_symbols(text):
    return SF_SYMBOL.sub("", text)


def inline_html(text):
    out = html.escape(without_symbols(text), quote=False)
    out = re.sub(r"\*\*(.+?)\*\*", r"<b>\1</b>", out)
    out = re.sub(r"`(.+?)`", r"<code>\1</code>", out)
    return out


def plain(text):
    return re.sub(r"\*\*(.+?)\*\*|`(.+?)`", lambda m: m.group(1) or m.group(2), without_symbols(text))


def sparkle_html(doc):
    """Mac features with their summary, then the Mac's minor changes."""
    parts = [SPARKLE_STYLE]
    for feat in doc["features"]:
        if "mac" in feat["platforms"]:
            parts.append(f"<h3>{inline_html(feat['title'])}</h3>")
            parts.append(f"<p>{inline_html(feat['summary'])}</p>")
    items = [i for i in doc["items"] if "mac" in i["platforms"]]
    if items:
        parts.append(f"<h3>{inline_html(doc['more_title'])}</h3>")
        parts.append("<ul>" + "".join(f"<li>{inline_html(i['text'])}</li>" for i in items) + "</ul>")
    return "\n".join(parts) + "\n"


def appstore_text(doc):
    """iPad/iPhone features with their summary, then their minor changes."""
    ios = ("ipad", "iphone")
    blocks = []
    for feat in doc["features"]:
        if any(p in feat["platforms"] for p in ios):
            blocks.append(f"{plain(feat['title'])}\n{plain(feat['summary'])}")
    items = [i for i in doc["items"] if any(p in i["platforms"] for p in ios)]
    if items:
        blocks.append(plain(doc["more_title"]) + "\n" + "\n".join(f"• {plain(i['text'])}" for i in items))
    return "\n\n".join(blocks) + "\n"


def set_date(version, date):
    for lang in LANGS:
        path = path_for(version, lang)
        with open(path, encoding="utf-8") as f:
            text = f.read()
        text = re.sub(r"(?m)^date:.*$", f"date: {date}", text, count=1)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)


def main(argv):
    if len(argv) < 3:
        print(__doc__, file=sys.stderr)
        return 2
    command, version = argv[1], argv[2]
    rest = argv[3:]
    lang = rest[rest.index("--lang") + 1] if "--lang" in rest else None
    if command == "status":
        print(status(version))
        return 0
    if command == "check":
        errors = check(version)
        for e in errors:
            print(f"  - {e}", file=sys.stderr)
        if errors:
            return 1
        if status(version) != "reviewed" and "--allow-draft" not in rest:
            print("  - still a draft: set `status: reviewed` in every language once reviewed", file=sys.stderr)
            return 3
        return 0
    if command in ("sparkle", "appstore"):
        doc = load(version, lang or ("en" if command == "sparkle" else "es"))
        if doc is None:
            print(f"missing what's-new file for {version}", file=sys.stderr)
            return 1
        sys.stdout.write(sparkle_html(doc) if command == "sparkle" else appstore_text(doc))
        return 0
    if command == "set-date":
        set_date(version, rest[0])
        return 0
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv))
