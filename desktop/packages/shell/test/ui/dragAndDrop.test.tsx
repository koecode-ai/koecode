// The drag and drop piece, driven only by pointer events (no HTML5 drag events): a move between two zones, the
// item it falls before, the state marks during the drag, the cancels that leave no mark, the click and right click
// that start nothing (also a press on what the item portals out of it, its dialog), a disabled item, and the localized
// screen-reader texts.
import { TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import type { ReactElement } from "react";
import { createPortal } from "react-dom";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";
import { DRAG_THRESHOLD, DragAndDrop, type DragAndDropProps, DragItem, DropZone } from "../../src/index";

// jsdom lays nothing out: every element of the test gives its rectangle in `data-rect` ("x y width height").
const realRect = Element.prototype.getBoundingClientRect;
beforeAll(() => {
  Element.prototype.getBoundingClientRect = function (this: Element) {
    const spec = this.getAttribute("data-rect");
    if (spec === null) return realRect.call(this);
    const [x = 0, y = 0, width = 0, height = 0] = spec.split(" ").map(Number);
    return { x, y, width, height, left: x, top: y, right: x + width, bottom: y + height, toJSON: () => ({}) } as DOMRect;
  };
});
afterAll(() => {
  Element.prototype.getBoundingClientRect = realRect;
});
afterEach(async () => {
  cleanup();
  // After a drag dnd-kit keeps swallowing clicks for 50 ms, so the click that ends a real drag does not reach the
  // item: let that time pass before the next test.
  await new Promise((done) => setTimeout(done, 60));
});

/*
 * Two zones side by side, «To do» (x 0-200) and «Done» (x 300-500), 400 high. To do holds a1 (y 0-50) and a2
 * (y 60-110, disabled); Done holds b1 (y 0-50) and b2 (y 60-110). The item a1 has a button.
 */
function Board(props: DragAndDropProps & { onButton?: () => void }) {
  const { onButton, ...callbacks } = props;
  return (
    <DragAndDrop {...callbacks}>
      <DropZone zone="todo" label="To do" data-testid="todo" data-rect="0 0 200 400">
        <DragItem item="a1" label="Write the plan" data-testid="a1" data-rect="0 0 200 50">
          Write the plan
          <button type="button" onClick={onButton} data-rect="150 10 30 30">
            Open
          </button>
        </DragItem>
        <DragItem item="a2" label="Offline task" disabled data-testid="a2" data-rect="0 60 200 50">
          Offline task
        </DragItem>
      </DropZone>
      <DropZone zone="done" label="Done" data-testid="done" data-rect="300 0 200 400">
        <DragItem item="b1" label="Ship it" data-testid="b1" data-rect="300 0 200 50">
          Ship it
        </DragItem>
        <DragItem item="b2" label="Celebrate" data-testid="b2" data-rect="300 60 200 50">
          Celebrate
        </DragItem>
      </DropZone>
    </DragAndDrop>
  );
}

function withTexts(ui: ReactElement, language: "en" | "es" = "en") {
  return <TextsProvider texts={createTexts(language)}>{ui}</TextsProvider>;
}

function renderBoard(language: "en" | "es" = "en") {
  const onStart = vi.fn();
  const onDrop = vi.fn();
  const onCancel = vi.fn();
  const onButton = vi.fn();
  render(withTexts(<Board onStart={onStart} onDrop={onDrop} onCancel={onCancel} onButton={onButton} />, language));
  return { onStart, onDrop, onCancel, onButton };
}

const pointer = { pointerId: 1, isPrimary: true, pointerType: "mouse" };

function press(element: Element, x: number, y: number, button = 0) {
  fireEvent.pointerDown(element, { ...pointer, button, buttons: button === 0 ? 1 : 2, clientX: x, clientY: y });
}

function moveTo(x: number, y: number) {
  fireEvent.pointerMove(document, { ...pointer, buttons: 1, clientX: x, clientY: y });
}

function release(x: number, y: number) {
  fireEvent.pointerUp(document, { ...pointer, button: 0, buttons: 0, clientX: x, clientY: y });
}

/** Presses the element at a point and moves past the threshold, in steps as a real pointer does. */
function startDrag(element: Element, x: number, y: number) {
  press(element, x, y);
  moveTo(x + DRAG_THRESHOLD + 2, y);
  moveTo(x + DRAG_THRESHOLD + 6, y);
}

const MARKS = ["data-dragging", "data-drop-over", "data-drop-before"] as const;

function marked(): string[] {
  const found: string[] = [];
  for (const mark of MARKS) for (const element of document.querySelectorAll(`[${mark}]`)) found.push(`${element.getAttribute("data-testid")}:${mark}`);
  if (document.documentElement.hasAttribute("data-koe-dragging")) found.push("root:data-koe-dragging");
  return found.sort();
}

describe("DragAndDrop", () => {
  it("moves an item to the other zone with pointer events and says so once", () => {
    const { onStart, onDrop, onCancel } = renderBoard();
    startDrag(screen.getByTestId("a1"), 20, 20);
    expect(onStart).toHaveBeenCalledTimes(1);
    expect(onStart).toHaveBeenCalledWith("a1");
    moveTo(400, 300);
    release(400, 300);
    expect(onDrop).toHaveBeenCalledTimes(1);
    expect(onDrop).toHaveBeenCalledWith({ item: "a1", from: "todo", zone: "done", before: null, point: { x: 400, y: 300 } });
    expect(onCancel).not.toHaveBeenCalled();
    expect(marked()).toEqual([]);
  });

  it("says before which item of the zone the item falls", () => {
    const { onDrop } = renderBoard();
    startDrag(screen.getByTestId("a1"), 20, 20);
    moveTo(350, 80);
    release(350, 80);
    expect(onDrop).toHaveBeenCalledTimes(1);
    expect(onDrop).toHaveBeenCalledWith({ item: "a1", from: "todo", zone: "done", before: "b2", point: { x: 350, y: 80 } });
  });

  it("marks the dragged item, the zone and the item under the pointer while dragging, and nothing after", () => {
    renderBoard();
    expect(marked()).toEqual([]);
    startDrag(screen.getByTestId("a1"), 20, 20);
    moveTo(350, 300);
    expect(marked()).toEqual(["a1:data-dragging", "done:data-drop-over", "root:data-koe-dragging"]);
    moveTo(350, 20);
    expect(marked()).toEqual(["a1:data-dragging", "b1:data-drop-before", "done:data-drop-over", "root:data-koe-dragging"]);
    moveTo(100, 300);
    expect(marked()).toEqual(["a1:data-dragging", "root:data-koe-dragging", "todo:data-drop-over"]);
    release(100, 300);
    expect(marked()).toEqual([]);
  });

  it("cancels on Escape: no drop, a cancel and no mark left", () => {
    const { onDrop, onCancel } = renderBoard();
    startDrag(screen.getByTestId("a1"), 20, 20);
    moveTo(350, 20);
    expect(marked()).not.toEqual([]);
    fireEvent.keyDown(document, { key: "Escape", code: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onCancel).toHaveBeenCalledWith("a1");
    expect(marked()).toEqual([]);
    release(350, 20);
    expect(onDrop).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("cancels when released outside every zone", () => {
    const { onDrop, onCancel } = renderBoard();
    startDrag(screen.getByTestId("a1"), 20, 20);
    moveTo(250, 200);
    expect(marked()).toEqual(["a1:data-dragging", "root:data-koe-dragging"]);
    release(250, 200);
    expect(onDrop).not.toHaveBeenCalled();
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onCancel).toHaveBeenCalledWith("a1");
    expect(marked()).toEqual([]);
  });

  it("starts nothing on a press that moves less than the threshold, and the click reaches the item's button", () => {
    const { onStart, onDrop, onCancel, onButton } = renderBoard();
    const button = screen.getByRole("button", { name: "Open" });
    press(button, 160, 20);
    moveTo(160 + DRAG_THRESHOLD - 1, 20);
    release(160 + DRAG_THRESHOLD - 1, 20);
    fireEvent.click(button);
    expect(onButton).toHaveBeenCalledTimes(1);
    expect(onStart).not.toHaveBeenCalled();
    expect(onDrop).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
    expect(marked()).toEqual([]);
  });

  it("starts nothing on a right click, even when the pointer moves", () => {
    const { onStart, onDrop } = renderBoard();
    press(screen.getByTestId("a1"), 20, 20, 2);
    moveTo(350, 20);
    release(350, 20);
    expect(onStart).not.toHaveBeenCalled();
    expect(onDrop).not.toHaveBeenCalled();
    expect(marked()).toEqual([]);
  });

  it("starts nothing from what the item portals out of it (its dialog), even when the press moves: the dialog's button gets its click", () => {
    const onStart = vi.fn();
    const onButton = vi.fn();
    render(
      withTexts(
        <DragAndDrop onStart={onStart}>
          <DropZone zone="todo" label="To do" data-rect="0 0 200 400">
            <DragItem item="a1" label="Write the plan" data-testid="a1" data-rect="0 0 200 50">
              Write the plan
              {createPortal(
                <div role="dialog" data-rect="400 200 300 200">
                  <button type="button" onClick={onButton} data-rect="600 350 80 30">
                    Delete all
                  </button>
                </div>,
                document.body,
              )}
            </DragItem>
          </DropZone>
        </DragAndDrop>,
      ),
    );
    const button = screen.getByRole("button", { name: "Delete all" });
    press(button, 620, 360);
    moveTo(620 + DRAG_THRESHOLD + 2, 362);
    moveTo(620 + DRAG_THRESHOLD + 6, 364);
    release(620 + DRAG_THRESHOLD + 6, 364);
    fireEvent.click(button);
    expect(onStart).not.toHaveBeenCalled();
    expect(onButton).toHaveBeenCalledTimes(1);
    expect(marked()).toEqual([]);
  });

  it("does nothing when a disabled item is dragged, which stays a target", () => {
    const { onStart, onDrop, onCancel } = renderBoard();
    const disabled = screen.getByTestId("a2");
    expect(disabled.hasAttribute("data-drag-disabled")).toBe(true);
    startDrag(disabled, 20, 80);
    moveTo(350, 300);
    release(350, 300);
    expect(onStart).not.toHaveBeenCalled();
    expect(onDrop).not.toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
    expect(marked()).toEqual([]);

    startDrag(screen.getByTestId("b1"), 320, 20);
    moveTo(50, 80);
    release(50, 80);
    expect(onDrop).toHaveBeenCalledWith({ item: "b1", from: "done", zone: "todo", before: "a2", point: { x: 50, y: 80 } });
  });

  it("gives screen readers the package's localized instructions and announcements", () => {
    renderBoard("es");
    const item = screen.getByTestId("a1");
    const describedBy = item.getAttribute("aria-describedby");
    expect(describedBy).not.toBeNull();
    const es = createTexts("es");
    expect(document.getElementById(describedBy ?? "")?.textContent).toBe(es.t("drag_instructions"));
    expect(screen.getByTestId("a2").hasAttribute("aria-describedby")).toBe(false);

    startDrag(item, 20, 20);
    moveTo(350, 80);
    const live = () => document.querySelector("[aria-live]")?.textContent ?? "";
    expect(live()).toBe(es.t("drag_announce_over_item", "Write the plan", "Done", "Celebrate"));
    release(350, 80);
    expect(live()).toBe(es.t("drag_announce_drop_item", "Write the plan", "Done", "Celebrate"));
    expect(live()).toContain("se ha soltado");
  });

  it("uses no HTML5 drag: no draggable attribute, and an HTML5 dragstart starts nothing", () => {
    const { onStart } = renderBoard();
    expect(document.querySelector("[draggable]")).toBeNull();
    act(() => {
      screen.getByTestId("a1").dispatchEvent(new Event("dragstart", { bubbles: true }));
    });
    expect(onStart).not.toHaveBeenCalled();
    const source = readFileSync(resolve(import.meta.dirname, "..", "..", "src", "ui", "DragAndDrop.tsx"), "utf8");
    for (const html5 of ["dataTransfer", "DragEvent", "draggable=", "onDragStart="]) expect(source, html5).not.toContain(html5);
  });
});
