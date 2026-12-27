#!/usr/bin/env python3
"""Fails when anything of buying reaches the iPhone and iPad app.

    scripts/check-no-purchase.py [--root APP_DIR] [--ios-tables DIR]
    scripts/check-no-purchase.py --selftest

On the iPhone and iPad, Pro is only signing in, its state and signing out: no price, no trial, no plan to buy, no
Checkout or billing portal, no link to Pro or account pages and no text sending the person to buy elsewhere, in the
refusal of a second engine too (App Store 3.1.3). Buying is the Mac's alone, and its code and texts live under
macOS/, which this script does not read.

It reads every file the iOS app and its extensions are built from: the Swift files under iOS/, Shared/,
NotificationServiceExtension/ and VoiceActivityWidget/ (the `#if os(macOS)` blocks of Shared/ too, so that a
condition cannot hide a phone's path to buying: the Mac's buying goes in macOS/), and the property lists under the
same folders. Their texts are not in apple/: the build generates the tables of the iPhone and iPad from the common
catalog (../assets/texts), so the script reads the same tables, the ios/ folder of `texts generate -target apple`,
which it generates into a temporary folder with Go (KOE_GO or go on the PATH), or takes from --ios-tables. In Swift
it looks at the code outside comments and at the text of string literals; in a string table at its keys and values;
in a property list or a stringsdict at its <string> values. It reports each line that names:

  - a price: an amount with a currency (`4.99 €`, `€3`, `$4`, `4 EUR`), or the words price, pricing, precio,
    per month, al mes, monthly, yearly, mensual, anual…. The service's own amounts are not listed: they are its
    configuration, they change without a release, and a bare number with no currency and no period is no price;
  - a trial: trial, free for N days, prueba gratuita, periodo de prueba…;
  - a checkout or portal: Stripe's checkout.stripe.com and billing.stripe.com, the service's /v1/app/checkout and
    /v1/app/portal, the words checkout, portal, buy, purchase, comprar, subscribe, suscríbete, manage
    subscription, «Get Pro», «Upgrade to Pro», «Hazte Pro», and pages of koecode.ai about Pro or the account;
  - a store: StoreKit, or the code identifiers checkout, portal, purchase.

The exceptions are in ALLOWED: each names a file and the exact text that is allowed there, and why. Exit code 1
when something matches, 2 on bad usage. It only reads files. --selftest runs every rule on a sample it must catch
and on one it must let through, and fails if a rule does not.
"""

import argparse
import os
import re
import shutil
import subprocess
import sys
import tempfile

FOLDERS = ("iOS", "Shared", "NotificationServiceExtension", "VoiceActivityWidget")

# Rules on text: the string literals of Swift and the keys and values of string tables and property lists.
TEXT_RULES = [
    ("a price", re.compile(
        r"\d+(?:[.,]\d{1,2})?\s*(?:€|£|EUR\b|USD\b|GBP\b|euros?\b|dollars?\b|dólares\b)"
        r"|(?:€|£|US\$)\s*\d|\$\s*\d+[.,]\d{2}\b"
        r"|\b(?:prices?|pricing|precios?|tarifas?)\b"
        r"|\b(?:per|a|/)\s*(?:month|year)\b|/\s*(?:mo|mes|año|yr)\b|\b(?:al|por)\s+(?:mes|año)\b"
        r"|\b(?:monthly|yearly|annual|annually|mensual(?:es)?|anual(?:es)?)\b",
        re.IGNORECASE)),
    ("a trial", re.compile(
        r"\btrials?\b|\bfree\s+for\s+\d+\s+days?\b|\bdays?\s+free\b"
        r"|\bprueba\s+(?:gratuita|gratis)\b|\bper[ií]odo\s+de\s+prueba\b|\bd[ií]as\s+gratis\b|\bgratis\s+durante\b",
        re.IGNORECASE)),
    ("a checkout, portal or purchase", re.compile(
        r"checkout\.stripe\.com|billing\.stripe\.com|\bstripe\b|/v1/app/(?:checkout|portal)"
        r"|\bcheck[- ]?out\b|\bportal\b|\bbuy(?:ing|s)?\b|\bpurchas(?:e|es|ed|ing)\b|\bcompr(?:a|ar|as|e|ando)\b"
        r"|\bsubscribe\s+(?:to\s+(?:koecode|pro)|now|today)\b|\bsuscr[ií]b(?:ete|irse|irte)\b"
        r"|\bmanage\s+(?:your\s+|the\s+)?subscription\b|\bgestionar\s+(?:la\s+|tu\s+)?suscripci[oó]n\b"
        r"|\bget\s+pro\b|\bupgrade\s+to\s+pro\b|\bgo\s+pro\b|\bhazte\s+pro\b|\bconsigue\s+pro\b|\bpásate\s+a\s+pro\b"
        r"|koecode\.ai/(?:pro|pricing|precios|account|cuenta|buy|checkout|subscribe|billing)\b",
        re.IGNORECASE)),
]

