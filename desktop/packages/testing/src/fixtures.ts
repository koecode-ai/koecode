import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { type Frame, type RpcMethod, type RpcResult, decodeFrame, rpcOutcome } from "@koecode/koewire";

/** The protocol's fixtures, `protocol/schema/koewire/fixtures`: one frame per file, as the engine writes it. Node only. */
export const KOEWIRE_FIXTURES_DIR = fileURLToPath(new URL("../../../../protocol/schema/koewire/fixtures/", import.meta.url));

/** The names of every MessagePack fixture, without extension (`session.patch@unset`), sorted. */
export function fixtureNames(): string[] {
  return readdirSync(KOEWIRE_FIXTURES_DIR)
    .filter((name) => name.endsWith(".msgpack"))
    .map((name) => name.slice(0, -".msgpack".length))
    .sort();
}

/** The frame of fixture `name`; throws when it does not decode as its type. */
export function fixtureFrame(name: string): Frame {
  const decoded = decodeFrame(new Uint8Array(readFileSync(`${KOEWIRE_FIXTURES_DIR}${name}.msgpack`)));
  if (!decoded.ok) throw new Error(`${name} is not a frame: ${decoded.error.message}`);
  if (decoded.frame.decodeError !== undefined) throw new Error(`${name} does not decode: ${decoded.frame.decodeError.message}`);
  return decoded.frame;
}

/** The typed result of `method` in the fixture `rpc_result@<name>` (the method's name unless said). */
export function fixtureResult<R>(method: RpcMethod<unknown, R>, name: string = method.name): R {
  const message = fixtureFrame(`rpc_result@${name}`).message;
  if (message.type !== "rpc_result") throw new Error(`rpc_result@${name} is not an rpc_result`);
  const outcome = rpcOutcome(message as RpcResult, method);
  if (outcome.kind !== "ok") throw new Error(`rpc_result@${name} does not read as ${method.name}: ${outcome.kind}`);
  return outcome.result;
}
