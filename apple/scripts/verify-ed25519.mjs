// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
//     node verify-ed25519.mjs <public key> <signature> <file>
//
// Fails unless the file has that signature of Sparkle's, both values in base64 as in the app's SUPublicEDKey and the feed's
// sparkle:edSignature. An app refuses an update signed with another key, and generate_appcast signs with whatever it finds.
import { createPublicKey, verify } from "node:crypto";
import { readFileSync } from "node:fs";

const [key, signature, file] = process.argv.slice(2);
/** An Ed25519 public key's SPKI header, which goes before its 32 bytes. */
const spki = Buffer.concat([Buffer.from("302a300506032b6570032100", "hex"), Buffer.from(key, "base64")]);
const publicKey = createPublicKey({ key: spki, format: "der", type: "spki" });
if (!verify(null, readFileSync(file), publicKey, Buffer.from(signature, "base64"))) {
  console.error(`verify-ed25519: ${file} is not signed with the key the app trusts`);
  process.exit(1);
}
