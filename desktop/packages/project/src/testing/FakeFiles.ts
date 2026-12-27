/*
 * The fake engine's folders, translated from Android's `FakeFiles` (android/testing/fake-engine
 * `domain/FakeFiles.kt`): `files.list` and `files.read` as protocol/schema/koewire/rpc/files.*.json describes them and the engine
 * does (`engine/internal/domain/files`): the scope's folder and nothing outside it, folders first and then files,
 * each in natural order ignoring case, no hidden entries nor the skipped folders, a folder that is not there lists
 * nothing, and the viewer's kinds with their limits. It serves both test doubles: the fake engine that speaks KoeWire
 * (`new FakeEngine({ domains: [files.domain()] })`) and the fake host of the window's tests (`installFiles(host,
 * files)`). Nothing here ships in the app.
 *
 * `files.read_range` serves the same files a chunk at a time, with each file's size
 * and modification time ({@link modified}), so the previews' download runs against sample files.
 *
 * Beyond Android's: `files.write` (Android's explorer does not write; the desktop's editor does): it replaces or
 * creates a file whose folder exists (else `not_found`), records the write, and fails with {@link refuseWrites} when
 * a test sets it. It gives versions (unless not {@link versioned}) and compares `if_version`. With {@link fresh} it is an
 * engine that announces `files_watch`: it tells `files.changed` to who watches a file that {@link change} or a `files.write` changes. Its
 * files are its own ({@link seed}) plus a working tree a git double may give
 * ({@link FakeWorkingTree}, read live, as Android's reads `FakeGit.workingFiles`), which wins over its own.
 */
import { type FakeDomain, type FakeEngine, type FakeHost, type FakeLink, type FakeMethodHandler, FakeRpcError, FakeSession, KoeWire, type RpcFields, fakeMethod, readParams, resultFields } from "@koe/testing";
import { type FileEntry, type FilesReadRangeResult, type FilesReadResult, type FilesWriteResult, type Message, type Project, type RpcMethod, RpcMethods, type Session } from "@koecode/koewire";

/** Text over this is `too_large` (files.read.json). */
export const FILES_TEXT_LIMIT = 5_000_000;
/** An image over this is `too_large`. */
export const FILES_IMAGE_LIMIT = 10_000_000;
/** The extensions read as an image, compared without case (the engine's list). */
export const FILES_IMAGE_EXTENSIONS: ReadonlySet<string> = new Set(["png", "jpg", "jpeg", "gif", "bmp", "tiff", "tif", "heic", "heif", "webp", "ico", "svg"]);
/** The most bytes `files.read_range` gives per call (files.read_range.json). */
export const FILES_RANGE_LIMIT = 512 * 1024;

/** Folders never listed, besides the hidden ones (the engine's `SkippedDirectory`, without the hidden names). */
export const FILES_SKIPPED_FOLDERS: ReadonlySet<string> = new Set(["node_modules", "bower_components", "build", "DerivedData", "Pods", "Carthage", "dist", "out", "target", "venv", "__pycache__"]);

/** Files another double owns (a repository's working tree): read live, and written there when it has the path. */
export interface FakeWorkingTree {
  files(): ReadonlyMap<string, Uint8Array>;
  /** Writes `path` if it belongs to this tree; whether it did. */
  write?(path: string, data: Uint8Array): boolean;
}

/** The sessions and projects whose folders are the scopes. */
export interface FakeScopes {
  sessions(): readonly Session[];
  projects(): readonly Project[];
}

export interface FakeScope {
  sessionId?: string | undefined;
  projectId?: string | undefined;
}

const encoder = new TextEncoder();

/** `text` as the bytes of a file. */
export function fileBytes(text: string): Uint8Array {
  return encoder.encode(text);
}

/**
 * Names as a person reads them (the engine's `CompareNatural`): runs of digits by their value, the rest letter by
 * letter without case, and the exact names as the last tie-break.
 */
export function compareNatural(a: string, b: string): number {
  const isDigit = (c: string | undefined) => c !== undefined && c >= "0" && c <= "9";
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    if (isDigit(a[i]) && isDigit(b[j])) {
      let endA = i;
      while (endA < a.length && isDigit(a[endA])) endA++;
      let endB = j;
      while (endB < b.length && isDigit(b[endB])) endB++;
      const x = a.slice(i, endA).replace(/^0+/, "");
      const y = b.slice(j, endB).replace(/^0+/, "");
      const byValue = x.length !== y.length ? x.length - y.length : x < y ? -1 : x > y ? 1 : 0;
      if (byValue !== 0) return Math.sign(byValue);
      i = endA;
      j = endB;
      continue;
    }
    const x = a[i]!.toLowerCase();
    const y = b[j]!.toLowerCase();
    if (x !== y) return x < y ? -1 : 1;
    i++;
    j++;
  }
  const byLength = a.length - i - (b.length - j);
  if (byLength !== 0) return Math.sign(byLength);
  return a < b ? -1 : a > b ? 1 : 0;
}

