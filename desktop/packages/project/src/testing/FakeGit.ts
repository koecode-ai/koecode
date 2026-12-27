/*
 * The fake engine's git repositories, translated from Android's `FakeGit`
 * (android/testing/fake-engine `domain/FakeGit.kt`): in memory, each file has its `HEAD`, index and working-tree text,
 * and the engine answers `git.repos` / `branch` / `changes` / `fingerprint` / `content` / `action` / `commit` /
 * `watch` / `unwatch` and `git.status` (the file explorer's colours) as protocol/schema/koewire/rpc/git.*.json describes, with
 * `git diff`'s raw output. Each change is told as `git.changed` for every watch of its repository. It serves both
 * test doubles: the fake engine that speaks KoeWire (`new FakeEngine({ domains: [git.domain()] })`) and the fake host of
 * the window's tests (`installGit(host, link, git)`). Nothing here ships in the app.
 *
 * Simplified, as Android's: a watch is the engine's, not the connection's (every client hears it); the diffs have one hunk per file.
 *
 * Beyond Android's, for what the desktop's Git tab does: `git.save` (the diff editor writes the working tree), the
 * commits it made kept for `git.commit_diff`, `git.commit_subject` and `git.content` of a commit, a branch git cannot
 * tell ({@link setBranch}), and the agent's edits ({@link edit}). It is a {@link FakeWorkingTree} of {@link FakeFiles}:
 * the explorer shows (and writes) the repositories' working trees, and a `files.write` there is a `git.changed`.
 */
import type { FakeDomain, FakeEngine, FakeHost, FakeLink, FakeMethodHandler, RpcFields } from "@koe/testing";
import { FakeRpcError, FakeSession, KoeWire, fakeMethod, readParams, resultFields } from "@koe/testing";
import type { GitActionKind, GitContentKind, GitContentResult, GitFileStatus, Message, RpcMethod } from "@koecode/koewire";
import { RpcMethods } from "@koecode/koewire";
import { type FakeScope, type FakeScopes, type FakeWorkingTree, fakeVersion, fileBytes, refuseChanged, scopeFolder } from "./FakeFiles";

/** One file: its text in `HEAD`, in the index and in the working tree; undefined where it does not exist. */
export interface FakeGitFile {
  readonly head?: string | undefined;
  readonly index?: string | undefined;
  readonly working?: string | undefined;
}

/** A file only in the working tree: untracked. */
function isUntracked(file: FakeGitFile): boolean {
  return file.head === undefined && file.index === undefined && file.working !== undefined;
}

/** A commit the fake made: its files' `HEAD` text before and after, its subject and its raw diff. */
interface Commit {
  readonly sha: string;
  readonly subject: string;
  readonly diff: string;
  readonly before: ReadonlyMap<string, string | undefined>;
  readonly after: ReadonlyMap<string, string | undefined>;
}

interface Repo {
  readonly root: string;
  branch: string | undefined;
  readonly files: Map<string, FakeGitFile>;
  readonly commits: Commit[];
}

/** The scope and root of a call. */
type RepoParams = FakeScope & { repoRoot: string };

const CONTEXT = 3;

function lines(text: string | undefined): string[] {
  if (text === undefined || text === "") return [];
  return (text.endsWith("\n") ? text.slice(0, -1) : text).split("\n");
}

/**
 * `git diff` of one file from `old` to `next` (undefined: the file does not exist there), with one hunk around what
 * changed and three lines of context; empty when they are the same.
 */
export function unifiedDiff(path: string, old: string | undefined, next: string | undefined): string {
  if (old === next) return "";
  const a = lines(old);
  const b = lines(next);
  let prefix = 0;
  while (prefix < a.length && prefix < b.length && a[prefix] === b[prefix]) prefix++;
  let suffix = 0;
  while (suffix < a.length - prefix && suffix < b.length - prefix && a[a.length - 1 - suffix] === b[b.length - 1 - suffix]) suffix++;
  const from = Math.max(prefix - CONTEXT, 0);
  const oldEnd = Math.min(a.length - suffix + CONTEXT, a.length);
  const newEnd = Math.min(b.length - suffix + CONTEXT, b.length);
  const body = [
    ...a.slice(from, prefix).map((l) => ` ${l}`),
    ...a.slice(prefix, a.length - suffix).map((l) => `-${l}`),
    ...b.slice(prefix, b.length - suffix).map((l) => `+${l}`),
    ...a.slice(a.length - suffix, oldEnd).map((l) => ` ${l}`),
  ];
  const oldCount = oldEnd - from;
  const newCount = newEnd - from;
  const start = (count: number) => (count === 0 ? from : from + 1);
  let header = `diff --git a/${path} b/${path}\n`;
  if (old === undefined) header += "new file mode 100644\n";
  else if (next === undefined) header += "deleted file mode 100644\n";
  header += `--- ${old === undefined ? "/dev/null" : `a/${path}`}\n`;
  header += `+++ ${next === undefined ? "/dev/null" : `b/${path}`}\n`;
  header += `@@ -${start(oldCount)},${oldCount} +${start(newCount)},${newCount} @@\n`;
  return header + body.map((l) => `${l}\n`).join("");
}

