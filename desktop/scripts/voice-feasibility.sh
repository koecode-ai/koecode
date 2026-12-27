#!/usr/bin/env bash
# The voice's feasibility check: crates/koe-voice builds against sherpa-onnx and
# piper-phonemize, cpal builds with ALSA, and Silero, Parakeet and the TTS work over Android's test WAVs, with no
# microphone and no speaker:
#   mac          natively on this Mac;
#   linux-arm64  in an Ubuntu LTS container (Docker), built and run;
#   linux-amd64  built only, for x86_64, cross-compiled in the same Ubuntu on arm64 (a linux/amd64 container runs
#                rustc under qemu on this Mac, where it crashes).
# The macOS and Linux arm64 runs must give the same results (Silero's utterances and Parakeet's text).
#
#   scripts/voice-feasibility.sh                     every target
#   scripts/voice-feasibility.sh --only mac          only those targets (mac, linux-arm64, linux-amd64)
#   scripts/voice-feasibility.sh --verify            also checks every model file's SHA-256, not only its size
#
# The models are downloaded once, checked against the pins of crates/koe-voice/src/catalog.rs, to
# $KOE_VOICE_MODELS (default ~/.cache/koecode-desktop/voice-models), outside the tree. A model in
# ~/.cache/koecode-spike/models is used as a local copy. Silero comes from Android's assets.
# With KOECODE_BUILD_DIR the outputs go outside the tree, as in scripts/check.sh: Rust's target to
# $KOECODE_BUILD_DIR/cargo-target and the logs to $KOECODE_BUILD_DIR/voice-feasibility/ (without it, under target/); the
# containers build in Docker volumes (koecode-voice-feasibility-*). Exit code 0 when every
# target passed, 1 when one failed, 2 for a wrong argument.
set -euo pipefail

desktop="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
repo="$(cd "$desktop/.." && pwd)"
cd "$desktop"

ALL_TARGETS=(mac linux-arm64 linux-amd64)
targets=("${ALL_TARGETS[@]}")
verify=()

die() {
	echo "voice-feasibility: $*" >&2
	exit 2
}

