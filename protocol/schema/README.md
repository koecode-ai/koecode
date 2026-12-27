# KoeCode protocol schema

The wire protocol between a KoeCode engine and its clients (Mac app, iPhone,
iPad, Android, `koecode client`) is KoeWire. Its schema, the rules of the frame and
the MessagePack encoding, and how to add a frame or a method are in
[`koewire/README.md`](koewire/README.md); the generated reference starts at
[`koewire/docs/index.md`](koewire/docs/index.md).

Licence: [MIT](LICENSE), unlike the engine (GPLv3), so any client may use the
schema, its documentation and the client code generated from it.