/** A stable hash of `text` as `length` hexadecimal characters (FNV-1a, chained): a fingerprint, a sha. */
function hex(text: string, length: number): string {
  let out = "";
  let seed = 0x811c9dc5;
  while (out.length < length) {
    let h = seed;
    for (let i = 0; i < text.length; i++) {
      h ^= text.charCodeAt(i);
      h = Math.imul(h, 0x01000193) >>> 0;
    }
    out += h.toString(16).padStart(8, "0");
    seed = (h ^ out.length) >>> 0;
  }
  return out.slice(0, length);
}

const sortedEntries = <V>(map: ReadonlyMap<string, V>): [string, V][] => [...map].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));

export class FakeGit implements FakeWorkingTree {
  private scopes: FakeScopes | undefined;
  private readonly repos = new Map<string, Repo>();
  /** `git.watch`es: scope and root → how many. */
  private readonly watches = new Map<string, { scope: FakeScope; root: string; count: number }>();
  private emitter: ((message: Message) => void) | undefined;
  private commitCount = 0;

  constructor(o: { scopes?: FakeScopes } = {}) {
    this.scopes = o.scopes;
  }

  /** The sessions and projects that scope the calls, when none were given to the constructor. */
  scopedBy(scopes: FakeScopes): this {
    this.scopes ??= scopes;
    return this;
  }

  /** Where `git.changed` goes: the fake engine's or the fake host's (set by {@link domain} and {@link installGit}). */
  emitTo(emit: (message: Message) => void): void {
    this.emitter = emit;
  }

  // --- What the tests give, ask and do -----------------------------------------------------------------------------

  /** Gives the repository at `root` its `branch` and `files` (path → versions), replacing it. */
  seed(root: string, branch: string | undefined, files: Readonly<Record<string, FakeGitFile>>): this {
    this.repos.set(root, { root, branch, files: new Map(Object.entries(files)), commits: [] });
    return this;
  }

  /** The files of the repository at `root`, as they are now. */
  filesOf(root: string): Map<string, FakeGitFile> {
    return new Map(this.repos.get(root)?.files ?? []);
  }

  /** {@link FakeWorkingTree}: every repository's working tree, by absolute path (Android's `workingFiles`, what {@link FakeFiles} shows). */
  files(): Map<string, Uint8Array> {
    const working = new Map<string, Uint8Array>();
    for (const repo of this.repos.values()) {
      for (const [path, file] of repo.files) if (file.working !== undefined) working.set(`${repo.root}/${path}`, fileBytes(file.working));
    }
    return working;
  }

  /** {@link FakeWorkingTree}: a `files.write` inside a repository changes its working tree (a new file is untracked), and tells its watches. */
  write(path: string, data: Uint8Array): boolean {
    const repo = [...this.repos.values()].filter((r) => path.startsWith(`${r.root}/`)).sort((a, b) => b.root.length - a.root.length)[0];
    if (repo === undefined) return false;
    this.edit(repo.root, path.slice(repo.root.length + 1), new TextDecoder().decode(data));
    return true;
  }

  /** The agent changes `path` of the repository at `root` on disk (undefined: deletes it), and its watches are told. */
  edit(root: string, path: string, working: string | undefined): void {
    const repo = this.repos.get(root);
    if (repo === undefined) throw new Error(`no repository at ${root}`);
    put(repo, path, { ...(repo.files.get(path) ?? {}), working });
    this.changed(repo);
  }

  /** The branch git gives now (undefined: git cannot tell, a repository without commits); its watches are told. */
  setBranch(root: string, branch: string | undefined): void {
    const repo = this.repos.get(root);
    if (repo === undefined) throw new Error(`no repository at ${root}`);
    repo.branch = branch;
    this.changed(repo);
  }

