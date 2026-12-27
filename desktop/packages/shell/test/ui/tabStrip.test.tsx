// TabStrip: horizontal tabs for files and processes, with their keyboard, close button, middle click and dots.
import { TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { ReactElement } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TabStrip, type TabStripItem, type TabStripProps } from "../../src/index";

afterEach(cleanup);

const FILES: readonly TabStripItem[] = [
  { id: "a", label: "main.ts", closable: true, modified: true, modifiedLabel: "Modified" },
  { id: "b", label: "styles.css", closable: true, tooltip: "~/src/styles.css" },
  { id: "c", label: "README.md" },
];

function withTexts(ui: ReactElement, language: "en" | "es" = "en") {
  return <TextsProvider texts={createTexts(language)}>{ui}</TextsProvider>;
}

function renderStrip(props: Partial<TabStripProps> = {}, language: "en" | "es" = "en") {
  const onSelect = vi.fn();
  const onClose = vi.fn();
  const onContextMenu = vi.fn();
  render(
    withTexts(
      <TabStrip
        size="regular"
        items={FILES}
        selectedId="b"
        label="Open files"
        onSelect={onSelect}
        onClose={onClose}
        onContextMenu={onContextMenu}
        {...props}
      />,
      language,
    ),
  );
  const tab = (name: string | RegExp) => screen.getByRole("tab", { name });
  return { onSelect, onClose, onContextMenu, tab };
}

/** Base UI's tab list moves the focus a frame after the key: press it on the tab and let that frame run. */
async function press(tab: HTMLElement, key: string) {
  fireEvent.keyDown(tab, { key });
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
}

