// @vitest-environment jsdom
/*
 * The controls the measuring pass leaves out because the Mac draws them at a size of their own (MAC_SIZED in
 * ../measure.ts): collectMeasures runs over a page whose boxes come from each element's data-h, and measures every
 * control but those.
 */
import { afterEach, describe, expect, it } from "vitest";
import { collectMeasures } from "../measure.ts";

const box = (element: Element): DOMRect => {
  const height = Number(element.getAttribute("data-h") ?? "0");
  return { x: 10, y: 10, left: 10, top: 10, width: height === 0 ? 0 : 40, height, right: 50, bottom: 10 + height, toJSON: () => ({}) } as DOMRect;
};

const original = { rect: Element.prototype.getBoundingClientRect, rects: Element.prototype.getClientRects };
afterEach(() => {
  Element.prototype.getBoundingClientRect = original.rect;
  Element.prototype.getClientRects = original.rects;
  document.body.innerHTML = "";
});

describe("the controls the Mac sizes itself", () => {
  it("leaves out the sidebar's list selector and the buttons of the header's island, also those drawn through its slot, and measures any other control", () => {
    Element.prototype.getBoundingClientRect = function (this: Element) {
      return box(this);
    };
    Element.prototype.getClientRects = function (this: Element) {
      return (this.getAttribute("data-h") === null ? [] : [box(this)]) as unknown as DOMRectList;
    };
    Object.defineProperty(document.documentElement, "clientWidth", { configurable: true, value: 1280 });
    Object.defineProperty(document.documentElement, "scrollHeight", { configurable: true, value: 800 });
    document.body.innerHTML = `
      <div class="koe-ui-segmented koe-sidebar-list-selector" data-h="20" aria-label="List view"></div>
      <div class="koe-session-pair koe-session-capsule" data-island="capsule">
        <div class="koe-slot">
          <button class="koe-ui-icon-button" data-h="26" aria-label="View terminal"></button>
          <button class="koe-ui-icon-button" data-h="26" aria-label="Clear context"></button>
        </div>
        <button class="koe-ui-icon-button" data-h="26" aria-label="Close panel"></button>
      </div>
      <button class="koe-ui-icon-button" data-h="26" aria-label="Elsewhere"></button>
      <div class="koe-ui-segmented" data-h="20" aria-label="Other picker"></div>`;
    const controls = collectMeasures().filter((measure) => measure.kind === "control");
    expect(controls.map((measure) => [measure.element.split(" «")[1]?.split("»")[0], measure.actual])).toEqual([
      ["Elsewhere", 26],
      ["Other picker", 20],
    ]);
  });
});