  /** The watches of `root` now. */
  watchCount(root: string): number {
    return [...this.watches.values()].filter((w) => w.root === root).reduce((sum, w) => sum + w.count, 0);
  }

  /** The commits made on `root`, newest first: their sha and subject. */
  log(root: string): { sha: string; subject: string }[] {
    return [...(this.repos.get(root)?.commits ?? [])].reverse().map(({ sha, subject }) => ({ sha, subject }));
  }

  // --- The engine's answers ----------------------------------------------------------------------------------------

  /** As `git.repos`: the folder's own repository, else an ancestor's (the nearest), else its children's by name. */
  private reposOf(folder: string): Repo[] {
    const own = [...this.repos.values()].filter((r) => folder === r.root || folder.startsWith(`${r.root}/`)).sort((a, b) => b.root.length - a.root.length)[0];
    if (own !== undefined) return [own];
    return [...this.repos.values()].filter((r) => r.root.slice(0, r.root.lastIndexOf("/")) === folder).sort((a, b) => (a.root < b.root ? -1 : 1));
  }

  private repo(p: RepoParams): Repo {
    const folder = scopeFolder(this.scopes, p);
    const repo = this.reposOf(folder).find((r) => r.root === p.repoRoot);
    if (repo === undefined) throw new FakeRpcError("invalid_params", `${p.repoRoot} is not a repository of ${folder}`);
    return repo;
  }

  private changed(repo: Repo): void {
    for (const watch of this.watches.values()) {
      if (watch.root !== repo.root) continue;
      const { sessionId, projectId } = watch.scope;
      this.emitter?.({ type: "git.changed", ...(sessionId !== undefined ? { sessionId } : projectId !== undefined ? { projectId } : {}), repoRoot: repo.root });
    }
  }

  private fingerprint(repo: Repo): string {
    return hex(`${repo.branch ?? ""}\n${JSON.stringify(sortedEntries(repo.files))}`, 40);
  }

  private changes(repo: Repo): { stagedDiff: string; unstagedDiff: string; untracked: string[] } {
    const files = sortedEntries(repo.files);
    return {
      stagedDiff: files.map(([path, f]) => unifiedDiff(path, f.head, f.index)).join(""),
      unstagedDiff: files
        .filter(([, f]) => !isUntracked(f) && f.index !== undefined)
        .map(([path, f]) => unifiedDiff(path, f.index, f.working))
        .join(""),
      untracked: files.filter(([, f]) => isUntracked(f)).map(([path]) => path),
    };
  }

  /**
   * What `git status --porcelain=v1` makes of `file`, the first that applies as GitFileStatus.json orders them (no
   * conflicts, ignored files or renames here); undefined when it is unchanged.
   */
  private status(file: FakeGitFile): GitFileStatus | undefined {
    if (isUntracked(file)) return "untracked";
    if (file.working === undefined || file.index === undefined) return "deleted";
    if (file.index !== file.working || (file.head !== undefined && file.head !== file.index)) return "modified";
    if (file.head === undefined) return "added";
    return undefined;
  }

  private act(repo: Repo, action: GitActionKind, path: string | undefined, pathspec: string | undefined): void {
    const one = (): string => {
      if (path === undefined) throw new FakeRpcError("invalid_params", `path is required for ${action}`);
      return path;
    };
    const inSpec = (file: string) => pathspec === undefined || file === pathspec || file.startsWith(`${pathspec}/`);
    switch (action) {
      case "stage":
        return updateOne(repo, one(), (f) => ({ ...f, index: f.working }));
      case "unstage":
        return updateOne(repo, one(), (f) => ({ ...f, index: f.head }));
      case "discard":
        return updateOne(repo, one(), (f) => {
          if (isUntracked(f)) throw new FakeRpcError("conflict", `error: pathspec '${one()}' did not match any file(s) known to git`);
          return { ...f, working: f.index };
        });
      case "remove_untracked":
        return updateOne(repo, one(), (f) => (isUntracked(f) ? { ...f, working: undefined } : f));
      case "stage_all":
        return updateAll(repo, (p, f) => (inSpec(p) ? { ...f, index: f.working } : f));
      case "unstage_all":
        return updateAll(repo, (p, f) => (inSpec(p) ? { ...f, index: f.head } : f));
      case "discard_all":
        return updateAll(repo, (p, f) => (!inSpec(p) ? f : isUntracked(f) ? { ...f, working: undefined } : { ...f, working: f.index }));
      default:
        throw new FakeRpcError("invalid_params", `unknown action ${String(action)}`);
    }
  }

