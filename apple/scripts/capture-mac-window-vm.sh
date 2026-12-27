#!/bin/bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Copyright © 2026 Think Big Labs S.L.
#
# The Mac's whole window, taken from the screen of a macOS virtual machine: ViewCaptureTests'
# whole-window captures (mainWindow by default) with KOECODE_CAPTURE_ON_SCREEN=1, the demo content and the in-process fake engine,
# in a throwaway clone of the UI tests' golden VM (tart, `koe-uitest-golden`). Its glass and its
# traffic lights only look right on a screen, and the window never goes on this Mac's: the user's
# KoeCode, its preferences, keychain and socket are never touched.
#
# Usage: scripts/capture-mac-window-vm.sh <output-dir> [derived-data-dir]
#
# - Builds the Mac tests on this Mac (scripts/run-mac-tests.sh, its own test host and
#   DerivedData; KOECODE_BUILD_DIR or the second argument), in the capture's language.
# - Clones the golden VM (APFS: a light copy), boots it without a window, with this Mac's
#   Xcode shared read-only and a work folder, and deletes the clone on the way out. The golden
#   VM is never booted nor changed.
# - In the clone: Xcode's licence accepted (the clone's own copy), the screen at 1440×900 points
#   at 2x, the Dock hidden, screen capture granted to the test host in its TCC database (SIP is
#   off in the golden VM, so no dialog) and in replayd's approvals (no "bypass the private window
#   picker" alert), and the test run there; the test host is brought to the front with `open`.
# - KOECODE_CAPTURE_VM_DIAGNOSE=1 also keeps the guest's whole screen during the run
#   (<output-dir>/vm-screens) and the window bar's views in the test's log.
#
# Env: KOECODE_CAPTURE_LANGUAGE=en|es (en by default),
#      KOECODE_CAPTURE_MAC_TESTS="mainWindow voiceDemo koeWindow planWindow planStepsWindow shopWindow welcomeAgents welcomeLinkPhone projectIconPicker home projectMCPWindow sessionTitleBar", the
#        ViewCaptureTests to run in one run of the VM (mainWindow by default), as scripts/capture-views.sh takes them,
#      KOECODE_CAPTURE_GOLDEN to use another golden VM (koe-uitest-golden),
#      KOECODE_CAPTURE_MIN_FREE_GB, the free space it needs to start (25 GB),
#      KOECODE_CAPTURE_VM_1X=1 to take the window at 1x (1280×800 PNGs) when the VM offers no 2x mode
#        that holds it: for checking a window, never for the website's captures (2x is still preferred).
#
# Writes the PNGs the tests take into <output-dir>, 2560×1600: mainWindow's mac-window-light.png and
# mac-window-dark.png, koeWindow's mac-koe-dark.png, planWindow's mac-plan-dark.png, planStepsWindow's
# mac-plan-steps-dark.png and mac-plan-steps-contract-dark.png, shopWindow's mac-shop-terminal-light.png,
# voiceDemo's mac-demo-1-listening-dark.png … mac-demo-4-koe-dark.png and
# welcomeAgents' welcome-agents-*.png, welcomeLinkPhone's welcome-link-phone-light.png and -dark.png and
# projectIconPicker's mac-project-icon-{light,dark}[-es].png, mac-project-icon-picture-{light,dark}[-es].png and
# mac-project-icon-header-{light,dark}[-es].png, and home's mac-home-{normal,narrow}[-linked]-{light,dark}[-es].png,
# mac-home-{new-project,pairing}-{light,dark}[-es].png, mac-home-voice-guide-{light,dark}[-es].png (the guide's sheet) and
# mac-whats-new[-guide]-{light,dark}[-es].png (the what's-new sheet, and the guide's in its place), and projectMCPWindow's
# mac-project-mcp-store-window-{light,dark}.png and mac-project-mcp-store-save-{light,dark}.png (the «…» menu of aws),
# and sessionTitleBar's mac-title-bar[-chat]-{light,dark}.png (on the terminal, and on the chat), mac-title-{project,session}-menu-{light,dark}.png (the popover
# of the title's project or session open) and mac-title-sidebar-hidden-{light,dark}.png.
set -euo pipefail

