// The registry of open overlays: a dialog covers the whole window, a menu or a popover only its panel's rectangle,
// followed as it moves; the listeners hear each opening, closing and move.
import { TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, render } from "@testing-library/react";
import { type ReactElement, useRef } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Dialog, Menu, MenuItem, type OverlayBounds, Popover, overlaysCover, registerOverlay, subscribeOverlays } from "../../src/index";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function withTexts(ui: ReactElement) {
  return <TextsProvider texts={createTexts("en")}>{ui}</TextsProvider>;
}

/** Where a native page would be: the right part of the window. */
const PAGE: OverlayBounds = { x: 300, y: 100, width: 500, height: 400 };
/** A sidebar, left of the page. */
const SIDEBAR: OverlayBounds = { x: 0, y: 100, width: 260, height: 400 };

/** jsdom has no layout: the menus' and popovers' panels are at `place` (read when asked). */
function panelsAt(place: { current: OverlayBounds }) {
  const original = HTMLElement.prototype.getBoundingClientRect;
  vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
    if (!this.classList.contains("koe-ui-menu") && !this.classList.contains("koe-ui-popover")) return original.call(this);
    const { x, y, width, height } = place.current;
    return { x, y, left: x, top: y, width, height, right: x + width, bottom: y + height, toJSON: () => ({}) } as DOMRect;
  });
}

function Anchored({ kind, open }: { kind: "menu" | "popover"; open: boolean }) {
  const anchor = useRef<HTMLButtonElement | null>(null);
  return (
    <>
      <button type="button" ref={anchor}>
        Anchor
      </button>
      {kind === "menu" ? (
        <Menu open={open} onClose={() => {}} anchor={anchor} label="Session">
          <MenuItem label="Rename" />
        </Menu>
      ) : (
        <Popover open={open} onClose={() => {}} anchor={anchor} label="Usage">
          <p>Usage</p>
        </Popover>
      )}
    </>
  );
}

describe("overlay registry", () => {
  it("a registered window overlay covers any rectangle until it closes; the listeners hear both", () => {
    const heard = vi.fn();
    const stop = subscribeOverlays(heard);
    expect(overlaysCover(PAGE)).toBe(false);
    const handle = registerOverlay("window");
    expect(overlaysCover(PAGE)).toBe(true);
    expect(overlaysCover(SIDEBAR)).toBe(true);
    handle.close();
    handle.close();
    expect(overlaysCover(PAGE)).toBe(false);
    expect(heard).toHaveBeenCalledTimes(2);
    stop();
  });

  it("a rectangle overlay covers what it overlaps, read each time; an empty or missing one covers nothing", () => {
    let area: OverlayBounds | null = { x: 200, y: 120, width: 140, height: 80 };
    const heard = vi.fn();
    const stop = subscribeOverlays(heard);
    const handle = registerOverlay(() => area);
    expect(overlaysCover(PAGE)).toBe(true);
    expect(overlaysCover(SIDEBAR)).toBe(true);
    area = { x: 20, y: 120, width: 200, height: 80 };
    handle.moved();
    expect(heard).toHaveBeenCalledTimes(2);
    expect(overlaysCover(PAGE)).toBe(false);
    expect(overlaysCover(SIDEBAR)).toBe(true);
    // Touching edges do not overlap.
    area = { x: 800, y: 100, width: 50, height: 50 };
    expect(overlaysCover(PAGE)).toBe(false);
    area = { x: 400, y: 200, width: 0, height: 0 };
    expect(overlaysCover(PAGE)).toBe(false);
    area = null;
    expect(overlaysCover(PAGE)).toBe(false);
    handle.close();
    handle.moved();
    expect(heard).toHaveBeenCalledTimes(3);
    stop();
  });

  it("an open Dialog covers the whole window until it closes", () => {
    const heard = vi.fn();
    const stop = subscribeOverlays(heard);
    const view = render(withTexts(<Dialog open title="Delete" cancel={{ onAction: () => {} }} />));
    expect(overlaysCover(PAGE)).toBe(true);
    expect(overlaysCover(SIDEBAR)).toBe(true);
    view.rerender(withTexts(<Dialog open={false} title="Delete" cancel={{ onAction: () => {} }} />));
    expect(overlaysCover(PAGE)).toBe(false);
    expect(heard).toHaveBeenCalled();
    view.rerender(withTexts(<Dialog open title="Delete" cancel={{ onAction: () => {} }} />));
    expect(overlaysCover(PAGE)).toBe(true);
    view.unmount();
    expect(overlaysCover(PAGE)).toBe(false);
    stop();
  });

  for (const kind of ["menu", "popover"] as const) {
    it(`an open ${kind} covers only its panel's rectangle, followed as its positioner moves it`, async () => {
      const place = { current: { x: 400, y: 150, width: 200, height: 120 } };
      panelsAt(place);
      const heard = vi.fn();
      const stop = subscribeOverlays(heard);
      const view = render(withTexts(<Anchored kind={kind} open />));
      expect(document.querySelector(`.koe-ui-${kind}`)).not.toBeNull();
      expect(overlaysCover(PAGE)).toBe(true);
      expect(overlaysCover({ x: 0, y: 0, width: 100, height: 100 })).toBe(false);

      // Placed elsewhere (over the sidebar): the listeners hear the move, and it no longer falls on the page.
      place.current = { x: 20, y: 150, width: 200, height: 120 };
      const calls = heard.mock.calls.length;
      const positioner = document.querySelector<HTMLElement>(`.koe-ui-${kind}-positioner`)!;
      await act(async () => {
        positioner.style.left = "20px";
        await Promise.resolve();
      });
      expect(heard.mock.calls.length).toBeGreaterThan(calls);
      expect(overlaysCover(PAGE)).toBe(false);
      expect(overlaysCover(SIDEBAR)).toBe(true);

      view.rerender(withTexts(<Anchored kind={kind} open={false} />));
      expect(overlaysCover(SIDEBAR)).toBe(false);
      stop();
    });
  }
});