  private commit(repo: Repo, message: string): { sha: string } {
    if (message.trim() === "") throw new FakeRpcError("conflict", "Aborting commit due to empty commit message.");
    if (![...repo.files.values()].some((f) => f.head !== f.index)) throw new FakeRpcError("conflict", "nothing to commit, working tree clean");
    const diff = this.changes(repo).stagedDiff;
    const before = new Map([...repo.files].map(([path, f]) => [path, f.head]));
    updateAll(repo, (_, f) => ({ ...f, head: f.index }));
    const after = new Map([...before.keys()].map((path) => [path, repo.files.get(path)?.head]));
    const sha = hex(`${repo.root}\n${++this.commitCount}\n${message}\n${diff}`, 40);
    repo.commits.push({ sha, subject: message.split("\n")[0]!, diff, before, after });
    return { sha };
  }

  private commitOf(repo: Repo, sha: string | undefined): Commit {
    if (sha === undefined || !/^[0-9a-f]{4,64}$/i.test(sha)) throw new FakeRpcError("invalid_params", `not a commit: ${sha}`);
    const commit = repo.commits.find((c) => c.sha.startsWith(sha.toLowerCase()));
    if (commit === undefined) throw new FakeRpcError("not_found", `fatal: bad object ${sha}`);
    return commit;
  }

  private content(repo: Repo, path: string, kind: GitContentKind, sha: string | undefined): GitContentResult {
    const content = (() => {
      switch (kind) {
        case "head":
          return repo.files.get(path)?.head;
        case "working":
          return repo.files.get(path)?.working;
        case "commit_parent":
          return this.commitOf(repo, sha).before.get(path);
        case "commit":
          return this.commitOf(repo, sha).after.get(path);
        default:
          throw new FakeRpcError("invalid_params", `unknown kind ${String(kind)}`);
      }
    })();
    if (content === undefined) return {};
    return kind === "working" ? { content, version: fakeVersion(content) } : { content };
  }

  /** Each method and its answer from typed params (throws {@link FakeRpcError} for an error answer). */
  answers(): [RpcMethod<any, any>, (params: any) => unknown][] {
    const M = RpcMethods;
    return [
      [M.GitRepos, (p: FakeScope) => ({ repos: this.reposOf(scopeFolder(this.scopes, p)).map((r) => ({ name: r.root.slice(r.root.lastIndexOf("/") + 1), root: r.root })) })],
      [
        M.GitStatus,
        (p: FakeScope) => {
          const statuses = new Map<string, GitFileStatus>();
          for (const repo of this.reposOf(scopeFolder(this.scopes, p))) {
            for (const [path, file] of repo.files) {
              const status = this.status(file);
              if (status !== undefined) statuses.set(`${repo.root}/${path}`, status);
            }
          }
          return { statuses };
        },
      ],
      [M.GitBranch, (p: RepoParams) => ((branch) => (branch === undefined ? {} : { branch }))(this.repo(p).branch)],
      [M.GitChanges, (p: RepoParams) => this.changes(this.repo(p))],
      [M.GitFingerprint, (p: RepoParams) => ({ fingerprint: this.fingerprint(this.repo(p)) })],
      [M.GitContent, (p: RepoParams & { path: string; kind: GitContentKind; sha?: string }) => this.content(this.repo(p), relative(p.path), p.kind, p.sha)],
      [
        M.GitAction,
        (p: RepoParams & { action: GitActionKind; path?: string; pathspec?: string }) => {
          const repo = this.repo(p);
          this.act(repo, p.action, p.path === undefined ? undefined : relative(p.path), p.pathspec === undefined ? undefined : relative(p.pathspec));
          this.changed(repo);
          return {};
        },
      ],
      [
        M.GitCommit,
        (p: RepoParams & { message: string }) => {
          const repo = this.repo(p);
          const result = this.commit(repo, p.message);
          this.changed(repo);
          return result;
        },
      ],
      [
        M.GitSave,
        (p: RepoParams & { path: string; content: string; ifVersion?: string }) => {
          const repo = this.repo(p);
          const path = relative(p.path);
          const now = repo.files.get(path)?.working;
          refuseChanged(path, now, p.content, p.ifVersion);
          put(repo, path, { ...(repo.files.get(path) ?? {}), working: p.content });
          this.changed(repo);
          return { version: fakeVersion(p.content) };
        },
      ],
      [M.GitCommitDiff, (p: RepoParams & { sha: string }) => ({ diff: this.commitOf(this.repo(p), p.sha).diff })],
      [
        M.GitCommitSubject,
        (p: RepoParams & { sha: string }) => {
          const repo = this.repo(p);
          // git fails on a sha it does not know: no subject.
          const commit = repo.commits.find((c) => c.sha.startsWith(p.sha.toLowerCase()));
          return commit === undefined ? {} : { subject: commit.subject };
        },
      ],
      [
        M.GitWatch,
        (p: RepoParams) => {
          this.repo(p);
          const scope: FakeScope = p.sessionId !== undefined ? { sessionId: p.sessionId } : { projectId: p.projectId };
          const key = `${p.sessionId ?? ""}\n${p.projectId ?? ""}\n${p.repoRoot}`;
          const watch = this.watches.get(key) ?? { scope, root: p.repoRoot, count: 0 };
          watch.count++;
          this.watches.set(key, watch);
          return {};
        },
      ],
      [
        M.GitUnwatch,
        (p: RepoParams) => {
          const key = `${p.sessionId ?? ""}\n${p.projectId ?? ""}\n${p.repoRoot}`;
          const watch = this.watches.get(key);
          if (watch !== undefined && --watch.count <= 0) this.watches.delete(key);
          return {};
        },
      ],
    ];
  }

