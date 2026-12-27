/*
 * The chat anchored at its bottom (Android's `BottomFollower.kt`): the rule on a scroller of its
 * own, and the chat over the app's window with a list whose heights the test sets (jsdom lays nothing out). The work
 * thread's cases (Apple's ChatFollowRule): the rule's table, a row that opens with the chat anchored or scrolled
 * up, and a permission's card that arrives while the user reads higher up.
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { slot } from "@koe/shell";
import { refKey, sessionRef } from "@koe/state";
import { KoeWire, KoeWireFixtures, page } from "@koe/testing";
import type { ChatItem, Session } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type Mounted, P_WEB, S_WEB, all, feature, mount, one, twoEngines } from "../../shell/test/support";
import {
  BOTTOM_SLACK,
  BottomFollower,
  type ChatScrollAction,
  type ChatScrollEvent,
  type Scroller,
  chatScroll,
  distanceFromBottom,
  sessionsFeature,
} from "../src/index";

afterEach(cleanup);

const WEB = sessionRef(OWN_ENGINE_ID, S_WEB);
const VIEW = 100;
const ROW = 50;

/** A scroller of `height` px of content in a {@link VIEW} px view, which clamps like a browser. */
function scroller(height: number): Scroller & { height: number } {
  let top = 0;
  const s = {
    height,
    clientHeight: VIEW,
    get scrollHeight() {
      return s.height;
    },
    get scrollTop() {
      return top;
    },
    set scrollTop(value: number) {
      top = Math.max(0, Math.min(value, s.height - VIEW));
    },
  };
  return s;
}

describe("BottomFollowerTest", () => {
  it("follows what arrives while the last scroll ended at the bottom", () => {
    const follower = new BottomFollower();
    const list = scroller(300);
    follower.follow(list);
    expect(distanceFromBottom(list)).toBe(0);

    // Several items at once grow the list below the view: it still follows.
    list.height = 600;
    expect(distanceFromBottom(list)).toBe(300);
    follower.follow(list);
    expect(distanceFromBottom(list)).toBe(0);
  });

  it("keeps still when the user scrolled up, and a scroll that ends near the bottom follows again", () => {
    const follower = new BottomFollower();
    const list = scroller(600);
    follower.follow(list);
    list.scrollTop = 200;
    follower.scrolled(list);
    expect(follower.following).toBe(false);
    list.height = 900;
    follower.follow(list);
    expect(list.scrollTop).toBe(200);

    list.scrollTop = 800 - BOTTOM_SLACK;
    follower.scrolled(list);
    expect(follower.following).toBe(true);
    list.height = 1_000;
    follower.follow(list);
    expect(distanceFromBottom(list)).toBe(0);
  });

  it("goes back to the bottom when the user acts there (sends)", () => {
    const follower = new BottomFollower();
    const list = scroller(600);
    list.scrollTop = 0;
    follower.scrolled(list);
    follower.toBottom(list);
    expect(follower.following).toBe(true);
    expect(distanceFromBottom(list)).toBe(0);
  });
});

