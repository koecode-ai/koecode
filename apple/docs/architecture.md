# Apple clients

The [Mac app](../macOS/) manages a local engine and connects over its Unix
socket. Other engines appear alongside it through the same shared client
layer in [Shared/Engine](../Shared/Engine/). Scope every selection and
command to its originating engine. Two hosts can have the same session ID.

The iPhone and iPad connect directly to paired engines using
[KoeWire](../../engine/docs/protocol.md). The [watch app](../watchOS/)
uses WatchConnectivity to reach the phone. The phone owns the engine
connection, so reconnecting the watch does not require pairing it to a host.

## Voice and notifications

Capture and audio route changes belong to the client. The
[audio state machine](../Shared/AudioFSM/) separates those transitions
from session events. Keep recognition vocabulary scoped to the selected
session when switching engines.

The [notification extension](../NotificationServiceExtension/) decrypts
pushes and renders localized text. The app reconciles these with live
[alerts](../../engine/docs/alerts.md). See the [account contract](../../docs/account.md)
for access to multiple engines and background delivery.

For signing, local builds and tests see the [Apple README](../README.md).
