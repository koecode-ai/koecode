# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# The clean Linux machine of scripts/test-installer.sh: Debian with systemd as
# PID 1 (logind, a D-Bus system bus and pam_systemd, so `su -l koe` opens a
# real login session with its user manager) and an unprivileged user, koe,
# with linger off. No koecode in it: the test installs it with the
# installer, from a local release site mounted on /test.
#
# Run privileged with a private cgroup namespace and tmpfs on /run (see
# scripts/test-installer.sh); STOPSIGNAL makes `docker stop` a clean shutdown.
FROM debian:stable-slim

# curl and openssl: the installer's download and Ed25519 check (OpenSSL 3);
# git: doctor's first requirement; procps: pgrep for the checks.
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
