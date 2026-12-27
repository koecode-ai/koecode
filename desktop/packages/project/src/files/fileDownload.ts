/*
 * The one way the app brings a remote engine's file to this computer: `files.read_range` a chunk
 * at a time, each chunk written to the copy where it goes as it arrives (nothing joins the file in memory), with its
 * progress and its cancel. The first chunk gives the version (`size` and `modified_at`); a chunk of another version
 * throws the half copy away and starts again from the first byte, so a copy is never made of two versions.
 * Cancelled or failed, the partial copy is removed. The engine is the only barrier: nothing here
 * checks paths, types or contents.
 */
import type { ActionResult } from "@koe/state";
import type { FilesReadRangeResult } from "@koecode/koewire";
import type { PreviewFile, PreviewFolderApi } from "./previewFolder";

/** `files.read_range` of the session's file `path`. */
export type ChunkReader = (path: string, offset: number, length: number) => Promise<ActionResult<FilesReadRangeResult>>;

/** What a download asks per call: the engine's most (files.read_range.json). */
export const CHUNK_BYTES = 512 * 1024;
/** How many times a download starts again because the file keeps changing before it gives up. */
export const DOWNLOAD_RESTARTS = 3;

/** A file's version as the engine gives it. */
export interface FileVersion {
  readonly size: number;
  readonly modifiedAt: number;
}

export type DownloadResult =
  /** The complete copy, read only, of the version `version`. */
  | { readonly kind: "done"; readonly copy: PreviewFile; readonly version: FileVersion }
  | { readonly kind: "cancelled" }
  /** The engine says from the first chunk that it is not a regular file, or not there, or not readable. */
  | { readonly kind: "unreadable" }
  /** It stopped half way: the engine refused or went away, or the disk failed (`result` when it was the engine). */
  | { readonly kind: "failed"; readonly result?: ActionResult<unknown> | undefined };

export interface DownloadOptions {
  /** The copy's name: the file's own. */
  readonly name: string;
  /** The type the window loads it with. */
  readonly mime: string;
  readonly signal?: AbortSignal | undefined;
  /** What arrived so far of the total, after each chunk (and 0 of the total after the first answer). */
  readonly progress?: ((received: number, total: number) => void) | undefined;
}

const sameVersion = (a: FileVersion, b: FileVersion) => a.size === b.size && a.modifiedAt === b.modifiedAt;

/** The version of a `file` answer. */
function versionOf(chunk: FilesReadRangeResult): FileVersion {
  return { size: chunk.size ?? 0, modifiedAt: chunk.modifiedAt ?? 0 };
}

/** The file's version now, from a one-byte range; undefined when the engine does not give it (refused, gone). */
export async function fileVersion(read: ChunkReader, path: string): Promise<FileVersion | "unreadable" | undefined> {
  const answer = await read(path, 0, 1);
  if (answer.kind !== "done") return undefined;
  return answer.value.kind === "file" ? versionOf(answer.value) : "unreadable";
}

/** Brings `path` to a copy in `folder`, chunk by chunk. */
export async function downloadCopy(read: ChunkReader, folder: PreviewFolderApi, path: string, o: DownloadOptions): Promise<DownloadResult> {
  let copy: PreviewFile | undefined;
  const discard = async () => {
    if (copy === undefined) return;
    const id = copy.id;
    copy = undefined;
    await folder.remove(id).catch(() => undefined);
  };
  const cancelled = () => o.signal?.aborted === true;
  try {
    for (let attempt = 0; attempt <= DOWNLOAD_RESTARTS; attempt++) {
      let version: FileVersion | undefined;
      let offset = 0;
      let changed = false;
      while (!changed) {
        if (cancelled()) {
          await discard();
          return { kind: "cancelled" };
        }
        const answer = await read(path, offset, CHUNK_BYTES);
        if (cancelled()) {
          await discard();
          return { kind: "cancelled" };
        }
        if (answer.kind !== "done") {
          await discard();
          return { kind: "failed", result: answer };
        }
        const chunk = answer.value;
        if (chunk.kind !== "file") {
          await discard();
          return offset === 0 && version === undefined && attempt === 0 ? { kind: "unreadable" } : { kind: "failed" };
        }
        const now = versionOf(chunk);
        if (version === undefined) {
          version = now;
          copy = await folder.create(o.name, o.mime);
          o.progress?.(0, version.size);
        } else if (!sameVersion(version, now)) {
          changed = true;
          break;
        }
        const data = chunk.data ?? new Uint8Array();
        if (data.length > 0) {
          await folder.append(copy!.id, offset, data);
          offset += data.length;
          o.progress?.(offset, version.size);
        }
        if (chunk.eof === true || data.length === 0) {
          if (cancelled()) {
            await discard();
            return { kind: "cancelled" };
          }
          const done = await folder.finish(copy!.id);
          copy = undefined;
          return { kind: "done", copy: done, version };
        }
      }
      // Another version arrived half way: the half copy goes, and the file is asked again from its first byte.
      await discard();
    }
    return { kind: "failed" };
  } catch {
    // The disk (create, append, finish) or a dropped call.
    await discard();
    return cancelled() ? { kind: "cancelled" } : { kind: "failed" };
  }
}
