# The Linux of the voice's feasibility check (scripts/voice-feasibility.sh): Ubuntu LTS with what
# building crates/koe-voice needs. Built for linux/arm64 (run there) and linux/amd64 (compiled only).
FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive
# build-essential: the C++ runtime and linker for the static sherpa-onnx and piper-phonemize libraries;
# pkg-config + libasound2-dev: cpal's ALSA backend.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends build-essential ca-certificates curl pkg-config libasound2-dev \
	&& rm -rf /var/lib/apt/lists/*

ARG RUST_VERSION=1.95.0
ENV RUSTUP_HOME=/opt/rustup CARGO_HOME=/opt/cargo PATH=/opt/cargo/bin:$PATH
RUN curl -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain "$RUST_VERSION" --no-modify-path
