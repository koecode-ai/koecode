# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# The clean Linux machine of the end-to-end test (scripts/test-linux-e2e.sh):
# standard Debian with systemd as PID 1 (logind, a D-Bus
# system bus, pam_systemd and polkit, so `su -l koe` opens a real login
# session with its user manager, as SSH would) and an unprivileged user,
# koe (uid 1000), with linger off.
#
# Nothing of KoeCode is in it: no koecode binary, no engine data and no
# agent CLI. The test installs the engine with the published install.sh
# from a release folder served on the Mac. It is not the image of
# scripts/docker-engine.sh, which carries the engine already.
#
# Run privileged with a private cgroup namespace and tmpfs on /run (see
# scripts/test-linux-e2e.sh); STOPSIGNAL makes `docker stop` and `docker restart`
# a clean shutdown.
FROM debian:stable-slim

# curl and openssl: what the installer needs to download and to check the
# Ed25519 signature (OpenSSL 3); git: the engine's first requirement;
# procps: pgrep and ps for the test's checks.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		systemd systemd-sysv dbus libpam-systemd polkitd \
		ca-certificates curl openssl git procps \
	&& rm -rf /var/lib/apt/lists/* \
	&& systemctl mask getty@tty1.service console-getty.service \
		systemd-networkd-wait-online.service \
	&& useradd --create-home --uid 1000 --shell /bin/bash koe

STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
