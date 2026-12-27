# koewire

The Kotlin/JVM library for KoeWire of the KoeCode engine, package
`ai.koecode.koewire`. It is pure JVM (Kotlin, kotlinx.serialization,
`org.msgpack:msgpack-core`), so Android can use it as it is.

- `src/generated/kotlin/ai/koecode/koewire`: one type per frame, def and rpc
  method of `schema/koewire`, written by `cmd/koegen`. Do not edit these files.
- `src/main/kotlin/ai/koecode/koewire`: the hand-written runtime they use
  (`KoeValue`, `KoeMsgPack`, `KoeJson`, `Frame`, the field converters, the rpc
  helpers).
- `src/test/kotlin/ai/koecode/koewire`: unit tests and the fixture test over
  `schema/koewire/fixtures`.

## Reading and writing

`Frame.decode(bytes)` reads one frame, MessagePack or JSON text. Reading is
strict: a string field takes a MessagePack str only, an integer field any
integer width (but not a float, a bool or a uint64 above `Long.MAX_VALUE`), a
boolean field a bool only, a bin field a MessagePack bin (a base64 string in
JSON), and a field sent as nil is an error ("omit the field"); nil is a value
only inside free values (`KoeValue`). Unknown fields are ignored, an unknown
frame type is `Message.Unknown`, and an enum value the schema does not list is
kept as the enum's `Unknown`. A known frame that fails to read comes back as
`Message.Unknown` with `Frame.decodeError` set, so one bad frame never breaks
the connection.

The typed params and results of rpc travel inside the free `params`/`result`
maps, so their helpers (`rpc.params(RpcMethods.SessionSend)`,
`result.result(RpcMethods.ChatHistory)`, or any `fromValue`) accept a bin field
as MessagePack bin or as a base64 string.

`Frame.encode()` writes MessagePack (absent optionals omitted, integers in their
shortest form, bin as bin, doubles as float64, keys sorted: the same bytes as
the fixtures); `Frame.encodeJson()` writes JSON with bin as base64.

## Regenerate

From the module root (`engine/`):

```sh
go run ./cmd/koegen          # rewrites every generated file, this library's included
go run ./cmd/koegen -check   # fails if the committed code differs from the schema
```

## Test

From `protocol/`:

```sh
cd clients/kotlin/koewire
./gradlew test
```

`-Pkoewire.buildDir=<dir>` puts the build outputs outside the source tree. The
fixture test is skipped while `schema/koewire/fixtures` does not exist; once it
exists, every fixture must pass.

## Vendoring in an Android app

The app copies the sources rather than depending on a published artifact. An
app that also talks the old protocol to the Mac app keeps its own copy of that
library (the engine no longer has one) in a package of its own:

1. Copy `src/main/kotlin/ai/koecode/koewire` and
   `src/generated/kotlin/ai/koecode/koewire` into one folder of the app
   module, for example `app/src/main/java/ai/koecode/koewire/`. Everything,
   the runtime included, lives in `ai.koecode.koewire`, so nothing clashes
   with the old protocol's copy (whose classes have the same names in
   `ai.koecode.koewire`, or in the package the app moves it to).
2. Add the dependencies of `build.gradle.kts` to the module:
   `org.jetbrains.kotlinx:kotlinx-serialization-json` and
   `org.msgpack:msgpack-core`, plus the `org.jetbrains.kotlin.plugin.serialization`
   plugin (the generated types are `@Serializable`).
3. Refresh the copy whenever the schema changes: regenerate here, run the tests,
   then copy both folders again. Do not edit the copied generated files.

## License

MIT, like the schema it is generated from: see [LICENSE](LICENSE). The
engine is GPLv3; this package is not.

The Gradle wrapper (`gradlew`, `gradlew.bat` and
`gradle/wrapper/gradle-wrapper.jar`, Gradle 8.9) is part of
[Gradle](https://gradle.org), © the Gradle authors, under the Apache License
2.0, as its scripts say. It only runs the build and is not part of the
library.
