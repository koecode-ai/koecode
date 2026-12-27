#!/bin/sh
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Generates packaging/install.sh from packaging/install.sh.in and, for
# Windows, packaging/install.ps1 from packaging/install.ps1.in, with the
# release public keys of packaging/keys/release.pub built in (the
# current key and the next one). Edit the .in files, never the outputs, and
# run this again (the outputs are committed, for review and publishing).
#
# Usage: packaging/gen-installers.sh [--check] [--out DIR] [--keys FILE]
#   --check      generate into a temporary folder and fail if the committed
#                installers differ (for CI).
#   --out DIR    write the installers to DIR instead of packaging/.
#   --keys FILE  read the keys from FILE, in the form of keys/release.pub,
#                instead of keys/release.pub (for tests, with --out).
set -eu

here="$(cd "$(dirname "$0")" && pwd)"
check=0
out="$here"
keys_file="$here/keys/release.pub"
while [ $# -gt 0 ]; do
	case "$1" in
	--check) check=1 ;;
	--out)
		out="$2"
		shift
		;;
	--keys)
		keys_file="$2"
		shift
		;;
	*)
		echo "gen-installers.sh: unknown option $1" >&2
		exit 2
		;;
	esac
	shift
done

# The key lines: those that are neither empty nor # comments. Either UNSET
# alone, or exactly two different keys, the current one and the next one.
lines="$(awk '!/^[ \t]*(#|$)/ { gsub(/[ \t\r]/, ""); print }' "$keys_file")" || exit 1
if [ "$lines" = UNSET ]; then
	keys=UNSET
else
	keys=''
	n=0
	for key in $lines; do
		case "$key" in
		*[!A-Za-z0-9+/=]*)
			echo "gen-installers.sh: $keys_file: a key line is neither base64 nor UNSET alone" >&2
			exit 1
			;;
		esac
		if [ "${#key}" -ne 44 ]; then
			echo "gen-installers.sh: $keys_file: each key must be 44 base64 characters" >&2
			exit 1
		fi
		if [ "$key" = "$keys" ]; then
			echo "gen-installers.sh: $keys_file: the current and the next key are the same key" >&2
			exit 1
		fi
		keys="${keys:+$keys }$key"
		n=$((n + 1))
	done
	if [ "$n" -ne 2 ]; then
		echo "gen-installers.sh: $keys_file: $n keys, want 2 (the current key and the next one) or UNSET" >&2
		exit 1
	fi
fi

if [ "$check" = 1 ]; then
	out="$(mktemp -d)"
	trap 'rm -rf "$out"' EXIT
fi
mkdir -p "$out"

# gen <script name>: from <script name>.in. A PowerShell script (.ps1) starts
# with a UTF-8 byte order mark, without which Windows PowerShell 5.1 reads
# it in the system's code page.
gen() {
	generated="Generated from packaging/$1.in by packaging/gen-installers.sh: edit that file, not this one."
	case "$1" in
	*.ps1) printf '\357\273\277' >"$out/$1.tmp" ;;
	*) : >"$out/$1.tmp" ;;
	esac
	sed -e "s|@PUBKEYS@|$keys|g" \
		-e "s|@GENERATED@|$generated|g" \
		"$here/$1.in" >>"$out/$1.tmp"
	if grep -n '@[A-Z]*@' "$out/$1.tmp" >&2; then
		echo "gen-installers.sh: placeholders left in $1" >&2
		rm -f "$out/$1.tmp"
		exit 1
	fi
	chmod 755 "$out/$1.tmp"
	mv -f "$out/$1.tmp" "$out/$1"
}

gen install.sh
gen install.ps1

if [ "$check" = 1 ]; then
	status=0
	for f in install.sh install.ps1; do
		if ! cmp -s "$out/$f" "$here/$f"; then
			echo "gen-installers.sh: packaging/$f is out of date; run packaging/gen-installers.sh" >&2
			status=1
		fi
	done
	exit "$status"
fi
echo "wrote install.sh and install.ps1 in $out"