[ $# -ge 1 ] || { echo "usage: $0 <output-dir> [derived-data-dir]" >&2; exit 2; }
cd "$(dirname "$0")/.."
mkdir -p "$1"
OUT="$(cd "$1" && pwd)"
DERIVED="${2:-${KOECODE_BUILD_DIR:-${TMPDIR:-/tmp}/koecode-captures}}"
LANGUAGE="${KOECODE_CAPTURE_LANGUAGE:-en}"
GOLDEN="${KOECODE_CAPTURE_GOLDEN:-koe-uitest-golden}"
MIN_FREE_GB="${KOECODE_CAPTURE_MIN_FREE_GB:-25}"
VM="koe-capture-$$"
TESTS=()
for test in ${KOECODE_CAPTURE_MAC_TESTS:-mainWindow}; do TESTS+=("'-only-testing:macOSTests/ViewCaptureTests/$test()'"); done
WORK="$DERIVED/capture-vm"
GUEST_WORK="/Volumes/My Shared Files/work"
XCODE="$(xcode-select -p | sed 's|/Contents/Developer$||')"
GUEST_PASSWORD=admin   # the golden VM's user, admin/admin (Cirrus Labs base image)

log() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'capture-mac-window-vm: %s\n' "$*" >&2; exit 1; }
free_gb() { df -g / | awk 'NR==2 {print $4}'; }
guest() { tart exec "$VM" /bin/bash -lc "$1"; }
guest_sudo() { tart exec "$VM" /bin/bash -lc "echo '$GUEST_PASSWORD' | sudo -S -p '' /bin/bash -c $(printf '%q' "$1")"; }

command -v tart >/dev/null || die "tart is not installed"
tart list --quiet | grep -qx "$GOLDEN" || die "no golden VM $GOLDEN (tart list)"
(( $(free_gb) >= MIN_FREE_GB )) || die "only $(free_gb) GB free, $MIN_FREE_GB needed"

log "Building the Mac tests ($LANGUAGE)"
built=$(KOECODE_MAC_TESTS_BUILD_ONLY=1 KOECODE_MAC_TESTS_LANGUAGE="$LANGUAGE" \
    scripts/run-mac-tests.sh "$DERIVED" COMPILER_INDEX_STORE_ENABLE=NO -quiet | tail -1)
XCTESTRUN="${built##*: }"
[ -f "$XCTESTRUN" ] || die "no .xctestrun after the build ($built)"

# What the clone sees: the products and the .xctestrun beside them, as __TESTROOT__ wants.
# In one tar: the virtiofs share breaks the symlinks inside the frameworks (Sparkle's).
rm -rf "$WORK"
mkdir -p "$WORK/products" "$WORK/out"
tar -C "$(dirname "$XCTESTRUN")" -cf "$WORK/products/products.tar" \
    --exclude '*.swiftmodule' --exclude '*.swiftdoc' --exclude '*.dSYM' Debug
cp "$XCTESTRUN" "$WORK/products/tests.xctestrun"

# The guest's screen: the mode of 1440×900 points at 2x, or the closest 2x mode that holds the
# window (1280×800) under the menu bar; with the argument 1x (KOECODE_CAPTURE_VM_1X=1) and no such
# mode, the same choice among the 1x modes. The modes are listed in the run's output.
cat > "$WORK/display.swift" <<'EOF'
import CoreGraphics
import Foundation
let display = CGMainDisplayID()
let options = [kCGDisplayShowDuplicateLowResolutionModes: true] as CFDictionary
let modes = (CGDisplayCopyAllDisplayModes(display, options) as? [CGDisplayMode]) ?? []
for mode in modes { print("mode \(mode.width)×\(mode.height) pt, \(mode.pixelWidth)×\(mode.pixelHeight) px") }
func holding(scale: Int) -> CGDisplayMode? {
    let fit = modes.filter { $0.pixelWidth == scale * $0.width && $0.width >= 1280 && $0.height >= 860 }
    return fit.first(where: { $0.width == 1440 && $0.height == 900 })
        ?? fit.min(by: { $0.width * $0.height < $1.width * $1.height })
}
let allows1x = CommandLine.arguments.dropFirst().first == "1x"
guard let mode = holding(scale: 2) ?? (allows1x ? holding(scale: 1) : nil) else {
    print("no \(allows1x ? "2x nor 1x" : "2x") mode that holds a 1280×800 window"); exit(1)
}
var config: CGDisplayConfigRef?
CGBeginDisplayConfiguration(&config)
CGConfigureDisplayWithDisplayMode(config, display, mode, nil)
let error = CGCompleteDisplayConfiguration(config, .permanently)
print("display \(mode.width)×\(mode.height) pt at \(mode.pixelWidth / mode.width)x (\(error == .success ? "set" : "error \(error.rawValue)"))")
exit(error == .success ? 0 : 1)
EOF

