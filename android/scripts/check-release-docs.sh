#!/usr/bin/env bash
# Checks the documents of the Play release (docs/release), and exits with 1 at the end if
# any check failed:
#   1. every document is there (docs/release/README.md lists them);
#   2. the store listings (listing-es.md, listing-en.md) keep Play's limits: title ≤ 30 characters, short
#      description ≤ 80, full description ≤ 4000. Each text is the first ```text block after its heading
#      («## Title», «## Short description», «## Full description»), counted in characters (Unicode code points);
#   3. no personal data in any file of the folder: no email address, phone number or home folder (a path under
#      /home or a macOS home folder), and not this machine's git identity (user.name, user.email) nor its login.
#      Contact details are placeholders, {{CONTACT_EMAIL}} and the rest, that the publisher fills when publishing;
#   4. every placeholder is one of the known ones (a typo would be published as is);
#   5. the Play screenshots (docs/screenshots/play, screenshots.md): 4 to 8 PNGs in es/ and in en/, the same
#      names in both, each one 9:16, at least 1080 px wide, within Play's limits and without alpha
#      (scripts/PlayScreenshot.java --check, with the JDK of $JAVA_HOME or the `java` on the PATH).
#
#   scripts/check-release-docs.sh [folder] [screenshots folder]   (default: docs/release, docs/screenshots/play)
#
# scripts/check.sh runs it as its release-docs step.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="${1:-$root/docs/release}"
shots="${2:-$root/docs/screenshots/play}"
[[ -d "$dir" ]] || { printf 'check-release-docs: no folder %s\n' "$dir" >&2; exit 1; }