# Rules on code outside comments and strings: a store, or a call to buy.
CODE_RULES = [
    # Case-sensitive, so that a word inside an identifier (transpor·tAl·ready) is not taken for one.
    ("a store or a call to buy", re.compile(
        r"\bStoreKit\b|\bSKProduct\w*|\bSKPayment\w*|\b(?:checkout|portal|purchase|buy)\w*"
        r"|[a-z_](?:Checkout|Portal|Purchase)\w*|\b(?:Checkout|Portal|Purchase)\w*")),
]

# (path relative to apple/, text of the line): a match on a line of that file holding that text is allowed. Each
# says why.
ALLOWED = {
    # Only the App Store country for the version lookup.
    ("iOS/Services/StoreUpdate.swift", "import struct StoreKit.Storefront"),
    # Existing account status. The phone never offers a trial.
    ("texts:ios/en.lproj/Localizable.strings", '"pro_desktop_trial" = "On trial";'),
    # The proof's kinds in the shared rule (assets/pro): a proof of kind trial is read, never offered.
    ("Shared/Pro/ProProof.swift", 'kind == "trial" || kind == "paid"'),
}


def swift_code_and_strings(source):
    """Splits Swift source into, per line, its code outside comments and its string literals' text.

    A small scanner, not a parser: enough for `//`, nested `/* */`, "…" with escapes and multi-line \"\"\"…\"\"\".
    Returns a list of (code, strings) pairs, one per line of the source."""
    lines = [["", ""]]
    i, n = 0, len(source)
    state = "code"  # code | line_comment | block_comment | string | multiline
    depth = 0
    while i < n:
        c = source[i]
        if c == "\n":
            if state == "line_comment":
                state = "code"
            lines.append(["", ""])
            i += 1
            continue
        if state == "code":
            if source.startswith("//", i):
                state = "line_comment"
                i += 2
            elif source.startswith("/*", i):
                state, depth = "block_comment", 1
                i += 2
            elif source.startswith('"""', i):
                state = "multiline"
                lines[-1][0] += '"""'
                i += 3
            elif c == '"':
                state = "string"
                lines[-1][0] += c
                i += 1
            else:
                lines[-1][0] += c
                i += 1
        elif state == "line_comment":
            i += 1
        elif state == "block_comment":
            if source.startswith("/*", i):
                depth += 1
                i += 2
            elif source.startswith("*/", i):
                depth -= 1
                i += 2
                if depth == 0:
                    state = "code"
            else:
                i += 1
        else:  # string or multiline
            closing = '"""' if state == "multiline" else '"'
            if c == "\\" and i + 1 < n and source[i + 1] != "\n":
                lines[-1][1] += source[i:i + 2]
                i += 2
            elif source.startswith(closing, i):
                lines[-1][0] += closing
                lines[-1][1] += " "
                state = "code"
                i += len(closing)
            else:
                lines[-1][1] += c
                i += 1
    return [(code, strings) for code, strings in lines]


STRINGS_ENTRY = re.compile(r'"((?:[^"\\]|\\.)*)"\s*=\s*"((?:[^"\\]|\\.)*)"\s*;')
PLIST_STRING = re.compile(r"<string>(.*?)</string>")


def table_texts(source):
    """The keys and values of a .strings table, per line, comments left out."""
    texts = []
    for code, _ in swift_code_and_strings(source.replace('"', "\u0000")):
        # The table's quotes are hidden from the Swift scanner so that it only drops the comments; they come back
        # here, and the entries are read from what is left.
        line = code.replace("\u0000", '"')
        texts.append(" ".join(" ".join(m.groups()) for m in STRINGS_ENTRY.finditer(line)))
    return texts


def plist_texts(source):
    return [" ".join(PLIST_STRING.findall(line)) for line in source.split("\n")]


def match_rules(rules, text):
    for name, rule in rules:
        for match in rule.finditer(text):
            yield name, match.group(0)