describe("BottomFollowerTest, the chat", () => {
  /** The chat's list, laid out as {@link ROW} px per item in a {@link VIEW} px view. */
  function laidOut(m: Mounted): HTMLElement {
    const list = one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"] .koe-chat-list`);
    let top = 0;
    const height = (): number => ROW * all(list, "[data-entry], .koe-chat-processing, .koe-thread-meta").length + ROW;
    Object.defineProperty(list, "clientHeight", { configurable: true, get: () => VIEW });
    Object.defineProperty(list, "scrollHeight", { configurable: true, get: height });
    Object.defineProperty(list, "scrollTop", {
      configurable: true,
      get: () => top,
      set: (value: number) => {
        top = Math.max(0, Math.min(value, height() - VIEW));
      },
    });
    return list;
  }

  const item = (n: number) => KoeWire.chat(KoeWire.assistantItem(`a${n}`, n * 1_000, `respuesta ${n}`, { sessionId: S_WEB }));

  async function arrive(m: Mounted, ...frames: ReturnType<typeof item>[]): Promise<void> {
    act(() => {
      for (const frame of frames) m.engines.own.link.current.emit(frame);
    });
    await m.settle();
  }

  it("stays at the bottom as items arrive, also several at once and the «working» line; keeps still when the user scrolled up; goes down on sending", async () => {
    const m = await mount({ features: [sessionsFeature] });
    act(() => m.app.navigation.select(WEB));
    await m.settle();
    const list = laidOut(m);

    await arrive(m, item(1), item(2), item(3));
    expect(distanceFromBottom(list)).toBe(0);
    await arrive(m, item(4), item(5), KoeWire.upsert(KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev: 2, activity: "working" })));
    // The «working» line is the turn's own, «Trabajando · …» at its end.
    expect(all(list, '.koe-thread-meta[data-working="true"]')).toHaveLength(1);
    expect(distanceFromBottom(list)).toBe(0);

    // The user scrolls up to read: what arrives does not move the view.
    list.scrollTop = 100;
    fireEvent.scroll(list);
    await arrive(m, item(6), item(7));
    expect(list.scrollTop).toBe(100);
    expect(distanceFromBottom(list)).toBeGreaterThan(BOTTOM_SLACK);

    // Sending brings it back down, and it follows from then on.
    fireEvent.change(one(m.container, ".koe-chat-input"), { target: { value: "vuelvo" } });
    fireEvent.keyDown(one(m.container, ".koe-chat-input"), { key: "Enter" });
    await m.settle();
    expect(distanceFromBottom(list)).toBe(0);
    await arrive(m, item(8));
    expect(distanceFromBottom(list)).toBe(0);
  });
});

