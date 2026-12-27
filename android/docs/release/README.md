# Android release

Follow the [shared release procedure](../../../docs/release.md) to reserve
a build number. Check [signing](signing.md) before uploading the bundle.
Review the merged release manifest against [permissions](permissions.md)
and [data flows](privacy-android.md).

From `android/`, run `scripts/check-release-docs.sh`. With publisher
materials, pass the complete release folder and [screenshot folder](screenshots.md)
as its two arguments to check both listings and their images.
