#!/usr/bin/env bash
# Downloads the voice models outside the repository (they are never versioned nor packaged): the app
# downloads Parakeet itself (ParakeetModelStore); this copy is for pushing it with adb.
#
#   scripts/voice/fetch_models.sh [vad|parakeet|all]      (default: all)
#
# Destination: $KOE_VOICE_MODELS, default ~/.cache/koecode/voice-models
#   silero_vad.onnx                                  Silero VAD as redistributed by sherpa-onnx
#   sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8/      NVIDIA Parakeet TDT 0.6B v3, int8 (~640 MB)
#
# Copy to the device afterwards:
#   adb -s <serial> push ~/.cache/koecode/voice-models/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8 \
#       /sdcard/Android/data/<package>/files/models/
set -euo pipefail

what="${1:-all}"
dest="${KOE_VOICE_MODELS:-$HOME/.cache/koecode/voice-models}"
base="https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models"
# Parakeet comes from our copy, the one the app downloads (ModelArchive.PARAKEET_V3_INT8), checked with its pin.
parakeet_sha="b9f99ccd44dc60e0b9b07ba4e374a36ef414b8cc78aa68aeb060529d4e6b3e10"
parakeet_url="https://get.koecode.ai/models/$parakeet_sha/sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8.tar.bz2"
mkdir -p "$dest"

fetch_vad() {
  local out="$dest/silero_vad.onnx"
  if [[ -s "$out" ]]; then
    echo "ok   $out (already there)"
  else
    curl -fL --retry 3 -o "$out.part" "$base/silero_vad.onnx"
    mv "$out.part" "$out"
    echo "got  $out"
  fi
  shasum -a 256 "$out"
}

fetch_parakeet() {
  local name="sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8"
  if [[ -s "$dest/$name/tokens.txt" ]]; then
    echo "ok   $dest/$name (already there)"
  else
    local tmp
    tmp="$(mktemp -d "${TMPDIR:-/tmp}/koe-parakeet.XXXXXX")"
    curl -fL --retry 3 -o "$tmp/$name.tar.bz2" "$parakeet_url"
    if [[ "$(shasum -a 256 "$tmp/$name.tar.bz2" | cut -d' ' -f1)" != "$parakeet_sha" ]]; then
      rm -rf "$tmp"
      echo "error: $parakeet_url is not the pinned archive" >&2
      exit 1
    fi
    tar -xjf "$tmp/$name.tar.bz2" -C "$dest"
    rm -rf "$tmp"
    echo "got  $dest/$name"
  fi
  ls -la "$dest/$name"
}

case "$what" in
  vad) fetch_vad ;;
  parakeet) fetch_parakeet ;;
  all) fetch_vad; fetch_parakeet ;;
  *) echo "usage: $0 [vad|parakeet|all]" >&2; exit 2 ;;
esac
