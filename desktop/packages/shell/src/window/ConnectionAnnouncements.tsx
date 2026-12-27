import type { ClientStore, ConnectionSnapshot, EngineStore, Presentation } from "@koe/state";
import type { Translate } from "@koe/texts";
import { useLayoutEffect, useRef } from "react";
import { connectionLabel } from "../connectionLabel";
import { engineName } from "../engineName";
import { useApp } from "../hooks";

/** The window owns the live regions, even when the sidebar is collapsed or Settings covers the session.
 * Subscribe before React can batch adjacent signals. Publish one change per frame so assistive technology
 * sees an empty region first and then each transition, even when the next snapshot arrives synchronously. */
function follow(host: HTMLElement, store: EngineStore, client: ClientStore, t: Translate) {
  const region = document.createElement("div");
  region.dataset.announceEngine = store.engineId;
  region.setAttribute("aria-live", "polite");
  region.setAttribute("aria-atomic", "true");
  host.append(region);
  const pending: Presentation[] = [];
  let previous: Presentation | undefined;
  let frame: number | undefined;

  function publish() {
    frame = undefined;
    const value = pending.shift();
    const engine = client.state.value.engine(store.engineId);
    if (!value || !engine || client.store(store.engineId) !== store) return;
    // WebKitGTK exposes a block insertion to AT-SPI even when replacing bare text emits nothing.
    const message = document.createElement("div");
    message.textContent = connectionLabel(engineName(engine, t), value, t);
    region.replaceChildren(message);
    if (pending.length) frame = requestAnimationFrame(publish);
  }
  function enqueue({ presentation }: ConnectionSnapshot) {
    // The projection preserves identity on retries, history changes and repeated failures.
    if (presentation === previous) return;
    previous = presentation;
    pending.push(presentation);
    frame ??= requestAnimationFrame(publish);
  }

  enqueue(store.snapshot.value);
  const stop = store.snapshot.subscribe(enqueue);
  return () => {
    stop();
    if (frame !== undefined) cancelAnimationFrame(frame);
    region.remove();
  };
}

export function ConnectionAnnouncements() {
  const { client, texts } = useApp();
  const host = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const active = new Map<EngineStore, () => void>();
    function sync(stores: readonly EngineStore[]) {
      for (const [store, stop] of active) {
        if (stores.includes(store)) continue;
        stop();
        active.delete(store);
      }
      for (const store of stores) {
        if (!active.has(store)) active.set(store, follow(host.current!, store, client, texts.t));
      }
    }
    sync(client.engineStores.value);
    const stop = client.engineStores.subscribe(sync);
    return () => {
      stop();
      sync([]);
    };
  }, [client, texts]);
  return <div ref={host} className="koe-connection-news" />;
}