  /** These repositories as a domain of the fake engine that speaks KoeWire, scoped by its sessions and projects. */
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
      id: "git",
      methods,
      start: (engine: FakeEngine) => {
        this.scopedBy({ sessions: () => engine.state.sessions, projects: () => engine.state.projects });
        this.emitTo((message) => engine.emit(message));
      },
    };
  }
}

/** `path` relative to the repository, as git takes it; `invalid_params` when empty, absolute or with `..`. */
function relative(path: string): string {
  if (path === "" || path.startsWith("/") || path.split("/").includes("..")) throw new FakeRpcError("invalid_params", `not a relative path: ${path}`);
  return path.replace(/\/+$/, "");
}

/** A file that exists nowhere any more leaves the repository. */
function put(repo: Repo, path: string, file: FakeGitFile): void {
  if (file.head === undefined && file.index === undefined && file.working === undefined) repo.files.delete(path);
  else repo.files.set(path, file);
}

function updateOne(repo: Repo, path: string, change: (file: FakeGitFile) => FakeGitFile): void {
  const file = repo.files.get(path);
  if (file === undefined) throw new FakeRpcError("conflict", `fatal: pathspec '${path}' did not match any files`);
  put(repo, path, change(file));
}

function updateAll(repo: Repo, change: (path: string, file: FakeGitFile) => FakeGitFile): void {
  for (const [path, file] of [...repo.files]) put(repo, path, change(path, file));
}

/**
 * Makes `host` answer `git.*` with `git`, scoped by the host's sessions and projects (unless given others), and send
 * its `git.changed` on the link's session.
 */
export function installGit(host: FakeHost, link: FakeLink, git: FakeGit): FakeGit {
  git.scopedBy({ sessions: () => host.sessions, projects: () => host.projects });
  for (const [method, answer] of git.answers()) {
    host.handlers.set(method.name, (params: RpcFields | undefined) => resultFields(method, answer(readParams(method, params))));
  }
  git.emitTo((message) => {
    const session = link.session.value;
    host.seq += 1;
    if (session instanceof FakeSession) session.emit(KoeWire.event(message, host.seq));
  });
  return git;
}

/** Android's `FakeDomain.DEMO_FILES`: one staged change, one unstaged, a deleted file, an untracked one, a clean one. */
export const DEMO_GIT_FILES: Readonly<Record<string, FakeGitFile>> = (() => {
  const main = Array.from({ length: 12 }, (_, i) => `fun step${i + 1}() = ${i + 1}\n`).join("");
  return {
    "README.md": { head: "# KoeCode\n", index: "# KoeCode\nVoz para Claude Code.\n", working: "# KoeCode\nVoz para Claude Code.\n" },
    "app/src/Main.kt": { head: main, index: main, working: main.replace("fun step6() = 6", "fun step6() = 60") },
    "docs/old.md": { head: "Viejo\n", index: "Viejo\n", working: undefined },
    "notas.txt": { head: undefined, index: undefined, working: "Ideas para la demo\n" },
    LICENSE: { head: "MIT\n", index: "MIT\n", working: "MIT\n" },
  };
})();
