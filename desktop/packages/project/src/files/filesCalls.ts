/*
 * The Files tab's calls to the session's engine: `files.list`, `files.read`, `files.write`, `git.status` and
 * `files.read_range` (the chunks of a preview's download), all through the app's dispatcher with the session's
 * `SessionRef` and its id as scope; and the watch of an open file, through the app's {@link fileWatchesOf}.
 */
import type { AppContext } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { fileWatchesOf } from "./FileWatches";
import type { FilesCalls } from "./FilesModel";

export function filesCalls(app: Pick<AppContext, "client" | "dispatcher">, ref: SessionRef): FilesCalls {
  const sessionId = ref.sessionId;
  return {
    list: (path) => app.dispatcher.request(ref, RpcMethods.FilesList, { sessionId, path }),
    read: (path) => app.dispatcher.request(ref, RpcMethods.FilesRead, { sessionId, path }),
    watch: (path, onChanged) => fileWatchesOf(app.client).follow(ref.engineId, { sessionId, path }, onChanged),
    reached: (path) => fileWatchesOf(app.client).engine(ref.engineId)?.reached({ sessionId, path }),
    write: (path, content, ifVersion) => app.dispatcher.request(ref, RpcMethods.FilesWrite, { sessionId, path, content, ...(ifVersion === undefined ? {} : { ifVersion }) }),
    status: () => app.dispatcher.request(ref, RpcMethods.GitStatus, { sessionId }),
    readRange: (path, offset, length) => app.dispatcher.request(ref, RpcMethods.FilesReadRange, { sessionId, path, offset, length }),
  };
}

/** Re-exported from @koe/shell, where the plan tab uses it too. */
export { formatBytes } from "@koe/shell";
