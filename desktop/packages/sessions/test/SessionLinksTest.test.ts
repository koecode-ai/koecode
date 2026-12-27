// @vitest-environment node
// The one rule of a session's links: a remote engine's loopback to the session's Web tab, any other web page to
// the system's browser, the rest to each caller. Loopback is the window's one definition, tested here through the
// rule against the common table of loopback URL cases (the tunnel proxy's and the other apps' too).
import { readFileSync } from "node:fs";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type ClientStore, sessionRef } from "@koe/state";
import { describe, expect, it } from "vitest";
import { linkPlace, openSessionLink, setSessionWebOpener } from "../src/index";

interface Table {
  readonly cases: readonly { readonly url: string; readonly loopback: boolean }[];
}

/** The common table of loopback URL cases, read where it is (assets/loopback/url-cases.json). */
const TABLE = JSON.parse(readFileSync(new URL("../../../../assets/loopback/url-cases.json", import.meta.url), "utf8")) as Table;

const REMOTE = "engine-b";

/** `{alias}` of the table: the Mac's alias of a test engine. */
const ALIAS = "e-6f1c2b9a-0d3e-8f5a-9b7c-1e2d3c4b5a69.localhost";

describe("SessionLinksTest", () => {
  it("a remote engine's link goes to the Web tab exactly when the shared table says its host is loopback", () => {
    const urls = TABLE.cases.flatMap((c) => {
      const url = c.url.replaceAll("{alias}", ALIAS);
      return URL.canParse(url) ? [{ url, loopback: c.loopback }] : [];
    });
    expect(urls.filter((c) => c.loopback).length).toBeGreaterThan(15);
    expect(urls.filter((c) => !c.loopback).length).toBeGreaterThan(15);
    const wrong = urls.filter((c) => linkPlace(REMOTE, c.url) !== (c.loopback ? "web_tab" : "browser")).map((c) => c.url);
    expect(wrong).toEqual([]);
  });

  it("the own engine's web links all go to the browser; what is not a web page is the caller's", () => {
    for (const url of ["http://localhost:3000/x", "http://127.0.0.1:8080", "http://[::1]:5173/", "https://example.com"]) {
      expect(linkPlace(OWN_ENGINE_ID, url), url).toBe("browser");
    }
    expect(linkPlace(REMOTE, "https://example.com/")).toBe("browser");
    for (const url of ["mailto:a@b.c", "file:///etc/passwd", "ws://localhost:3000/", "localhost:3000", "http://", ""]) {
      expect(linkPlace(REMOTE, url), url).toBe("other");
      expect(linkPlace(OWN_ENGINE_ID, url), url).toBe("other");
    }
  });

  it("openSessionLink opens the Web tab of the session given, the browser, or nowhere without a session or an opener", async () => {
    const client = {} as ClientStore;
    const browsed: string[] = [];
    const browser = async (url: string) => void browsed.push(url);
    const ref = sessionRef(REMOTE, "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa");
    const link = (url: string, session = ref) => openSessionLink(client, { engineId: REMOTE, session, url, browser });

    expect(await link("http://localhost:3000/")).toBe("nowhere");
    const webOpened: string[] = [];
    const unset = setSessionWebOpener(client, async (to, url) => {
      webOpened.push(`${to.sessionId} ${url}`);
      return { kind: "done", value: {} };
    });
    expect(await link("http://localhost:3000/")).toBe("web_tab");
    expect(await openSessionLink(client, { engineId: REMOTE, session: null, url: "http://localhost:3000/", browser })).toBe("nowhere");
    expect(await link("https://example.com/")).toBe("browser");
    expect(await link("mailto:a@b.c")).toBe("other");
    unset();
    expect(await link("http://localhost:3000/")).toBe("nowhere");
    expect(webOpened).toEqual([`${ref.sessionId} http://localhost:3000/`]);
    expect(browsed).toEqual(["https://example.com/"]);
  });
});
