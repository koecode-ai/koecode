# The clean Ubuntu machine of the package gate (scripts/package-gate.sh): ubuntu:24.04 with systemd as PID 1
# (logind, a D-Bus system bus, pam_systemd and polkit, so `su -l koe` opens a real login session with its user
# manager and its session bus) and an unprivileged user, koe (uid 1000), with linger off.
#
# Nothing of KoeCode is in it: the gate installs the .deb with apt, or copies the AppImage into koe's home. What it
# carries besides a clean system is what drives the app from outside: Xvfb (a display), WebKitWebDriver (Ubuntu's
# webkit2gtk-driver) and tauri-driver, which sits in front of it; socat lets the Mac reach tauri-driver, which
# only listens on the container's loopback; xdotool drives the native menus (GTK), which WebDriver cannot reach.
# The same image also stands for a system without systemd when it runs with another PID 1. sudo is there only for Tauri's updater of the .deb: koe may run dpkg
# as root without a password, and nothing else.
#
# Built for the architecture of the packages. tauri-driver is compiled in the packages' build image
# (scripts/package/Dockerfile, built by scripts/package.sh), passed as BUILDER.
#
# Run privileged with a private cgroup namespace and tmpfs on /run (see scripts/package-gate.sh); STOPSIGNAL makes
# `docker stop` a clean shutdown.
ARG BUILDER=koecode-desktop-package:ubuntu22.04-arm64

FROM ${BUILDER} AS driver
ARG TAURI_DRIVER_VERSION=2.1.0
RUN cargo install tauri-driver --version "$TAURI_DRIVER_VERSION" --locked --root /opt/tauri-driver

FROM ubuntu:24.04

ENV DEBIAN_FRONTEND=noninteractive
# git: the engine's first requirement (projects are git folders); procps: pgrep and ps for the gate's checks.
# libasound2t64: ALSA, which every desktop system has and the AppImage therefore leaves out (it is on AppImage's
# list of libraries a desktop provides); this image is a server's, so it is added to stand for a desktop.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		systemd systemd-sysv dbus dbus-user-session libpam-systemd polkitd \
		ca-certificates git procps sudo socat xvfb xauth xdotool webkit2gtk-driver libasound2t64 \
	&& rm -rf /var/lib/apt/lists/* \
	&& systemctl mask getty@tty1.service console-getty.service systemd-networkd-wait-online.service \
	&& (userdel --remove ubuntu 2>/dev/null || true) \
	&& useradd --create-home --uid 1000 --shell /bin/bash koe \
	&& printf 'koe ALL=(root) NOPASSWD: /usr/bin/dpkg\n' >/etc/sudoers.d/koe-dpkg \
	&& chmod 0440 /etc/sudoers.d/koe-dpkg

COPY --from=driver /opt/tauri-driver/bin/tauri-driver /usr/local/bin/tauri-driver

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
