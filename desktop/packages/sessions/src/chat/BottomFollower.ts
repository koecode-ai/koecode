/*
 * Whether the chat follows what arrives at its bottom: translation of Android's `BottomFollower.kt`
 * to a scrolling element, with the work thread's cases of the Apple apps'
 * `ChatFollowRule` (apple/Shared/Models/ChatFollowRule.swift).
 *
 * It is not decided by what is on screen when something arrives: an insertion at the bottom (the prompt sent, the
 * agent at work, several items at once) grows the list below the view, so the view would read as «not at the
 * bottom» exactly when it should follow. It is decided where the user's last scroll left the list instead: at the
 * bottom (within {@link BOTTOM_SLACK}), it follows; anywhere above, the view stays where the user put it. Sending
 * a prompt brings it back to the bottom.
 *
 * The decision is {@link chatScroll}, pure, and its table is in BottomFollowerTest: anchored at the bottom, the chat
 * stays anchored when a block arrives; scrolled up, opening a row does not move it; a permission that
 * arrives while the user reads higher up brings its card on screen (anchored, the card is at the end already).
 */
import { useApp } from "@koe/shell";
import { perDispatcher } from "./barState";
import { type MouseEvent, type RefObject, useCallback, useLayoutEffect, useMemo, useRef } from "react";

/** How far from the bottom (px) a scroll still counts as at the bottom. */
export const BOTTOM_SLACK = 24;

/** What the follower reads and moves of a scrolling element. */
export interface Scroller {
  scrollTop: number;
  readonly scrollHeight: number;
  readonly clientHeight: number;
}

/** How far `element`'s view is from its bottom, in px (0 at the bottom). */
export function distanceFromBottom(element: Scroller): number {
  return Math.max(0, element.scrollHeight - element.clientHeight - element.scrollTop);
}

/** What the chat's scroll knows: whether the user's last scroll left it at the bottom (`pinned`). */
export interface ChatScrollState {
  readonly pinned: boolean;
}

/** What happened to the chat. */
export type ChatScrollEvent =
  /** The content or the box changed size: a block arrived or grew, a row opened or closed, the window resized. */
  | { readonly event: "sizeChanged" }
  | { readonly event: "disclosure" }
  /** A scroll ended, at the bottom (`nearBottom`) or above it. */
  | { readonly event: "scrolled"; readonly nearBottom: boolean }
  /** The user acted at the bottom: sent a prompt. */
  | { readonly event: "sent" }
  /** A pending permission's card appeared, in the block with this id. */
  | { readonly event: "permissionArrived"; readonly blockId: string };

/** What the chat does with its scroll. */
export type ChatScrollAction = { readonly action: "none" } | { readonly action: "toBottom" } | { readonly action: "toBlock"; readonly blockId: string };

const NONE: ChatScrollAction = { action: "none" };
const TO_BOTTOM: ChatScrollAction = { action: "toBottom" };

/** The chat's scroll decision: the state after `event`, and what to do. Pure. */
export function chatScroll(state: ChatScrollState, event: ChatScrollEvent): { readonly state: ChatScrollState; readonly action: ChatScrollAction } {
  switch (event.event) {
    case "sizeChanged":
      // Anchored, it stays anchored; scrolled up, nothing moves it (a row opened higher up included).
      return { state, action: state.pinned ? TO_BOTTOM : NONE };
    case "disclosure":
      return { state: { pinned: false }, action: NONE };
    case "scrolled":
      return { state: { pinned: event.nearBottom }, action: NONE };
    case "sent":
      return { state: { pinned: true }, action: TO_BOTTOM };
    case "permissionArrived":
      // The agent waits on it: brought on screen when the user reads higher up.
      return { state, action: state.pinned ? NONE : { action: "toBlock", blockId: event.blockId } };
  }
}

/** The element of the block `blockId` in `list` (`data-permission-card`), if it is there. */
function blockElement(list: HTMLElement, blockId: string): HTMLElement | null {
  for (const element of list.querySelectorAll<HTMLElement>("[data-permission-card]")) {
    if (element.dataset.permissionCard === blockId) return element;
  }
  return null;
}

// Only chats left above the end need a bookmark. The key includes the engine.
const readingPositions = perDispatcher(() => new Map<string, number>());

export class BottomFollower {
  /**
   * Set where each scroll ends (at the bottom or not); the app sets it too when the user acts at the bottom
   * (sends a prompt). On at first: a chat opens at its end.
   */
  following = true;
  private settlingDisclosure = false;
  private height = 0;

