#!/usr/bin/env bash
# Checks that the .deb declares every runtime dependency: in each clean Ubuntu container (a fresh official image,
# nothing of KoeCode), it installs the package with apt (`--no-install-recommends`, so only what the package
# declares comes in) and runs ldd on every ELF file the package installs. A library that does not resolve fails
# the check, naming the library and the file that needs it.
# The system's root certificates, which the app's downloads need, must have come in too.
#
#   scripts/check-package-deps.sh <package.deb> [<image>...]
#
# The images default to ubuntu:22.04 and ubuntu:24.04, the systems the packages support. The architecture comes
# from the package's name (koecode_<version>_<amd64|arm64>.deb, as scripts/package.sh leaves it). It needs Docker
# and network (apt). The containers are removed when they end.
#
# The dependencies themselves are declared in one place: bundle.linux.deb.depends of src-tauri/tauri.conf.json.
set -euo pipefail

die() {
	echo "check-package-deps: $*" >&2
	exit 1
}

[ $# -ge 1 ] || {
	echo "usage: scripts/check-package-deps.sh <package.deb> [<image>...]" >&2
	exit 2
}
deb="$1"
shift
images=("$@")
[ ${#images[@]} -gt 0 ] || images=(ubuntu:22.04 ubuntu:24.04)

[ -f "$deb" ] || die "no package at $deb"
command -v docker >/dev/null || die "docker is not installed"
dir="$(cd "$(dirname "$deb")" && pwd)"
name="$(basename "$deb")"
case "$name" in
*_amd64.deb) arch=amd64 ;;
*_arm64.deb) arch=arm64 ;;
*) die "cannot tell the architecture of $name (koecode_<version>_<amd64|arm64>.deb)" ;;
esac

# What runs in each container (expanded there, hence the single quotes): $1 is the image (for the messages), $2
# the package's name in /pkg.
# shellcheck disable=SC2016
inside='
set -euo pipefail
image="$1"
deb="/pkg/$2"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq >/tmp/apt.log 2>&1 || { cat /tmp/apt.log; echo "check-package-deps: $image: apt-get update failed" >&2; exit 1; }
if ! apt-get install -y -qq --no-install-recommends "$deb" >>/tmp/apt.log 2>&1; then
	cat /tmp/apt.log
	echo "check-package-deps: $image: apt cannot install the package" >&2
	exit 1
fi
pkg="$(dpkg-deb -f "$deb" Package)"
echo "check-package-deps: $image: installed $pkg $(dpkg-deb -f "$deb" Version) (Depends: $(dpkg-deb -f "$deb" Depends))"
failed=0
checked=0
while IFS= read -r f; do
	if [ -L "$f" ] || [ ! -f "$f" ]; then continue; fi
	if [ "$(head -c 4 "$f" | od -An -c | tr -d " ")" != "177ELF" ]; then continue; fi
	checked=$((checked + 1))
	if ! out="$(ldd "$f" 2>&1)"; then
		case "$out" in
		*"not a dynamic executable"*) echo "check-package-deps: $image: $f: static"; continue ;;
		esac
		echo "check-package-deps: $image: ldd fails on $f: $out" >&2
		failed=1
		continue
	fi
	missing="$(printf "%s\n" "$out" | awk "/not found/ { print \$1 }")"
	if [ -n "$missing" ]; then
		for lib in $missing; do
			echo "check-package-deps: $image: $f needs $lib, which no installed package provides" >&2
		done
		failed=1
	else
		echo "check-package-deps: $image: $f: every library resolves"
	fi
done < <(dpkg -L "$pkg")
if [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then
	echo "check-package-deps: $image: no root certificates: the package must depend on ca-certificates" >&2
	failed=1
fi
[ "$checked" -gt 0 ] || { echo "check-package-deps: $image: the package installs no executable" >&2; exit 1; }
exit "$failed"
'

failed=()
for image in "${images[@]}"; do
	if docker run --rm --platform "linux/$arch" -v "$dir:/pkg:ro" "$image" bash -c "$inside" check "$image" "$name"; then
		echo "check-package-deps: $image: ok"
	else
		failed+=("$image")
	fi
done
[ ${#failed[@]} -eq 0 ] || die "the package fails on ${failed[*]} (its runtime dependencies go in bundle.linux.deb.depends of src-tauri/tauri.conf.json)"
echo "check-package-deps: $name: every library resolves on ${images[*]}"
