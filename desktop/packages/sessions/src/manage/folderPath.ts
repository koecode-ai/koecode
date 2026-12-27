/*
 * Folders of an engine's machine, which may run any system: their paths in pieces, as the engine writes them (the
 * Apple apps' `EngineFolderPath`). A `\` separates folders only in a Windows path; elsewhere it may be in a name.
 */

/** A folder's path in pieces. */
export interface FolderPath {
  /** What the path starts with: `/`, a drive (`C:\`) or a shared folder (`\\server\share\`); "" for a relative one. */
  readonly root: string;
  /** The folders from the root down to this one; empty for the root itself. */
  readonly names: readonly string[];
  readonly windows: boolean;
}

/** `path` in pieces, without the separators at its end. */
export function parseFolder(text: string): FolderPath {
  if (/^[A-Za-z]:/.test(text)) return { root: `${text.slice(0, 2)}\\`, names: pieces(text.slice(2)), windows: true };
  if (text.startsWith("\\\\")) {
    const all = pieces(text);
    return { root: `\\\\${all.slice(0, 2).map((name) => `${name}\\`).join("")}`, names: all.slice(2), windows: true };
  }
  return { root: text.startsWith("/") ? "/" : "", names: text.split("/").filter((name) => name !== ""), windows: false };
}

function pieces(path: string): string[] {
  return path.split(/[\\/]/).filter((name) => name !== "");
}

/** `folder` as one path, with its system's separator. */
export function formatFolder({ root, names, windows }: FolderPath): string {
  return root + names.join(windows ? "\\" : "/");
}

/** Whether `path` is absolute on some machine: `/…` (Linux, macOS), `C:\…` or `\\server\…` (Windows). */
export function isAbsolutePath(path: string): boolean {
  return /^(\/|[A-Za-z]:[\\/]|\\\\)/.test(path.trim());
}

/** The last part of a folder's path, or its root: a new project's name. */
export function folderName(path: string): string {
  const folder = parseFolder(path);
  return folder.names[folder.names.length - 1] ?? folder.root;
}

/** `path` relative to `root` when it is `root` itself ("") or inside it; null when it is elsewhere. */
export function relativeTo(root: string, path: string): string | null {
  const base = parseFolder(root);
  const wanted = parseFolder(path);
  if (base.root !== wanted.root || !base.names.every((name, index) => wanted.names[index] === name)) return null;
  return wanted.names.slice(base.names.length).join(wanted.windows ? "\\" : "/");
}

/** The path of `relative` (a folder's name, or several) inside `path`. */
export function folderInside(path: string, relative: string): string {
  const base = parseFolder(path);
  const names = relative.split(base.windows ? /[\\/]/ : "/").filter((name) => name !== "");
  return formatFolder({ ...base, names: [...base.names, ...names] });
}

/** `path` and the folders above it, from the root down. */
export function folderAncestry(path: string): string[] {
  const folder = parseFolder(path);
  return [...Array(folder.names.length + 1).keys()].map((count) => formatFolder({ ...folder, names: folder.names.slice(0, count) }));
}

/** Whether `name` can be one folder's on `path`'s system; what else a system refuses the engine says when it makes it. */
export function isFolderName(name: string, path: string): boolean {
  if (name === "" || name === "." || name === "..") return false;
  // eslint-disable-next-line no-control-regex
  return !(parseFolder(path).windows ? /[/\\:*?"<>|\x00-\x1f]/ : /[/\x00-\x1f]/).test(name);
}
