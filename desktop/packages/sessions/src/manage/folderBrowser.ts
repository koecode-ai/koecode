/*
 * The engine's folder browser, where «Nuevo proyecto» and «Nueva sesión» choose a folder of a remote engine's machine
 * (the Apple apps' `FolderBrowser`): `folders.list` of one folder at a time. It shows what the engine answers, whole
 * and in its order; which folders are already a project's is the engine's word too. Nothing is created: a new folder is
 * a path, which `project.create` makes. Nothing here paints; `FolderBrowserDialog.tsx` does.
 */
import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import type { ActionResult } from "@koe/state";
import type { FoldersListResult } from "@koecode/koewire";
import { folderAncestry, folderInside, folderName, isFolderName, relativeTo } from "./folderPath";

/**
 * What the folder is for. `project`: a new project's root, so a folder that already is a project's can be neither
 * chosen nor entered. `session`: where a session works, so a project's folders are as good as any.
 */
export type FolderUse = "project" | "session";

export interface BrowsedFolder {
  readonly name: string;
  readonly path: string;
  /** The project whose root it already is. */
  readonly projectId?: string;
}

/** A folder as the engine listed it. */
export interface FolderListing {
  readonly path: string;
  /** The folder above; absent at the root of the file system, or of the project the browser stays in. */
  readonly parent?: string;
  readonly projectId?: string;
  readonly folders: readonly BrowsedFolder[];
  /** The engine left folders out: there are more than it gives. */
  readonly truncated: boolean;
}

export interface FolderBrowserState {
  /** The open folder: the last one listed. It stays while another loads or does not open, to go back to it. */
  readonly listing?: FolderListing;
  readonly loading: boolean;
  /** The folder that did not open (absent: the home), and how its call ended. */
  readonly failure?: { readonly path?: string; readonly result: ActionResult<unknown> };
  /** The home of the engine's user, once listed. */
  readonly home?: string;
}

/** One step of where the open folder is, to go back to it. */
export interface FolderCrumb {
  readonly name: string;
  readonly path: string;
  readonly home: boolean;
}

/** A new folder's path, to choose it, or why its name cannot be: no folder's, or that of a project's folder. */
export type NewFolder =
  | { readonly kind: "path"; readonly path: string }
  | { readonly kind: "invalid" }
  | { readonly kind: "taken"; readonly folder: BrowsedFolder };

export class FolderBrowser {
  private readonly current = new StateValue<FolderBrowserState>({ loading: true });
  /** The last folder asked for: an answer for an earlier one is dropped. */
  private round = 0;

  private readonly list: (path: string | undefined) => Promise<ActionResult<FoldersListResult>>;
  readonly use: FolderUse;
  /** The root of the project the session is in, which the browser does not leave. */
  readonly within: string | undefined;

  constructor(list: (path: string | undefined) => Promise<ActionResult<FoldersListResult>>, use: FolderUse, within?: string) {
    this.list = list;
    this.use = use;
    this.within = within;
  }

  get state(): ReadonlyState<FolderBrowserState> {
    return this.current;
  }

  /** Opens a folder; undefined is the home of the engine's user. */
  async open(path?: string): Promise<void> {
    const asked = ++this.round;
    const { failure: _, ...before } = this.current.value;
    this.current.set({ ...before, loading: true });
    const result = await this.list(path);
    if (asked !== this.round) return;
    if (result.kind !== "done") {
      this.current.set({ ...before, loading: false, failure: { ...(path === undefined ? {} : { path }), result } });
      return;
    }
    this.current.set({ ...before, ...(path === undefined ? { home: result.value.path } : {}), listing: this.listing(result.value), loading: false });
  }

  async enter(folder: BrowsedFolder): Promise<void> {
    if (this.admits(folder)) await this.open(folder.path);
  }

  async goUp(): Promise<void> {
    const parent = this.current.value.listing?.parent;
    if (parent !== undefined) await this.open(parent);
  }

  /** The folder that did not open, again. */
  async retry(): Promise<void> {
    const { failure } = this.current.value;
    if (failure !== undefined) await this.open(failure.path);
  }

  /** Away from the folder that did not open: the one that was open, else the project's root, else the home. */
  async goBack(): Promise<void> {
    const { failure, ...before } = this.current.value;
    if (failure === undefined) return;
    if (before.listing !== undefined) this.current.set(before);
    else await this.open(this.within);
  }

  /** Whether there is somewhere to go back to from the folder that did not open. */
  get canGoBack(): boolean {
    const { listing, failure } = this.current.value;
    return failure !== undefined && (listing !== undefined || failure.path !== this.within);
  }

  /** Whether `folder` can be entered and chosen. */
  admits(folder: Pick<BrowsedFolder, "projectId">): boolean {
    return this.use === "session" || folder.projectId === undefined;
  }

  /** «Usar»: whether the open folder can be chosen. */
  get canUse(): boolean {
    const { listing, loading, failure } = this.current.value;
    return listing !== undefined && !loading && failure === undefined && this.admits(listing) && (this.within === undefined || relativeTo(this.within, listing.path) !== null);
  }

  /** Where the open folder is: from the project the browser stays in, from the home when it is inside it, else from the root. */
  get crumbs(): FolderCrumb[] {
    const { listing, home } = this.current.value;
    if (listing === undefined) return [];
    const from = [this.within, home].find((path) => path !== undefined && relativeTo(path, listing.path) !== null);
    return folderAncestry(listing.path)
      .filter((path) => from === undefined || relativeTo(from, path) !== null)
      .map((path) => ({ name: folderName(path), path, home: home !== undefined && relativeTo(home, path) === "" }));
  }

  /**
   * «Nueva carpeta…» in the open one. A folder that is already there is chosen as any other, unless it is a project's
   * (most systems do not tell the case of a name apart).
   */
  newFolder(typed: string): NewFolder {
    const name = typed.trim();
    const { listing } = this.current.value;
    if (listing === undefined || !isFolderName(name, listing.path)) return { kind: "invalid" };
    const there = listing.folders.find((folder) => folder.name.toLowerCase() === name.toLowerCase());
    if (there !== undefined && !this.admits(there)) return { kind: "taken", folder: there };
    return { kind: "path", path: folderInside(listing.path, there?.name ?? name) };
  }

  private listing(result: FoldersListResult): FolderListing {
    const atTop = result.parent === undefined || (this.within !== undefined && relativeTo(this.within, result.parent) === null);
    return {
      path: result.path,
      ...(atTop || result.parent === undefined ? {} : { parent: result.parent }),
      ...(result.projectId === undefined ? {} : { projectId: result.projectId }),
      folders: result.folders.map(({ name, projectId }) => ({ name, path: folderInside(result.path, name), ...(projectId === undefined ? {} : { projectId }) })),
      truncated: result.truncated === true,
    };
  }
}
