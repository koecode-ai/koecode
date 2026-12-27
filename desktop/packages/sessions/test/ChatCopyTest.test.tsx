/*
 * Copying in the chat: every bubble (the user's, the agent's, a message between sessions, a tool's)
 * has a context menu with «Copy», which puts the message as it came in the clipboard (the agent's Markdown, a tool's
 * summary); with text selected inside the bubble, «Copy selection» comes first. Over the app's window with the
 * context menu's and the clipboard's doubles.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { KoeWire, page } from "@koe/testing";
import { createTexts } from "@koe/texts";
import type { ChatItem } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type FakeContextMenu } from "../../shell/src/index";
import { type Mounted, S_APP_2, mount, one } from "../../shell/test/support";
import { type DeviceSystem, selectionWithin, sessionsFeature, setDeviceSystem } from "../src/index";

afterEach(() => {
  document.getSelection()?.removeAllRanges();
  cleanup();
});

const es = createTexts("es").t;

const STOPPED = sessionRef(OWN_ENGINE_ID, S_APP_2);
const MARKDOWN = "Hecho: **tres** ficheros\n\n- `a.go`\n- [docs](https://example.com)";

/** The clipboard's double. */
class FakeClipboard implements DeviceSystem {
  readonly copied: string[] = [];
  copy(text: string): Promise<void> {
    this.copied.push(text);
    return Promise.resolve();
  }
  open(): Promise<void> {
    return Promise.resolve();
  }
  openFolder(): Promise<void> {
    return Promise.resolve();
  }
}

const peer = (id: string, ts: number, text: string): ChatItem => ({
  ...KoeWire.item(id, 1, ts, "peer", { sessionId: S_APP_2 }),
  peer: { messageId: id, text, outgoing: false, peerKind: "session", sessionName: "web" },
});

async function setUp(): Promise<{ m: Mounted; menu: FakeContextMenu; clipboard: FakeClipboard }> {
  const m = await mount({ features: [sessionsFeature] });
  const clipboard = new FakeClipboard();
  setDeviceSystem(m.app.client, clipboard);
  m.engines.own.host.history = (sessionId) =>
    sessionId === S_APP_2
      ? page([
          KoeWire.userItem("u1", 1_000, "lista los ficheros\ncon detalle", { sessionId: S_APP_2 }),
          KoeWire.assistantItem("a1", 2_000, MARKDOWN, { sessionId: S_APP_2 }),
          { ...KoeWire.toolItem("t1", 3_000, "succeeded", 1), sessionId: S_APP_2 },
          peer("p1", 4_000, "¿Has terminado?"),
        ])
      : page([]);
  await open(m, STOPPED);
  return { m, menu: m.app.contextMenu as FakeContextMenu, clipboard };
}

async function open(m: Mounted, ref: SessionRef): Promise<void> {
  act(() => m.app.navigation.select(ref));
  await m.settle();
}

const entry = (m: Mounted, id: string): HTMLElement => one(m.container, `.koe-chat[data-ref="${refKey(STOPPED)}"] [data-entry="${id}"]`);

/** Right-clicks `element` and picks the item `id` of its menu. */
async function choose(m: Mounted, menu: FakeContextMenu, element: HTMLElement, id: string): Promise<void> {
  fireEvent.contextMenu(element, { clientX: 5, clientY: 6 });
  act(() => menu.choose(id));
  await m.settle();
}

/** Selects the text of `node` (a text node) from `start` to `end`. */
function select(node: Node, start: number, end: number): void {
  const range = document.createRange();
  range.setStart(node, start);
  range.setEnd(node, end);
  const selection = document.getSelection();
  selection?.removeAllRanges();
  selection?.addRange(range);
}

function textNodeOf(element: Element, containing: string): Node {
  const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) if (node.textContent?.includes(containing) === true) return node;
  throw new Error(`no text «${containing}»`);
}

