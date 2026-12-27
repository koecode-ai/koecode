#!/usr/bin/env bash
# Takes the app's screenshots on an emulator, against the fake engines, with ScreenshotsTest (app/src/androidTest):
#
#   KOECODE_SCREENSHOT_DEVICE=emulator-5554 scripts/screenshots.sh [app|play|microphone|koe|alerts|preview|files|tasks|plans|pro|home|voice|terminal|chat|general|settings|mcp]
#
# - app (the default), the app's main screens in $KOECODE_BUILD_DIR/screenshots-app/: the list (its projects), a project
#   open, «Lo que te espera», the chat (also with the keyboard up, and with text in its field), the permission, the question, the chat's «⋯» menu
#   and the menu of a stopped session read again (chat-menu-stopped),
#   each in light and dark (list-light.png, project-light.png, inbox-light.png…).
# - koe, the sessions' states, their waiting messages, the blocks of auto mode and the questions Koe has first, in
#   $KOECODE_BUILD_DIR/screenshots-koe/, in light and dark, the first engine playing «koe-sessions»: koe-project,
#   koe-inbox, koe-queue, koe-queue-sheet, koe-queue-delivered, koe-blocked, koe-question-koe and koe-question-note
#   (-light.png, -dark.png), left there for review.
# - alerts, the engine's alerts and Koe's footprint in $KOECODE_BUILD_DIR/screenshots-alerts/, in light and dark (the
#   system's night mode too, for the notification shade), the engines playing «koe-sessions» and «demo-2»:
#   alerts-notifications (the shade with the permission, the question, the escalations and the blocks), then each
#   alone and expanded with its buttons: alerts-notification-permission, alerts-notification-escalation (its options)
#   and alerts-notification-action («Hecho»),
#   alerts-waiting («Lo que te espera»), alerts-footprint and alerts-footprint-chat (🦊), alerts-koe-message,
#   alerts-menu («Llévala tú, Koe»), alerts-notification-settings (the four switches)
#   (-light.png, -dark.png), left there for review.
# - preview, the preview's own pages in $KOECODE_BUILD_DIR/screenshots-preview/, in light and dark, left there for
#   review: preview-update-engine (a fake engine, which has no loopback tunnel) and preview-port-not-served (a port where
#   nothing listens, on the real engine of scripts/preview-engine.sh, paired by its address; needs Go).
# - plans, the plan view in $KOECODE_BUILD_DIR/screenshots-plans/, left there for review, the first engine playing
#   «plans» (two plans of more than forty steps): the running one, with a contract that waits, then with its blocks
#   unfolded, a review of it that did not pass, its contract to approve, and the completed one, on a phone and on a
#   tablet's screen (`wm size` and `wm density`, put back afterwards), in light and dark, in Spanish:
#   android-<movil|tableta>-<en-marcha|bloque|revision|contrato|completado>-<claro|oscuro>.png (20).
# - pro, Pro's screens in $KOECODE_BUILD_DIR/screenshots-pro/, in light and dark, left there for review (or in
#   $KOECODE_SCREENSHOT_OUT): Settings with the account's row, Settings › Account signed out, the code asked for and a
#   wrong one, signed in with Pro, «Pro has ended», the account without Pro, a second engine's pairing refused and
#   Settings › Notifications without Pro (pro-<screen>-<es|en>-<light|dark>.png), in Spanish and in English. The account is the real one against
#   appsim, built from ../engine and started here (needs Go): the debug build is installed, handed its ready
#   file in no_backup/account, reaches it by `adb reverse`, and the test runs
#   with `am instrument`, so the file is there when the app starts; everything is taken away afterwards.
# - files, the files' viewer in $KOECODE_BUILD_DIR/screenshots-files/, in light and dark, left there for review, the
#   first engine playing «demo» (its assets/ has the viewer's files and serves `files.read_range`): files-pdf,
#   files-image-zoomed, files-video, files-audio, files-downloading, files-open-with, files-outside, files-outside-edit,
#   files-overwrite and files-discard
#   (-light.png, -dark.png).
# - tasks, the project's task board in $KOECODE_BUILD_DIR/screenshots-tasks/, in light and dark, left there for review,
#   the first engine playing «demo»: tasks-phone (one column, «Todas»), tasks-drag (a card held above another
#   pending card) and tasks-wide (the three columns, the emulator's screen as a tablet's meanwhile: `wm size` and
#   `wm density`, put back afterwards) (-light.png, -dark.png).
# - chat, the chat's work thread in $KOECODE_BUILD_DIR/screenshots-chat/, left there for review, the first engine
#   playing «chat-thread»: an ACP agent's turn and Claude Code's in its chat, each working, waiting for a permission
#   and done, on a phone and on a tablet's screen (`wm size` and `wm density`, put back afterwards), in light and
#   dark, in Spanish: android-<movil|tableta>-<acp|claude>-<trabajando|permiso|terminado>-<claro|oscuro>.png (24).
#   Eight more show the alternate ACP endings: acp-fallo-terminado and acp-larga-terminado.
# - home, the empty home in $KOECODE_BUILD_DIR/screenshots-home/, in light and dark, in Spanish and in English, the
#   first engine playing «home» (initially empty), then Koe’s chat after tapping the band, and
#   the home with the app's theme against the system's night mode (home-crossed-system-<light|dark>-app-<dark|light>-en,
#   the system's mode put back afterwards), left there for review.
# - terminal, the agent's terminal taken by another device in $KOECODE_BUILD_DIR/screenshots-terminal/: the session back
#   on its chat, in light and dark (terminal-to-another-device-<light|dark>.png).
# - voice, Settings › Conversación at its «Comportamiento» switches in $KOECODE_BUILD_DIR/screenshots-voice/, in light
#   and dark, in Spanish, the engines playing «demo»/«demo-2»: voice-settings-es-<light|dark>.png, left there for review.
# - mcp, user MCP settings on phone and tablet, both appearances, Spanish, in screenshots-mcp/.
# - general, General settings with restoration enabled, both appearances in Spanish, in screenshots-general/.
# - settings, Settings' steps in $KOECODE_BUILD_DIR/screenshots-settings/, in light and dark, in Spanish, left there for
#   review, the engines playing «demo»/«demo-2» with their agents: on the phone, the list, Settings, an engine's page and
#   back twice (android-movil-motor-<1-lista|2-ajustes|3-motor|4-atras-ajustes|5-atras-lista>); on a tablet's screen
#   (`wm size` and `wm density`, put back afterwards), a session, Settings on Connection, an engine's page and back twice
#   (android-tableta-motor-<1-sesion|2-ajustes-conexion|3-motor|4-atras-conexion|5-atras-sesion>). Agent settings on both:
#   android-<movil|tableta>-agente-<1-agentes|2-agente|3-anadir|4-fallo|5-sin-conexion>, each with -claro.png and -oscuro.png.
# - play, the Play listing's phone screenshots (docs/release/screenshots.md) in docs/screenshots/play/es/ and
#   docs/screenshots/play/en/: 01-voice, 02-chat, 03-notification, 04-sessions, 05-plan, 06-terminal, 07-tasks and
#   08-git. One pass per language, the first engine playing «store» in Spanish and «store-en» in English, the app
#   in that language. The emulator's screen is 1080 × 1920 meanwhile (`wm size`, Play's 9:16), and each PNG
#   is written again without its alpha channel after checking Play's sizes (scripts/PlayScreenshot.java).
# - microphone, the video of the microphone in the background Play asks for, in
#   $KOECODE_BUILD_DIR/screenshots-microphone/microphone-<es|en>.mp4: voice mode on, its notification, the app left,
#   the screen locked and voice mode ended. An emulator hears nobody: nothing is said in it.
#
# It starts two fake KoeWire engines (scripts/fake-hosts.sh, ports 8787 and 8788 unless
# KOECODE_SCREENSHOT_ENGINE_PORT says otherwise), puts the status bar in demo mode (09:41, full battery),
# hides heads-up notifications (for play and microphone it also puts the system in dark mode and, when the image
# lets adb be root, in each pass's language), runs ScreenshotsTest and pulls what it wrote with `screencap`. Whatever it changed on the emulator is put
# back when it ends, also when it fails.
set -euo pipefail

