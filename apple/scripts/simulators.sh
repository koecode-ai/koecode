#!/bin/bash
# KoeCode's simulators: one iPhone and one iPad, by name, shared by every script and session of the
# machine. The scripts that need a simulator (capture-views.sh, screenshots.sh, ios-scenarios.sh) and the
# sessions that check something by hand use these two, never one of their own:
#
#   «KoeCode iPhone»  the newest iPhone Pro (not Max) of the newest iOS runtime installed;
#   «KoeCode iPad»    the newest iPad Pro 11-inch of that runtime.
#
# The first use creates the one it needs; nothing else is ever created. Whoever boots a simulator shuts it
# down when done, and one already booted (by the user, in Xcode) is left as it was. The Simulator app is
# never opened: simctl and xcodebuild work without its window.
#
# Two runs at once wait for each other: each holds a lock on the device while it uses it (a folder under
# ~/Library/Caches/KoeCode/simulators, with the holder's pid), and the next one waits until it is released,
# or until the holder's process is gone. Why waiting rather than a clone per run: a clone is a whole device
# folder (several GB once booted) for each concurrent run, created and deleted every time, on a disk that is
# often short; a cold clone also boots slower than the waiting costs, since a run that needs the simulator
# takes a few minutes.
#
# As a command, for a session or a terminal:
#   scripts/simulators.sh udid iphone|ipad        prints the device's UDID (creating it the first time)
#   scripts/simulators.sh run iphone|ipad -- cmd  holds the device, boots it if needed, runs cmd with
#                                                 KOECODE_SIM_UDID set, then shuts down what it booted
#   scripts/simulators.sh selftest                checks the lock without any simulator
#
# From a script:
#   source "$root/scripts/simulators.sh"
#   trap koe_sim_release EXIT
#   udid="$(koe_sim_udid iphone)"
#   koe_sim_acquire "$udid"            # waits for the lock, boots if needed
#   …                                  # koe_sim_release shuts down what this run booted, and unlocks
#
# Env: KOECODE_SIM_WAIT  seconds to wait for a device another run holds (default 1800);
#      KOECODE_SIM_LOCKS the locks' folder (default ~/Library/Caches/KoeCode/simulators).

KOE_SIM_IPHONE_NAME="KoeCode iPhone"
KOE_SIM_IPAD_NAME="KoeCode iPad"
KOE_SIM_LOCKS="${KOECODE_SIM_LOCKS:-$HOME/Library/Caches/KoeCode/simulators}"
# What this run holds and booted, released by koe_sim_release.
KOE_SIM_HELD=()
KOE_SIM_BOOTED=()

koe_sim_say() { printf 'simulators: %s\n' "$*" >&2; }

# koe_sim_name <iphone|ipad>: the device's name.
koe_sim_name() {
    case "$1" in
        iphone) printf '%s\n' "$KOE_SIM_IPHONE_NAME" ;;
        ipad) printf '%s\n' "$KOE_SIM_IPAD_NAME" ;;
        *) koe_sim_say "unknown device «${1}» (iphone or ipad)"; return 2 ;;
    esac
}

