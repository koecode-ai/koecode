# SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
# SPDX-License-Identifier: GPL-3.0-or-later

# The Linux engine container of scripts/docker-engine.sh: Debian with the koecode engine from dist/, git and
# Claude Code (official installer), run by an unprivileged user.
#
# No secret goes into the image: Claude Code's token arrives as
# CLAUDE_CODE_OAUTH_TOKEN when the container starts.
FROM debian:stable-slim

# curl: Claude Code's installer and the engine's hooks (curl to the engine);
# procps: ps and pgrep, to look at the engine's processes.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl git procps \
	&& rm -rf /var/lib/apt/lists/*

ARG KOE_UID=1000
RUN useradd --create-home --uid "$KOE_UID" --shell /bin/bash koe

COPY koecode /usr/local/bin/koecode
COPY engine-ctl /usr/local/bin/engine-ctl
# The engine's start, stop and pair (scripts/lib/engine.sh).
COPY engine.sh /usr/local/lib/koecode/engine.sh

USER koe
WORKDIR /home/koe
ENV SHELL=/bin/bash \
	PATH=/home/koe/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
	DISABLE_AUTOUPDATER=1

# Claude Code's official installer puts the CLI in ~/.local/bin, which
# Debian's ~/.profile adds to the login shell's PATH (the engine starts the
# CLI through a login shell). The first-run onboarding is marked done: the
# token replaces the login and the engine cannot answer a theme picker.
ARG CLAUDE_VERSION=stable
RUN curl -fsSL https://claude.ai/install.sh | bash -s "$CLAUDE_VERSION" \
	&& claude --version \
	&& printf '{"hasCompletedOnboarding": true}\n' > /home/koe/.claude.json \
	&& mkdir -p /home/koe/.claude /home/koe/koecode

EXPOSE 8765
CMD ["engine-ctl", "boot"]
