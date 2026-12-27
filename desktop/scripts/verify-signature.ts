/**
 * Checks the updater's signature of finished packages, as an installed app will before it updates:
 *
 *     node scripts/verify-signature.ts <public key> <package>…
 *
 *   <public key>  `plugins.updater.pubkey`: the base64 of a minisign public key file
 *   <package>     a file with its .sig next to it
 *
 * Tauri signs with whatever private key it is given and only warns when it is not the public key's. Exit code 1,
 * naming the package, when one is not signed with that key.
 */
import { createHash, createPublicKey, verify } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";
import { basename } from "node:path";

/** An Ed25519 public key's SPKI header, which goes before its 32 bytes. */
const SPKI = Buffer.from("302a300506032b6570032100", "hex");

/** The lines of a minisign file that Tauri keeps in base64. */
function lines(encoded: string): string[] {
  return Buffer.from(encoded.trim(), "base64").toString("utf8").split("\n");
}

/** Why `file` is not signed with `pubkey`, or null when it is. */
export function signatureProblem(file: string, pubkey: string): string | null {
  const key = Buffer.from(lines(pubkey)[1] ?? "", "base64");
  if (key.length !== 42 || key.toString("latin1", 0, 2) !== "Ed") return "the public key is not a minisign key";
  if (!existsSync(`${file}.sig`)) return "it has no .sig";
  const [, signatureLine = "", trusted = "", globalLine = ""] = lines(readFileSync(`${file}.sig`, "utf8"));
  // «ED»: the signature is of the file's BLAKE2b hash. Tauri writes no other kind.
  const signature = Buffer.from(signatureLine, "base64");
  if (signature.length !== 74 || signature.toString("latin1", 0, 2) !== "ED") return "its .sig is not a signature of Tauri's updater";
  if (!signature.subarray(2, 10).equals(key.subarray(2, 10))) return "it is signed with another key";
  const publicKey = createPublicKey({ key: Buffer.concat([SPKI, key.subarray(10)]), format: "der", type: "spki" });
  const signed = signature.subarray(10);
  const hash = createHash("blake2b512").update(readFileSync(file)).digest();
  if (!verify(null, hash, publicKey, signed)) return "the signature is not this package's";
  // The trusted comment, with the version, has a signature of its own.
  const comment = Buffer.from(trusted.replace(/^trusted comment: /, ""));
  if (!verify(null, Buffer.concat([signed, comment]), publicKey, Buffer.from(globalLine, "base64"))) return "the signature's comment was changed";
  return null;
}

if (process.argv[1] !== undefined && basename(process.argv[1]) === "verify-signature.ts") {
  const [pubkey, ...files] = process.argv.slice(2);
  if (pubkey === undefined || files.length === 0) {
    console.error("usage: node scripts/verify-signature.ts <public key> <package>…");
    process.exit(2);
  }
  for (const file of files) {
    const problem = signatureProblem(file, pubkey);
    if (problem !== null) {
      console.error(`verify-signature: ${basename(file)}: ${problem}`);
      process.exitCode = 1;
    }
  }
}
