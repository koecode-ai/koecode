/*
 * The one rule of a session's links: where a link of a session's terminal, chat, processes or `browser.open_url`
 * goes. A loopback link of a remote engine (`http://localhost:3000`, `127.0.0.1`, `[::1]`, `0.0.0.0`…) names that
 * engine's computer, which only the session's Web tab reaches (through the engine's tunnel): it opens there, as it
 * is. Any other `http(s)` link with a host goes to the system's browser, as it is; with the own engine, every one
 * does. Anything else is each caller's. Loopback is `isLoopbackUrl` of `@koe/state`, the one definition
 * the tunnel proxy shares.
 *
 * The Web tab's pages are the project feature's: it gives the opener when it starts ({@link setSessionWebOpener});
 * until then, or without it, a link for the Web tab opens nowhere.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type ActionResult, type ClientStore, type SessionRef, isLoopbackUrl } from "@koe/state";

/** Where a link goes: the session's Web tab, the system's browser, or neither (the caller's own way). */
export type LinkPlace = "web_tab" | "browser" | "other";

/** A web page: `http` or `https` with a host. */
const WEB_URL = /^https?:\/\/[^/\s]/i;

/** Where `url`, a link of a session of engine `engineId`, goes. */
export function linkPlace(engineId: string, url: string): LinkPlace {
  if (!WEB_URL.test(url)) return "other";
  return engineId !== OWN_ENGINE_ID && isLoopbackUrl(url) ? "web_tab" : "browser";
}

/** Loads `url` in the Web tab of session `ref`, brings it to the front and publishes it; its answer is the publication's. */
export type SessionWebOpener = (ref: SessionRef, url: string) => Promise<ActionResult<unknown>>;

const openers = new WeakMap<ClientStore, SessionWebOpener>();

/** The project feature's opener of the app whose state is `client`, from its start; the function returned removes it. */
export function setSessionWebOpener(client: ClientStore, opener: SessionWebOpener): () => void {
  openers.set(client, opener);
  return () => {
    if (openers.get(client) === opener) openers.delete(client);
  };
}

/** The opener of the Web tab of the app whose state is `client`; undefined when no feature gave one. */
export function sessionWebOpenerOf(client: ClientStore): SessionWebOpener | undefined {
  return openers.get(client);
}

/** What {@link openSessionLink} did: opened it in the Web tab or the browser, or not (`other`, or nowhere to open it). */
export type LinkOpened = "web_tab" | "browser" | "other" | "nowhere";

/**
 * Opens `url`, a link of engine `engineId`, by the rule: in the Web tab of `session` (the session it belongs to, or
 * the one on screen for a process's), or with `browser`. A link for the Web tab with no session, or no opener, opens
 * nowhere; one of another kind is left to the caller (`other`). Rejects as `browser` does.
 */
export async function openSessionLink(
  client: ClientStore,
  o: { engineId: string; session: SessionRef | null; url: string; browser: (url: string) => Promise<void> },
): Promise<LinkOpened> {
  const place = linkPlace(o.engineId, o.url);
  if (place === "other") return "other";
  if (place === "browser") {
    await o.browser(o.url);
    return "browser";
  }
  const opener = sessionWebOpenerOf(client);
  if (o.session === null || opener === undefined) return "nowhere";
  void opener(o.session, o.url);
  return "web_tab";
}
