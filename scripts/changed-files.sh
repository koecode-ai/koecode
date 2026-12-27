#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later
#
# Lists the files a change touches, one per line, relative to the repository's root: what the branch committed
# since it left the base, what is staged or modified in the working tree, and the new files git does not ignore.
# Deleted files are listed too (a check may need to know that a file went away); callers test -e when they read
# them. The quick checks of every folder read their change from here (engine/scripts/ci.sh --quick,
# apple/scripts/check.sh --quick, android/scripts/check.sh --quick, desktop/scripts/check.sh --quick).
#
#   scripts/changed-files.sh                 against the base below
#   scripts/changed-files.sh --base <ref>    against <ref> (a branch, a tag or a commit)
#   scripts/changed-files.sh --print-base    prints the base commit and nothing else
#
# The base is where this branch left <ref>: git merge-base HEAD <ref>. <ref> is --base, else $KOECODE_CHECK_BASE,
# else origin/main, else main. A plan's lane branches from the plan's branch, which branches from main, so the
# change is the lane's together with the plan's steps already merged into it: more than the step alone, never less.
set -euo pipefail

base_ref="${KOECODE_CHECK_BASE:-}"
print_base=0
while (($# > 0)); do
	case "$1" in
	--base)
		(($# > 1)) || { echo "changed-files: --base needs a ref" >&2; exit 2; }
		base_ref="$2"
		shift 2
		;;
	--base=*) base_ref="${1#*=}"; shift ;;
	--print-base) print_base=1; shift ;;
	*) echo "changed-files: unknown argument «$1»" >&2; exit 2 ;;
	esac
done

root="$(git -C "$(dirname "${BASH_SOURCE[0]}")" rev-parse --show-toplevel)"
cd "$root"

if [[ -z "$base_ref" ]]; then
	for candidate in origin/main main; do
		if git rev-parse -q --verify "$candidate^{commit}" >/dev/null; then
			base_ref="$candidate"
			break
		fi
	done
	[[ -n "$base_ref" ]] || { echo "changed-files: no origin/main nor main here; pass --base <ref>" >&2; exit 2; }
fi
git rev-parse -q --verify "$base_ref^{commit}" >/dev/null || { echo "changed-files: unknown ref «$base_ref»" >&2; exit 2; }
base="$(git merge-base HEAD "$base_ref")" || { echo "changed-files: HEAD and «$base_ref» share no commit" >&2; exit 2; }

if ((print_base)); then
	echo "$base"
	exit 0
fi

{
	# Committed since the base, then staged and unstaged (git diff <base> compares the working tree with it).
	git diff --name-only --no-renames "$base" --
	git ls-files --others --exclude-standard
} | sort -u