describe("TabStrip", () => {
  it("is a horizontal tablist with the selected tab marked and as the only tab stop", () => {
    const { tab } = renderStrip();
    const list = screen.getByRole("tablist", { name: "Open files" });
    expect(list.getAttribute("aria-orientation")).toBe("horizontal");
    expect(list.dataset.size).toBe("regular");
    expect(within(list).getAllByRole("tab")).toHaveLength(3);
    expect(tab("styles.css").getAttribute("aria-selected")).toBe("true");
    expect(tab("README.md").getAttribute("aria-selected")).toBe("false");
    expect(tab("styles.css").tabIndex).toBe(0);
    expect(tab("README.md").tabIndex).toBe(-1);
    expect(tab("styles.css").title).toBe("~/src/styles.css");
  });

  it("moves the focus with Left/Right (wrapping) and Home/End, and selects with Enter and Space", async () => {
    const { tab, onSelect } = renderStrip();
    tab("styles.css").focus();
    await press(tab("styles.css"), "ArrowRight");
    expect(document.activeElement).toBe(tab("README.md"));
    expect(tab("README.md").tabIndex).toBe(0);
    await press(tab("README.md"), "ArrowRight");
    expect(document.activeElement).toBe(tab(/main\.ts/));
    await press(tab(/main\.ts/), "ArrowLeft");
    expect(document.activeElement).toBe(tab("README.md"));
    await press(tab("README.md"), "Home");
    expect(document.activeElement).toBe(tab(/main\.ts/));
    await press(tab(/main\.ts/), "End");
    expect(document.activeElement).toBe(tab("README.md"));
    await press(tab("README.md"), "ArrowDown");
    expect(document.activeElement).toBe(tab("README.md"));
    expect(onSelect).not.toHaveBeenCalled();

    fireEvent.keyDown(tab("README.md"), { key: "Enter" });
    fireEvent.keyDown(tab("README.md"), { key: " " });
    expect(onSelect).toHaveBeenCalledTimes(2);
    expect(onSelect).toHaveBeenNthCalledWith(1, "c");
    expect(onSelect).toHaveBeenNthCalledWith(2, "c");
  });

  it("selects on click", () => {
    const { tab, onSelect } = renderStrip();
    fireEvent.click(tab("README.md"));
    expect(onSelect).toHaveBeenCalledWith("c");
  });

  it("closes from the close button, which is beside the tab and not a tab stop, without selecting", () => {
    const { tab, onSelect, onClose } = renderStrip();
    const close = screen.getAllByRole("button", { name: "Close" });
    expect(close).toHaveLength(2);
    for (const button of close) {
      expect(button.tabIndex).toBe(-1);
      expect(button.title).toBe("Close");
      expect(button.closest("[role='tab']")).toBeNull();
      expect(button.querySelector("svg")?.getAttribute("data-icon")).toBe("xmark");
    }
    expect(tab(/main\.ts/).parentElement?.contains(close[0] ?? null)).toBe(true);
    fireEvent.click(close[0]!);
    expect(onClose).toHaveBeenCalledWith("a");
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("closes a closable tab on a middle click without selecting it, and leaves the others", () => {
    const { tab, onSelect, onClose } = renderStrip();
    fireEvent.mouseDown(tab("styles.css"), { button: 1 });
    fireEvent(tab("styles.css"), new MouseEvent("auxclick", { bubbles: true, cancelable: true, button: 1 }));
    expect(onClose).toHaveBeenCalledWith("b");
    fireEvent(tab("README.md"), new MouseEvent("auxclick", { bubbles: true, cancelable: true, button: 1 }));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("names the close button with the catalog's text in each language, or the caller's", () => {
    renderStrip({}, "es");
    expect(screen.getAllByRole("button", { name: "Cerrar" })).toHaveLength(2);
    cleanup();
    renderStrip({ closeLabel: "Close tab" });
    expect(screen.getAllByRole("button", { name: "Close tab" })).toHaveLength(2);
  });

  it("draws no close button without onClose", () => {
    renderStrip({ onClose: undefined });
    expect(screen.queryAllByRole("button", { name: "Close" })).toHaveLength(0);
  });

  it("draws the orange modified dot only on modified tabs, named when asked", () => {
    const { tab } = renderStrip();
    const dot = tab(/main\.ts/).querySelector<HTMLElement>(".koe-ui-tab-strip-modified");
    expect(dot).not.toBeNull();
    expect(dot?.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-orange)");
    expect(dot?.getAttribute("aria-label")).toBe("Modified");
    expect(tab("styles.css").querySelector(".koe-ui-tab-strip-modified")).toBeNull();
  });

  it("draws the small size with a status dot, the leading content and red text for an error", () => {
    const { tab } = renderStrip({
      size: "small",
      selectedId: "web",
      items: [
        { id: "web", label: "web", status: "running", tooltip: "Running" },
        { id: "api", label: "api", status: "stopped", error: true, leading: <span data-testid="lead" /> },
      ],
    });
    expect(screen.getByRole("tablist").dataset.size).toBe("small");
    expect(tab("web").querySelector(".koe-ui-tab-strip-status")?.getAttribute("data-state")).toBe("running");
    expect(tab("api").querySelector(".koe-ui-tab-strip-status")?.getAttribute("data-state")).toBe("stopped");
    expect(tab("api").parentElement?.dataset.error).toBe("true");
    expect(tab("web").parentElement?.hasAttribute("data-error")).toBe(false);
    expect(within(tab("api")).getByTestId("lead")).toBeTruthy();
  });

  it("asks for the context menu on right-click at the pointer, and on Shift+F10 at the tab", () => {
    const { tab, onContextMenu } = renderStrip();
    expect(fireEvent.contextMenu(tab("README.md"), { clientX: 40, clientY: 10 })).toBe(false);
    expect(onContextMenu).toHaveBeenLastCalledWith("c", { x: 40, y: 10 });
    fireEvent.keyDown(tab("styles.css"), { key: "F10", shiftKey: true });
    expect(onContextMenu).toHaveBeenCalledTimes(2);
    expect(onContextMenu.mock.calls[1]?.[0]).toBe("b");
    fireEvent.contextMenu(tab("styles.css"));
    expect(onContextMenu).toHaveBeenCalledTimes(2);
  });

  it("brings the selected tab into view in its own scroller when the selection changes", () => {
    const onSelect = vi.fn();
    const { rerender } = render(withTexts(<TabStrip size="regular" items={FILES} selectedId="a" label="Files" onSelect={onSelect} />));
    const strip = screen.getByRole("tablist");
    const rect = (left: number, width: number) => ({ left, right: left + width, top: 0, bottom: 30, width, height: 30, x: left, y: 0, toJSON: () => ({}) });
    strip.getBoundingClientRect = () => rect(0, 200) as DOMRect;
    const holder = screen.getByRole("tab", { name: "README.md" }).parentElement!;
    holder.getBoundingClientRect = () => rect(260, 100) as DOMRect;
    rerender(withTexts(<TabStrip size="regular" items={FILES} selectedId="c" label="Files" onSelect={onSelect} />));
    expect(strip.scrollLeft).toBe(160);
  });
});
