import type { AppContext } from "@koe/shell";
import { refKey } from "@koe/state";
import { filesMemoryOf } from "../files/FilesMemory";
import { gitTabMemoryOf } from "../git/GitTabMemory";

/** Tells the app the files with unsaved text, of the Files and Git tabs of every session, hidden engines' too. */
export function followUnsaved(app: AppContext): () => void {
  const sources = [filesMemoryOf(app.client).unsaved, gitTabMemoryOf(app.client).unsaved];
  /** A session of a hidden engine is not in the state: it keeps the name it had. */
  const names = new Map<string, string>();
  const tell = () => {
    const files = new Map<string, { readonly session: string | undefined; readonly path: string }>();
    for (const { ref, path } of sources.flatMap((source) => source.value)) {
      const key = refKey(ref);
      const name = app.client.state.value.session(ref)?.name;
      if (name !== undefined) names.set(key, name);
      files.set(`${key}\n${path}`, { session: names.get(key), path });
    }
    app.unsaved.files.set([...files.values()]);
  };
  tell();
  const stops = sources.map((source) => source.subscribe(tell));
  return () => {
    for (const stop of stops) stop();
  };
}