# Again before the clone, which grows on this Mac while it runs: the build may have used the room.
(( $(free_gb) >= MIN_FREE_GB )) || die "only $(free_gb) GB free before the clone, $MIN_FREE_GB needed"
log "Cloning $GOLDEN as $VM"
tart clone "$GOLDEN" "$VM"
trap 'kill ${ACTIVATOR:-} ${SCREENS:-} 2>/dev/null || true; tart stop "$VM" >/dev/null 2>&1 || true; tart delete "$VM" >/dev/null 2>&1 || true' EXIT
trap 'exit 1' INT TERM
tart set "$VM" --cpu 4 --memory 8192 --display 1440x900pt
tart run "$VM" --no-graphics --dir="xcode:$XCODE:ro" --dir="work:$WORK" >"$DERIVED/capture-vm.log" 2>&1 &
for _ in $(seq 1 90); do
    tart exec "$VM" /usr/bin/true >/dev/null 2>&1 && break
    sleep 2
done
tart exec "$VM" /usr/bin/true >/dev/null 2>&1 || die "$VM did not start ($DERIVED/capture-vm.log)"
log "$VM is up: macOS $(guest 'sw_vers -productVersion')"

# Xcode, shared from this Mac, has a newer license than the golden VM accepted: it is accepted in
# this clone, its own copy of the system, never in the golden VM, with
# Xcode's first launch if it asks for it, as the golden VM's setup did.
guest_sudo "xcodebuild -license accept && { xcodebuild -checkFirstLaunchStatus || xcodebuild -runFirstLaunch; }" \
    || die "could not accept Xcode's licence in $VM"

guest "swift '$GUEST_WORK/display.swift' $([ "${KOECODE_CAPTURE_VM_1X:-}" = 1 ] && echo 1x)" \
    || die "could not set the VM's screen to a mode for the window"

# Screen capture for the test host, written as the golden VM's setup writes its permissions.
guest_sudo "sqlite3 '/Library/Application Support/com.apple.TCC/TCC.db' \"INSERT OR REPLACE INTO access
    (service, client, client_type, auth_value, auth_reason, auth_version, csreq, policy_id,
     indirect_object_identifier_type, indirect_object_identifier, indirect_object_code_identity, flags, last_modified)
    VALUES ('kTCCServiceScreenCapture', 'ai.koecode.mac.testhost', 0, 2, 4, 1, NULL, NULL, 0, 'UNUSED', NULL, 0,
            CAST(strftime('%s','now') AS INTEGER));\" && killall tccd 2>/dev/null; true"

# Since macOS 15 a screen capture also asks, once a month, to "bypass the system private window
# picker": the alert stays in front of the window, which is then not the active one. Screen
# capture is granted above, so its approval goes where replayd keeps it (per user, outside TCC),
# for the test host only: an app under its bundle's URL, a command under its path, as already
# alerted and hinted (replayd's own keys).
cat > "$WORK/approve.swift" <<'EOF'
import Foundation
let url = FileManager.default.homeDirectoryForCurrentUser
    .appendingPathComponent("Library/Group Containers/group.com.apple.replayd/ScreenCaptureApprovals.plist")
try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
var approvals = (try? PropertyListSerialization.propertyList(from: Data(contentsOf: url), format: nil)) as? [String: Any] ?? [:]
let later = Date(timeIntervalSince1970: 4_070_908_800)   // 2099-01-01
for key in CommandLine.arguments.dropFirst() {
    approvals[key] = ["kScreenCaptureApprovalLastAlerted": later, "kScreenCaptureApprovalLastUsed": Date(),
                      "kScreenCapturePrivacyHintDate": later, "kScreenCapturePrivacyHintPolicy": 2_592_000]
}
try PropertyListSerialization.data(fromPropertyList: approvals, format: .xml, options: 0).write(to: url)
print("approved: \(CommandLine.arguments.dropFirst().joined(separator: ", "))")
EOF
approve() { guest "swift '$GUEST_WORK/approve.swift' $* && { killall replayd 2>/dev/null; true; }"; }
# The test host as the guest launches it: its replayd keys an approval by the app's file URL.
GUEST_APP="$(guest 'printf %s "$HOME"')/capture/Debug/KoeCode.app"
approve "'file://$GUEST_APP/'"

# The Dock hidden, once it has slid away: the window keeps its 800 points under the menu bar.
guest "defaults write com.apple.dock autohide -bool true && killall Dock && sleep 5"

