#!/usr/bin/env bash
# Builds the Linux packages of the desktop app for one architecture: a .deb and an AppImage, each with the engine
# (the sidecar) built from ../engine in the same run. The same script serves whoever develops (Docker on this Mac)
# and the CI workflow (Docker on its runner):
#
#   scripts/package.sh [--ephemeral-key] <arch> <version>
#
#   <arch>            amd64 or arm64
#   <version>         the app's version (semver: 1.2.3, 1.2.3-beta.1)
#   --ephemeral-key   sign the updater's artifacts with a key made for this build only, inside the container, and
#                     gone with it; the packages trust its public key, which is left next to them
#                     (koecode_<version>_ephemeral.pub) so the .sig files can be checked. The CI workflow builds
#                     this way: it has no key of its own, and the packages it leaves are never published
#
# Out, in $KOECODE_BUILD_DIR/packages/<arch>/ (desktop/dist/packages/<arch>/ without KOECODE_BUILD_DIR; both outside git):
#
#   koecode_<version>_<amd64|arm64>.deb
#   koecode_<version>_<amd64|aarch64>.AppImage   (Tauri's names: Debian's for x86_64, the machine's for arm64)
#
# plus their .sig files when TAURI_SIGNING_PRIVATE_KEY (and TAURI_SIGNING_PRIVATE_KEY_PASSWORD) are set, or with
# --ephemeral-key. A given key is passed to the build and never written anywhere; if it is not the one of the public
# key the app trusts, the script stops and leaves no package. scripts/write-manifest.ts writes
# the updater's latest.json from them.
#
# Updates (docs/updates.md): a normal build takes the updater's configuration of src-tauri/tauri.conf.json (https
# and the production key; without that key the build stops, as its app would never update). With KOE_UPDATER_TEST_PUBKEY (the public key of a test key created outside the
# repository) it is a test build instead: the Cargo feature test-updates, src-tauri/tauri.test-updates.conf.json
# (the local manifest server, http) and that key; KOE_UPDATER_TEST_ENDPOINT changes the manifest's URL.
#
# The engine gets $KOE_ENGINE_VERSION, or <version> without it; the script stops unless `koecode version` of the
# engine inside each package says that version, and unless each package carries usr/share/doc/koecode/copyright,
# which must be packages/distribution/linux/copyright as scripts/licenses.ts wrote it.
#
# Windows' installer is built on Windows, in the two halves of .github/workflows/release.yml, so that no
# dependency's build code runs where the signing identity is within reach:
#
#   scripts/package.sh --windows-build <version>    compiles the app and its engine, unsigned, into $KOE_PACKAGE_OUT
#   scripts/package.sh --windows-bundle <version>   makes the installer from those two, compiling nothing; Tauri signs
#                                                   each piece with the signCommand of KOE_WINDOWS_SIGN_CONFIG. It has no .sig:
#                                                   the updater's key is not there (docs/updates.md)
#
# How: it builds the image of scripts/package/Dockerfile (Ubuntu 22.04, the oldest system the packages support) for
# linux/<arch>, copies desktop/, engine/ and what the window's build takes from the Mac (its Monaco,
# apple/Shared/Monaco/Resources; its file icons, apple/Shared/FileExplorer/Resources/FileIcons; and the guide's
# illustrations, apple/Shared/Assets.xcassets/Guide, and its app icon), and the guide's source and generator
# (assets/guide, which the window's build runs), the catalog of texts (assets/texts, likewise) and the panel layout it
# imports (assets/panel-layout) into a container (the files git knows, tracked or not ignored, without macOS metadata) and runs itself
# there with --inside. The Rust, npm and Go caches live in the Docker volumes
# koecode-desktop-build-cache-<arch> and koecode-desktop-cargo-registry-<arch>, never in a folder of the host
# (Rust builds over a shared folder of Docker Desktop crash). Tauri downloads its AppImage tools while it bundles,
# so the build needs network.
#
# The packages' runtime dependencies are declared in one place: bundle.linux.deb.depends of
# src-tauri/tauri.conf.json (Tauri adds WebKitGTK, GTK and the tray library itself). scripts/check-package-deps.sh
# checks them in clean Ubuntu containers.
set -euo pipefail
# KOE_BUILD_DIR is the build folder's old name, still read for the plans launched before the rename.
if [[ -z "${KOECODE_BUILD_DIR:-}" && -n "${KOE_BUILD_DIR:-}" ]]; then
	export KOECODE_BUILD_DIR="$KOE_BUILD_DIR"
