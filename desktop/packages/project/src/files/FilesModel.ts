/*
 * What the Files tab of one session holds: the tree of the session's folder as the
 * engine lists it (`files.list`, one folder at a time, in the engine's order), the expanded folders, the git colours
 * (`git.status`), the open files with what each one shows (`files.read` by its
 * `kind`) and its unsaved edits, and the question asked before closing one with changes. The Mac's
 * `FileExplorerView`, without its view: the tab paints a snapshot and calls these methods; Monaco is the tab's.
 *
 * Nothing here reads the disk: every call goes through {@link FilesCalls} (the app's dispatcher with the session's
 * `SessionRef`). It is a plain object so that the session's memory ({@link FilesMemory}) keeps it while the app
 * lives: the open files, the active one, the expanded folders, each file's place and unsaved text.
 *
 * {@link refresh} («Volver a escanear», a `git.changed` of the session's repository) lists the root and the
 * expanded folders again, the git colours, and reads again the open files without local changes; a file with unsaved
 * changes is never read over. The file on screen is also watched on its own ({@link start} to {@link hide}): it is
 * read after the engine watches it and at each change, whoever makes it and with or without a repository.
 *
 * A save names the version its text was typed over (`if_version`): when the file is another one by then, nothing is
 * written and the tab asks ({@link OpenFile.conflict}). The saves of one file go one at a time.
 *
 * A file that `files.read` gives as `binary` or `too_large` gets a
 * {@link FilePreview}: the types the window shows inside are brought at once ({@link downloadCopy} to a
 * copy in the core's folder of previews, or, with the own engine, read where they are), the others wait for
 * «Abrir con la app por defecto». Closing the file, a refresh that finds another version and {@link dispose} stop
 * its download and remove its copy.
 */
import type { ActionResult } from "@koe/state";
import type { FileEntry, FilesListResult, FilesReadResult, FilesWriteResult, GitFileStatus, GitStatusResult } from "@koecode/koewire";
import { monacoLanguageFor } from "../monaco/monacoLanguage";
import type { Following } from "../common/EngineWatches";
import { type ChunkReader, type FileVersion, downloadCopy, fileVersion } from "./fileDownload";
import { type PreviewMode, type PreviewShow, previewOf } from "./filePreview";
import { FilesSystem } from "./filesSystem";
import { PreviewFolder, type PreviewFolderApi } from "./previewFolder";

/** The calls the tab makes, with the session's scope already in them. */
export interface FilesCalls {
  list(path: string): Promise<ActionResult<FilesListResult>>;
  read(path: string): Promise<ActionResult<FilesReadResult>>;
  /** `files.write`; with `ifVersion`, only over that version. */
  write(path: string, content: string, ifVersion?: string): Promise<ActionResult<FilesWriteResult>>;
  /** `onChanged` runs when the file may have changed (`files.changed`, a reconnection), until it leaves. */
  watch(path: string, onChanged: () => void): Following;
  /** The file was read: a watch that the engine refused or dropped can be asked again. */
  reached(path: string): void;
  /** `git.status`. */
  status(): Promise<ActionResult<GitStatusResult>>;
  /** `files.read_range`. */
  readonly readRange: ChunkReader;
}

/** What the previews of a session's files need of this computer. */
export interface PreviewPlace {
  /** The own engine's session: its files are on this disk, read where they are, with no copy. */
  readonly own: boolean;
  /** The core's folder of previews. */
  readonly folder: PreviewFolderApi;
  /** Opens a file of this computer with the system's default app (the crate's `open_path`). */
  open(path: string): Promise<void>;
}

/** A remote engine's session, the app's folder of previews and the system's default app. */
export const REMOTE_PREVIEWS: PreviewPlace = { own: false, folder: PreviewFolder, open: (path) => FilesSystem.open(path) };

/** What a preview could not do; the tab shows the file's notice with it and the button that tries again. */
export type PreviewProblem =
  /** «Cancelar» was pressed. */
  | "cancelled"
  /** The engine refused half way, the connection went or the disk failed. */
  | "download_failed"
  /** The window could not show what it had to show inside. */
  | "cannot_show"
  /** No program of the system could open it (`files_open_failed`). */
  | "open_failed";

