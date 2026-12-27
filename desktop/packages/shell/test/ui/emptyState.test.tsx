import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Button, EMPTY_STATE_SYMBOL_SIZE, EmptyState } from "../../src/index";

afterEach(cleanup);

const empty = (container: HTMLElement) => container.firstElementChild as HTMLElement;
const parts = (root: HTMLElement) => [...root.children].map((child) => child.getAttribute("class"));

describe("EmptyState", () => {
  it("is a panel with the symbol over the headline by default", () => {
    const { container } = render(<EmptyState symbol="doc.text" headline="Nothing to answer" />);
    const root = empty(container);
    expect(root.tagName).toBe("DIV");
    expect(root.className).toBe("koe-ui-empty-state");
    expect(root.dataset.size).toBe("panel");
    expect(parts(root)).toEqual([expect.stringContaining("koe-ui-empty-state-symbol"), "koe-ui-empty-state-headline"]);
    const symbol = root.firstElementChild!;
    expect(symbol.tagName.toLowerCase()).toBe("svg");
    expect(symbol.getAttribute("data-icon")).toBe("doc.text");
    expect(symbol.getAttribute("aria-hidden")).toBe("true");
    expect(symbol.getAttribute("width")).toBe(String(EMPTY_STATE_SYMBOL_SIZE.panel));
    expect(EMPTY_STATE_SYMBOL_SIZE.panel).toBe(40);
    expect(root.querySelector(".koe-ui-empty-state-headline")!.textContent).toBe("Nothing to answer");
  });

  it("adds the footer and the action under the headline", () => {
    const onNew = vi.fn();
    const { container } = render(
      <EmptyState
        symbol="books.vertical"
        headline="No notes yet"
        footer="Notes keep what the agent should remember."
        action={<Button onClick={onNew}>New note</Button>}
      />,
    );
    const root = empty(container);
    expect(parts(root)).toEqual([
      expect.stringContaining("koe-ui-empty-state-symbol"),
      "koe-ui-empty-state-headline",
      "koe-ui-empty-state-footer",
      "koe-ui-empty-state-action",
    ]);
    expect(root.querySelector(".koe-ui-empty-state-footer")!.textContent).toBe("Notes keep what the agent should remember.");
    fireEvent.click(screen.getByRole("button", { name: "New note" }));
    expect(onNew).toHaveBeenCalledTimes(1);
  });

  it("has a compact size with a smaller symbol", () => {
    const { container } = render(<EmptyState symbol="doc.text" headline="Nothing to answer" size="compact" />);
    const root = empty(container);
    expect(root.dataset.size).toBe("compact");
    expect(root.firstElementChild!.getAttribute("width")).toBe(String(EMPTY_STATE_SYMBOL_SIZE.compact));
  });
});