source "$(dirname "$0")/common.sh"

set_name="${1:-app}"
case "$set_name" in
    app|play|microphone|koe|alerts|preview|files|tasks|plans|pro|home|voice|terminal|chat|general|settings|mcp) ;;
    *) printf 'usage: scripts/screenshots.sh [app|play|microphone|koe|alerts|preview|files|tasks|plans|pro|home|voice|terminal|chat|general|settings|mcp]\n' >&2; exit 2 ;;
esac
device="${KOECODE_SCREENSHOT_DEVICE:?KOECODE_SCREENSHOT_DEVICE=<adb serial of an emulator>}"
engine_port="${KOECODE_SCREENSHOT_ENGINE_PORT:-8787}"
adb=("$ANDROID_HOME/platform-tools/adb" -s "$device")
on_device=/data/local/tmp/koecode-screenshots
java="${JAVA_HOME:+$JAVA_HOME/bin/}java"

# Never a real device: the screenshots launch the app with test arguments and pair it with the fake engines.
qemu="$("${adb[@]}" shell getprop ro.kernel.qemu | tr -d '\r')$("${adb[@]}" shell getprop ro.boot.qemu | tr -d '\r')"
[[ "$qemu" == *1* ]] || { printf '%s is not an emulator; screenshots are taken on an emulator only\n' "$device" >&2; exit 2; }

