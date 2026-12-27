#!/usr/bin/env bash
# release.sh <version> <out> build <build number>
# release.sh <version> <out> sign <unsigned bundle>
# release.sh <version> <out> rehearse <build number>
#
# 'build' leaves the bundle unsigned: Gradle runs its plugins and the code of the dependencies, and the upload key is not
# for them. 'sign' only signs, with KOECODE_UPLOAD_*. 'rehearse' does both with a key of its own.
set -euo pipefail
version=$1 out=$2 mode=$3 input=$4
# Before the trap: with one, macOS's bash ends such an error as a success.
if [[ $mode == sign ]]; then
    : "${KOECODE_UPLOAD_STORE_FILE:?}" "${KOECODE_UPLOAD_STORE_PASSWORD:?}" "${KOECODE_UPLOAD_KEY_ALIAS:?}" "${KOECODE_UPLOAD_KEY_PASSWORD:?}"
fi
work=$(mktemp -d "$PWD/.android-release.XXXXXX")
trap 'rm -rf "$work"' EXIT

build() {
    (cd android && KOECODE_BUILD_DIR="$work/build" ./gradlew --no-daemon :app:bundleRelease -Pkoecode.signedApart=true \
        "-Pkoecode.versionName=$version" "-Pkoecode.versionCode=$input" "$@")
    cp "$work/build/app/outputs/bundle/release/app-release.aab" "$work/unsigned.aab"
}
sign() {
    jarsigner -keystore "$KOECODE_UPLOAD_STORE_FILE" -storepass:env KOECODE_UPLOAD_STORE_PASSWORD \
        -keypass:env KOECODE_UPLOAD_KEY_PASSWORD -digestalg SHA-256 -signedjar "$out/KoeCode-$version.aab" \
        "$1" "$KOECODE_UPLOAD_KEY_ALIAS" >/dev/null
    jarsigner -J-Duser.language=en -verify "$out/KoeCode-$version.aab" | grep 'jar verified'
}
# A second signature would make a bundle that Google Play refuses.
unsigned() {
    jarsigner -J-Duser.language=en -verify "$1" | grep 'jar is unsigned'
}

case $mode in
    build)
        build -Pkoecode.requireTelemetry=true
        unsigned "$work/unsigned.aab"
        cp "$work/unsigned.aab" "$out/KoeCode-$version.unsigned.aab"
        ;;
    sign)
        unsigned "$input"
        sign "$input"
        ;;
    rehearse)
        build
        unsigned "$work/unsigned.aab"
        export KOECODE_UPLOAD_STORE_FILE="$work/test.p12" KOECODE_UPLOAD_KEY_ALIAS=rehearsal
        KOECODE_UPLOAD_STORE_PASSWORD=$(openssl rand -hex 24)
        export KOECODE_UPLOAD_STORE_PASSWORD KOECODE_UPLOAD_KEY_PASSWORD="$KOECODE_UPLOAD_STORE_PASSWORD"
        keytool -genkeypair -keystore "$KOECODE_UPLOAD_STORE_FILE" -storepass:env KOECODE_UPLOAD_STORE_PASSWORD \
            -alias rehearsal -dname CN=Rehearsal -keyalg RSA -keysize 3072 -validity 2 >/dev/null 2>&1
        sign "$work/unsigned.aab"
        ;;
    *) exit 2 ;;
esac
