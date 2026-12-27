# Data flows to review before distribution

Prompts, attachments and terminal input reach the selected engine. Its
agent may forward them to a model provider. Check the configured speech
recognizer separately when describing audio processing.

Review [push registration](../../../docs/push.md) for device tokens,
encrypted payloads and delivery metadata. [Account requests](../../../docs/account.md)
identify the installation with a signing key.

Check the actual release configuration for telemetry and bundled SDKs
before completing store disclosures. A debug build can omit integrations
that are active in the distributed app.