/** The file the window loads: a complete copy, or the own engine's original. */
export interface PreviewSource {
  /** The core's id of the open file. */
  readonly id: string;
  /** On this computer: the copy, or the original. */
  readonly path: string;
  /** The window's address of it (`koe-preview`). */
  readonly url: string;
  /** A copy of a remote engine's file (removed with the tab), or the own engine's original. */
  readonly copy: boolean;
  /** The version it is of; undefined when the engine did not give it. */
  readonly version: FileVersion | undefined;
}

/** The preview of a file `files.read` could not give: by {@link previewOf}'s choice. */
export type FilePreview =
  /** Nothing brought: the notice with its button («Mostrar vista previa» or «Abrir con la app por defecto»). */
  | { readonly kind: "offer"; readonly mode: PreviewMode; readonly show: PreviewShow | undefined; readonly problem?: PreviewProblem | undefined }
  /** Chunks arriving: `received` of `total` bytes. */
  | { readonly kind: "downloading"; readonly mode: PreviewMode; readonly show: PreviewShow | undefined; readonly received: number; readonly total: number }
  /** Shown inside (`inside`), or kept to open again (`open_with`). */
  | { readonly kind: "ready"; readonly mode: PreviewMode; readonly show: PreviewShow | undefined; readonly source: PreviewSource; readonly problem?: PreviewProblem | undefined };

/** A folder of the tree. */
export type FolderState =
  | { readonly kind: "loading" }
  | { readonly kind: "loaded"; readonly entries: readonly FileEntry[] }
  | { readonly kind: "failed"; readonly result: ActionResult<unknown> };

/** What an open file shows, by `files.read`'s `kind`. */
export type FileView =
  | { readonly kind: "loading" }
  /** In Monaco: `saved` is what the engine has; the unsaved edits are the file's `draft`. */
  | { readonly kind: "text"; readonly saved: string; readonly language: string }
  | { readonly kind: "image"; readonly data: Uint8Array; readonly bytes: number }
  | { readonly kind: "binary" | "too_large"; readonly bytes: number }
  | { readonly kind: "unreadable" }
  | { readonly kind: "directory" }
  /** The read did not happen: not connected, refused, no answer. */
  | { readonly kind: "failed"; readonly result: ActionResult<unknown> };

/** A text of the engine's that the editor has: what is typed over it is saved over its version. */
export interface FileBase {
  text: string;
  /** The engine's version of `text`, for `files.write`; undefined when it gave none. */
  version: string | undefined;
}

export interface OpenFile {
  /** Absolute, on the engine's machine. */
  readonly path: string;
  readonly name: string;
  readonly view: FileView;
  readonly formatted?: boolean;
  /** The text the editor's comes from; with something typed, not a later one the user has not seen. */
  readonly base: FileBase;
  /** Edited and not saved (the tab's dot). */
  readonly dirty: boolean;
  /** The editor's text when it was last taken from Monaco (switching away, saving); undefined: as saved. */
  readonly draft: string | undefined;
  /** Monaco's view state (cursor, selection, scroll) when it was left. */
  readonly viewState: string | undefined;
  readonly saving: boolean;
  /** The last save that failed; cleared by the next save, or when the agent opens the file again. The edits stay. */
  readonly saveError: ActionResult<unknown> | undefined;
  /** The last save found another program's version and wrote nothing: the user chooses. */
  readonly conflict?: boolean | undefined;
  /** How many times a refresh found another text on the engine (the editor puts it in when this changes). */
  readonly reloads: number;
  /** A range the editor still has to select (`editor.open_file`); cleared once it did. */
  readonly reveal?: EditorRange | undefined;
  /** For a `binary` or `too_large` file. */
  readonly preview?: FilePreview | undefined;
}

/** A place in a text file, from 1: the cursor, or the range up to `endLine`/`endColumn`. `n` tells two asks apart. */
export interface EditorRange {
  readonly line: number;
  readonly column: number;
  readonly endLine?: number | undefined;
  readonly endColumn?: number | undefined;
  readonly n: number;
}

export interface FilesSnapshot {
  readonly root: string;
  readonly folders: ReadonlyMap<string, FolderState>;
  readonly expanded: ReadonlySet<string>;
  /** Absolute path → state; empty without git. */
  readonly gitStatus: ReadonlyMap<string, GitFileStatus>;
  readonly open: readonly OpenFile[];
  readonly active: string | undefined;
  readonly treeHidden: boolean;
  /** The file whose close waits for «Guardar / Descartar / Cancelar». */
  readonly closing: string | undefined;
}

/** `name` inside `folder`. */
export function childPath(folder: string, name: string): string {
  return folder.endsWith("/") ? `${folder}${name}` : `${folder}/${name}`;
}

