import { type ConnectionLogger, type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { ActionResult, ClientDispatcher } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";

/**
 * Files of bytes in the app's cache (`@koe/platform` gives the real one, over the cache directory; the tests,
 * {@link MemoryByteFiles}). Paths are relative, with `/`.
 */
export interface ByteFiles {
  /** The file's bytes; null when it does not exist. */
  read(path: string): Promise<Uint8Array | null>;
  /** Replaces the file atomically (`.part` and rename), creating its folder. */
  write(path: string, bytes: Uint8Array): Promise<void>;
}

/** {@link ByteFiles} in memory, for the tests. */
export class MemoryByteFiles implements ByteFiles {
  readonly files = new Map<string, Uint8Array>();

  read(path: string): Promise<Uint8Array | null> {
    return Promise.resolve(this.files.get(path) ?? null);
  }

  write(path: string, bytes: Uint8Array): Promise<void> {
    this.files.set(path, bytes);
    return Promise.resolve();
  }
}

/** Asks engine `engineId` for the PNG of `projectId` (`project.image`). */
export type ProjectImageFetch = (engineId: EngineId, projectId: string) => Promise<ActionResult<Uint8Array>>;

export interface ProjectImagesOptions {
  /** Where the pictures are kept, by hash: `project-images/<hash>.png`. */
  readonly cache: ByteFiles;
  readonly fetch: ProjectImageFetch;
  /** What a picture becomes for the screen: a `data:` URL of the PNG unless said. */
  readonly decode?: (bytes: Uint8Array) => string | null;
  readonly logger?: ConnectionLogger;
}

/** The folder of the cache the pictures are kept in. */
export const PROJECT_IMAGES_FOLDER = "project-images";

const HASH = /^[0-9a-f]{64}$/;

/** A PNG as a `data:` URL: no object URL to release, and it works the same in the tests. */
export function pngDataUrl(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return `data:image/png;base64,${btoa(binary)}`;
}

/**
 * The projects' pictures (KoeWire `project.image`), by the hash of their PNG, as the iPhone keeps them
 * (Android's `ProjectImages`): each one read from the cache if it is there, otherwise asked for once with
 * `project.image` and written there. A new hash is a new picture; one that failed to arrive for want of a
 * connection is asked for again the next time it is {@link want}ed. An engine that answers it
 * has none now is not asked again for that hash.
 */
export class ProjectImages {
  private readonly cache: ByteFiles;
  private readonly fetch: ProjectImageFetch;
  private readonly decode: (bytes: Uint8Array) => string | null;
  private readonly logger: ConnectionLogger;
  private readonly held = new StateValue<ReadonlyMap<string, string>>(new Map());
  /** The hashes held, being read or asked for, or that cannot be had (not found, not a picture). */
  private readonly wanted = new Set<string>();

  constructor(options: ProjectImagesOptions) {
    this.cache = options.cache;
    this.fetch = options.fetch;
    this.decode = options.decode ?? pngDataUrl;
    this.logger = options.logger ?? (() => {});
  }

  /** The app's: asked for through `dispatcher`, kept in `cache`. */
  static of(cache: ByteFiles, dispatcher: ClientDispatcher, logger?: ConnectionLogger): ProjectImages {
    return new ProjectImages({
      cache,
      fetch: async (engineId, projectId) => {
        const result = await dispatcher.request(engineId, RpcMethods.ProjectImage, { projectId });
        return result.kind === "done" ? { kind: "done", value: result.value.data } : result;
      },
      ...(logger === undefined ? {} : { logger }),
    });
  }

  /** The pictures held, by hash, ready for an `<img src>`. */
  get images(): ReadonlyState<ReadonlyMap<string, string>> {
    return this.held;
  }

  /**
   * The picture `hash` of `projectId` on `engineId`: read or asked for, unless it is already. Resolves when it
   * is done (held, or not to be had now). A hash that is not a SHA-256 in hex names no file and is never asked.
   */
  async want(engineId: EngineId, projectId: string, hash: string): Promise<void> {
    if (!HASH.test(hash) || this.wanted.has(hash)) return;
    this.wanted.add(hash);
    const path = `${PROJECT_IMAGES_FOLDER}/${hash}.png`;
    let bytes: Uint8Array | null = null;
    try {
      bytes = await this.cache.read(path);
    } catch (e) {
      this.logger("project_image_unreadable", { hash, error: String(e) });
    }
    if (bytes === null) {
      const result = await this.fetch(engineId, projectId);
      switch (result.kind) {
        case "done":
          bytes = result.value;
          try {
            await this.cache.write(path, bytes);
          } catch (e) {
            this.logger("project_image_not_saved", { hash, error: String(e) });
          }
          break;
        case "not_connected":
          this.wanted.delete(hash);
          return;
        case "failed":
          // The engine's answer: not again for this hash. The connection's failure: again later.
          if (result.error.kind !== "remote") this.wanted.delete(hash);
          return;
        case "unavailable":
          return;
      }
    }
    const image = this.decode(bytes);
    if (image === null) return;
    const next = new Map(this.held.value);
    next.set(hash, image);
    this.held.set(next);
  }
}