describe("ChatCopyTest", () => {
  it("the agent's text copies its whole Markdown as it came, not what is painted", async () => {
    const { m, menu, clipboard } = await setUp();
    // The work thread draws the agent's text without a bubble: the menu is the text's own.
    const bubble = entry(m, "a1");
    expect(bubble.querySelector(".koe-chat-bubble")).toBeNull();
    fireEvent.contextMenu(bubble, { clientX: 5, clientY: 6 });
    expect(menu.ids()).toEqual(["copy-message"]);
    expect(menu.texts()).toEqual([es("copy_message")]);
    expect(menu.last?.point).toEqual({ x: 5, y: 6 });
    act(() => menu.choose("copy-message"));
    await m.settle();
    expect(clipboard.copied).toEqual([MARKDOWN]);
    // The painted text is not what went to the clipboard.
    expect(bubble.textContent).not.toBe(MARKDOWN);
  });

  it("the user's bubble, a message between sessions and a tool copy their text; the tool, the summary its pill shows", async () => {
    const { m, menu, clipboard } = await setUp();
    await choose(m, menu, one(entry(m, "u1"), ".koe-chat-bubble"), "copy-message");
    await choose(m, menu, one(entry(m, "p1"), ".koe-chat-peer"), "copy-message");
    const pill = one(entry(m, "t1"), ".koe-chat-tool-pill");
    await choose(m, menu, pill, "copy-message");
    expect(clipboard.copied).toEqual(["lista los ficheros\ncon detalle", "¿Has terminado?", "go test ./..."]);
    expect(one(pill, ".koe-chat-tool-summary").textContent).toBe("go test ./...");
  });

  it("with text selected inside the bubble the menu also offers copying the selection", async () => {
    const { m, menu, clipboard } = await setUp();
    const bubble = one(entry(m, "u1"), ".koe-chat-bubble");
    select(textNodeOf(bubble, "lista"), 0, 5);
    fireEvent.contextMenu(bubble, { clientX: 1, clientY: 1 });
    expect(menu.ids()).toEqual(["copy-selection", "copy-message"]);
    expect(menu.texts()).toEqual([es("chat_copy_selection"), es("copy_message")]);
    act(() => menu.choose("copy-selection"));
    await m.settle();
    expect(clipboard.copied).toEqual(["lista"]);

    // A selection in another bubble is not this one's: only «Copy».
    fireEvent.contextMenu(one(entry(m, "p1"), ".koe-chat-peer"), { clientX: 1, clientY: 1 });
    expect(menu.ids()).toEqual(["copy-message"]);
    menu.dismiss();
  });

  it("from the keyboard (Shift+F10) the same menu opens at the bubble", async () => {
    const { m, menu, clipboard } = await setUp();
    const pill = one(entry(m, "t1"), ".koe-chat-tool-pill");
    fireEvent.keyDown(pill, { key: "F10", shiftKey: true });
    expect(menu.ids()).toEqual(["copy-message"]);
    act(() => menu.choose("copy-message"));
    await m.settle();
    expect(clipboard.copied).toEqual(["go test ./..."]);
  });

  it("selectionWithin: only a selection that starts and ends inside the element", () => {
    const outer = document.createElement("div");
    outer.innerHTML = "<p>uno dos</p><p>tres</p>";
    document.body.append(outer);
    const first = outer.querySelector("p") as HTMLElement;
    expect(selectionWithin(first, document.getSelection())).toBe("");
    select(textNodeOf(first, "uno"), 4, 7);
    expect(selectionWithin(first, document.getSelection())).toBe("dos");
    const range = document.createRange();
    range.setStart(textNodeOf(first, "uno"), 0);
    range.setEnd(textNodeOf(outer, "tres"), 2);
    document.getSelection()?.removeAllRanges();
    document.getSelection()?.addRange(range);
    expect(selectionWithin(first, document.getSelection())).toBe("");
    expect(selectionWithin(outer, document.getSelection())).not.toBe("");
    outer.remove();
  });
});
