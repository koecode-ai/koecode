/*
 * The app's watches on git repositories ({@link EngineWatches}): `git.watch` of a scope's repository while the Files
 * tab's tree, the Git tab or a summary needs it, and its `git.changed` to each of them.
 */
import { type GitWatchParams, RpcMethods } from "@koecode/koewire";
import { type ClientWatches, watchesByClient } from "../common/EngineWatches";

/** What a call names: a session's folder or a project's root (exactly one). */
export type GitScope = { readonly sessionId: string; readonly projectId?: never } | { readonly projectId: string; readonly sessionId?: never };

export type GitWatches = ClientWatches<GitWatchParams>;

/** The git watches of the app whose state is `client`. */
export const gitWatchesOf = watchesByClient<GitWatchParams>({
  name: "git",
  watch: RpcMethods.GitWatch,
  unwatch: RpcMethods.GitUnwatch,
  id: (params) => params.repoRoot,
  changed: (m) => (m.type === "git.changed" ? { params: m } : undefined),
});
