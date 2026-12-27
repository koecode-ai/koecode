/*
 * What the account needs of the Rust core (crate koe-account): the build's service, the installation key's public part
 * and its signatures, the one door to the service, and the account record in the system's secret store. The key never
 * reaches the page. Tests give a double (real/support.ts: a key of their own and the network, against appsim).
 */
import { invoke, isTauri } from "@tauri-apps/api/core";
import { fromBase64 } from "./ProProof";

/** The plugin of this package's crate. */
export const ACCOUNT_PLUGIN = "koe-account";

/** The accounts service of the build, without its address: the core alone sends to it. */
export interface AccountService {
  /** The host every signed request names. */
  readonly audience: string;
  /** Its signing keys, `ed25519:<base64>`. */
  readonly keys: readonly string[];
  /** Whether the public test-only key counts (a debug build only). */
  readonly allowTestKey: boolean;
  /** What this installation declares at sign-in: `linux`, `windows` (or `macos` while developed there). */
  readonly platform: string;
}

/** The installation key's public part. */
export interface Installation {
  /** The DER of its SubjectPublicKeyInfo. */
  readonly spki: Uint8Array;
  /** Its id: the SHA-256 of the SPKI, 64 lower-case hex. */
  readonly fingerprint: string;
}

/** What the service answered to one call. */
export interface CoreResponse {
  readonly status: number;
  readonly body: string;
  /** `Retry-After`, in seconds. */
  readonly retryAfter: number | null;
}

/**
 * Why the core could not do it: `no_store` (the system has no secret store), `unreadable` (the store refused),
 * `corrupt` (the key's entry is not a key), `too_large` (a record over the store's limit), `unreachable` (the service
 * did not answer), `refused` (not a call the core sends), `unavailable` (no core: outside the app).
 */
export type CoreFailureKind = "no_store" | "unreadable" | "corrupt" | "generate" | "too_large" | "refused" | "unreachable" | "unavailable";

export class CoreError extends Error {
  readonly kind: CoreFailureKind;
  constructor(kind: CoreFailureKind) {
    super(`account core: ${kind}`);
    this.kind = kind;
  }
}

export interface AccountCore {
  service(): Promise<AccountService>;
  installation(): Promise<Installation>;
  /** The DER ECDSA P-256 SHA-256 signature of `message`'s UTF-8 bytes, by the installation key. */
  sign(message: string): Promise<Uint8Array>;
  /** A `POST` of `body` to the app's call `path`, with the signature's headers. */
  request(path: string, headers: readonly (readonly [string, string])[], body: string): Promise<CoreResponse>;
  readRecord(): Promise<string | null>;
  writeRecord(record: string): Promise<void>;
  deleteRecord(): Promise<void>;
}

const KINDS: readonly CoreFailureKind[] = ["no_store", "unreadable", "corrupt", "generate", "too_large", "refused", "unreachable", "unavailable"];

function failure(e: unknown): CoreError {
  const kind = (e as { kind?: unknown } | null)?.kind;
  return new CoreError(KINDS.includes(kind as CoreFailureKind) ? (kind as CoreFailureKind) : "unavailable");
}

async function call<T>(command: string, args?: Record<string, unknown>): Promise<T> {
  if (!isTauri()) throw new CoreError("unavailable");
  try {
    return await invoke<T>(`plugin:${ACCOUNT_PLUGIN}|${command}`, args);
  } catch (e) {
    throw failure(e);
  }
}

/** The core of the app (Tauri). */
export const tauriAccountCore: AccountCore = {
  async service() {
    const answer = await call<{ audience: string; keys: string[]; allow_test_key: boolean; platform: string }>("service");
    return { audience: answer.audience, keys: answer.keys, allowTestKey: answer.allow_test_key, platform: answer.platform };
  },
  async installation() {
    const answer = await call<{ spki: string; fingerprint: string }>("installation");
    return { spki: fromBase64(answer.spki), fingerprint: answer.fingerprint };
  },
  async sign(message) {
    return fromBase64(await call<string>("sign", { message }));
  },
  async request(path, headers, body) {
    const answer = await call<{ status: number; body: string; retry_after: number | null }>("request", { path, headers, body });
    return { status: answer.status, body: answer.body, retryAfter: answer.retry_after };
  },
  readRecord: () => call<string | null>("record_read"),
  writeRecord: (record) => call<void>("record_write", { record }),
  deleteRecord: () => call<void>("record_delete"),
};
