#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# make-dmg.sh <app> <dmg>: the Mac app's disk image, with the app next to a link to Applications to
# drag it onto. Opened from the image instead, macOS runs the app from a read-only path of its own,
# where it can neither update itself nor register its engine.
set -euo pipefail
app=$1 dmg=$2
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
ditto "$app" "$stage/$(basename "$app")"
ln -s /Applications "$stage/Applications"
hdiutil create -volname KoeCode -srcfolder "$stage" -format UDZO "$dmg"
