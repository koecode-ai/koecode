/*
 * The window's guard against the browser's context menu: one `contextmenu` listener on the window.
 * An element that opened its own menu (`useContextMenu`, `defaultPrevented`) wins; anywhere else the browser's
 * menu never shows, and a text field or an editor gets the system's edit menu instead.
 */
import { useCallback, useEffect, useRef } from "react";
import type { App } from "./app";
import { type ContextMenuEntry, openContextMenu } from "./contextMenu";
import type { ContextMenuPoint } from "./ui/roving";
import { useApp, useAppIfAny } from "./hooks";

/** The `<input>` types that hold editable text. */
const TEXT_INPUTS = new Set(["", "text", "search", "url", "tel", "email", "password", "number"]);

/** A field the edit menu acts on, and whether it can be changed. */
interface EditTarget {
  /** The element that holds the text and the focus (Monaco's: its hidden textarea). */
  readonly element: HTMLElement;
  readonly readOnly: boolean;
}

/** The editable field `target` is in: an input of text, a textarea, a `contenteditable` or a Monaco editor. */
function editTargetOf(target: EventTarget | null): EditTarget | null {
  // By shape, not `instanceof`: a frame's elements (Monaco's) belong to another realm.
  if (target === null || typeof (target as Partial<Element>).closest !== "function") return null;
  const element = target as Element;
  const monaco = element.closest(".monaco-editor");
  if (monaco !== null) {
    const area = monaco.querySelector("textarea");
    if (area === null) return null;
    return { element: area, readOnly: area.readOnly || area.getAttribute("aria-readonly") === "true" };
  }
  if (isTextArea(element)) return { element, readOnly: element.readOnly || element.disabled };
  if (isInput(element)) {
    if (!TEXT_INPUTS.has(element.type)) return null;
    return { element, readOnly: element.readOnly || element.disabled };
  }
  // The nearest element that says it: `contenteditable="false"` inside an editable one turns it off again.
  const editable = element.closest<HTMLElement>("[contenteditable]");
  if (editable !== null && editable.getAttribute("contenteditable") !== "false") return { element: editable, readOnly: false };
  return null;
}

function isTextArea(element: Element): element is HTMLTextAreaElement {
  return element.tagName === "TEXTAREA";
}

function isInput(element: Element): element is HTMLInputElement {
  return element.tagName === "INPUT";
}

function isTextField(element: Element): element is HTMLInputElement | HTMLTextAreaElement {
  return isTextArea(element) || isInput(element);
}

/** The text selected in `field`, or in the page for anything else. */
function selectedText(field: HTMLElement): string {
  if (isTextField(field)) {
    try {
      return field.value.slice(field.selectionStart ?? 0, field.selectionEnd ?? 0);
    } catch {
      // Inputs without selection (number) throw.
      return "";
    }
  }
  return field.ownerDocument.getSelection()?.toString() ?? "";
}

/** Runs an editing command in `field`'s document; false where it did nothing or does not exist (jsdom). */
function command(field: HTMLElement, name: string, value?: string): boolean {
  const document = field.ownerDocument;
  return typeof document.execCommand === "function" && document.execCommand(name, false, value);
}

/** Writes `text` over the selection of `field`, as typing would (undoable, `input` fired). */
function insertText(field: HTMLElement, text: string): void {
  field.focus();
  if (!command(field, "insertText", text) && isTextField(field)) {
    field.setRangeText(text, field.selectionStart ?? field.value.length, field.selectionEnd ?? field.value.length, "end");
    field.dispatchEvent(new Event("input", { bubbles: true }));
  }
}

function copy(text: string, app: App): void {
  if (text === "") return;
  void navigator.clipboard?.writeText(text).catch((e: unknown) => app.log("context_menu_copy_failed", { error: String(e) }));
}

function selectAll(field: HTMLElement): void {
  field.focus();
  if (isTextField(field)) field.select();
  else command(field, "selectAll");
}

/**
 * The edit menu of the field `target` is in, or null when it is not in one: cut, copy, paste and select all; copy
 * and select all when it is read-only, with the symbols of the Mac's edit menu. They act through the DOM and the
 * clipboard.
 */
