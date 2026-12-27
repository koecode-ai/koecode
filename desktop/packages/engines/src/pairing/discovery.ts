import { Channel, isTauri, Resource } from "@tauri-apps/api/core";
import { tauriEnginesIpc } from "../identity";

export interface NearbyEngine {
  name: string;
  hosts: readonly string[];
  port: number;
}

/** A null snapshot means browsing is unavailable. The dialog can close while the native resource is being created. */
export function browseEngines(update: (engines: NearbyEngine[] | null) => void): () => void {
  if (!isTauri()) {
    update(null);
    return () => {};
  }
  let closed = false;
  const updates = new Channel<NearbyEngine[] | null>();
  updates.onmessage = (engines) => {
    if (!closed) update(engines);
  };
  const browser = tauriEnginesIpc<number>("browse_engines", { updates }).then(
    (id) => new Resource(id),
    () => {
      if (!closed) update(null);
      return null;
    },
  );
  return () => {
    closed = true;
    void browser.then((resource) => resource?.close()).catch(() => {});
  };
}