/** The folder of a call's scope: exactly one of session and project (`invalid_params` otherwise), known (`not_found` otherwise). */
export function scopeFolder(scopes: FakeScopes | undefined, scope: FakeScope): string {
  if ((scope.sessionId === undefined) === (scope.projectId === undefined)) throw new FakeRpcError("invalid_params", "exactly one of session_id and project_id");
  if (scope.sessionId !== undefined) {
    const session = scopes?.sessions().find((s) => s.id === scope.sessionId);
    if (session === undefined) throw new FakeRpcError("not_found", `no session ${scope.sessionId}`);
    return session.fullPath.replace(/\/+$/, "") || "/";
  }
  const project = scopes?.projects().find((p) => p.id === scope.projectId);
  if (project?.rootDirectory === undefined) throw new FakeRpcError("not_found", `no project ${scope.projectId}`);
  return project.rootDirectory.replace(/\/+$/, "") || "/";
}

/** `path`, when it is absolute and inside `root` (the root itself included); otherwise `invalid_params`. */
function inside(root: string, path: string): string {
  const clean = path.replace(/\/+$/, "") || "/";
  const parts = clean.split("/");
  if (!clean.startsWith("/") || parts.includes("..") || parts.includes(".") || (clean !== root && !clean.startsWith(`${root}/`))) {
    throw new FakeRpcError("invalid_params", `${path} is outside ${root}`);
  }
  return clean;
}

function utf8(data: Uint8Array): string | undefined {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(data);
  } catch {
    return undefined;
  }
}

export class FakeFiles {
  private readonly own = new Map<string, Uint8Array>();
  private scopes: FakeScopes | undefined;
  private readonly working: FakeWorkingTree | undefined;
  /** The files outside the scope's folder that the session's agent opened: the calls reach them too. */
  readonly opened = new Set<string>();
  /** Every `files.write` done, in order. */
  readonly writes: { path: string; content: string }[] = [];
  /** When set, `files.write` fails with it (and writes nothing). */
  refuseWrites: FakeRpcError | undefined;
  /** An engine that announces `files_watch`. */
  fresh = false;
  /** It gives each text's version; an engine without them is false. */
  versioned = true;
  /** When set, `files.watch` fails with it. */
  refuseWatches: FakeRpcError | undefined;
  /** The watches there are, one entry each. */
  readonly watches: { scope: { sessionId: string } | { projectId: string }; path: string }[] = [];
  private emitter: ((message: Message) => void) | undefined;
  /** Every `files.read_range` asked, in order. */
  readonly ranges: { path: string; offset: number; length: number }[] = [];
  /** Each file's modification time (unix ms) for `files.read_range`; a file not here has 0. */
  readonly modified = new Map<string, number>();
  /** When set, `files.read_range` fails with it from this offset on (an engine that refuses or goes half way). */
  refuseRanges: { from: number; error: FakeRpcError } | undefined;
  /** Called before each `files.read_range` answers (a test changes the file half way here). */
  beforeRange: ((path: string, offset: number) => void) | undefined;

  constructor(o: { scopes?: FakeScopes; working?: FakeWorkingTree } = {}) {
    this.scopes = o.scopes;
    this.working = o.working;
  }

  /** The sessions and projects that scope the calls, when none were given to the constructor. */
  scopedBy(scopes: FakeScopes): this {
    this.scopes ??= scopes;
    return this;
  }

  /** Its own files (absolute path → bytes or text), replacing the ones it had. */
  seed(files: Readonly<Record<string, Uint8Array | string>>): this {
    this.own.clear();
    for (const [path, data] of Object.entries(files)) this.own.set(path, typeof data === "string" ? fileBytes(data) : data);
    return this;
  }

  /** The text of a file now (a test's check); undefined when there is none. */
  text(path: string): string | undefined {
    const data = this.tree().get(path);
    return data === undefined ? undefined : new TextDecoder().decode(data);
  }

  /** Where `files.changed` goes. */
  emitTo(emit: (message: Message) => void): void {
    this.emitter = emit;
  }

