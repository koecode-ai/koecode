/*
 * The chat bubbles' context menu (the Mac's `copyMessageText`, apple/Shared/Views/Chat/SharedChatBubbleView.swift:
 * 29-36): «Copy» puts the whole message in the clipboard as it came (the agent's Markdown, not what is painted), and
 * with text selected inside the bubble «Copy selection» comes first. Through the device system, so a test's double
 * of the clipboard sees it.
 */
import { type ContextMenuEntry, contextMenuPointOf, isContextMenuKey, openContextMenu, useAppIfAny } from "@koe/shell";
import { useText } from "@koe/texts";
import { type KeyboardEvent, type MouseEvent, useMemo } from "react";
import { deviceSystemOf } from "../device/deviceSystem";

/** The text selected inside `element`: empty when nothing is, or when the selection starts or ends outside it. */
export function selectionWithin(element: Node, selection: Selection | null): string {
  if (selection === null || selection.isCollapsed || selection.rangeCount === 0) return "";
  const { anchorNode, focusNode } = selection;
  if (anchorNode === null || focusNode === null || !element.contains(anchorNode) || !element.contains(focusNode)) return "";
  return selection.toString();
}

/** The handlers that give a bubble its menu. */
export interface CopyMenuHandlers {
  onContextMenu(event: MouseEvent<HTMLElement>): void;
  onKeyDown(event: KeyboardEvent<HTMLElement>): void;
}

/**
 * The context menu of a bubble whose whole text is `message`: «Copy selection» while text inside it is selected,
 * and «Copy» (the Mac's `copy_message`). A link or a field inside with a menu of its own wins (`defaultPrevented`).
 * Painted without an app (a look test), it opens nothing.
 */
export function useCopyMenu(message: string): CopyMenuHandlers {
  const app = useAppIfAny();
  const t = useText();
  return useMemo<CopyMenuHandlers>(() => {
    if (app === null) return { onContextMenu() {}, onKeyDown() {} };
    const copy = (text: string) => {
      if (text === "") return;
      void deviceSystemOf(app.client)
        .copy(text)
        .catch((e: unknown) => app.log("chat_copy_failed", { error: String(e) }));
    };
    const entries = (bubble: HTMLElement): ContextMenuEntry[] => {
      const selected = selectionWithin(bubble, bubble.ownerDocument.getSelection());
      return [
        ...(selected === "" ? [] : [{ kind: "item" as const, id: "copy-selection", text: t("chat_copy_selection"), icon: "doc.on.doc" as const, run: () => copy(selected) }]),
        { kind: "item", id: "copy-message", text: t("copy_message"), icon: "doc.on.doc", enabled: message !== "", run: () => copy(message) },
      ];
    };
    return {
      onContextMenu(event) {
        if (event.defaultPrevented) return;
        event.preventDefault();
        openContextMenu(app, entries(event.currentTarget), { x: event.clientX, y: event.clientY });
      },
      onKeyDown(event) {
        if (event.defaultPrevented || !isContextMenuKey(event)) return;
        event.preventDefault();
        openContextMenu(app, entries(event.currentTarget), contextMenuPointOf(event.currentTarget));
      },
    };
  }, [app, t, message]);
}