# koe_sim_udid <iphone|ipad>: the UDID of KoeCode's device of that kind, created the first time.
koe_sim_udid() {
    local kind="$1" name udid spec devicetype runtime
    name="$(koe_sim_name "$kind")" || return
    udid="$(xcrun simctl list devices available | grep -F "    $name (" | head -1 \
        | sed -E 's/.*\(([0-9A-F-]{36})\).*/\1/')"
    if [ -n "$udid" ]; then
        printf '%s\n' "$udid"
        return 0
    fi
    # The runtimes list their device types newest first.
    spec="$(xcrun simctl list -j runtimes available | python3 -I -c '
import json, sys
kind = sys.argv[1]
def version(r):
    return tuple(int(p) for p in r["version"].split(".") if p.isdigit())
def fits(d):
    if kind == "iphone":
        return d.get("productFamily") == "iPhone" and d["name"].endswith(" Pro")
    return d.get("productFamily") == "iPad" and d["name"].startswith("iPad Pro 11")
runtimes = sorted((r for r in json.load(sys.stdin)["runtimes"]
                   if r.get("platform") == "iOS" and r.get("isAvailable")), key=version)
for r in reversed(runtimes):
    types = [d for d in r.get("supportedDeviceTypes", []) if fits(d)]
    if types:
        print(types[0]["identifier"], r["identifier"])
        break
' "$kind")" || true
    read -r devicetype runtime <<<"$spec"
    if [ -z "${runtime:-}" ]; then
        koe_sim_say "no iOS runtime installed has a device for «${name}» (Xcode > Settings > Components)"
        return 1
    fi
    udid="$(xcrun simctl create "$name" "$devicetype" "$runtime")" || {
        koe_sim_say "could not create «${name}» ($devicetype, $runtime)"
        return 1
    }
    koe_sim_say "created «${name}» ($devicetype, $runtime): $udid"
    printf '%s\n' "$udid"
}

# koe_sim_lock <udid>: takes the device's lock, waiting while another live process holds it.
koe_sim_lock() {
    local udid="$1" lock waited=0 limit="${KOECODE_SIM_WAIT:-1800}" holder
    lock="$KOE_SIM_LOCKS/$udid.lock"
    mkdir -p "$KOE_SIM_LOCKS"
    while ! mkdir "$lock" 2>/dev/null; do
        holder="$(cat "$lock/pid" 2>/dev/null || true)"
        if [ -n "$holder" ] && ! kill -0 "$holder" 2>/dev/null; then
            # Its holder died without releasing it.
            rm -rf "$lock"
            continue
        fi
        if [ -z "$holder" ] && [ "$waited" -ge 5 ]; then
            # A lock that never got its pid: its holder died between the two steps.
            rm -rf "$lock"
            continue
        fi
        if [ "$waited" -ge "$limit" ]; then
            koe_sim_say "gave up after ${limit}s waiting for $udid (held by pid ${holder:-?})"
            return 1
        fi
        if [ $((waited % 60)) -eq 0 ]; then
            koe_sim_say "waiting for $udid, in use by pid ${holder:-?}"
        fi
        sleep 1
        waited=$((waited + 1))
    done
    printf '%s\n' "$$" >"$lock/pid"
    KOE_SIM_HELD+=("$udid")
}

# koe_sim_booted <udid>: whether the device is booted.
koe_sim_booted() {
    xcrun simctl list devices | grep -F "($1)" | grep -q "(Booted)"
}

# koe_sim_acquire <udid>: holds the device and boots it if it was not, noting it to shut it down later.
koe_sim_acquire() {
    local udid="$1"
    koe_sim_lock "$udid" || return
    if ! koe_sim_booted "$udid"; then
        xcrun simctl boot "$udid" 2>/dev/null || true
        KOE_SIM_BOOTED+=("$udid")
    fi
    xcrun simctl bootstatus "$udid" -b >/dev/null
}

# koe_sim_note_booted <udid>: a device this run booted by other means (xcodebuild test boots its destination).
koe_sim_note_booted() {
    KOE_SIM_BOOTED+=("$1")
}

# koe_sim_release: shuts down what this run booted and releases its locks. Safe to call twice.
koe_sim_release() {
    local udid
    for udid in ${KOE_SIM_BOOTED[@]+"${KOE_SIM_BOOTED[@]}"}; do
        xcrun simctl shutdown "$udid" >/dev/null 2>&1 || true
    done
    KOE_SIM_BOOTED=()
    for udid in ${KOE_SIM_HELD[@]+"${KOE_SIM_HELD[@]}"}; do
        if [ "$(cat "$KOE_SIM_LOCKS/$udid.lock/pid" 2>/dev/null)" = "$$" ]; then
            rm -rf "$KOE_SIM_LOCKS/$udid.lock"
        fi
    done
    KOE_SIM_HELD=()
}

# The lock's own test: no simulator, a temporary locks folder.
koe_sim_selftest() {
    local dir rc=0 other
    dir="$(mktemp -d)"
    KOE_SIM_LOCKS="$dir"
    KOECODE_SIM_WAIT=3
    koe_sim_lock "TEST-UDID" || { echo "selftest: the first lock failed" >&2; rc=1; }
    [ "$(cat "$dir/TEST-UDID.lock/pid")" = "$$" ] || { echo "selftest: the lock does not hold this pid" >&2; rc=1; }
    # Another process waits for it, and gives up after KOECODE_SIM_WAIT.
    if (KOE_SIM_HELD=(); KOE_SIM_LOCKS="$dir" KOECODE_SIM_WAIT=2 bash -c \
        "source '${BASH_SOURCE[0]}'; KOE_SIM_LOCKS='$dir'; koe_sim_lock TEST-UDID" 2>/dev/null); then
        echo "selftest: a second process took a held lock" >&2
        rc=1
    fi
    koe_sim_release
    [ ! -e "$dir/TEST-UDID.lock" ] || { echo "selftest: release left the lock" >&2; rc=1; }
    # A lock whose holder is gone is taken over.
    mkdir "$dir/STALE.lock"
    sh -c 'exit 0' & other=$!
    wait "$other"
    printf '%s\n' "$other" >"$dir/STALE.lock/pid"
    koe_sim_lock "STALE" || { echo "selftest: a dead holder's lock was not taken over" >&2; rc=1; }
    koe_sim_release
    rm -rf "$dir"
    [ "$rc" -eq 0 ] && echo "simulators: the lock waits for a live holder, takes over a dead one's and is released"
    return "$rc"
}

# As a command.
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
    set -euo pipefail
    case "${1:-}" in
        udid)
            [ $# -eq 2 ] || { echo "usage: $0 udid iphone|ipad" >&2; exit 2; }
            koe_sim_udid "$2"
            ;;
        run)
            [ $# -ge 4 ] && [ "$3" = "--" ] || { echo "usage: $0 run iphone|ipad -- command…" >&2; exit 2; }
            kind="$2"
            shift 3
            trap koe_sim_release EXIT
            trap 'exit 130' INT TERM
            KOECODE_SIM_UDID="$(koe_sim_udid "$kind")"
            export KOECODE_SIM_UDID
            koe_sim_acquire "$KOECODE_SIM_UDID"
            "$@"
            ;;
        selftest)
            koe_sim_selftest
            ;;
        *)
            echo "usage: $0 udid iphone|ipad | run iphone|ipad -- command… | selftest" >&2
            exit 2
            ;;
    esac
fi