heads_up=""
night=""
system_language=""
preview_args=()
billing_pid=""
billing_port=""
restore() {
    stop_fake_hosts
    if [[ -n "$billing_pid" ]]; then kill "$billing_pid" 2> /dev/null || true; fi
    if [[ -n "$billing_port" ]]; then
        "${adb[@]}" reverse --remove "tcp:$billing_port" > /dev/null 2>&1 || true
        "${adb[@]}" shell run-as ai.koecode.android rm -f no_backup/account/debug-service.json no_backup/account/debug-relay.json > /dev/null 2>&1 || true
    fi
    stop_preview_engine
    "${adb[@]}" shell am broadcast -a com.android.systemui.demo -e command exit > /dev/null 2>&1 || true
    if [[ -n "$heads_up" ]]; then
        if [[ "$heads_up" == null ]]; then
            "${adb[@]}" shell settings delete global heads_up_notifications_enabled > /dev/null 2>&1 || true
        else
            "${adb[@]}" shell settings put global heads_up_notifications_enabled "$heads_up" > /dev/null 2>&1 || true
        fi
    fi
    if [[ -n "$night" ]]; then "${adb[@]}" shell cmd uimode night "$night" > /dev/null 2>&1 || true; fi
    if [[ -n "$system_language" ]]; then restart_in "${system_language}" || true; fi
    if [[ "$set_name" == play || "$set_name" == tasks || "$set_name" == chat || "$set_name" == plans || "$set_name" == settings || "$set_name" == mcp ]]; then "${adb[@]}" shell wm size reset > /dev/null 2>&1 || true; fi
    if [[ "$set_name" == tasks || "$set_name" == chat || "$set_name" == plans || "$set_name" == settings || "$set_name" == mcp ]]; then "${adb[@]}" shell wm density reset > /dev/null 2>&1 || true; fi
}
trap restore EXIT

# restart_in <locale>: Android's framework again, in that language (the shade and the lock screen are the system's).
restart_in() {
    "${adb[@]}" shell setprop persist.sys.locale "$1"
    "${adb[@]}" shell setprop sys.boot_completed 0
    "${adb[@]}" shell setprop ctl.restart zygote
    for _ in $(seq 1 120); do
        [[ "$("${adb[@]}" shell getprop sys.boot_completed 2> /dev/null | tr -d '\r')" == 1 ]] && { sleep 10; return 0; }
        sleep 1
    done
    printf 'The emulator did not come back in %s\n' "$1" >&2
    return 1
}

# store_system <es|en>: the system as the store's images show it: that language and dark, then the tidy status bar.
store_system() {
    local locale=en-US
    if [[ "$1" == es ]]; then locale=es-ES; fi
    if "${adb[@]}" root 2>&1 | grep -qv 'cannot run as root'; then
        "${adb[@]}" wait-for-device
        if [[ -z "$system_language" ]]; then
            system_language="$("${adb[@]}" shell getprop persist.sys.locale | tr -d '\r')"
            system_language="${system_language:-en-US}"
        fi
        restart_in "$locale"
    fi
    if [[ -z "$night" ]]; then night="$("${adb[@]}" shell cmd uimode night | tr -d '\r' | sed 's/.*: //')"; fi
    "${adb[@]}" shell cmd uimode night yes > /dev/null
    if [[ "$set_name" == play ]]; then "${adb[@]}" shell wm size 1080x1920; fi
    sleep 5
    "${adb[@]}" shell settings put global heads_up_notifications_enabled 0
    tidy_status_bar
}