def findings(path, source):
    """The (line number, rule, text) of every match in one file; path is relative to apple/."""
    found = []
    if path.endswith(".swift"):
        for number, (code, strings) in enumerate(swift_code_and_strings(source), start=1):
            found += [(number, name, text) for name, text in match_rules(CODE_RULES, code)]
            found += [(number, name, text) for name, text in match_rules(TEXT_RULES, strings)]
    else:
        texts = table_texts(source) if path.endswith(".strings") else plist_texts(source)
        for number, text in enumerate(texts, start=1):
            found += [(number, name, match) for name, match in match_rules(TEXT_RULES, text)]
    raw = source.split("\n")
    allowed = [text for allowed_path, text in ALLOWED if allowed_path == path]
    return [(number, name, text) for number, name, text in found
            if not any(a in raw[number - 1] for a in allowed)]


def wanted(name):
    return name.endswith((".swift", ".strings", ".plist"))


# The label of the generated tables in reports and in ALLOWED: «texts:ios/<lang>.lproj/<table>».
TABLES_LABEL = "texts:ios"


def generate_ios_tables(app_root, out):
    """Writes the apple target of ../assets/texts into out and returns its ios/ folder, or None with the reason."""
    catalog = os.path.join(app_root, "..", "assets", "texts")
    if not os.path.isfile(os.path.join(catalog, "go.mod")):
        return None, f"no text catalog at {catalog}"
    go = os.environ.get("KOE_GO") or shutil.which("go")
    if not go:
        return None, "Go not found (set KOE_GO or put go on the PATH): the iPhone's tables are generated from ../assets/texts"
    env = dict(os.environ, GOTOOLCHAIN="local", GOPROXY="off")
    run = subprocess.run([go, "run", "./cmd/texts", "generate", "-target", "apple", "-out", out],
                         cwd=catalog, env=env, capture_output=True, text=True)
    if run.returncode != 0:
        return None, "the catalog of ../assets/texts does not generate:\n" + run.stdout + run.stderr
    return os.path.join(out, "ios"), None


def table_findings(tables):
    """The findings of every generated table of the iPhone and iPad, labelled texts:ios/<lang>.lproj/<table>."""
    found, scanned = [], 0
    for directory, subdirectories, files in os.walk(tables):
        subdirectories.sort()
        for name in sorted(files):
            if not name.endswith((".strings", ".stringsdict")):
                continue
            path = os.path.join(directory, name)
            relative = TABLES_LABEL + "/" + os.path.relpath(path, tables)
            with open(path, encoding="utf-8", errors="replace") as handle:
                found += [(relative, *f) for f in findings(relative, handle.read())]
            scanned += 1
    return found, scanned


# --selftest: every rule must catch its sample and let the harmless one through.
CAUGHT = [
    ("iOS/A.swift", 'let t = "Pro is 4.99 € a month"'),
    ("iOS/A.swift", 'let t = "Only $4.99"'),
    ("iOS/A.swift", 'let t = "29,99 EUR"'),
    ("iOS/A.swift", 'let t = "See the prices"'),
    ("iOS/A.swift", 'let t = "Yearly"'),
    ("iOS/A.swift", 'let t = "Start your free trial"'),
    ("iOS/A.swift", 'let t = "14 días de prueba gratuita"'),
    ("iOS/A.swift", 'let u = URL(string: "https://checkout.stripe.com/c/pay/cs_test")'),
    ("iOS/A.swift", 'let u = "https://billing.stripe.com/p/session"'),
    ("iOS/A.swift", 'let p = "/v1/app/checkout"'),
    ("iOS/A.swift", 'let t = "Get Pro on the web"'),
    ("iOS/A.swift", 'let t = "Hazte Pro"'),
    ("iOS/A.swift", 'let t = "Buy it at koecode.ai"'),
    ("iOS/A.swift", 'let u = "https://koecode.ai/pro"'),
    ("iOS/A.swift", 'let t = "Manage subscription"'),
    ("iOS/A.swift", "import StoreKit"),
    ("iOS/A.swift", "try await client.checkout(plan: .monthly)"),
    ("iOS/A.swift", "let url = try await client.openPortal()"),
    ("Shared/A.swift", '#if os(macOS)\nlet t = "Get Pro"\n#endif'),
    ("texts:ios/en.lproj/Localizable.strings", '"buying_get_pro" = "Get Pro";'),
    ("texts:ios/es.lproj/Localizable.strings", '"pro.x" = "4,99 € al mes";'),
    ("texts:ios/en.lproj/Localizable.stringsdict", "<key>other</key>\n<string>%1$lld days of free trial</string>"),
    ("iOS/Info.plist", "<key>X</key>\n<string>Subscribe to Pro</string>"),
    ("Shared/Pro/ProProof.swift", 'let t = "Free trial"'),
]
LET_THROUGH = [
    ("iOS/A.swift", '// A checkout of the branch, at a price of nothing'),
    ("iOS/A.swift", 'let t = "Pro is on for this account"'),
    ("iOS/A.swift", 'let v = "version 2.99.1"; let w = 0.99'),
    ("iOS/A.swift", 'let s = "Upgrade: websocket"'),
    ("iOS/A.swift", 'let m = manualConnection; let r = transportAlreadyDropped'),
    ("iOS/A.swift", 'let t = "Subscription usage"'),
    ("iOS/A.swift", 'let c = cost.formatted(.currency(code: "USD"))'),
    ("iOS/A.swift", 'let t = "Sign in to your KoeCode account"'),
    ("iOS/A.swift", 'let f = { $0.id != activeId }'),
    ("texts:ios/en.lproj/Localizable.strings", '/* the price of nothing */\n"pro.state" = "Pro, renews on %@";'),
    ("texts:ios/en.lproj/Localizable.stringsdict", "<key>other</key>\n<string>%1$lld sessions</string>"),
    ("Shared/Pro/ProProof.swift", 'kind == "trial" || kind == "paid"'),
]


