# koe-voice

This Rust crate handles desktop audio locally. The [TypeScript adapter](../../packages/voice/)
receives levels, events and completed utterances through the Tauri plugin.
See [device routing](src/routes/).

## Audio pipeline

- `audio` captures mono PCM at 16 kHz in 512-sample frames with cpal.
  The playback gate keeps the microphone from transcribing the app's own output.
- `sherpa` uses bundled Silero for voice activity detection, Parakeet for
  recognition, and Kokoro or Piper for speech. Long utterances are decoded in
  overlapping work with capture and joined by `ChainedDecode`.
- `routes` and `platform` monitor devices, suspend events and microphone access.
  `engine` connects these services to the adapter through the JSON messages
  defined in `src/engine/protocol.rs`.
- `speech` queues sentences for playback. `tone` generates notification sounds.

## Models and attribution

The catalogue pins model URLs, sizes, checksums and licences. Downloads
move from absent through downloading and installing to installed or failed.
Cancelling keeps partial data for a range request. Installation verifies
the checksum before unpacking. Development builds can use complete model
directories under `KOE_VOICE_LOCAL_MODELS`.

The plugin exposes `model_download`, `model_cancel`, `model_delete` and
`voices`. Select a voice by its catalogue ID in `VoiceAudioSettings.speech.voiceId`.
Keep the model licence, attribution, source and delivery method in
[third-party.json](third-party.json) when updating the catalogue.

## Development

From `desktop/`, run `cargo test --locked -p koe-voice`. The optional
`dev` feature enables diagnostics. The release check rejects builds that
include development commands. See [desktop checks](../../docs/development.md).

## Linux packaging

What the `.deb` (and the other Linux packages) must carry for the voice. The package declares it in
`bundle.linux.deb` of `src-tauri/tauri.conf.json` (see the app's [README](../../README.md)).

- **Run-time dependencies**: `libasound2t64 | libasound2` (ALSA, for `cpal`), plus `libstdc++6`, `libgcc-s1` and
  `libc6`. sherpa-onnx, ONNX Runtime and espeak-ng are linked in statically. On desktops with PipeWire or PulseAudio,
  ALSA reaches them through `pipewire-alsa` or `libasound2-plugins`, which desktop distributions install already; the
  package recommends them (`Recommends: pipewire-alsa | libasound2-plugins`) and does not depend on them.
- **Root certificates**: `ca-certificates`, for the downloads. Without them voice still starts and a download fails.
- **Build dependencies**: `build-essential`, `pkg-config` and `libasound2-dev`.
- **No microphone**: nothing to depend on; voice says so in the bar (`no_device`) and does not start.
- **Models and voices**: downloaded by the app on demand into `<app data>/voice-models/`; none is in the package.
- **Third-party attributions**: [`third-party.json`](third-party.json) (`koe-third-party/1`), for the Licenses view.
  `src/tests/third_party_test.rs` keeps it in step with `Cargo.lock`.
- **macOS**: the microphone's usage description in English and Spanish is part of the app bundle
  (`src-tauri/Info.plist`, `src-tauri/macos/{en,es}.lproj/InfoPlist.strings`).