while [[ $# -gt 0 ]]; do
	case "$1" in
	--only)
		[[ $# -ge 2 ]] || die "--only needs targets"
		IFS=, read -r -a targets <<<"$2"
		for t in "${targets[@]}"; do
			[[ " ${ALL_TARGETS[*]} " == *" $t "* ]] || die "unknown target $t"
		done
		shift 2
		;;
	--verify)
		verify=(--verify)
		shift
		;;
	*) die "unknown argument $1" ;;
	esac
done

wants() { [[ " ${targets[*]} " == *" $1 "* ]]; }

build_dir="${KOECODE_BUILD_DIR:-$desktop/target}"
if [[ -z "${CARGO_TARGET_DIR:-}" ]]; then
	if [[ -n "${KOECODE_BUILD_DIR:-}" ]]; then export CARGO_TARGET_DIR="$KOECODE_BUILD_DIR/cargo-target"; else export CARGO_TARGET_DIR="$desktop/target"; fi
fi
models="${KOE_VOICE_MODELS:-$HOME/.cache/koecode-desktop/voice-models}"
local_copy="$HOME/.cache/koecode-spike/models"
assets="$repo/android/app/src/main/assets"
wavs="$repo/android/app/src/androidTest/assets/voice"
mkdir -p "$models" "$build_dir/voice-feasibility"

sha256() {
	if command -v sha256sum >/dev/null; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

failed=()
results=()

# 1. This Mac's binary: it says which models are missing, and is the macOS target.
echo "==> build (macOS)"
cargo build --locked -p koe-voice --features dev --bin koe-voice-feasibility
bin="$CARGO_TARGET_DIR/debug/koe-voice-feasibility"

model_args=(--models "$models")
[[ -d "$local_copy" ]] && model_args+=(--models "$local_copy")
model_args+=(--models "$assets")

# 2. The models: .part (resumed) → size and SHA-256 → unpacked to .staging (a model that is its only file, moved
#    there) → renamed into place.
echo "==> models ($models)"
while read -r dir sha size url packing; do
	[[ -n "$dir" ]] || continue
	part="$models/$dir.tar.bz2.part"
	[[ "$packing" == file:* ]] && part="$models/$dir.part"
	echo "downloading $dir ($size bytes)"
	curl -fsSL --retry 3 -C - -o "$part" "$url"
	actual_size=$(wc -c <"$part" | tr -d ' ')
	actual_sha=$(sha256 "$part")
	if [[ "$actual_size" != "$size" || "$actual_sha" != "$sha" ]]; then
		rm -f "$part"
		echo "voice-feasibility: $dir: got $actual_size bytes, SHA-256 $actual_sha; pinned $size, $sha" >&2
		exit 1
	fi
	rm -rf "$models/$dir.staging" && mkdir -p "$models/$dir.staging"
	rm -rf "${models:?}/$dir"
	if [[ "$packing" == file:* ]]; then
		mkdir -p "$models/$dir.staging/$dir"
		mv "$part" "$models/$dir.staging/$dir/${packing#file:}"
	else
		tar -xjf "$part" -C "$models/$dir.staging"
	fi
	mv "$models/$dir.staging/$dir" "$models/$dir"
	rm -rf "$models/$dir.staging" "$part"
done < <("$bin" missing "${model_args[@]}")

run_check() { # <target> <log> <command…>
	local target="$1" log="$2"
	shift 2
	echo "==> $target"
	if "$@" 2>&1 | tee "$log"; then
		results+=("$target")
	else
		failed+=("$target")
	fi
}

check_args=("${verify[@]+"${verify[@]}"}")

# 3. macOS, natively.
if wants mac; then
	run_check mac "$build_dir/voice-feasibility/mac.log" \
		"$bin" check "${model_args[@]}" --wavs "$wavs" "${check_args[@]+"${check_args[@]}"}"
fi

# 4. Linux, in the container. The monorepo and the models are mounted read-only. The target folder and Cargo's
#    registry live in Docker volumes, kept between runs: rustc crashes (SIGBUS) writing its archives into a folder
#    shared from macOS.
if wants linux-arm64 || wants linux-amd64; then
	command -v docker >/dev/null || {
		echo "voice-feasibility: docker is needed for the Linux targets" >&2
		exit 1
	}
	image=koecode-voice-feasibility:ubuntu24.04
	container_models=(--models /models/download)
	mounts=(-v "$repo:/repo:ro" -v "$models:/models/download:ro" -v "$assets:/models/assets:ro")
	if [[ -d "$local_copy" ]]; then
		mounts+=(-v "$local_copy:/models/local:ro")
		container_models+=(--models /models/local)
	fi
	container_models+=(--models /models/assets)
	cargo_build="cd /repo/desktop && cargo build --locked -p koe-voice --features dev --bin koe-voice-feasibility"
	if wants linux-arm64; then
		echo "==> image (linux/arm64)"
		docker build --platform linux/arm64 -t "$image" -f "$desktop/scripts/voice-feasibility/Dockerfile" \
			"$desktop/scripts/voice-feasibility"
		run_check linux-arm64 "$build_dir/voice-feasibility/linux-arm64.log" docker run --rm --platform linux/arm64 \
			"${mounts[@]}" -v koecode-voice-feasibility-target-arm64:/build \
			-v koecode-voice-feasibility-cargo-arm64:/opt/cargo/registry -e CARGO_TARGET_DIR=/build "$image" \
			bash -c "$cargo_build && echo '==> runtime libraries' && ldd /build/debug/koe-voice-feasibility \
				&& /build/debug/koe-voice-feasibility check ${container_models[*]} \
					--wavs /repo/android/app/src/androidTest/assets/voice ${check_args[*]+"${check_args[*]}"}"
	fi
	# x86_64: built only, cross-compiled from the arm64 container (Dockerfile.x86_64 says why).
	if wants linux-amd64; then
		echo "==> image (x86_64 cross)"
		docker build --platform linux/arm64 -t "$image-x86_64" -f "$desktop/scripts/voice-feasibility/Dockerfile.x86_64" \
			"$desktop/scripts/voice-feasibility"
		bin_x86_64=/build/x86_64-unknown-linux-gnu/debug/koe-voice-feasibility
		run_check linux-amd64 "$build_dir/voice-feasibility/linux-amd64.log" docker run --rm --platform linux/arm64 \
			"${mounts[@]}" -v koecode-voice-feasibility-target-x86_64:/build \
			-v koecode-voice-feasibility-cargo-arm64:/opt/cargo/registry -e CARGO_TARGET_DIR=/build "$image-x86_64" \
			bash -c "$cargo_build --target x86_64-unknown-linux-gnu \
				&& x86_64-linux-gnu-readelf -h $bin_x86_64 | grep -E 'Class|Machine' \
				&& echo '==> runtime libraries' && x86_64-linux-gnu-readelf -d $bin_x86_64 | grep NEEDED"
	fi
fi

# 5. The same results on macOS and on Linux.
if wants mac && wants linux-arm64 && [[ " ${results[*]-} " == *" mac "* && " ${results[*]-} " == *" linux-arm64 "* ]]; then
	echo "==> same results on macOS and Linux arm64"
	mac_results=$(grep '^RESULT ' "$build_dir/voice-feasibility/mac.log")
	linux_results=$(grep '^RESULT ' "$build_dir/voice-feasibility/linux-arm64.log")
	if [[ "$mac_results" == "$linux_results" ]]; then
		echo "$mac_results"
		results+=(same-results)
	else
		printf 'macOS:\n%s\nLinux arm64:\n%s\n' "$mac_results" "$linux_results"
		failed+=(same-results)
	fi
fi

echo
for t in "${results[@]+"${results[@]}"}"; do printf '  ok      %s\n' "$t"; done
for t in "${failed[@]+"${failed[@]}"}"; do printf '  FAILED  %s\n' "$t"; done
[[ ${#failed[@]} -eq 0 ]]