export function editMenuFor(target: EventTarget | null, app: App): ContextMenuEntry[] | null {
  const field = editTargetOf(target);
  if (field === null) return null;
  const { t } = app.texts;
  const { element } = field;
  const copyItem: ContextMenuEntry = { kind: "item", id: "copy", text: t("edit_copy"), icon: "doc.on.doc", run: () => copy(selectedText(element), app) };
  const selectAllItem: ContextMenuEntry = { kind: "item", id: "selectAll", text: t("edit_select_all"), icon: "selection.pin.in.out", run: () => selectAll(element) };
  if (field.readOnly) return [copyItem, { kind: "separator" }, selectAllItem];
  return [
    {
      kind: "item",
      id: "cut",
      text: t("edit_cut"),
      icon: "scissors",
      run: () => {
        const text = selectedText(element);
        if (text === "") return;
        copy(text, app);
        insertText(element, "");
      },
    },
    copyItem,
    {
      kind: "item",
      id: "paste",
      text: t("edit_paste"),
      icon: "doc.on.clipboard",
      run: () => {
        void navigator.clipboard
          ?.readText()
          .then((text) => insertText(element, text))
          .catch((e: unknown) => app.log("context_menu_paste_failed", { error: String(e) }));
      },
    },
    { kind: "separator" },
    selectAllItem,
  ];
}

/** An edit command of the Edit menu. */
export type EditCommand = "undo" | "redo" | "cut" | "copy" | "paste" | "selectAll";

/**
 * Runs `name` on the focused field, as the Edit menu does where the system's own items do not reach the WebView
 * (Linux and Windows): through the DOM and the clipboard. Outside a field, «Copy» copies the page's selection and
 * the rest do nothing. False when it did nothing.
 */
export function runEditCommand(name: EditCommand, app: App, focused: Element | null = document.activeElement): boolean {
  const field = editTargetOf(focused);
  if (field === null) {
    if (name !== "copy") return false;
    const text = document.getSelection()?.toString() ?? "";
    copy(text, app);
    return text !== "";
  }
  if (name === "copy" || name === "selectAll") {
    const entries = editMenuFor(field.element, app) ?? [];
    const entry = entries.find((item) => item.kind === "item" && item.id === name);
    if (entry?.kind !== "item") return false;
    entry.run();
    return true;
  }
  if (field.readOnly) return false;
  if (name === "undo" || name === "redo") return command(field.element, name);
  const entry = (editMenuFor(field.element, app) ?? []).find((item) => item.kind === "item" && item.id === name);
  if (entry?.kind !== "item") return false;
  entry.run();
  return true;
}

/**
 * Puts the guard on `target` (the window, or a same-origin frame's window, whose events do not reach the page's):
 * the browser's menu never shows; an element's own menu wins; a text field or an editor gets the edit menu; anywhere
 * else, no menu. `origin` is where `target`'s coordinates start in the window. Returns what removes it.
 */
export function installContextMenuGuard(app: App, target: Window, origin: () => ContextMenuPoint = () => ({ x: 0, y: 0 })): () => void {
  const onContextMenu = (event: MouseEvent) => {
    if (event.defaultPrevented) return;
    event.preventDefault();
    const entries = editMenuFor(event.target, app);
    if (entries === null) return;
    const at = origin();
    openContextMenu(app, entries, { x: at.x + event.clientX, y: at.y + event.clientY });
  };
  target.addEventListener("contextmenu", onContextMenu);
  return () => target.removeEventListener("contextmenu", onContextMenu);
}

/** The guard on the window while mounted (Window and Welcome). */
export function useContextMenuGuard(): void {
  const app = useApp();
  useEffect(() => installContextMenuGuard(app, window), [app]);
}

/**
 * The guard on a same-origin frame (Monaco's pages), whose events never reach the window's: call the function given
 * on each load of the frame. It is removed on the next load and when the component goes. Outside an app it does
 * nothing.
 */
export function useFrameContextMenuGuard(): (frame: HTMLIFrameElement) => void {
  const app = useAppIfAny();
  const remove = useRef<(() => void) | null>(null);
  useEffect(
    () => () => {
      remove.current?.();
      remove.current = null;
    },
    [],
  );
  return useCallback(
    (frame: HTMLIFrameElement) => {
      remove.current?.();
      remove.current = null;
      const inner = frame.contentWindow;
      if (app === null || inner === null) return;
      remove.current = installContextMenuGuard(app, inner, () => {
        const rect = frame.getBoundingClientRect();
        return { x: rect.left, y: rect.top };
      });
    },
    [app],
  );
}