  /** Another program writes `path`, or removes it (`undefined`): who watches it is told. */
  change(path: string, data: Uint8Array | string | undefined): void {
    if (data === undefined) this.own.delete(path);
    else this.own.set(path, typeof data === "string" ? fileBytes(data) : data);
    this.tell(path);
  }

  /** The engine drops the watches of `path`, and says so. */
  endWatch(path: string): void {
    const ended = this.watches.filter((w) => w.path === path);
    this.watches.splice(0, this.watches.length, ...this.watches.filter((w) => w.path !== path));
    for (const { scope } of ended) this.emitter?.({ type: "files.changed", ...scope, path, ended: true });
  }

  private tell(path: string): void {
    for (const w of this.watches) if (w.path === path) this.emitter?.({ type: "files.changed", ...w.scope, path });
  }

  /** Every file there is, by absolute path. */
  private tree(): Map<string, Uint8Array> {
    const all = new Map(this.own);
    for (const [path, data] of this.working?.files() ?? []) all.set(path, data);
    return all;
  }

  /** The folder of a call's scope ({@link scopeFolder}). */
  private folder(scope: FakeScope): string {
    return scopeFolder(this.scopes, scope);
  }

  /** The file of a call, inside its scope's folder or {@link opened}. */
  private reach(p: FakeScope & { path: string }): string {
    const root = this.folder(p);
    return p.sessionId !== undefined && this.opened.has(p.path) ? p.path : inside(root, p.path);
  }

  list(p: FakeScope & { path: string }): { entries: FileEntry[] } {
    const folder = inside(this.folder(p), p.path);
    const prefix = folder === "/" ? "/" : `${folder}/`;
    const found = new Map<string, boolean>();
    for (const path of this.tree().keys()) {
      if (!path.startsWith(prefix)) continue;
      const rest = path.slice(prefix.length);
      const slash = rest.indexOf("/");
      const name = slash < 0 ? rest : rest.slice(0, slash);
      found.set(name, (found.get(name) ?? false) || slash >= 0);
    }
    const entries = [...found]
      .filter(([name, isDir]) => !name.startsWith(".") && !(isDir && FILES_SKIPPED_FOLDERS.has(name)))
      .map(([name, isDir]) => ({ name, isDir }))
      .sort((a, b) => (a.isDir !== b.isDir ? (a.isDir ? -1 : 1) : compareNatural(a.name, b.name)));
    return { entries };
  }

  read(p: FakeScope & { path: string }): FilesReadResult {
    const path = this.reach(p);
    const tree = this.tree();
    const data = tree.get(path);
    if (data === undefined) return [...tree.keys()].some((k) => k.startsWith(`${path}/`)) ? { kind: "directory" } : { kind: "unreadable" };
    const bytes = data.length;
    const name = path.slice(path.lastIndexOf("/") + 1);
    const dot = name.lastIndexOf(".");
    const image = dot >= 0 && FILES_IMAGE_EXTENSIONS.has(name.slice(dot + 1).toLowerCase());
    if (image) return bytes > FILES_IMAGE_LIMIT ? { kind: "too_large", bytes } : { kind: "image", data, bytes };
    if (bytes > FILES_TEXT_LIMIT) return { kind: "too_large", bytes };
    const content = utf8(data);
    return content === undefined ? { kind: "binary", bytes } : { kind: "text", content, ...(this.versioned ? { version: fakeVersion(content) } : {}) };
  }

  private watch(p: FakeScope & { path: string }): Record<string, never> {
    const path = this.reach(p);
    if (this.refuseWatches !== undefined) throw this.refuseWatches;
    this.watches.push({ scope: p.sessionId !== undefined ? { sessionId: p.sessionId } : { projectId: p.projectId! }, path });
    return {};
  }

  private unwatch(p: FakeScope & { path: string }): Record<string, never> {
    const at = this.watches.findIndex((w) => w.path === p.path && ("sessionId" in w.scope ? w.scope.sessionId === p.sessionId : w.scope.projectId === p.projectId));
    if (at >= 0) this.watches.splice(at, 1);
    return {};
  }