fi

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

die() {
	echo "package: $*" >&2
	exit 1
}

usage() {
	echo "usage: scripts/package.sh [--ephemeral-key] <amd64|arm64> <version>" >&2
	echo "       scripts/package.sh --windows-build|--windows-bundle <version>" >&2
	exit 2
}

windows_triple=x86_64-pc-windows-msvc

# arch_names <arch>: sets triple, deb_arch and appimage_arch.
arch_names() {
	case "$1" in
	amd64) triple=x86_64-unknown-linux-gnu deb_arch=amd64 appimage_arch=amd64 ;;
	arm64) triple=aarch64-unknown-linux-gnu deb_arch=arm64 appimage_arch=aarch64 ;;
	*) usage ;;
	esac
}

check_version() {
	[[ "$1" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]] ||
		die "the version must be semver (1.2.3, 1.2.3-beta.1): $1"
}

# check_engine <binary> <version> <arch> <where>: `koecode version` says that version, for linux/<arch>. It runs
# with a throwaway HOME, so it reads no engine's data.
check_engine() {
	local bin="$1" want="$2" arch="$3" where="$4" home out line
	[ -x "$bin" ] || die "no engine in $where ($bin)"
	home="$(mktemp -d)"
	# All its output, then the first line: through `head -n 1` the engine could die of SIGPIPE writing its second
	# line, and pipefail would take that for an engine that does not run.
	out="$(HOME="$home" XDG_CONFIG_HOME="$home/.config" XDG_DATA_HOME="$home/.local/share" \
		XDG_STATE_HOME="$home/.local/state" "$bin" version)" || die "the engine in $where does not run"
	line="${out%%$'\n'*}"
	rm -rf "$home"
	[[ "$line" == "koecode $want (linux/$arch, "* ]] ||
		die "the engine in $where says «$line», not koecode $want for linux/$arch"
	echo "package: $where: $line"
}

# check_copyright <root> <where>
# check_copyright <root> <where>: the package carries the copyright file scripts/licenses.ts writes, as it is: the
# same third-party list and texts as the app's Licenses view.
check_copyright() {
	[ -s "$1/usr/share/doc/koecode/copyright" ] || die "no usr/share/doc/koecode/copyright in $2"
	cmp -s "$1/usr/share/doc/koecode/copyright" packages/distribution/linux/copyright ||
		die "the copyright file in $2 is not packages/distribution/linux/copyright"
}

# production_key: the public key of tauri.conf.json.
production_key() {
	node -p 'JSON.parse(fs.readFileSync("src-tauri/tauri.conf.json", "utf8")).plugins.updater.pubkey.trim()'
}

# check_update_key: a package to give out trusts the production key. An ephemeral or test build brings its own.
check_update_key() {
	[[ "${KOECODE_EPHEMERAL_KEY:-}" != 1 && -z "${KOE_UPDATER_TEST_PUBKEY:-}" ]] || return 0
	[[ "$(production_key)" ]] ||
		die "no public key in plugins.updater.pubkey of src-tauri/tauri.conf.json: this app would never update"
}

# check_signatures <package>...: when there is a key to sign with, each package is signed with the private half of the
# public key its app trusts; otherwise every installed app would refuse the update.
check_signatures() {
	[ -n "${TAURI_SIGNING_PRIVATE_KEY:-}" ] || return 0
	local pubkey="${KOE_UPDATER_TEST_PUBKEY:-}"
	if [ -z "$pubkey" ]; then
		if [ -n "$key_dir" ]; then pubkey="$(cat "$key_dir/updater.key.pub")"; else pubkey="$(production_key)"; fi
	fi
	node scripts/verify-signature.ts "$pubkey" "$@" ||
		die "the packages are not signed with the key their app trusts: is TAURI_SIGNING_PRIVATE_KEY the right one?"
	echo "package: signed with the key the app trusts"
}