def selftest():
    failures = 0
    for path, source in CAUGHT:
        if not findings(path, source):
            print(f"selftest: not caught in {path}: {source!r}", file=sys.stderr)
            failures += 1
    for path, source in LET_THROUGH:
        found = findings(path, source)
        if found:
            print(f"selftest: wrongly caught in {path}: {source!r}: {found}", file=sys.stderr)
            failures += 1
    if failures:
        print(f"check-no-purchase: selftest FAILED ({failures})", file=sys.stderr)
        return 1
    print(f"selftest: {len(CAUGHT)} samples caught, {len(LET_THROUGH)} let through")
    return 0


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--root", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), ".."),
                        help="the apple/ folder (default: this script's parent)")
    parser.add_argument("--ios-tables", help="the ios/ folder of `texts generate -target apple` (default: generated here)")
    parser.add_argument("--selftest", action="store_true", help="check that every rule catches its sample")
    args = parser.parse_args()
    if args.selftest:
        return selftest()
    root = os.path.abspath(args.root)

    scanned, found = 0, []
    for folder in FOLDERS:
        top = os.path.join(root, folder)
        if not os.path.isdir(top):
            print(f"check-no-purchase: {folder}/ is missing under {root}", file=sys.stderr)
            return 2
        for directory, subdirectories, files in os.walk(top):
            subdirectories.sort()
            for name in sorted(files):
                if not wanted(name):
                    continue
                path = os.path.join(directory, name)
                relative = os.path.relpath(path, root)
                with open(path, encoding="utf-8", errors="replace") as handle:
                    found += [(relative, *f) for f in findings(relative, handle.read())]
                scanned += 1

    with tempfile.TemporaryDirectory(prefix="no-purchase-") as scratch:
        tables = args.ios_tables
        if not tables:
            tables, why = generate_ios_tables(root, os.path.join(scratch, "apple"))
            if not tables:
                print(f"check-no-purchase: {why}", file=sys.stderr)
                return 2
        if not os.path.isdir(tables):
            print(f"check-no-purchase: no tables at {tables}", file=sys.stderr)
            return 2
        table_found, table_count = table_findings(tables)
    if table_count == 0:
        print(f"check-no-purchase: no .strings or .stringsdict in {tables}", file=sys.stderr)
        return 2
    found += table_found
    scanned += table_count

    for path, number, name, text in found:
        print(f"{path}:{number}: nothing of buying on the iPhone and iPad: {name}: «{text}»", file=sys.stderr)
    if found:
        print(f"check-no-purchase: {len(found)} matches in {', '.join(f + '/' for f in FOLDERS)} or the iPhone's "
              "tables of ../assets/texts (buying lives in macOS/ only, and its texts have x-platforms without ios)",
              file=sys.stderr)
        return 1
    print(f"{scanned} files of {', '.join(f + '/' for f in FOLDERS)} and the generated tables of the iPhone and iPad "
          "hold nothing of buying")
    return 0


if __name__ == "__main__":
    sys.exit(main())
