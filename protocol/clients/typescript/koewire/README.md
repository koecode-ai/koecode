# koewire

The TypeScript library for KoeWire of the KoeCode engine, package
`@koecode/koewire`. It is plain TypeScript with no runtime dependencies and
no Node APIs (no `Buffer`, `fs` or `node:` modules), so it runs the same in a
WebView (WebKitGTK on Linux) and in Node. Only its tests use Node.

- `src/generated`: one type per frame, def, enum and rpc method of `schema/koewire`,
  the frame registry and the catalog texts, written by `cmd/koegen`. Do not
  edit these files.
- `src`: the hand-written runtime they use (`KoeValue`, MessagePack, the JSON
  reader and writer, base64, the field converters, `Frame`, the rpc and text
  helpers). `src/index.ts` is the public surface.
- `test`: unit tests and the fixture test over `schema/koewire/fixtures`, run with
  vitest.

## Reading and writing

`decodeFrame(data)` reads one frame: MessagePack bytes, or JSON as text or as
its UTF-8 bytes. It never throws. It gives `{ ok: true, frame }`, or
`{ ok: false, error }` only for bytes that are not a frame at all (not a map,
no `type`, a `seq` that is not an integer of at least 1).

```ts
import { decodeFrame, encodeFrame, Unknown } from "@koecode/koewire";

const r = decodeFrame(bytes);
if (r.ok) {
  const m = r.frame.message;
  switch (m.type) {
    case "session.upsert":
      show(m.session); // typed: Session
      break;
    case Unknown:
      log(m.rawType, r.frame.decodeError); // a newer frame type, or a bad one
      break;
  }
}
```

Reading is strict, with the same rules as the Swift and Kotlin libraries
(`schema/koewire/README.md`, «Encoding»): a string field takes a MessagePack str
only, an integer field any integer width, a boolean field a bool only, a bin
field a MessagePack bin (a base64 string in JSON), and a field sent as nil is
an error ("omit the field"); nil is a value only inside free values
(`KoeValue`). Unknown fields are ignored. Messages are a union discriminated by
`type`; a frame type this version does not know is an `UnknownMessage`, whose
`type` is the `Unknown` symbol and whose `rawType` and `fields` are kept as
they came. A known frame that fails to read is an `UnknownMessage` too, with
`frame.decodeError` set, so one bad frame never breaks the connection.

Enums are unions of string literals, plus a branded string for a value the
schema does not list, which is kept and written back as it came. Each enum has
a constant of the same name with its `values`, `isKnown(v)`, `of(raw)` and one
constant per value (`CloseCode.Revoked`).

Integers: a typed integer field is a `number`, so one outside ±(2^53 − 1) is a
read error of that field, never a rounded number. Inside free values
(`KoeValue`) every int64 and uint64 is kept exact, as a `bigint` when it does
not fit a `number`.

`encodeFrame(frame)` writes MessagePack (absent optionals omitted, integers in
their shortest form, bin as bin, doubles as float64, keys sorted: the same
bytes as the fixtures); `encodeFrameJson(frame)` writes JSON with bin as
base64. `frameOf(message, seq?)` builds a frame; only the engine's events
carry `seq`.

Each def and the params and result of each rpc method have a codec constant of
the same name as their type (`Session.fromValue(v)`, `Session.toValue(s)`),
which throws `KoeWireError` on a value that does not fit.

## Calling and answering

`RpcMethods` has one entry per method of the schema, with its wire name, who
may call it (`auth`, from `x-auth`), who serves it (`callee`), how the engine
runs it (`concurrency`), its capability and the codecs of its params and
result. `rpcMethodList`, `rpcMethodNames` and `rpcMethodByName` list and look
them up.

```ts
import { RpcMethods, encodeFrame, frameOf, rpcCall, rpcOutcome } from "@koecode/koewire";

send(encodeFrame(frameOf(rpcCall("7", RpcMethods.SessionSend, { sessionId, messageId, text }))));

// When the rpc_result with id "7" arrives:
const outcome = rpcOutcome(result, RpcMethods.SessionSend);
// { kind: "ok", result } | { kind: "error", error: RpcError } | { kind: "malformed", error }
```

A client that serves device rpc reads the params with `rpcParams(rpc, method)`
and answers with `rpcSuccess(id, method, result)` or
`rpcFailure(id, code, message)`. The typed params and results travel inside the
free `params`/`result` maps, so their helpers accept a bin field as
MessagePack bin or as a base64 string.

## Catalog texts

Texts the engine sends for a client to translate are a `Text` (`code`, `args`
and the English `text`). `catalogText(text)` turns one into a `CatalogText`, a
union discriminated by `code` with the arguments typed as `texts.yaml` declares
them. A code this version does not know, or arguments that do not fit, give the
case whose `code` is `Unknown`, with the `Text` as it came: show its `text`.
`catalogTextArguments` and `catalogTextEnglishTemplates` give each code's
arguments and English template.

## Regenerate

From the module root (`engine/`):

```sh
go run ./cmd/koegen          # rewrites every generated file, this library's included
go run ./cmd/koegen -check   # fails if the committed code differs from the schema
```

## Test

From `protocol/`:

```sh
cd clients/typescript/koewire
npm ci
npm run typecheck   # tsc --noEmit, strict, of the library and of its tests
npm test            # vitest run
```

The dependencies (TypeScript, vitest and Node's types, for the tests only) are
pinned in `package-lock.json`. The tests need Node 22 or later and read the
fixtures from `schema/koewire/fixtures` by their path in the module: every fixture
must pass, and a fixture without its pair or a stray file fails the test.
`scripts/check-schema.sh` runs all of this as its last step.

## Using it in an app

The package is not published: an app in the same repository depends on it by
its path, and its bundler compiles the TypeScript sources (`exports` points to
`src/index.ts`). From the desktop app, for example:

```json
{
  "dependencies": {
    "@koecode/koewire": "file:../protocol/clients/typescript/koewire"
  }
}
```

The app's `tsconfig.json` needs `"moduleResolution": "bundler"` (the sources
import each other without extensions) and a target of ES2022 or later (the
runtime uses `bigint`). The package has no side effects, so a bundler keeps
only what the app uses.

## License

MIT, like the schema it is generated from: see [LICENSE](LICENSE). The
engine is GPLv3; this package is not.