# inside <arch> <version> <engine version>: the build itself, in the container, with the sources in /work.
inside() {
	local arch="$1" version="$2" engine_version="$3"
	if [[ $arch == windows ]]; then
		triple=$windows_triple
	else
		arch_names "$arch"
	fi
	cd "$desktop"
	check_update_key
	local out="${KOE_PACKAGE_OUT:-/out}"
	if [[ -z "${KOE_PACKAGE_OUT:-}" ]]; then
		export CARGO_TARGET_DIR=/cache/target npm_config_cache=/cache/npm GOMODCACHE=/cache/gomod GOCACHE=/cache/gobuild XDG_CACHE_HOME=/cache/xdg
	else
		export CARGO_TARGET_DIR="$KOE_PACKAGE_OUT/../target"
	fi
	npm ci --no-audit --no-fund
	# An official release (scripts/release) carries the publisher's TelemetryDeck app id; any other build may not.
	if [ "${KOE_REQUIRE_TELEMETRY:-}" = 1 ]; then
		node scripts/telemetry-app.ts || die "an official release needs the TelemetryDeck app id"
	fi
	key_dir=""
	if [ "${KOECODE_EPHEMERAL_KEY:-}" = 1 ]; then
		key_dir="$(mktemp -d)"
		trap 'rm -rf "$key_dir"' EXIT
		npx tauri signer generate --ci -p "" -w "$key_dir/updater.key" >/dev/null ||
			die "tauri signer generate failed"
		TAURI_SIGNING_PRIVATE_KEY="$key_dir/updater.key"
		export TAURI_SIGNING_PRIVATE_KEY TAURI_SIGNING_PRIVATE_KEY_PASSWORD=""
		echo "package: using a temporary signing key"
	fi
	KOE_ENGINE_VERSION="$engine_version" scripts/build-engine.sh "$triple"

	local config=(--config "{\"version\":\"$version\"}")
	# The .sig files of the updater, only when there is a key to sign with.
	[ -z "${TAURI_SIGNING_PRIVATE_KEY:-}" ] || config+=(--config '{"bundle":{"createUpdaterArtifacts":true}}')
	# Tauri checks the .sig files against the configuration's public key: the ephemeral key's own, as no other key
	# signs these packages (the production configuration has none).
	[ -z "$key_dir" ] ||
		config+=(--config "{\"plugins\":{\"updater\":{\"pubkey\":\"$(cat "$key_dir/updater.key.pub")\"}}}")
	if [ -n "${KOE_UPDATER_TEST_PUBKEY:-}" ]; then
		echo "package: a test build (updates from ${KOE_UPDATER_TEST_ENDPOINT:-tauri.test-updates.conf.json})"
		config+=(--features test-updates --config src-tauri/tauri.test-updates.conf.json
			--config "{\"plugins\":{\"updater\":{\"pubkey\":\"$KOE_UPDATER_TEST_PUBKEY\"}}}")
		[ -z "${KOE_UPDATER_TEST_ENDPOINT:-}" ] ||
			config+=(--config "{\"plugins\":{\"updater\":{\"endpoints\":[\"$KOE_UPDATER_TEST_ENDPOINT\"]}}}")
	fi
	if [[ $arch == windows ]]; then
		local sidecar="src-tauri/binaries/koecode-$triple.exe"
		[[ $("$sidecar" version) == "koecode $engine_version "* ]] || die "wrong engine"
		npx tauri build --ci --no-bundle "${config[@]}"
		cp "$CARGO_TARGET_DIR/release/koecode-desktop.exe" "$sidecar" "$out/"
		return
	fi
	check_engine "src-tauri/binaries/koecode-$triple" "$engine_version" "$arch" "the sidecar"
	npx tauri build --ci --bundles deb,appimage "${config[@]}"

	local bundle="$CARGO_TARGET_DIR/release/bundle" check
	local deb="$bundle/deb/koecode_${version}_${deb_arch}.deb"
	local appimage="$bundle/appimage/koecode_${version}_${appimage_arch}.AppImage"
	[ -f "$deb" ] || die "Tauri left no $deb"
	[ -f "$appimage" ] || die "Tauri left no $appimage"

	check="$(mktemp -d)"
	dpkg-deb -x "$deb" "$check/deb"
	check_engine "$check/deb/usr/bin/koecode" "$engine_version" "$arch" "the .deb"
	check_copyright "$check/deb" "the .deb"
	(cd "$check" && "$appimage" --appimage-extract >/dev/null)
	check_engine "$check/squashfs-root/usr/bin/koecode" "$engine_version" "$arch" "the AppImage"
	check_copyright "$check/squashfs-root" "the AppImage"
	rm -rf "$check"
	check_signatures "$deb" "$appimage"

	[[ -n "${KOE_PACKAGE_OUT:-}" ]] || rm -f /out/koecode_*
	local f
	for f in "$deb" "$deb.sig" "$appimage" "$appimage.sig"; do
		if [ -f "$f" ]; then cp "$f" "$out/"; fi
	done
	if [ -n "$key_dir" ]; then
		[ -f "$deb.sig" ] && [ -f "$appimage.sig" ] || die "Tauri left no .sig files with the ephemeral key"
		[[ -n "${KOE_PACKAGE_OUT:-}" ]] || cp "$key_dir/updater.key.pub" "/out/koecode_${version}_ephemeral.pub"
		rm -rf "$key_dir"
		unset TAURI_SIGNING_PRIVATE_KEY
	fi
	[ -z "${KOE_HOST_OWNER:-}" ] || chown "$KOE_HOST_OWNER" /out/koecode_*
	ls -l "$out"
}