  /** Applies {@link chatScroll}'s decision for `event` on `element`. */
  private apply(element: Scroller, event: ChatScrollEvent, find?: (blockId: string) => { scrollIntoView?: (options: ScrollIntoViewOptions) => void } | null): void {
    const { state, action } = chatScroll({ pinned: this.following }, event);
    this.following = state.pinned;
    switch (action.action) {
      case "toBottom":
        if (event.event === "sent" || distanceFromBottom(element) > 0) element.scrollTop = element.scrollHeight;
        return;
      case "toBlock":
        // At its bottom, so its buttons show.
        find?.(action.blockId)?.scrollIntoView?.({ block: "end" });
        return;
      case "none":
        return;
    }
  }

  /** A scroll ended at `element`'s current place (the user's, or the follower's own move to the bottom). */
  scrolled(element: Scroller): void {
    this.apply(element, { event: "scrolled", nearBottom: distanceFromBottom(element) <= BOTTOM_SLACK });
  }

  disclosure(element: Scroller): void {
    this.settlingDisclosure = true;
    this.apply(element, { event: "disclosure" });
  }

  /** Something changed in the list: to the bottom while following; otherwise the view is left alone. */
  follow(element: Scroller): void {
    const previous = this.height;
    this.height = element.clientHeight;
    if (this.settlingDisclosure) {
      this.settlingDisclosure = false;
      this.apply(element, { event: "scrolled", nearBottom: distanceFromBottom(element) <= 1 });
      return;
    }
    if (!this.following && previous && previous !== this.height) element.scrollTop += previous - this.height;
    this.apply(element, { event: "sizeChanged" });
  }

  /** The user acted at the bottom (sent a prompt): to the bottom, and following from now on. */
  toBottom(element: Scroller): void {
    this.settlingDisclosure = false;
    this.apply(element, { event: "sent" });
  }

  /** A permission's card appeared in block `blockId`: `find` gives its element, brought on screen unless following. */
  permissionArrived(element: Scroller, blockId: string, find: (blockId: string) => { scrollIntoView?: (options: ScrollIntoViewOptions) => void } | null): void {
    this.apply(element, { event: "permissionArrived", blockId }, find);
  }
}

/**
 * A {@link BottomFollower} over `list`: after every paint it follows (new items, a growing reply, the «working»
 * line), when the list's box changes size (the input grows, the window resizes), and when its content changes without
 * the chat painting (a row of the thread opened or closed). `onScroll` goes on the list's scroll events; `toBottom` is for
 * the user's own act at the bottom; `permissionArrived` for a permission's card that appeared.
 */
export function useBottomFollower(list: RefObject<HTMLElement | null>, key: string): {
  onClickCapture: (event: MouseEvent) => void;
  onScroll: () => void;
  toBottom: () => void;
  permissionArrived: (blockId: string) => void;
} {
  const positions = readingPositions(useApp().dispatcher);
  const follower = useRef(new BottomFollower()).current;

  // Restore before the first follow, and capture the offset while the list still has layout.
  useLayoutEffect(() => {
    const element = list.current;
    if (element === null) return;
    const top = positions.get(key);
    follower.following = top === undefined;
    if (top !== undefined) element.scrollTop = top;
    return () => {
      if (follower.following) positions.delete(key);
      else positions.set(key, element.scrollTop);
    };
  }, [follower, key, list, positions]);

  // Every paint: what arrived is followed while the user is at the bottom.
  useLayoutEffect(() => {
    const element = list.current;
    if (element !== null) follower.follow(element);
  });

  useLayoutEffect(() => {
    const element = list.current;
    if (element === null) return undefined;
    const resized = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(() => follower.follow(element));
    resized?.observe(element);
    // A row that opens or closes changes the list's content, not its box, and the chat does not paint for it.
    const changed = typeof MutationObserver === "undefined" ? null : new MutationObserver(() => follower.follow(element));
    changed?.observe(element, { childList: true, subtree: true });
    return () => {
      resized?.disconnect();
      changed?.disconnect();
    };
  }, [follower, list]);

  // Catch both pointer and keyboard activation before React changes the detail or the observer runs.
  const onClickCapture = useCallback((event: MouseEvent) => {
    const element = list.current;
    if (element && event.target instanceof Element && event.target.closest("button[aria-expanded]")) {
      follower.disclosure(element);
    }
  }, [follower, list]);
  const onScroll = useCallback(() => {
    const element = list.current;
    if (element !== null) follower.scrolled(element);
  }, [follower, list]);
  const toBottom = useCallback(() => {
    const element = list.current;
    if (element !== null) follower.toBottom(element);
  }, [follower, list]);
  const permissionArrived = useCallback(
    (blockId: string) => {
      const element = list.current;
      if (element !== null) follower.permissionArrived(element, blockId, (id) => blockElement(element, id));
    },
    [follower, list],
  );
  return useMemo(() => ({ onClickCapture, onScroll, toBottom, permissionArrived }), [onClickCapture, onScroll, toBottom, permissionArrived]);
}