# Public checkouts contain only the technical documentation. If any
# publisher material is present, require the entire set, including images.
documents=(README.md signing.md permissions.md privacy-android.md screenshots.md)
publisher_docs=(checklist.md play-forms.md review-guide.md listing-es.md listing-en.md)
publisher=false
if [[ -d "$shots" || $# -gt 0 ]]; then publisher=true; fi
for doc in "${publisher_docs[@]}"; do
    if [[ -e "$dir/$doc" ]]; then publisher=true; fi
done
if "$publisher"; then documents+=("${publisher_docs[@]}"); fi
placeholders=(CONTACT_EMAIL WEBSITE_URL PRIVACY_URL MAC_APP_URL DEMO_VIDEO_URL LAST_UPDATED)

failures=0
problem() {
    printf '  %s\n' "$*" >&2
    failures=$(( failures + 1 ))
}

# --- 1. The documents ---------------------------------------------------------------------------------
for d in "${documents[@]}"; do
    [[ -s "$dir/$d" ]] || problem "missing document: $dir/$d"
done

# --- 2. Play's limits ---------------------------------------------------------------------------------
# Prints «<section>\t<characters>\t<limit>» for each text, or «<section>\tmissing\t<limit>».
listing_lengths() {
    perl -CSD -e '
        my %limit = ("Title" => 30, "Short description" => 80, "Full description" => 4000);
        my @order = ("Title", "Short description", "Full description");
        local $/; my $text = <STDIN>;
        for my $section (@order) {
            if ($text =~ /^## \Q$section\E[ \t]*\n.*?^```text[ \t]*\n(.*?)^```[ \t]*$/ms) {
                my $body = $1; $body =~ s/\n\z//;
                my $single = ($section ne "Full description" && $body =~ /\n/) ? "multiline" : "";
                my $holes = ($body =~ /\{\{/) ? "placeholder" : "";
                printf "%s\t%d\t%d\t%s\n", $section, length($body), $limit{$section}, join(",", grep { $_ } $single, $holes);
            } else {
                printf "%s\tmissing\t%d\t\n", $section, $limit{$section};
            }
        }' < "$1"
}
for listing in listing-es.md listing-en.md; do
    [[ -f "$dir/$listing" ]] || continue
    while IFS=$'\t' read -r section length limit flags; do
        if [[ "$length" == missing ]]; then
            problem "$listing: no \`\`\`text block under «## ${section}»"
            continue
        fi
        printf '%s: %s, %d of %d characters\n' "$listing" "$section" "$length" "$limit"
        (( length > 0 )) || problem "$listing: «${section}» is empty"
        (( length <= limit )) || problem "$listing: «${section}» has $length characters, Play allows $limit"
        [[ "$flags" != *multiline* ]] || problem "$listing: «${section}» must be one line"
        [[ "$flags" != *placeholder* ]] || problem "$listing: «${section}» has a placeholder, so its length is not the real one"
    done < <(listing_lengths "$dir/$listing")
done

# --- 3. Personal data ---------------------------------------------------------------------------------
files=()
while IFS= read -r -d '' f; do files+=("$f"); done < <(find "$dir" -type f -print0)
text_files=()
for f in "${files[@]+"${files[@]}"}"; do
    grep -Iq . "$f" 2>/dev/null && text_files+=("$f")
done

# find <description> <grep -E pattern>: every match is a problem, with its file and line.
find_pattern() {
    local what=$1 pattern=$2 hits
    (( ${#text_files[@]} > 0 )) || return 0
    hits="$(grep -nHoE -- "$pattern" "${text_files[@]}" || true)"
    [[ -z "$hits" ]] && return 0
    while IFS= read -r hit; do problem "$what: ${hit#"$root/"}"; done <<< "$hits"
}
find_pattern "email address" '[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'
find_pattern "phone number" '\+[0-9][0-9 ().-]{7,}[0-9]'
find_pattern "home folder" '(/Users|/home)/[A-Za-z0-9._-]+'

# This machine's identity, read here and never written anywhere: whatever git signs with, and the login.
identities=()
for key in user.email user.name; do
    value="$(git -C "$root" config --get "$key" 2>/dev/null || true)"
    [[ ${#value} -ge 3 ]] && identities+=("$value")
done
login="${USER:-}"
[[ ${#login} -ge 3 ]] && identities+=("$login")
seen=" "
for identity in "${identities[@]+"${identities[@]}"}"; do
    (( ${#text_files[@]} > 0 )) || break
    lower="$(printf '%s' "$identity" | tr '[:upper:]' '[:lower:]')"
    [[ "$seen" == *" $lower "* ]] && continue    # the login is often the git name too
    seen+="$lower "
    hits="$(grep -nHiF -- "$identity" "${text_files[@]}" | cut -d: -f1,2 || true)"
    [[ -z "$hits" ]] && continue
    while IFS= read -r hit; do problem "this machine's git identity or login: ${hit#"$root/"}"; done <<< "$hits"
done

# --- 4. Placeholders ----------------------------------------------------------------------------------
if (( ${#text_files[@]} > 0 )); then
    known="$(printf '%s\n' "${placeholders[@]}")"
    while IFS= read -r hit; do
        [[ -z "$hit" ]] && continue
        name="${hit##*\{\{}"; name="${name%\}\}}"
        grep -qxF -- "$name" <<< "$known" || problem "unknown placeholder {{$name}}: ${hit%%:\{\{*}"
    done <<< "$(grep -nHoE '\{\{[^}]*\}\}' "${text_files[@]}" | sed "s|^$root/||" || true)"
fi

# --- 5. The screenshots --------------------------------------------------------------------------------
pngs=()
names_es=""
if "$publisher"; then
    for language in es en; do
        names=""
        count=0
        for png in "$shots/$language"/*.png; do
            [[ -e "$png" ]] || continue
            pngs+=("$png")
            names+="$(basename "$png") "
            count=$(( count + 1 ))
        done
        (( count >= 4 && count <= 8 )) || problem "screenshots: $count in ${shots#"$root/"}/$language, Play's listing wants 4 to 8"
        if [[ "$language" == es ]]; then
            names_es="$names"
        elif [[ "$names" != "$names_es" ]]; then
            problem "screenshots: es has «${names_es% }» and en «${names% }»"
        fi
    done
    if (( ${#pngs[@]} > 0 )); then
        java="${JAVA_HOME:+$JAVA_HOME/bin/}java"
        if ! "$java" "$root/scripts/PlayScreenshot.java" --check "${pngs[@]}"; then
            problem "screenshots: some do not fit Play's phone screenshots (above)"
        fi
    fi
fi

if (( failures > 0 )); then
    printf 'check-release-docs: %d problem(s) in %s and %s\n' "$failures" "${dir#"$root/"}" "${shots#"$root/"}" >&2
    exit 1
fi
printf 'check-release-docs: %d files in %s, within Play'\''s limits, no personal data; %d screenshots in %s.\n' \
    "${#files[@]}" "${dir#"$root/"}" "${#pngs[@]}" "${shots#"$root/"}"
