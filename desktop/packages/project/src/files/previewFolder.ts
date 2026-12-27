import { convertFileSrc, invoke } from "@tauri-apps/api/core";
import { PROJECT_PLUGIN } from "./filesSystem";

/** A copy in the core's folder of copies, or an own engine's original the window may load: its id and its path. */
export interface PreviewFile {
  readonly id: string;
  readonly path: string;
}

/**
 * The core's folder of previews (crates/koe-project `preview`): the copies of a remote engine's files, written chunk
 * by chunk where they go (never joined in memory), read only once complete, and the own engine's originals the
 * window may load where they are. The window loads only the ids opened here, through the `koe-preview`
 * scheme ({@link url}). An error of the core is `{ kind: 'bad_name' | 'not_file' | 'unknown' | 'out_of_place' |
 * 'disk', message }`. The tests put their own functions in place (as with `FilesSystem`), so nothing reaches the disk.
 */
export const PreviewFolder = {
  /** An empty copy named `name` (a single file name) in a folder of its own. */
  create: (name: string, mime: string): Promise<PreviewFile> => invoke<PreviewFile>(`plugin:${PROJECT_PLUGIN}|preview_create`, { name, mime }),
  /** Writes `data` at `offset` of the copy `id`, which must be the bytes written so far; the copy's new length. */
  append: (id: string, offset: number, data: Uint8Array): Promise<number> =>
    invoke<number>(`plugin:${PROJECT_PLUGIN}|preview_append`, data, { headers: { "koe-preview-id": id, "koe-preview-offset": String(offset) } }),
  /** The copy is complete: read only from now on, and the window may load it. */
  finish: (id: string): Promise<PreviewFile> => invoke<PreviewFile>(`plugin:${PROJECT_PLUGIN}|preview_finish`, { id }),
  /** The own engine's file at `path`, read where it is (no copy); its id. */
  allow: (path: string, mime: string): Promise<string> => invoke<string>(`plugin:${PROJECT_PLUGIN}|preview_allow`, { path, mime }),
  /** At most 2 MiB of the open file `id` from `offset` (pdf.js reads this way). */
  read: (id: string, offset: number, length: number): Promise<ArrayBuffer> => invoke<ArrayBuffer>(`plugin:${PROJECT_PLUGIN}|preview_read`, { id, offset, length }),
  /** Removes the copy `id`, complete or not, or forgets the original `id`. A copy the disk keeps goes at the next cleaning. */
  remove: (id: string): Promise<void> => invoke<void>(`plugin:${PROJECT_PLUGIN}|preview_remove`, { id }),
  /** The address the window loads the open file `id` from. */
  url: (id: string): string => convertFileSrc(id, "koe-preview"),
};

export type PreviewFolderApi = typeof PreviewFolder;