# Diagnosis (KOECODE_CAPTURE_VM_DIAGNOSE=1): the guest's whole screen, before the test and every
# two seconds while it runs, into <output-dir>/vm-screens; screen capture is granted to the clone's
# tart guest agent for it, as to the test host. The test also logs what its window's bar holds.
DIAGNOSE="${KOECODE_CAPTURE_VM_DIAGNOSE:-0}"
DUMP_ENV=""
if [ "$DIAGNOSE" = 1 ]; then
    mkdir -p "$WORK/screens"
    agents=$(guest "ps -axo comm= | grep '/tart-guest-agent\$' | head -1; command -v tart-guest-agent || true")
    for agent in $(printf '%s\n' "$agents" | sort -u); do
        log "Screen capture for the guest agent $agent"
        guest_sudo "sqlite3 '/Library/Application Support/com.apple.TCC/TCC.db' \"INSERT OR REPLACE INTO access
            (service, client, client_type, auth_value, auth_reason, auth_version, csreq, policy_id,
             indirect_object_identifier_type, indirect_object_identifier, indirect_object_code_identity, flags, last_modified)
            VALUES ('kTCCServiceScreenCapture', '$agent', 1, 2, 4, 1, NULL, NULL, 0, 'UNUSED', NULL, 0,
                    CAST(strftime('%s','now') AS INTEGER));\""
    done
    guest_sudo "killall tccd 2>/dev/null; true"
    approve "$(for agent in $(printf '%s\n' "$agents" | sort -u); do
        printf "'%s' " "$agent" "$(guest "readlink -f '$agent'")"; done)"
    guest "plutil -p \"\$HOME/Library/Group Containers/group.com.apple.replayd/ScreenCaptureApprovals.plist\"" \
        > "$WORK/screens/approvals.txt" 2>&1 || true
    sleep 2
    guest "screencapture -x '$GUEST_WORK/screens/0-before.png'" || true
    ( for i in $(seq -w 1 40); do
          tart exec "$VM" /usr/sbin/screencapture -x "$GUEST_WORK/screens/$i.png" >/dev/null 2>&1 || true
          sleep 2
      done ) &
    SCREENS=$!
    DUMP_ENV="TEST_RUNNER_KOECODE_CAPTURE_TOOLBAR_DUMP=1"
fi

# The test host asks to come to the front (a `.activate-<name>` file in the capture folder,
# ViewCaptureTests' screenCapture): opened again by LaunchServices, it becomes the active app.
( seen=" "
  while true; do
      for request in "$WORK/out"/.activate-*; do
          [ -e "$request" ] || continue
          case "$seen" in *" ${request##*/} "*) continue ;; esac
          seen="$seen${request##*/} "
          tart exec "$VM" /usr/bin/open "$GUEST_APP" >/dev/null 2>&1 || true
      done
      sleep 0.3
  done ) &
ACTIVATOR=$!

log "Taking the window in $VM"
# The Xcode of this Mac may insert a library this macOS does not have (libRPAC): left out then.
guest "rm -rf ~/capture && mkdir ~/capture && tar -C ~/capture -xf '$GUEST_WORK/products/products.tar' \
    && cp '$GUEST_WORK/products/tests.xctestrun' ~/capture/ \
    && { [ -e /usr/lib/libRPAC.dylib ] || sed -i '' -e 's|:/usr/lib/libRPAC.dylib||' \
            -e 's|<string>/usr/lib/libRPAC.dylib</string>|<string></string>|' ~/capture/tests.xctestrun; } \
    && cd ~/capture && TEST_RUNNER_KOECODE_CAPTURE_DIR='$GUEST_WORK/out' TEST_RUNNER_KOECODE_CAPTURE_ON_SCREEN=1 $DUMP_ENV \
    xcodebuild test-without-building -xctestrun tests.xctestrun -derivedDataPath ~/capture/dd \
        -destination 'platform=macOS' -parallel-testing-enabled NO \
        ${TESTS[*]} > '$GUEST_WORK/test.log' 2>&1" \
    && tested=1 || tested=0
kill "$ACTIVATOR" 2>/dev/null || true

if [ "$DIAGNOSE" = 1 ]; then
    kill "$SCREENS" 2>/dev/null || true
    rm -rf "$OUT/vm-screens" && cp -R "$WORK/screens" "$OUT/vm-screens"
    grep '^ViewCaptureTests:' "$WORK/test.log" > "$OUT/vm-screens/test-bar.log" || true
    guest "plutil -p \"\$HOME/Library/Group Containers/group.com.apple.replayd/ScreenCaptureApprovals.plist\"" \
        > "$OUT/vm-screens/approvals-after.txt" 2>&1 || true
    guest "log show --last 5m --style compact --predicate 'process == \"replayd\" OR process == \"UserNotificationCenter\"'" \
        > "$OUT/vm-screens/replayd.log" 2>&1 || true
fi
(( tested )) || { tail -30 "$WORK/test.log" >&2; die "the capture failed in the VM (full log: $WORK/test.log)"; }

shopt -s nullglob
taken=("$WORK"/out/*.png)
(( ${#taken[@]} )) || die "no capture in the VM ($WORK/test.log)"
cp "${taken[@]}" "$OUT/"
for png in "${taken[@]}"; do echo "  $OUT/${png##*/}"; done
