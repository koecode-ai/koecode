# Connection relays

Remote access uses Tailcat with DERP. A connection relay forwards encrypted
traffic between peers. Pairing and mutual TLS still identify the engine and
device. Connecting requires no account, Pro proof or [push permit](push.md#permit).
A connection relay that requires a subscription would exclude current engines.

## Choosing a source

- `none` disables the relay. The engine can still serve local connections.
- `koecode` uses the [built-in region map](../engine/internal/tailcatnet/derpmap.json).
  The engine checks `https://koecode.ai/relays/derpmap-v1.json` for updates at
  startup, at most hourly. It can reuse a cached map on HTTP 304 or a fetch
  failure. With no cache it can use the built-in map offline.
- `own` uses only the supplied HTTPS URL. At the root the engine tries DERP
  first, then a map at the same URL. Other paths must return a map. The URL
  can contain a port and query, but no credentials, fragment or whitespace.
  Its maximum length is 2048 bytes.

## Custom map response

For a map the engine sends a GET with `Tailcat-Mode: server`. Return HTTP 200
directly with a JSON DERP map of at most 1 MiB after decompression. The
[example](../engine/internal/tailcatnet/derpmap.json) shows the required
`Regions` structure. Use at least one region. Its numeric key and the
`RegionID` of the region and its nodes must agree. Each region needs a
non-STUN-only relay. Give every node a globally unique name, a valid host
and a trusted TLS certificate. Test-only overrides are rejected. Each
region must fit in a Tailcat address of at most 1024 bytes.

See [map validation](../engine/internal/tailcatnet/derpmap.go) and
[the engine's remote settings](../engine/docs/engine.md#transport).
