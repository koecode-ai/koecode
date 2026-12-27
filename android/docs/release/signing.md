# Upload signing

Generate a dedicated upload keystore outside the checkout with
`keytool -genkeypair -keystore upload.jks -alias upload -keyalg RSA -keysize 2048 -validity 10000`.
Back up the key and credentials separately. For an existing app use its
registered upload key.

Set `koecode.upload.storeFile`, `koecode.upload.storePassword`,
`koecode.upload.keyAlias` and `koecode.upload.keyPassword` in the user's
Gradle properties. The [build](../../app/build.gradle.kts) also accepts
`KOECODE_UPLOAD_STORE_FILE`, `KOECODE_UPLOAD_STORE_PASSWORD`,
`KOECODE_UPLOAD_KEY_ALIAS` and `KOECODE_UPLOAD_KEY_PASSWORD`.

From `android/` run `./gradlew :app:bundleRelease`. Missing values leave
the release unsigned. Verify the AAB with `jarsigner -verify -verbose -certs`
and compare the signer with the registered upload certificate.

## The minified build

Use `scripts/minified-smoke.sh` to exercise R8 with a debug key and
separate application ID. Keep that build off the store.

## Versions

Use the repository's `scripts/release sync` to regenerate Gradle versions.