  /**
   * A range of a regular file, at most {@link FILES_RANGE_LIMIT} bytes, with the file's size and modification time
   * at this read; `not_regular` for a folder, `unreadable` for what is not there.
   */
  readRange(p: FakeScope & { path: string; offset: number; length: number }): FilesReadRangeResult {
    const path = this.reach(p);
    if (p.offset < 0 || p.length <= 0) throw new FakeRpcError("invalid_params", "offset ≥ 0 and length > 0");
    this.ranges.push({ path, offset: p.offset, length: p.length });
    this.beforeRange?.(path, p.offset);
    if (this.refuseRanges !== undefined && p.offset >= this.refuseRanges.from) throw this.refuseRanges.error;
    const tree = this.tree();
    const data = tree.get(path);
    if (data === undefined) return [...tree.keys()].some((k) => k.startsWith(`${path}/`)) ? { kind: "not_regular" } : { kind: "unreadable" };
    const start = Math.min(p.offset, data.length);
    const end = Math.min(data.length, start + Math.min(p.length, FILES_RANGE_LIMIT));
    return { kind: "file", data: data.slice(start, end), size: data.length, modifiedAt: this.modified.get(path) ?? 0, eof: end >= data.length };
  }

  write(p: FakeScope & { path: string; content: string; ifVersion?: string | undefined }): FilesWriteResult {
    const root = this.folder(p);
    const path = this.reach(p);
    if (this.refuseWrites !== undefined) throw this.refuseWrites;
    const parent = path.slice(0, path.lastIndexOf("/")) || "/";
    const tree = this.tree();
    const parentExists = parent === root || [...tree.keys()].some((k) => k.startsWith(`${parent}/`));
    if (!parentExists || [...tree.keys()].some((k) => k.startsWith(`${path}/`))) throw new FakeRpcError("not_found", `no folder for ${path}`);
    const now = this.text(path);
    if (now === undefined && this.opened.has(path)) throw new FakeRpcError("not_found", `${path} is gone`);
    refuseChanged(path, now, p.content, p.ifVersion);
    const data = fileBytes(p.content);
    if (this.working?.write?.(path, data) !== true) this.own.set(path, data);
    this.writes.push({ path, content: p.content });
    this.tell(path);
    return this.versioned ? { version: fakeVersion(p.content) } : {};
  }

  // --- the doubles --------------------------------------------------------------------------------------------------

  /** Each method and its answer from typed params (throws {@link FakeRpcError} for an error answer). */
  answers(): [RpcMethod<any, any>, (params: any) => unknown][] {
    const M = RpcMethods;
    return [
      [M.FilesList, (p) => this.list(p)],
      [M.FilesRead, (p) => this.read(p)],
      [M.FilesWrite, (p) => this.write(p)],
      [M.FilesReadRange, (p) => this.readRange(p)],
      [M.FilesWatch, (p) => this.watch(p)],
      [M.FilesUnwatch, (p) => this.unwatch(p)],
    ];
  }

  /** These folders as a domain of the fake engine that speaks KoeWire, scoped by its sessions and projects. */
  domain(): FakeDomain {
    const methods: Record<string, FakeMethodHandler> = {};
    for (const [method, answer] of this.answers()) {
      methods[method.name] = fakeMethod(method, (params) => {
        try {
          return answer(params);
        } catch (e) {
          if (e instanceof FakeRpcError) return e;
          throw e;
        }
      });
    }
    return {
      id: "files",
      methods,
      start: (engine: FakeEngine) => {
        this.scopedBy({ sessions: () => engine.state.sessions, projects: () => engine.state.projects });
      },
    };
  }
}

/** Refuses, as the engine, to save `content` over a file that is `now` another one than `ifVersion`. */
export function refuseChanged(path: string, now: string | undefined, content: string, ifVersion: string | undefined): void {
  if (ifVersion === undefined || now === content || (now !== undefined && fakeVersion(now) === ifVersion)) return;
  throw new FakeRpcError("conflict", `${path} changed`, { detail: { code: "file_changed", text: "The file changed." } });
}

/** The version the fake engine gives to a file with `content`. */
export function fakeVersion(content: string): string {
  return `v:${content}`;
}

/**
 * Makes `host` answer `files.*` with `files`, scoped by the host's sessions and projects (unless given others). With
 * `link` it is {@link FakeFiles.fresh}: what changes is told on the link's session, and a session that closes takes its
 * watches. The host has to announce `files_watch` before it connects.
 */
export function installFiles(host: FakeHost, files: FakeFiles, link?: FakeLink): FakeFiles {
  if (link !== undefined) {
    files.fresh = true;
    files.emitTo((message) => {
      const session = link.session.value;
      if (session instanceof FakeSession) session.stream(KoeWire.event(message));
    });
    link.session.subscribe((session) => void (session === null && files.watches.splice(0)));
  }
  files.scopedBy({ sessions: () => host.sessions, projects: () => host.projects });
  for (const [method, answer] of files.answers()) {
    host.handlers.set(method.name, (params: RpcFields | undefined) => resultFields(method, answer(readParams(method, params))));
  }
  return files;
}
