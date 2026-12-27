import { type ConnectionLogger, JsonEngineStore, type TextFile } from "@koe/koewire-client";
import type { AppFiles, ByteFiles } from "@koe/shell";
import { PlatformError, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/** Where the app keeps a file: its data (registry, stores, identity) or its cache (the projects' pictures). */
export type FilesRoot = "data" | "cache";

/** The headers of `write_file`. */
const ROOT_HEADER = "koe-root";
const PATH_HEADER = "koe-path";

/** The bytes the core answered (an `ArrayBuffer`); checked without `instanceof`, which a test's other realm fails. */
function bytesOf(answer: unknown): Uint8Array {
  if (ArrayBuffer.isView(answer)) return new Uint8Array(answer.buffer, answer.byteOffset, answer.byteLength);
  if (Object.prototype.toString.call(answer) === "[object ArrayBuffer]") return new Uint8Array(answer as ArrayBuffer);
  if (Array.isArray(answer)) return Uint8Array.from(answer as number[]);
  throw new PlatformError("ipc", "the core did not answer bytes");
}

/**
 * The app's own files under its data or its cache directory (`app_data_dir`, `app_cache_dir`), through the
 * core (crates/koe-platform): nothing outside them. Paths are relative, with `/`. Writing is atomic (`.part`
 * and rename, in the core); a file that cannot be read is moved aside to `<path>.corrupt`.
 */
export class PlatformFiles {
  readonly root: FilesRoot;
  private readonly ipc: PlatformIpc;

  constructor(root: FilesRoot, ipc: PlatformIpc = tauriPlatformIpc) {
    this.root = root;
    this.ipc = ipc;
  }

  /** The file's bytes; null when it does not exist. */
  async readBytes(path: string): Promise<Uint8Array | null> {
    try {
      return bytesOf(await this.ipc.invoke<unknown>(command("read_file"), { root: this.root, path }));
    } catch (e) {
      const error = PlatformError.from(e);
      if (error.kind === "not_found") return null;
      throw error;
    }
  }

  /** Replaces the file atomically, creating its folders. */
  async writeBytes(path: string, bytes: Uint8Array): Promise<void> {
    try {
      await this.ipc.invoke<void>(command("write_file"), bytes, {
        headers: { [ROOT_HEADER]: this.root, [PATH_HEADER]: encodeURIComponent(path) },
      });
    } catch (e) {
      throw PlatformError.from(e);
    }
  }

  async readText(path: string): Promise<string | null> {
    const bytes = await this.readBytes(path);
    return bytes === null ? null : new TextDecoder().decode(bytes);
  }

  writeText(path: string, text: string): Promise<void> {
    return this.writeBytes(path, new TextEncoder().encode(text));
  }

  /** Moves the file aside to `<path>.corrupt`; false when there was none. */
  async setAside(path: string): Promise<boolean> {
    try {
      return await this.ipc.invoke<boolean>(command("set_aside"), { root: this.root, path });
    } catch (e) {
      throw PlatformError.from(e);
    }
  }

  /** These files as text, for the features' stores (`FeatureStores.open`). */
  asText(): AppFiles {
    return { read: (path) => this.readText(path), write: (path, text) => this.writeText(path, text) };
  }

  /** These files as bytes, for the projects' pictures (`App`'s `imageCache`). */
  asBytes(): ByteFiles {
    return { read: (path) => this.readBytes(path), write: (path, bytes) => this.writeBytes(path, bytes) };
  }

  /** One text file, as `@koe/koewire-client` wants it (`JsonEngineStore`). */
  textFile(path: string): TextFile {
    return {
      read: async () => {
        const bytes = await this.readBytes(path);
        if (bytes === null) return null;
        try {
          return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
        } catch {
          return ""; // Unreadable JSON. The backup must preserve the original bytes.
        }
      },
      write: (text) => this.writeText(path, text),
      backup: async () => {
        const bytes = await this.readBytes(path);
        if (bytes === null) throw new Error("Missing registry");
        let target = `${path}.corrupt`;
        for (let i = 1; await this.readBytes(target) !== null; i++) target = `${path}.corrupt.${i}`;
        await this.writeBytes(target, bytes);
      },
    };
  }
}

/**
 * The registry of engines kept in `engines.json` of the app's data: read, written atomically, and
 * backed up in the same private directory before a lossy rewrite.
 */
export function engineStoreOf(data: PlatformFiles, logger?: ConnectionLogger): JsonEngineStore {
  return new JsonEngineStore(data.textFile(JsonEngineStore.FILE_NAME), logger);
}