# start_hosts <scenario> <second scenario>: the two fake engines, until they listen.
start_hosts() {
    start_fake_hosts screenshots 10.0.2.2 "$engine_port" 2 --scenario "$1" --second-scenario "$2"
}

# run_test <instrumentation argument=value>…: ScreenshotsTest, writing into $on_device (emptied first).
run_test() {
    "${adb[@]}" shell rm -rf "$on_device"
    local arg="-Pandroid.testInstrumentationRunnerArguments" extra=()
    for a in "$@"; do extra+=("$arg.$a"); done
    ANDROID_SERIAL="$device" ./gradlew --console=plain -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" connectedDebugAndroidTest \
        "$arg.class=ai.koecode.android.ScreenshotsTest" \
        "${host_args[@]}" \
        "$arg.koecodeScreenshots=$on_device" \
        "${extra[@]}" "${preview_args[@]+"${preview_args[@]}"}"
}

# A tidy status bar, and no heads-up notification over the app (the scenario's permission raises one).
heads_up="$("${adb[@]}" shell settings get global heads_up_notifications_enabled | tr -d '\r')"
"${adb[@]}" shell settings put global heads_up_notifications_enabled 0
"${adb[@]}" shell settings put global sysui_demo_allowed 1
demo() { "${adb[@]}" shell am broadcast -a com.android.systemui.demo -e command "$@" > /dev/null; }
tidy_status_bar() {
    demo enter
    demo clock -e hhmm 0941
    demo battery -e level 100 -e plugged false
    demo network -e wifi show -e level 4 -e fully true -e mobile hide
    demo notifications -e visible false
}
tidy_status_bar