describe("BottomFollowerTest, the work thread's cases", () => {
  it("decides by the table: a permission brought into view only when scrolled up; a disclosure pauses following; scrolled up, an opened row moves nothing", () => {
    const pinned = { pinned: true };
    const scrolledUp = { pinned: false };
    const rows: [string, { pinned: boolean }, ChatScrollEvent, { pinned: boolean }, ChatScrollAction][] = [
      ["a permission arrives, scrolled up", scrolledUp, { event: "permissionArrived", blockId: "perm-x1" }, scrolledUp, { action: "toBlock", blockId: "perm-x1" }],
      ["anchored, a row opens", pinned, { event: "disclosure" }, scrolledUp, { action: "none" }],
      ["anchored, a block arrives", pinned, { event: "sizeChanged" }, pinned, { action: "toBottom" }],
      ["scrolled up, a row opens", scrolledUp, { event: "disclosure" }, scrolledUp, { action: "none" }],
      // And the rest of the rule.
      ["a permission arrives, anchored: it is at the end already", pinned, { event: "permissionArrived", blockId: "perm-x1" }, pinned, { action: "none" }],
      ["a scroll ends above the bottom", pinned, { event: "scrolled", nearBottom: false }, scrolledUp, { action: "none" }],
      ["a scroll ends at the bottom", scrolledUp, { event: "scrolled", nearBottom: true }, pinned, { action: "none" }],
      ["the user sends from higher up", scrolledUp, { event: "sent" }, pinned, { action: "toBottom" }],
    ];
    for (const [name, state, event, next, action] of rows) {
      expect({ name, ...chatScroll(state, event) }).toEqual({ name, state: next, action });
    }
  });

  it("the follower brings a permission's card into view at its bottom only when the user scrolled up", () => {
    const follower = new BottomFollower();
    const list = { scrollTop: 0, scrollHeight: 600, clientHeight: 100 };
    const card = { scrollIntoView: vi.fn() };
    follower.permissionArrived(list, "perm-x1", () => card);
    expect(card.scrollIntoView).not.toHaveBeenCalled();
    follower.scrolled(list);
    expect(follower.following).toBe(false);
    follower.permissionArrived(list, "perm-x1", (id) => (id === "perm-x1" ? card : null));
    expect(card.scrollIntoView).toHaveBeenCalledWith({ block: "end" });
  });

  const START = 1_000;
  const answer = (n: number): ChatItem => KoeWire.assistantItem(`a${n}`, START + n, `respuesta ${n}`, { sessionId: S_WEB });
  const read = (id: string, n: number): ChatItem => ({ ...KoeWire.item(id, 1, START + n, "tool", { sessionId: S_WEB }), tool: { toolUseId: id, name: "Read", kind: "read", state: "succeeded", locations: [{ path: `${id}.ts` }] } });
  const ITEMS: ChatItem[] = [KoeWire.userItem("u1", START, "Lee el proyecto", { sessionId: S_WEB }), ...[1, 2, 3, 4].map(answer), read("r1", 5), read("r2", 6)];
  const web = (rev: number, changes: Partial<Session> = {}): Session => ({ ...KoeWireFixtures.session(S_WEB, { name: "web main", projectId: P_WEB, sortOrder: 2, rev }), ...changes });

  it.each([false, true])("returns from the terminal to the reading position or the new end (following = %s)", async (following) => {
    const terminal = feature("terminal", {
      slots: [slot("session.agentTerminal", { id: "terminal", order: 0, render: () => <div /> })],
    });
    const m = await mount({ features: [sessionsFeature, terminal], engines: await twoEngines() });
    m.engines.own.host.history = (id) => page(id === S_WEB ? ITEMS : []);
    const list = () => one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"] .koe-chat-list`);
    const showTerminal = async (show: boolean) => {
      act(() => m.app.dispatcher.chooseAgentTerminal(WEB, show));
      await m.settle();
    };
    // jsdom has no layout. Give the replacement list the same viewport and a longer history.
    let height = 600;
    const content = vi.spyOn(Element.prototype, "scrollHeight", "get").mockImplementation(() => height);
    const viewport = vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(VIEW);
    try {
      act(() => m.app.navigation.select(WEB));
      await showTerminal(false);
      list().scrollTop = following ? height - VIEW : 175;
      fireEvent.scroll(list());
      await showTerminal(true);
      expect(one(m.container, ".koe-agent-tab").dataset.shows).toBe("terminal");
      height += ROW;
      act(() => m.engines.own.link.current.emit(KoeWire.chat(answer(7))));
      await showTerminal(false);
      expect(following ? distanceFromBottom(list()) : list().scrollTop).toBe(following ? 0 : 175);
    } finally {
      content.mockRestore();
      viewport.mockRestore();
    }
  });

  /** The chat of web main on {@link ITEMS}, laid out as {@link ROW} px per row, step, open detail and card. */
  async function threadChat(tail: ChatItem[] = []): Promise<{ m: Mounted; list: HTMLElement }> {
    const m = await mount({ features: [sessionsFeature] });
    m.engines.own.host.history = (sessionId) => (sessionId === S_WEB ? page([...ITEMS, ...tail]) : page([]));
    act(() => m.app.navigation.select(WEB));
    await m.settle();
    const list = one(m.container, `.koe-chat[data-ref="${refKey(WEB)}"] .koe-chat-list`);
    let top = 0;
    const height = (): number => ROW * all(list, "[data-entry], .koe-thread-step, .koe-thread-detail, .koe-thread-meta, .koe-thread-permission").length;
    Object.defineProperty(list, "clientHeight", { configurable: true, get: () => VIEW });
    Object.defineProperty(list, "scrollHeight", { configurable: true, get: height });
    Object.defineProperty(list, "scrollTop", {
      configurable: true,
      get: () => top,
      set: (value: number) => {
        top = Math.max(0, Math.min(value, height() - VIEW));
      },
    });
    list.scrollTop = height();
    fireEvent.scroll(list);
    return { m, list };
  }

  const groupLine = (list: HTMLElement): HTMLElement => one(list, '[data-step="group-r1"] .koe-thread-line');

  it.each([false, true])("keeps the group header fixed through disclosure and streaming (middle = %s)", async (middle) => {
    const { m, list } = await threadChat(middle ? [7, 8, 9, 10, 11].map(answer) : []);
    // jsdom has no layout. Sum the fixture's rows that precede the clicked header.
    const screenY = () => {
      const header = groupLine(list);
      const above = all(list, "[data-entry], .koe-thread-step, .koe-thread-meta").filter(
        (row) => row.compareDocumentPosition(header) & Node.DOCUMENT_POSITION_FOLLOWING && !row.contains(header),
      );
      return above.length * ROW - list.scrollTop;
    };
    if (middle) {
      list.scrollTop += screenY() - ROW;
      fireEvent.scroll(list);
    }
    const before = screenY();
    expect(before).toBeGreaterThanOrEqual(0);
    expect(before).toBeLessThan(VIEW);
    fireEvent.click(groupLine(list));
    await m.settle();
    expect(all(list, ".koe-thread-detail")).toHaveLength(1);
    expect(screenY()).toBe(before);
    act(() => m.engines.own.link.current.emit(KoeWire.chat(answer(12))));
    await m.settle();
    expect(screenY()).toBe(before);
    fireEvent.click(groupLine(list));
    await m.settle();
    expect(all(list, ".koe-thread-detail")).toHaveLength(0);
    expect(screenY()).toBe(before);
  });

  it("a permission that arrives while the chat is scrolled up is brought into view; anchored, the chat just follows it", async () => {
    const shown: Element[] = [];
    const scrollIntoView = vi.fn(function (this: Element) {
      shown.push(this);
    });
    Object.defineProperty(HTMLElement.prototype, "scrollIntoView", { configurable: true, writable: true, value: scrollIntoView });
    try {
      const up = await threadChat();
      up.list.scrollTop = 0;
      fireEvent.scroll(up.list);
      act(() => up.m.engines.own.link.current.emit(KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: KoeWire.permission("x1") }))));
      await up.m.settle();
      const card = one(up.list, ".koe-thread-permission");
      expect(shown).toEqual([card]);
      expect(scrollIntoView).toHaveBeenCalledWith({ block: "end" });
      cleanup();

      scrollIntoView.mockClear();
      shown.length = 0;
      const anchored = await threadChat();
      act(() => anchored.m.engines.own.link.current.emit(KoeWire.upsert(web(2, { activity: "waiting_permission", pendingPermission: KoeWire.permission("x1") }))));
      await anchored.m.settle();
      expect(all(anchored.list, ".koe-thread-permission")).toHaveLength(1);
      expect(shown).toEqual([]);
      expect(distanceFromBottom(anchored.list)).toBe(0);
    } finally {
      Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
    }
  });
});

it("follows the shared scroll sequences", () => {
  const cases: string[][] = JSON.parse(readFileSync(resolve(import.meta.dirname, "../../../../assets/chat-thread/scroll.json"), "utf8"));
  for (const sequence of cases) {
    const follower = new BottomFollower();
    const box = { scrollTop: 500, scrollHeight: 800, clientHeight: 300 };
    for (const step of sequence) {
      const [event, geometry] = step.split(" ");
      switch (event) {
        case "open":
        case "close":
          follower.disclosure(box);
          box.scrollHeight = box.scrollTop + box.clientHeight + (geometry === "visible" ? 0 : 200);
          follower.follow(box);
          break;
        case "up":
        case "down":
          box.scrollTop = event === "up" ? 0 : box.scrollHeight - box.clientHeight;
          follower.scrolled(box);
          break;
        case "send": follower.toBottom(box); break;
        case "permission": follower.permissionArrived(box, "p", () => null); break;
        default: follower.follow(box);
      }
      expect(follower.following, step).toBe(step.endsWith("follow"));
    }
  }
});