/** Whether `path` is an absolute path of a Windows engine: from a drive (`C:\`) or a shared folder (`\\server`). */
export function isWindowsPath(path: string): boolean {
  return /^(?:[A-Za-z]:[\\/]|\\\\)/.test(path);
}

/** The last component of `path`. */
export function fileName(path: string): string {
  const trimmed = path.replace(/\/+$/, "");
  const slash = isWindowsPath(path) ? Math.max(trimmed.lastIndexOf("/"), trimmed.lastIndexOf("\\")) : trimmed.lastIndexOf("/");
  return trimmed.slice(slash + 1) || trimmed;
}

function viewOf(path: string, result: FilesReadResult): FileView {
  switch (result.kind) {
    case "text":
      return { kind: "text", saved: result.content ?? "", language: monacoLanguageFor(fileName(path)) };
    case "image":
      return { kind: "image", data: result.data ?? new Uint8Array(), bytes: result.bytes ?? result.data?.length ?? 0 };
    case "binary":
      return { kind: "binary", bytes: result.bytes ?? 0 };
    case "too_large":
      return { kind: "too_large", bytes: result.bytes ?? 0 };
    case "directory":
      return { kind: "directory" };
    default:
      // `unreadable`, and a kind this version does not know.
      return { kind: "unreadable" };
  }
}

/** Whether a read shows what is shown already (a refresh changes nothing then). */
function sameView(a: FileView, b: FileView): boolean {
  if (a.kind !== b.kind) return false;
  switch (a.kind) {
    case "text":
      return b.kind === "text" && a.saved === b.saved && a.language === b.language;
    case "image":
      return b.kind === "image" && a.bytes === b.bytes && a.data.length === b.data.length && a.data.every((byte, i) => byte === b.data[i]);
    case "binary":
    case "too_large":
      return (b.kind === "binary" || b.kind === "too_large") && a.bytes === b.bytes;
    default:
      return true;
  }
}

/** Whether a save was refused because the file is not the version its text was typed over. */
export function changedOnEngine(result: ActionResult<unknown>): boolean {
  return result.kind === "failed" && result.error.kind === "remote" && result.error.error?.detail?.code === "file_changed";
}

/** Nothing in the editor. */
const noBase = (): FileBase => ({ text: "", version: undefined });

/** A text the user asked to save. */
interface Save {
  readonly content: string;
  readonly base: FileBase;
  /** Over whatever the file has. */
  readonly overwrite: boolean;
  /** The file's edits when it was asked: with more by the time it is written, the mark stays. */
  readonly edits: number;
}

/** What goes with an open file and is not painted. A file closed and opened again has another. */
class Behind {
  /** Edits counted, so that a save only clears the mark when nothing was typed while it travelled. */
  edits = 0;
  /** The read on its way. */
  reading: Promise<void> | undefined;
  /** It may have changed since the last read that was shown. */
  stale = false;
  /** The save on its way and the ones after it; whether the last one was written. */
  saving: Promise<boolean> | undefined;
  /** The newest text still to write. */
  next: Save | undefined;
}

/** What a preview does once its file is here: show it, or open it with the default app. */
type PreviewThen = "show" | "open";

export class FilesModel {
  static supportsMarkdown(name: string): boolean {
    return /\.(md|markdown)$/i.test(name);
  }

  private current: FilesSnapshot;
  private readonly listeners = new Set<() => void>();
  private readonly behind = new Map<string, Behind>();
  /** The last write sent of each file, also of one closed meanwhile: the next one waits for it. */
  private readonly writes = new Map<string, Promise<unknown>>();
  /** The tab is on screen. */
  private shown = false;
  /** The watch of the file on screen. */
  private following: (Following & { readonly path: string }) | undefined;
  /** Whether the editor has something typed in `path`, whose text was `saved`, that it has not said yet. */
  private hasTyped: (path: string, saved: string) => boolean = () => false;
  private readonly calls: FilesCalls;
  private started = false;
  private reveals = 0;
  private readonly previews: PreviewPlace;
  /** The download or the allowing of each file's preview, to stop it. */
  private readonly loads = new Map<string, AbortController>();
  /** Set by {@link dispose}: nothing starts any more. */
  private disposed = false;

