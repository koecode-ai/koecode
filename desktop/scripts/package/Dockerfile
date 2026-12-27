# The Linux build machine of the desktop packages (scripts/package.sh): Ubuntu 22.04, the oldest LTS the packages
# support, so the binaries only ask for its glibc and libraries and run on 22.04 and 24.04. Built for the
# architecture of the packages (linux/arm64 on this Mac, linux/amd64 in CI). scripts/check-linux.sh runs the check
# on it too, and on the same machine over ubuntu:24.04 (--build-arg BASE=ubuntu:24.04).
ARG BASE=ubuntu:22.04
FROM ${BASE}

ENV DEBIAN_FRONTEND=noninteractive
# build-essential, pkg-config, libssl-dev: the Rust crates' C parts. libwebkit2gtk-4.1-dev, librsvg2-dev,
# libayatana-appindicator3-dev, libxdo-dev: Tauri on Linux (window, icons, tray, input). libasound2-dev: the voice's
# audio (cpal). file, patchelf, xz-utils, wget: the AppImage bundler (linuxdeploy). git: the engine's version.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		build-essential ca-certificates curl wget file git pkg-config patchelf xz-utils \
		libssl-dev libwebkit2gtk-4.1-dev librsvg2-dev libayatana-appindicator3-dev libxdo-dev libasound2-dev \
	&& rm -rf /var/lib/apt/lists/*

ARG TARGETARCH
ARG RUST_VERSION=1.95.0
ARG NODE_VERSION=22.21.1
ARG GO_VERSION=1.27.5

ENV RUSTUP_HOME=/opt/rustup CARGO_HOME=/opt/cargo GOTOOLCHAIN=local \
	PATH=/opt/cargo/bin:/opt/node/bin:/opt/go/bin:$PATH
RUN curl -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain "$RUST_VERSION" \
	--no-modify-path --component rustfmt,clippy
RUN case "$TARGETARCH" in arm64) node=arm64 ;; amd64) node=x64 ;; *) echo "unsupported $TARGETARCH" >&2; exit 1 ;; esac \
	&& mkdir -p /opt/node \
	&& curl -fsSL "https://nodejs.org/dist/v$NODE_VERSION/node-v$NODE_VERSION-linux-$node.tar.xz" \
		| tar -xJ -C /opt/node --strip-components=1 \
	&& mkdir -p /opt/go \
	&& curl -fsSL "https://go.dev/dl/go$GO_VERSION.linux-$TARGETARCH.tar.gz" | tar -xz -C /opt/go --strip-components=1
# The AppImage bundler is itself an AppImage; Docker has no FUSE, so it runs extracted.
ENV APPIMAGE_EXTRACT_AND_RUN=1
