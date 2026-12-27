/*
 * The app's watches on open files ({@link EngineWatches}): `files.watch` of the file each Files tab shows, whoever
 * writes it and in a repository or not, and its `files.changed` to the tab.
 */
import { type FilesWatchParams, RpcMethods } from "@koecode/koewire";
import { watchesByClient } from "../common/EngineWatches";

/** The file watches of the app whose state is `client`. */
export const fileWatchesOf = watchesByClient<FilesWatchParams>({
  name: "files",
  capability: "files_watch",
  watch: RpcMethods.FilesWatch,
  unwatch: RpcMethods.FilesUnwatch,
  id: (params) => params.path,
  changed: (m) => (m.type === "files.changed" ? { params: m, ended: m.ended } : undefined),
});