  constructor(root: string, calls: FilesCalls, previews: PreviewPlace = REMOTE_PREVIEWS) {
    this.calls = calls;
    this.previews = previews;
    this.current = {
      root,
      folders: new Map(),
      expanded: new Set(),
      gitStatus: new Map(),
      open: [],
      active: undefined,
      treeHidden: false,
      closing: undefined,
    };
  }

  get snapshot(): FilesSnapshot {
    return this.current;
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private set(change: Partial<FilesSnapshot>): void {
    this.current = { ...this.current, ...change };
    for (const listener of [...this.listeners]) listener();
  }

  private file(path: string): OpenFile | undefined {
    return this.current.open.find((file) => file.path === path);
  }

  private update(path: string, change: Partial<OpenFile>): void {
    if (this.file(path) === undefined) return;
    this.set({ open: this.current.open.map((file) => (file.path === path ? { ...file, ...change } : file)) });
  }

  // --- the tree -----------------------------------------------------------------------------------------------------

  /**
   * The tab shows: the first time, the root and the git colours; when it comes back (the session's memory), a
   * {@link refresh}, since the disk may have changed while it was not on screen.
   */
  async start(): Promise<void> {
    this.shown = true;
    const following = this.follow();
    if (this.started) return this.refresh();
    this.started = true;
    await Promise.all([this.load(this.current.root), this.loadStatus(), following]);
  }

  /** The tab leaves the screen: nobody sees its file. */
  hide(): void {
    this.shown = false;
    void this.follow();
  }

  /** The editor on screen says what it has not told yet ({@link hasTyped}), until the function returned runs. */
  attachEditor(hasTyped: (path: string, saved: string) => boolean): () => void {
    this.hasTyped = hasTyped;
    return () => {
      if (this.hasTyped === hasTyped) this.hasTyped = () => false;
    };
  }

  /** Watches the file on screen instead of the one before, and then reads it: it may have changed while nobody did. */
  private async follow(): Promise<void> {
    const path = this.shown ? this.current.active : undefined;
    if (path === this.following?.path) return;
    this.following?.leave();
    this.following = path === undefined ? undefined : { path, ...this.calls.watch(path, () => void this.read(path)) };
    if (path !== undefined && (await this.following!.ready)) await this.read(path);
  }

  /**
   * «Volver a escanear» and `git.changed`: the root and every expanded folder listed again (each keeps its
   * entries until the answer), the colours, and the open files without unsaved changes read again. The folders
   * known but collapsed are forgotten, so that expanding one lists it again.
   */
  async refresh(): Promise<void> {
    const keep = new Set([this.current.root, ...this.current.expanded]);
    const folders = new Map([...this.current.folders].filter(([folder]) => keep.has(folder)));
    if (folders.size !== this.current.folders.size) this.set({ folders });
    await Promise.all([
      ...[...keep].map((folder) => this.load(folder)),
      this.loadStatus(),
      ...this.current.open.map((file) => this.read(file.path)),
    ]);
  }

  /**
   * `files.read` of an open file, one at a time: asked while one travels, it is read once more after it. What it
   * shows changes only if the engine has something else and the file has no unsaved changes, neither when asked nor
   * when answered. A failed read (not connected) leaves what it showed.
   */
  private read(path: string): Promise<void> {
    const behind = this.behind.get(path);
    if (behind === undefined) return Promise.resolve();
    behind.stale = true;
    behind.reading ??= this.readWhileStale(path, behind);
    return behind.reading;
  }

  private async readWhileStale(path: string, behind: Behind): Promise<void> {
    // After the watch of the file on screen: no change falls between the two.
    await (this.following?.path === path ? this.following.ready : undefined);
    try {
      for (;;) {
        const file = this.file(path);
        // One with changes, or on its way to the disk, is read when that is over (`saveAll`).
        if (!behind.stale || file === undefined || this.behind.get(path) !== behind || file.dirty || file.saving) return;
        behind.stale = false;
        const { edits } = behind;
        const result = await this.calls.read(path);
        if (this.behind.get(path) !== behind) return;
        if (result.kind === "done") {
          if (result.value.kind !== "unreadable" && result.value.kind !== "directory") this.calls.reached(path);
          if (behind.edits !== edits) behind.stale = true;
          else if (!(await this.shows(path, behind, result.value))) return;
        } else if (file.view.kind === "loading") {
          this.update(path, { view: { kind: "failed", result } });
        }
      }
    } finally {
      behind.reading = undefined;
    }
  }

  /** The open file `path` shows `read`, what the engine has now, unless it has unsaved changes: false then. */
  private async shows(path: string, behind: Behind, read: FilesReadResult): Promise<boolean> {
    const now = this.file(path);
    if (now === undefined) return false;
    if (now.dirty || now.saving || (now.view.kind === "text" && this.hasTyped(path, now.view.saved))) {
      behind.stale = true;
      return false;
    }
    const view = viewOf(path, read);
    const base: FileBase = view.kind === "text" ? { text: view.saved, version: read.version } : noBase();
    if (view.kind === "directory" && now.view.kind === "loading") {
      this.update(path, { view });
      await this.expand(path);
    } else if (now.preview !== undefined || previewable(view)) {
      this.update(path, { base });
      await this.previewAgain(path, view);
    } else if (sameView(now.view, view)) {
      now.base.version = base.version;
    } else {
      this.update(path, { view, base, draft: undefined, reloads: now.view.kind === "loading" ? now.reloads : now.reloads + 1 });
    }
    return true;
  }

  /** `files.list` of `folder`, kept in the engine's order. */
  async load(folder: string): Promise<void> {
    const folders = new Map(this.current.folders);
    if (!folders.has(folder)) folders.set(folder, { kind: "loading" });
    this.set({ folders });
    const result = await this.calls.list(folder);
    const next = new Map(this.current.folders);
    next.set(folder, result.kind === "done" ? { kind: "loaded", entries: result.value.entries } : { kind: "failed", result });
    this.set({ folders: next });
  }

  /** The colours of the files (`git.status`). A failed call leaves the tree without colours. */
  async loadStatus(): Promise<void> {
    const result = await this.calls.status();
    if (result.kind === "done") this.set({ gitStatus: new Map(result.value.statuses) });
  }

  /** Expands or collapses a folder; expanding one never listed asks for it. */
  toggle(folder: string): Promise<void> {
    const expanded = new Set(this.current.expanded);
    if (expanded.delete(folder)) {
      this.set({ expanded });
      return Promise.resolve();
    }
    return this.expand(folder);
  }

  async expand(folder: string): Promise<void> {
    if (this.current.expanded.has(folder)) return;
    this.set({ expanded: new Set(this.current.expanded).add(folder) });
    const state = this.current.folders.get(folder);
    if (state === undefined || state.kind === "failed") await this.load(folder);
  }

  setTreeHidden(hidden: boolean): void {
    this.set({ treeHidden: hidden });
  }

  // --- the open files -----------------------------------------------------------------------------------------------

  /**
   * Opens `path` in a tab (or goes to its tab) and reads it; `read` is a read already done (`editor.open_file` checks
   * the file first): a tab already open is read again and loses the error of its last save, since the agent opened it
   * again and the engine reaches it. A folder read this way is expanded in the tree.
   */
  async open(path: string, o: { read?: FilesReadResult } = {}): Promise<void> {
    const known = this.behind.get(path);
    if (known !== undefined) {
      const following = this.activate(path);
      if (o.read !== undefined) {
        this.update(path, { saveError: undefined });
        // The session reaches it again, so the engine can watch it, also with changes, when it is not read.
        this.calls.reached(path);
        await this.read(path);
      }
      await following;
      return;
    }
    const file: OpenFile = { path, name: fileName(path), view: { kind: "loading" }, base: noBase(), dirty: false, draft: undefined, viewState: undefined, saving: false, saveError: undefined, reloads: 0 };
    const behind = new Behind();
    this.behind.set(path, behind);
    this.set({ open: [...this.current.open, file] });
    const following = this.activate(path);
    if (o.read === undefined) await this.read(path);
    else await this.shows(path, behind, o.read);
    await following;
  }

  /** Goes to the tab of `path`. */
  activate(path: string): Promise<void> {
    if (this.file(path) !== undefined && this.current.active !== path) this.set({ active: path });
    return this.follow();
  }

  /** The editor selects `range` of the open file `path` when it shows it. */
  reveal(path: string, range: Omit<EditorRange, "n">): void {
    this.reveals += 1;
    this.update(path, { reveal: { ...range, n: this.reveals } });
  }

  /** The editor selected the range `n` of `path`: it is not selected again. */
  revealed(path: string, n: number): void {
    if (this.file(path)?.reveal?.n === n) this.update(path, { reveal: undefined });
  }

  /** The user edited `path` in the editor, over `base`: the engine may have given a later text that is not in it yet. */
  markModified(path: string, base?: FileBase): void {
    const behind = this.behind.get(path);
    const file = this.file(path);
    if (behind === undefined || file?.view.kind !== "text") return;
    behind.edits += 1;
    if (!file.dirty) this.update(path, { dirty: true, base: base ?? file.base });
  }

  /** What the editor had when it left `path` (its text only when edited) and where it was. */
  keep(path: string, o: { draft?: string | undefined; viewState?: string | undefined }): void {
    const file = this.file(path);
    if (file === undefined) return;
    this.update(path, {
      ...(o.viewState === undefined ? {} : { viewState: o.viewState }),
      ...(o.draft === undefined || !file.dirty ? {} : { draft: o.draft }),
    });
  }

  /**
   * `files.write` of `content`, the editor's whole text, over the version it was typed over (over any, with
   * `overwrite`; with none known, the user is asked). Done: the engine's text is `content` and the mark goes, unless the user typed meanwhile. Failed: the
   * mark and the edits stay, with the error to show, or the question when the file had changed. Saves of one file never
   * cross: asked while one travels, only the newest is written after it. Whether the last one was written; a file
   * without changes writes nothing.
   */
  save(path: string, content: string, o: { overwrite?: boolean } = {}): Promise<boolean> {
    const file = this.file(path);
    const behind = this.behind.get(path);
    if (behind === undefined || file?.view.kind !== "text" || !file.dirty) return Promise.resolve(false);
    const { base } = file;
    behind.next = { content, base, overwrite: o.overwrite === true, edits: behind.edits };
    behind.saving ??= this.saveAll(path, behind);
    return behind.saving;
  }

  private async saveAll(path: string, behind: Behind): Promise<boolean> {
    let written = false;
    try {
      while (behind.next !== undefined) {
        const save = behind.next;
        behind.next = undefined;
        this.update(path, { saving: true, saveError: undefined, conflict: undefined });
        const { base, overwrite } = save;
        // Over a version nobody knows, writing would be writing over any.
        const send = async () => (overwrite || base.version !== undefined ? this.calls.write(path, save.content, overwrite ? undefined : base.version) : undefined);
        // One of the same file closed meanwhile may still be on its way.
        const before = this.writes.get(path);
        const write = before === undefined ? send() : before.then(send);
        this.writes.set(path, write);
        const result = await write;
        if (this.writes.get(path) === write) this.writes.delete(path);
        written = result?.kind === "done";
        const now = this.file(path);
        // Closed meanwhile, and perhaps open again: its next read says what it is.
        if (this.behind.get(path) !== behind || now?.view.kind !== "text") return written;
        const untouched = behind.edits === save.edits;
        if (result?.kind === "done") {
          base.text = save.content;
          base.version = result.value.version;
          this.update(path, { saving: false, view: { ...now.view, saved: save.content }, ...(untouched ? { dirty: false, draft: undefined } : {}) });
          continue;
        }
        const conflict = result === undefined || changedOnEngine(result);
        if (conflict) behind.next = undefined;
        // What the user typed meanwhile may already be kept as the draft (another file on screen): it is newer.
        this.update(path, { saving: false, ...(conflict ? { conflict } : { saveError: result }), ...(untouched && now.dirty ? { draft: save.content } : {}) });
      }
    } finally {
      behind.saving = undefined;
    }
    if (written) this.calls.reached(path);
    // Told while it was unsaved.
    if (behind.stale) void this.read(path);
    return written;
  }

  /** «Seguir editando»: the user does not write over the other version. */
  keepEditing(path: string): void {
    this.update(path, { conflict: undefined });
  }

  toggleMarkdown(path: string): void {
    const file = this.file(path);
    if (file?.view.kind === "text" && FilesModel.supportsMarkdown(file.name)) {
      this.update(path, { formatted: !file.formatted });
    }
  }

  /** The tab's close button: with unsaved changes it asks first; otherwise it closes. */
  requestClose(path: string): void {
    const file = this.file(path);
    if (file === undefined) return;
    if (file.dirty) this.set({ closing: path });
    else this.close(path);
  }

  /** «Cancelar» of the question. */
  cancelClose(): void {
    if (this.current.closing !== undefined) this.set({ closing: undefined });
  }

  /** Closes `path` without saving; the neighbour becomes the active tab, as on the Mac. */
  close(path: string): void {
    const index = this.current.open.findIndex((file) => file.path === path);
    if (index < 0) return;
    const open = this.current.open.filter((file) => file.path !== path);
    this.behind.delete(path);
    this.stopPreview(path);
    let active = this.current.active;
    if (active === path) active = open.length === 0 ? undefined : open[Math.min(index, open.length - 1)]!.path;
    this.set({ open, active, closing: this.current.closing === path ? undefined : this.current.closing });
    void this.follow();
  }

  // --- the previews -------------------------------------------------------------------------------------------------

  /**
   * A file `files.read` gave as `binary` or `too_large`: its preview by its name: the types shown inside are brought
   * at once, the others wait for the button.
   */
  private async offer(path: string): Promise<void> {
    const file = this.file(path);
    if (file === undefined || this.disposed) return;
    const { mode, show } = previewOf(file.name);
    this.update(path, { preview: { kind: "offer", mode, show } });
    if (mode === "inside") await this.bring(path, "show");
  }

  /** «Mostrar vista previa»: brings the file again after a cancel or a failure. */
  showPreview(path: string): Promise<void> {
    const preview = this.file(path)?.preview;
    if (preview === undefined || preview.kind === "downloading") return Promise.resolve();
    return this.bring(path, "show");
  }

  /**
   * «Abrir con la app por defecto»: the own engine's original, the copy already here, or a copy brought now (with its
   * progress and «Cancelar») and then opened. No program to open it: `open_failed`.
   */
  async openWithDefaultApp(path: string): Promise<void> {
    const file = this.file(path);
    const preview = file?.preview;
    if (file === undefined || preview === undefined || preview.kind === "downloading") return;
    if (this.previews.own) return this.openHere(path, path);
    if (preview.kind === "ready" && preview.source.copy) return this.openHere(path, preview.source.path);
    return this.bring(path, "open");
  }

  /** `length` bytes (at most 2 MiB) of a preview's open file from `offset`: what the PDF viewer reads. */
  readPreview(id: string, offset: number, length: number): Promise<ArrayBuffer> {
    return this.previews.folder.read(id, offset, length);
  }

  /** «Cancelar» of a download: no more chunks, the partial copy removed, the notice with its button. */
  cancelPreview(path: string): void {
    this.loads.get(path)?.abort();
  }

  /** The window could not show the file inside: the notice with «Abrir con la app por defecto». */
  cannotShow(path: string): void {
    const preview = this.file(path)?.preview;
    if (preview?.kind === "ready" && preview.mode === "inside") this.update(path, { preview: { ...preview, problem: "cannot_show" } });
  }

  /**
   * The session's memory forgets this model (its engine left, its folder changed): every download stops and every
   * copy goes.
   */
  dispose(): void {
    this.disposed = true;
    this.hide();
    for (const file of this.current.open) this.stopPreview(file.path);
  }

  /** Stops the file's download and removes its copy (or forgets its original); its preview is left as it was. */
  private stopPreview(path: string): void {
    this.loads.get(path)?.abort();
    this.loads.delete(path);
    const preview = this.file(path)?.preview;
    if (preview?.kind === "ready") void this.previews.folder.remove(preview.source.id).catch(() => undefined);
  }

  private async openHere(path: string, local: string): Promise<void> {
    try {
      await this.previews.open(local);
      this.clearProblem(path, "open_failed");
    } catch {
      const preview = this.file(path)?.preview;
      if (preview !== undefined && preview.kind !== "downloading") this.update(path, { preview: { ...preview, problem: "open_failed" } });
    }
  }

  private clearProblem(path: string, problem: PreviewProblem): void {
    const preview = this.file(path)?.preview;
    if (preview !== undefined && preview.kind !== "downloading" && preview.problem === problem) this.update(path, { preview: { ...preview, problem: undefined } });
  }

  /**
   * The file to this computer: the own engine's read where it is (no copy, no bar), a remote engine's downloaded to a
   * copy. Then shown, or opened with the default app.
   */
  private async bring(path: string, then: PreviewThen): Promise<void> {
    const file = this.file(path);
    const read = this.calls.readRange;
    const preview = file?.preview;
    if (file === undefined || preview === undefined || this.disposed) return;
    this.stopPreview(path);
    const { mode, show } = preview;
    const { mime } = previewOf(file.name);
    const controller = new AbortController();
    this.loads.set(path, controller);
    const total = file.view.kind === "binary" || file.view.kind === "too_large" ? file.view.bytes : 0;
    this.update(path, { preview: { kind: "downloading", mode, show, received: 0, total } });
    const current = () => this.loads.get(path) === controller && !controller.signal.aborted && this.file(path) !== undefined;

    if (this.previews.own) {
      // Only what is shown inside comes here: «Abrir con…» of the own engine opens the original at once.
      const version = await fileVersion(read, path);
      if (!current()) return this.settle(path, controller, mode, show);
      if (version === "unreadable") return this.unreadable(path, controller);
      let id: string;
      try {
        id = await this.previews.folder.allow(path, mime);
      } catch {
        return this.failed(path, controller, mode, show);
      }
      if (!current()) {
        void this.previews.folder.remove(id).catch(() => undefined);
        return this.settle(path, controller, mode, show);
      }
      this.loads.delete(path);
      this.update(path, { preview: { kind: "ready", mode, show, source: { id, path, url: this.previews.folder.url(id), copy: false, version } } });
      return;
    }

    const result = await downloadCopy(read, this.previews.folder, path, {
      name: file.name,
      mime,
      signal: controller.signal,
      progress: (received, size) => {
        if (current()) this.update(path, { preview: { kind: "downloading", mode, show, received, total: size } });
      },
    });
    if (result.kind === "done" && !current()) {
      // Closed, refreshed or forgotten while the last chunk travelled.
      void this.previews.folder.remove(result.copy.id).catch(() => undefined);
      return;
    }
    switch (result.kind) {
      case "done": {
        this.loads.delete(path);
        const source: PreviewSource = { id: result.copy.id, path: result.copy.path, url: this.previews.folder.url(result.copy.id), copy: true, version: result.version };
        this.update(path, { preview: { kind: "ready", mode, show, source } });
        if (then === "open") await this.openHere(path, source.path);
        return;
      }
      case "cancelled":
        return this.settle(path, controller, mode, show);
      case "unreadable":
        return this.unreadable(path, controller);
      case "failed":
        return this.failed(path, controller, mode, show);
    }
  }

  /** A load that stopped: «Cancelar» leaves the notice with its button; a newer load or a closed tab, nothing. */
  private settle(path: string, controller: AbortController, mode: PreviewMode, show: PreviewShow | undefined): void {
    if (this.loads.get(path) !== controller) return;
    this.loads.delete(path);
    this.update(path, { preview: { kind: "offer", mode, show, problem: "cancelled" } });
  }

  private failed(path: string, controller: AbortController, mode: PreviewMode, show: PreviewShow | undefined): void {
    if (this.loads.get(path) !== controller) return;
    this.loads.delete(path);
    this.update(path, { preview: { kind: "offer", mode, show, problem: "download_failed" } });
  }

  /** The engine says the file cannot be read (gone, no longer regular): the notice `files_unreadable`. */
  private unreadable(path: string, controller: AbortController): void {
    if (this.loads.get(path) !== controller) return;
    this.loads.delete(path);
    this.update(path, { view: { kind: "unreadable" }, preview: undefined });
  }

  /**
   * A refresh of a file with a preview (or that may have one now): a file that is no longer `binary`/`too_large`
   * loses it; one whose version changed is brought again and its old copy goes; one that did not change
   * keeps everything. A download under way checks its version by itself.
   */
  private async previewAgain(path: string, view: FileView): Promise<void> {
    const file = this.file(path);
    if (file === undefined) return;
    const preview = file.preview;
    if (!previewable(view)) {
      this.stopPreview(path);
      this.update(path, { view, preview: undefined, draft: undefined, reloads: file.reloads + 1 });
      return;
    }
    if (preview === undefined) {
      this.update(path, { view });
      return this.offer(path);
    }
    if (!sameView(file.view, view)) this.update(path, { view });
    if (preview.kind !== "ready") return;
    const version = preview.source.version;
    const now = await fileVersion(this.calls.readRange, path);
    const still = this.file(path)?.preview;
    if (now === undefined || still !== preview || version === undefined) return;
    if (now !== "unreadable" && now.size === version.size && now.modifiedAt === version.modifiedAt) return;
    this.stopPreview(path);
    if (now === "unreadable") {
      this.update(path, { view: { kind: "unreadable" }, preview: undefined });
      return;
    }
    const { mode, show } = preview;
    this.update(path, { preview: { kind: "offer", mode, show } });
    if (mode === "inside") await this.bring(path, "show");
  }
}

/** What `files.read` could not give and a preview may. */
function previewable(view: FileView): view is { kind: "binary" | "too_large"; bytes: number } {
  return view.kind === "binary" || view.kind === "too_large";
}
