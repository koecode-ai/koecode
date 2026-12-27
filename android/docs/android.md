# Android client

[Connection](../core/connection/) handles pairing and transport through
the generated Kotlin [KoeWire client](../../protocol/clients/kotlin/koewire/).
[State](../core/state/) keeps an EngineState per host. Use SessionRef
to carry both IDs through navigation and actions, including a notification
that opens a session on another engine.

[Voice](../core/voice/) owns audio routing. The microphone service keeps
active capture running. Background [alerts](../../engine/docs/alerts.md)
use encrypted FCM messages. Deduplicate them against live events.

## Telemetry

The app starts TelemetryDeck only when a publisher ID is configured.
Check the merged manifest and startup configuration when distributing
a custom build.

## The guide

Gradle runs Go generators for shared assets. Set `KOE_GO` to the Go
executable if Android Studio cannot find it on PATH.

## Texts

Edit the [shared catalog](../../assets/texts/). The voice module generates
`spoken.json` for spoken strings.

## Texts of the engine

KoeWire supplies a code, arguments and English fallback. Add Spanish
translations in `assets/texts/source/engine.es.arb`. See the
[build checks](../README.md) and [release guide](release/).
