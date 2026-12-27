// Popover: a non-modal dialog anchored to a button, its focus on opening and its return, Escape and an outside
// press, Tab kept inside, the caller's width, and placement next to the anchor inside the window (Base UI's
// positioner, measured against mocked boxes).
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { type ReactNode, useRef, useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Popover, type PopoverProps } from "../../src/index";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

function Harness({ children, props }: { children?: ReactNode; props?: Partial<PopoverProps> }) {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLButtonElement | null>(null);
  return (
    <>
      <button type="button" ref={anchor} onClick={() => setOpen((was) => !was)}>
        Usage
      </button>
      <input aria-label="Elsewhere" />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} label="Usage details" {...props}>
        {children ?? (
          <>
            <p>Tokens today</p>
            <button type="button">Refresh</button>
            <button type="button">Details</button>
          </>
        )}
      </Popover>
    </>
  );
}

function setup(options: { children?: ReactNode; props?: Partial<PopoverProps>; focusAnchor?: boolean } = {}) {
  render(<Harness {...options} />);
  const anchor = screen.getByRole("button", { name: "Usage" });
  if (options.focusAnchor !== false) anchor.focus();
  fireEvent.click(anchor);
  return { anchor };
}

function key(name: string, init: KeyboardEventInit = {}) {
  fireEvent.keyDown(document.activeElement ?? document.body, { key: name, ...init });
}

/** jsdom has no layout: the window gets its size, and the popover (its positioner) 220 by 120 px. */
function mockWindowAndPanel() {
  vi.spyOn(document.documentElement, "clientWidth", "get").mockReturnValue(window.innerWidth);
  vi.spyOn(document.documentElement, "clientHeight", "get").mockReturnValue(window.innerHeight);
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(function (this: HTMLElement) {
    return this.classList.contains("koe-ui-popover-positioner") ? 220 : 0;
  });
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (this: HTMLElement) {
    return this.classList.contains("koe-ui-popover-positioner") ? 120 : 0;
  });
}

describe("Popover", () => {
  it("is a named, non-modal dialog in a portal at the end of the body, on the overlay layer, with no backdrop", () => {
    setup();
    const popover = screen.getByRole("dialog", { name: "Usage details" });
    expect(popover.classList.contains("koe-ui-popover")).toBe(true);
    expect(popover.hasAttribute("aria-modal")).toBe(false);
    const portal = popover.closest("[data-base-ui-portal]");
    expect(portal).not.toBeNull();
    expect(document.body.lastElementChild).toBe(portal);
    expect(popover.parentElement?.classList.contains("koe-ui-popover-positioner")).toBe(true);
    expect(document.body.querySelector(".koe-ui-dialog-backdrop")).toBeNull();
  });

  it("renders nothing while closed", () => {
    render(<Harness />);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.body.querySelector("[data-base-ui-portal]")).toBeNull();
  });

  it("focuses its first tabbable element on opening, or itself when it has none", () => {
    setup();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Refresh" }));
    cleanup();
    setup({ children: <p>Nothing to press</p> });
    expect(document.activeElement).toBe(screen.getByRole("dialog"));
  });

  it("closes with Escape and gives the focus back to the anchor", () => {
    const { anchor } = setup();
    key("Escape");
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(anchor);
  });

  it("gives the focus back to the anchor even when the anchor did not have it (a mouse click in WebKit)", () => {
    const { anchor } = setup({ focusAnchor: false });
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Refresh" }));
    key("Escape");
    expect(document.activeElement).toBe(anchor);
  });

  it("keeps Escape from reaching the window", () => {
    setup();
    const seen = vi.fn();
    window.addEventListener("keydown", seen);
    key("Escape");
    window.removeEventListener("keydown", seen);
    expect(seen).not.toHaveBeenCalled();
  });

  it("closes on a press outside it and its anchor, lets the press through, and gives the focus back", () => {
    const { anchor } = setup();
    const delivered = fireEvent.pointerDown(screen.getByRole("textbox", { name: "Elsewhere" }));
    expect(delivered).toBe(true);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(document.activeElement).toBe(anchor);
  });

  it("stays open on a press inside it, and its anchor toggles it", () => {
    const { anchor } = setup();
    fireEvent.pointerDown(screen.getByText("Tokens today"));
    expect(screen.getByRole("dialog")).toBeTruthy();
    fireEvent.pointerDown(anchor);
    expect(screen.getByRole("dialog")).toBeTruthy();
    fireEvent.click(anchor);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("cycles Tab and Shift+Tab through its own controls", () => {
    setup();
    const refresh = screen.getByRole("button", { name: "Refresh" });
    const details = screen.getByRole("button", { name: "Details" });
    key("Tab");
    expect(document.activeElement).toBe(details);
    key("Tab");
    expect(document.activeElement).toBe(refresh);
    key("Tab", { shiftKey: true });
    expect(document.activeElement).toBe(details);
  });

  it("takes the caller's width as an inline custom property, and its class and attributes", () => {
    setup({ props: { width: 260, className: "mine", style: { color: "red" }, ...{ "data-testid": "pop" } } });
    const popover = screen.getByTestId("pop");
    expect(popover.className).toBe("koe-ui-popover mine");
    expect(popover.style.getPropertyValue("--koe-ui-popover-w")).toBe("260px");
    expect(popover.style.color).toBe("red");
  });

  it("sits under its anchor, centred on it, and above it when there is no room below", async () => {
    let anchorBox = { left: 100, top: 50, right: 160, bottom: 72 };
    mockWindowAndPanel();
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const box = this.classList.contains("koe-ui-popover-positioner")
        ? { left: 0, top: 0, right: 220, bottom: 120 }
        : this.textContent === "Usage"
          ? anchorBox
          : { left: 0, top: 0, right: 0, bottom: 0 };
      const width = box.right - box.left;
      const height = box.bottom - box.top;
      return { ...box, x: box.left, y: box.top, width, height, toJSON: () => ({}) } as DOMRect;
    });
    const placed = async () => {
      // Base UI places it after a frame.
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
      const positioner = screen.getByRole("dialog").parentElement as HTMLElement;
      return { transform: positioner.style.transform, side: positioner.dataset["side"] };
    };
    setup({ props: { width: 220 } });
    // Centred: (100 + 160) / 2 - 220 / 2 = 20; 6 px under the anchor's bottom (72).
    expect(await placed()).toEqual({ transform: "translate(20px, 78px)", side: "bottom" });
    key("Escape");

    anchorBox = { left: 100, top: window.innerHeight - 40, right: 160, bottom: window.innerHeight - 18 };
    fireEvent.click(screen.getByRole("button", { name: "Usage" }));
    expect(await placed()).toEqual({ transform: `translate(20px, ${window.innerHeight - 40 - 6 - 120}px)`, side: "top" });
  });

  it("keeps 8 px from the window's edge when its anchor is near it", async () => {
    mockWindowAndPanel();
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (this: HTMLElement) {
      const box = this.classList.contains("koe-ui-popover-positioner")
        ? { left: 0, top: 0, right: 220, bottom: 120 }
        : this.textContent === "Usage"
          ? { left: 2, top: 50, right: 30, bottom: 72 }
          : { left: 0, top: 0, right: 0, bottom: 0 };
      return { ...box, x: box.left, y: box.top, width: box.right - box.left, height: box.bottom - box.top, toJSON: () => ({}) } as DOMRect;
    });
    setup({ props: { width: 220 } });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expect((screen.getByRole("dialog").parentElement as HTMLElement).style.transform).toBe("translate(8px, 78px)");
  });
});
