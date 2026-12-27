#!/usr/bin/env bash
# Makes the demo folder's video and audio (FakeDomain.DEMO_OTHER_FILES), our own: ffmpeg's test pattern and a
# tone, nothing taken from elsewhere. Run it from this folder when they need to change; the files are committed.
#
#   demo.mp4: 6 s, 640 × 360, H.264 baseline and AAC (what every Android plays), the moov atom first.
#   voz.m4a:  8 s of a 330 Hz tone in AAC.
set -euo pipefail
cd "$(dirname "$0")"
ffmpeg -y -hide_banner -loglevel error \
    -f lavfi -i "testsrc2=size=640x360:rate=24:duration=6" -f lavfi -i "sine=frequency=440:duration=6" \
    -c:v libx264 -profile:v baseline -pix_fmt yuv420p -crf 32 -c:a aac -b:a 64k -movflags +faststart -shortest demo.mp4
ffmpeg -y -hide_banner -loglevel error \
    -f lavfi -i "sine=frequency=330:duration=8,volume=0.5" -c:a aac -b:a 64k -movflags +faststart voz.m4a
