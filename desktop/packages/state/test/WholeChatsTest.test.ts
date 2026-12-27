/* Android's `state/chat/WholeChatsTest.kt`, case by case. */
import type { ChatWatchParams } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { WholeChats, intersectWatch } from "../src/index";

const ids = (...sessionIds: string[]): ChatWatchParams => ({ sessionIds });
const all: ChatWatchParams = { all: true };

describe("WholeChatsTest", () => {
  it("the intersection of two watches, every chat being null or all, ids without case", () => {
    expect(intersectWatch(all, ids("a"))).toEqual(ids("a"));
    expect(intersectWatch(ids("a", "b"), all)).toEqual(ids("a", "b"));
    expect(intersectWatch(ids("a", "B"), ids("b", "c"))).toEqual(ids("B"));
    expect(intersectWatch(ids("a"), {})).toEqual(ids());
  });

  it("a chat watched again after being out of the watch is missing until it is filled", () => {
    const whole = new WholeChats();
    const loaded = ["a", "b"];
    whole.filled(ids("a", "b"), whole.sending(ids("a", "b")));
    expect(whole.missing(ids("a", "b"), loaded)).toEqual(new Set());

    whole.filled(ids("a"), whole.sending(ids("a")));
    const again = whole.sending(ids("a", "b"));
    expect(whole.missing(ids("a", "b"), loaded)).toEqual(new Set(["b"]));
    whole.filled(ids("a", "b"), again);
    expect(whole.missing(ids("a", "b"), loaded)).toEqual(new Set());
  });

  it("an older catch-up does not widen past a later watch", () => {
    const whole = new WholeChats();
    const loaded = ["a", "b"];
    whole.filled(ids("a", "b"), whole.sending(ids("a", "b")));
    const first = whole.sending(ids("a", "b"));
    whole.sending(ids("a"));
    whole.filled(ids("a", "b"), first);
    expect(whole.missing(ids("a", "b"), loaded)).toEqual(new Set(["b"]));
  });

  it("a watch is unsent until the engine takes the latest one", () => {
    const whole = new WholeChats();
    expect(whole.unsent).toBe(false);
    const first = whole.sending(ids("a"));
    const second = whole.sending(ids("b"));
    expect(whole.unsent).toBe(true);
    whole.taken(first);
    expect(whole.unsent).toBe(true);
    whole.taken(second);
    expect(whole.unsent).toBe(false);
  });
});
