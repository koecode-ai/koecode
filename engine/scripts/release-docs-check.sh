#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Checks that docs/release.md documents exactly the secrets and variables the
# release reads, so the guide and the scripts cannot drift apart. Run by
# scripts/ci.sh, step 1.
#
# The names the release reads:
#   - secrets.X and vars.X of the workflow release.yml (kind secret and
#     variable);
#   - every KOECODE_* name in it, in packaging/publish.sh, sign-darwin.sh
#     and notarize.sh, in ../scripts/apple-signing.sh and in
#     tools/releasetool (not its tests), and every $AWS_* they expand (kind
#     environment, unless a secret or a variable already).
# The names the guide documents: the rows of the table of its section
# "Reference: every secret and variable", `| `NAME` | kind | read by | what |`.
#
# It fails when a name read is not in the table, a row names something no
# file reads, a row's kind is wrong or its columns are empty, or the guide
# mentions a KOECODE_*/AWS_* name anywhere that nothing reads.
#
# Usage: scripts/release-docs-check.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"

guide=docs/release.md
workflows=(../.github/workflows/release.yml)
scripts=(packaging/publish.sh packaging/sign-darwin.sh packaging/notarize.sh ../scripts/apple-signing.sh)
tool=()
for f in tools/releasetool/*.go; do
	[[ "$f" == *_test.go ]] || tool+=("$f")
done

for f in "$guide" "${workflows[@]}" "${scripts[@]}" "${tool[@]}"; do
	[[ -f "$f" ]] || {
		echo "release-docs-check: $f is missing" >&2
		exit 1
	}
done

# kind_of NAME: what the release files make of it.
secrets="$(grep -ohE '\bsecrets\.[A-Z0-9_]+' "${workflows[@]}" | sed 's/^secrets\.//' | sort -u)"
vars="$(grep -ohE '\bvars\.[A-Z0-9_]+' "${workflows[@]}" | sed 's/^vars\.//' | sort -u)"
kind_of() {
	if grep -qxF "$1" <<<"$secrets"; then
		echo secret
	elif grep -qxF "$1" <<<"$vars"; then
		echo variable
	else
		echo environment
	fi
}

used="$(
	{
		printf '%s\n' "$secrets" "$vars"
		grep -ohE '\bKOECODE_[A-Z0-9_]+' "${workflows[@]}" "${scripts[@]}" "${tool[@]}"
		grep -ohE '\$\{?AWS_[A-Z0-9_]+' "${workflows[@]}" "${scripts[@]}" | sed 's/^\${\{0,1\}//'
	} | grep -v '^$' | sort -u
)"

# The table rows: name and kind, tab-separated. Rows with an empty column
# keep an empty field so they fail below.
table="$(awk '
	/^## / { in_ref = ($0 ~ /Reference: every secret and variable/) ; next }
	in_ref && /^\| `[A-Z][A-Z0-9_]*` \|/ {
		n = split($0, col, "|")
		name = col[2]; gsub(/[ `]/, "", name)
		kind = col[3]; gsub(/^ +| +$/, "", kind)
		by = col[4]; gsub(/^ +| +$/, "", by)
		what = col[5]; gsub(/^ +| +$/, "", what)
		if (n < 6 || by == "" || what == "") kind = "EMPTY"
		print name "\t" kind
	}
' "$guide")"
[[ -n "$table" ]] || {
	echo "release-docs-check: $guide has no table in a section \"Reference: every secret and variable\"" >&2
	exit 1
}
documented="$(cut -f1 <<<"$table" | sort -u)"

fail=0
problem() {
	echo "release-docs-check: $*" >&2
	fail=1
}

dups="$(cut -f1 <<<"$table" | sort | uniq -d)"
[[ -z "$dups" ]] || problem "$guide lists these more than once: $(tr '\n' ' ' <<<"$dups")"

while IFS= read -r n; do
	grep -qxF "$n" <<<"$documented" ||
		problem "$n is read by the release ($(kind_of "$n")) but not in the table of $guide"
done <<<"$used"

while IFS=$'\t' read -r n k; do
	if ! grep -qxF "$n" <<<"$used"; then
		problem "$guide documents $n, which no release file reads"
		continue
	fi
	want="$(kind_of "$n")"
	if [[ "$k" == EMPTY ]]; then
		problem "$guide: the row of $n leaves a column empty"
	elif [[ "$k" != "$want" ]]; then
		problem "$guide says $n is a $k; the workflows make it a $want"
	fi
done <<<"$table"

# Anywhere in the guide: no name that nothing reads.
while IFS= read -r n; do
	grep -qxF "$n" <<<"$used" || problem "$guide mentions $n, which no release file reads"
done < <(grep -ohE '\b(KOECODE|AWS)_[A-Z0-9_]+' "$guide" | sort -u)

if [[ "$fail" != 0 ]]; then
	exit 1
fi
printf 'release-docs-check: %s documents the %d names the release reads (%d secrets, %d variables, %d environment)\n' \
	"$guide" "$(wc -l <<<"$used" | tr -d ' ')" \
	"$(grep -c . <<<"$secrets")" "$(grep -c . <<<"$vars")" \
	"$(($(wc -l <<<"$used") - $(grep -c . <<<"$secrets") - $(grep -c . <<<"$vars")))"