if [[ "$set_name" == pro ]]; then
    out="${KOECODE_SCREENSHOT_OUT:-$KOECODE_BUILD_DIR/screenshots-pro}"
    go="${KOE_GO:-$(command -v go || true)}"
    [[ -n "$go" ]] || { printf 'The pro set needs Go, for appsim\n' >&2; exit 2; }
    services="$KOECODE_BUILD_DIR/screenshots-pro-services"
    rm -rf "$services"
    mkdir -p "$services"
    (cd "$root/../engine" && "$go" build -o "$services/appsim" ./tools/appsim)
    (cd "$root/../engine" && exec "$services/appsim" -ready "$services/ready.json") > "$services/appsim.log" 2>&1 &
    billing_pid=$!
    for _ in $(seq 1 200); do [[ -s "$services/ready.json" ]] && break; sleep 0.1; done
    [[ -s "$services/ready.json" ]] || { printf 'appsim did not start (%s)\n' "$services/appsim.log" >&2; exit 1; }
    service="$(sed -n 's/.*"base_url" *: *"\([^"]*\)".*/\1/p' "$services/ready.json")"
    billing_port="${service##*:}"
    billing_port="${billing_port%%/*}"
    "${adb[@]}" reverse "tcp:$billing_port" "tcp:$billing_port" > /dev/null

    start_hosts demo demo-2
    ANDROID_SERIAL="$device" ./gradlew --console=plain -q -Pkoewire.buildDir="$KOECODE_BUILD_DIR/koewire" :app:installDebug :app:installDebugAndroidTest
    # Keep both clients on loopback, with the audience of each signed request.
    push_audience="$(sed -n 's/.*"push_audience":"\([^"]*\)".*/\1/p' "$services/ready.json")"
    [[ -n "$push_audience" ]] || { printf 'Missing push audience\n' >&2; exit 1; }
    printf '{"base_url":"%s","audience":"%s"}' "$service" "$push_audience" > "$services/relay.json"
    "${adb[@]}" shell run-as ai.koecode.android mkdir -p no_backup/account
    for target in service relay; do
        source_file="$services/ready.json"
        if [[ "$target" == relay ]]; then source_file="$services/relay.json"; fi
        "${adb[@]}" shell -T run-as ai.koecode.android sh -c "'cat > no_backup/account/debug-$target.json'" < "$source_file"
    done
    rm -rf "$out"
    mkdir -p "$out"
    for language in es en; do
        "${adb[@]}" shell rm -rf "$on_device"
        instrument=(-e class ai.koecode.android.ScreenshotsTest#takesTheProScreenshots -e koecodeScreenshots "$on_device"
            -e koecodeScreenshotsSet pro -e koecodeScreenshotsLanguage "$language" -e koecodeProService "$service")
        for a in "${host_args[@]}"; do
            a="${a#-Pandroid.testInstrumentationRunnerArguments.}"
            instrument+=(-e "${a%%=*}" "${a#*=}")
        done
        result="$("${adb[@]}" shell am instrument -w -r "${instrument[@]}" ai.koecode.android.test/androidx.test.runner.AndroidJUnitRunner)"
        if [[ "$result" != *"OK (1 test)"* ]]; then
            printf '%s\n' "$result" | grep -vE '^INSTRUMENTATION_STATUS: (stream|numtests|current|id|class|test)=' >&2
            printf 'The Pro screenshots failed (%s)\n' "$language" >&2
            exit 1
        fi
        "${adb[@]}" pull "$on_device/." "$out/" > /dev/null
    done
    ls -1 "$out"/*.png
    exit 0
fi

if [[ "$set_name" == app || "$set_name" == chat || "$set_name" == koe || "$set_name" == alerts || "$set_name" == preview || "$set_name" == files || "$set_name" == tasks || "$set_name" == plans || "$set_name" == home || "$set_name" == voice || "$set_name" == terminal || "$set_name" == general || "$set_name" == settings || "$set_name" == mcp ]]; then
    out="$KOECODE_BUILD_DIR/screenshots-$set_name"
    case "$set_name" in
        mcp) export KOECODE_FAKE_MCP=1; start_hosts demo demo-2 ;;
        app|files|tasks|voice|terminal|general|settings) start_hosts demo demo-2 ;;
        koe|alerts) start_hosts koe-sessions demo-2 ;;
        chat) start_hosts chat-thread demo-2 ;;
        plans) start_hosts plans demo-2 ;;
        home) start_hosts home home ;;
        preview)
            start_hosts demo demo-2
            start_preview_engine screenshots
            preview_args 10.0.2.2
            ;;
    esac
    run_test "koecodeScreenshotsSet=$set_name"
    rm -rf "$out"
    mkdir -p "$out"
    "${adb[@]}" pull "$on_device/." "$out/" > /dev/null
    ls -1 "$out"/*.png
    exit 0
fi

if [[ "$set_name" == microphone ]]; then
    out="$KOECODE_BUILD_DIR/screenshots-microphone"
    rm -rf "$out"
    mkdir -p "$out"
    for language in es en; do
        store_system "$language"
        if [[ "$language" == es ]]; then start_hosts store demo-2; else start_hosts store-en demo-2-en; fi
        run_test koecodeScreenshotsSet=microphone "koecodeScreenshotsLanguage=$language"
        stop_fake_hosts
        "${adb[@]}" pull "$on_device/microphone.mp4" "$out/microphone-$language.mp4" > /dev/null
    done
    ls -1 "$out"/*.mp4
    exit 0
fi

# Play: 9:16 on the emulator's own density. Both languages are made in the build folder first, and replace
# docs/screenshots/play/ only when both are there: a run that fails leaves it as it was.
staging="$KOECODE_BUILD_DIR/screenshots-play"
rm -rf "$staging"
for language in es en; do
    store_system "$language"
    case "$language" in
        es) scenarios=(store demo-2) ;;
        en) scenarios=(store-en demo-2-en) ;;
    esac
    start_hosts "${scenarios[@]}"
    run_test koecodeScreenshotsSet=play "koecodeScreenshotsLanguage=$language"
    stop_fake_hosts

    mkdir -p "$staging/pulled/$language" "$staging/play/$language"
    "${adb[@]}" pull "$on_device/." "$staging/pulled/$language/" > /dev/null
    count=0
    for png in "$staging/pulled/$language"/*.png; do
        [[ -e "$png" ]] || continue
        "$java" "$root/scripts/PlayScreenshot.java" "$png" "$staging/play/$language/$(basename "$png")"
        count=$(( count + 1 ))
    done
    (( count == 8 )) || { printf 'Expected 8 screenshots in %s, got %d\n' "$language" "$count" >&2; exit 1; }
done
out="$root/docs/screenshots/play"
rm -rf "$out"
mkdir -p "$(dirname "$out")"
cp -R "$staging/play" "$out"
ls -1 "$out"/*/*.png