# windows_bundle <version>: the second half of the Windows build, from what the first left in $KOE_PACKAGE_OUT. The
# signatures are checked apart (scripts/check-windows-installer.ps1): NSIS goes on when the uninstaller's fails.
windows_bundle() {
	local version="$1" out="${KOE_PACKAGE_OUT:?}"
	[[ "${KOE_WINDOWS_SIGN_CONFIG:-}" == *signCommand* ]] || die "KOE_WINDOWS_SIGN_CONFIG has no signCommand"
	cd "$desktop"
	export CARGO_TARGET_DIR="$out/../target"
	mkdir -p "$CARGO_TARGET_DIR/release" src-tauri/binaries
	cp "$out/koecode-desktop.exe" "$CARGO_TARGET_DIR/release/"
	cp "$out/koecode-$windows_triple.exe" src-tauri/binaries/
	npx tauri bundle --ci --bundles nsis --config "{\"version\":\"$version\"}" --config "$KOE_WINDOWS_SIGN_CONFIG"
	cp "$CARGO_TARGET_DIR/release/bundle/nsis/KoeCode_${version}_x64-setup.exe" "$out/"
}

if [ "${1:-}" = --inside ]; then
	shift
	[ $# -eq 3 ] || usage
	inside "$@"
	exit 0
fi

if [[ "${1:-}" == --windows-build || "${1:-}" == --windows-bundle ]]; then
	[ $# -eq 2 ] || usage
	check_version "$2"
	: "${KOE_PACKAGE_OUT:?}"
	if [[ "$1" == --windows-bundle ]]; then
		windows_bundle "$2"
	else
		inside windows "$2" "$2"
	fi
	exit 0
fi

ephemeral=0
if [ "${1:-}" = --ephemeral-key ]; then
	ephemeral=1
	shift
fi
[ $# -eq 2 ] || usage
arch="$1"
version="$2"
arch_names "$arch"
check_version "$version"
# They go into the configuration's JSON as they are.
[[ "${KOE_UPDATER_TEST_PUBKEY:-}" =~ ^[A-Za-z0-9+/=]*$ ]] || die "KOE_UPDATER_TEST_PUBKEY is not a public key (base64)"
url_re='^(https?://[^"\[:space:]]+)?$'
[[ "${KOE_UPDATER_TEST_ENDPOINT:-}" =~ $url_re ]] ||
	die "KOE_UPDATER_TEST_ENDPOINT is not an http(s) URL: $KOE_UPDATER_TEST_ENDPOINT"
engine_version="${KOE_ENGINE_VERSION:-$version}"
command -v docker >/dev/null || die "docker is not installed (the packages are built in a Linux container)"

root="$(cd "$desktop/.." && pwd)"
out="${KOECODE_BUILD_DIR:-$desktop/dist}/packages/$arch"
mkdir -p "$out"
out="$(cd "$out" && pwd)"
image="koecode-desktop-package:ubuntu22.04-$arch"

docker build --platform "linux/$arch" -t "$image" "$desktop/scripts/package"

# The sources: what git knows of desktop/, engine/, the Mac's folders the window's build takes, the guide's source and
# generator, and the modules engine/go.mod replaces with folders outside it (assets/agents, the agents' icons, and
# assets/signed, the signed objects), the services' facts koe-account takes in at build (assets/pro), and
# «Vincula tu móvil»'s stores, badges and illustration the window imports (assets/mobile-apps), and the project icons'
# list, which the window imports and engine/go.mod replaces koecode.ai/projecticons with (assets/project-icons), and
# the empty home's drawings and the panel layout the window imports (assets/home, assets/panel-layout), and the common catalog of texts, whose engine table the
# window's build generates (assets/texts); tracked, or new and not ignored,
# as they are on disk. The CI workflow's paths list those folders too.
sources() {
	local f
	git -C "$root" ls-files -z --cached --others --exclude-standard -- desktop engine protocol apple/Shared/Monaco/Resources apple/Shared/FileExplorer/Resources/FileIcons apple/Shared/Assets.xcassets/Guide apple/Shared/Assets.xcassets/koecode-icon.imageset assets/guide assets/agents assets/signed assets/pro assets/mobile-apps assets/project-icons assets/home assets/panel-layout assets/texts |
		while IFS= read -r -d '' f; do
			if [ -f "$root/$f" ]; then printf '%s\0' "$f"; fi
		done
}

signing=()
if [ "$ephemeral" = 1 ]; then
	[ -z "${TAURI_SIGNING_PRIVATE_KEY:-}" ] || die "--ephemeral-key and TAURI_SIGNING_PRIVATE_KEY: choose one key"
	signing+=(-e KOECODE_EPHEMERAL_KEY=1)
fi
[ -z "${TAURI_SIGNING_PRIVATE_KEY:-}" ] || signing+=(-e TAURI_SIGNING_PRIVATE_KEY -e TAURI_SIGNING_PRIVATE_KEY_PASSWORD)
[ -z "${KOE_UPDATER_TEST_PUBKEY:-}" ] || signing+=(-e KOE_UPDATER_TEST_PUBKEY -e KOE_UPDATER_TEST_ENDPOINT)

# The container has no .env.local, which git ignores: these reach it only from the environment.
telemetry=(-e KOECODE_TELEMETRYDECK_APP_ID_DESKTOP -e KOECODE_TELEMETRYDECK_NAMESPACE -e KOE_REQUIRE_TELEMETRY)

sources | (cd "$root" && COPYFILE_DISABLE=1 tar --no-xattrs --null -T - -cf -) |
	docker run --rm -i --platform "linux/$arch" \
		-v "koecode-desktop-build-cache-$arch:/cache" \
		-v "koecode-desktop-cargo-registry-$arch:/opt/cargo/registry" \
		-v "$out:/out" \
		-e KOE_HOST_OWNER="$(id -u):$(id -g)" ${signing[@]+"${signing[@]}"} "${telemetry[@]}" \
		"$image" \
		bash -c 'mkdir -p /work && tar -x -C /work && exec /work/desktop/scripts/package.sh --inside "$@"' \
		package "$arch" "$version" "$engine_version"

echo "package: $out"
