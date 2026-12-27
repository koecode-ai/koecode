// ListRow: one row shape for every list, activated once by click, Enter or Space, with its selected state exposed.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Badge, ListRow } from "../../src/index";

afterEach(cleanup);

describe("ListRow", () => {
  it("runs onSelect once on click, Enter and Space", () => {
    const onSelect = vi.fn();
    render(<ListRow title="Session" onSelect={onSelect} />);
    const row = screen.getByRole("button", { name: "Session" });
    expect(row.tabIndex).toBe(0);
    fireEvent.click(row);
    expect(onSelect).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(row, { key: "Enter" });
    expect(onSelect).toHaveBeenCalledTimes(2);
    fireEvent.keyDown(row, { key: " " });
    expect(onSelect).toHaveBeenCalledTimes(3);
    fireEvent.keyDown(row, { key: "a" });
    fireEvent.keyDown(row, { key: "Enter", repeat: true });
    expect(onSelect).toHaveBeenCalledTimes(3);
  });

  it("ignores keys and control clicks from inside the accessory", () => {
    const onSelect = vi.fn();
    const onMore = vi.fn();
    render(
      <ListRow
        title="Session"
        onSelect={onSelect}
        accessory={
          <>
            <Badge count={3} data-testid="badge" />
            <button type="button" onClick={onMore}>
              More
            </button>
          </>
        }
      />,
    );
    const more = screen.getByRole("button", { name: "More" });
    fireEvent.keyDown(more, { key: "Enter" });
    fireEvent.click(more);
    expect(onMore).toHaveBeenCalledTimes(1);
    expect(onSelect).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("badge"));
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("lets the caller's handlers run first and cancel the selection", () => {
    const onSelect = vi.fn();
    render(<ListRow title="Row" onSelect={onSelect} onClick={(event) => event.preventDefault()} />);
    fireEvent.click(screen.getByRole("button", { name: "Row" }));
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("exposes the selected state as aria-current by default and aria-selected for selectable roles", () => {
    const { rerender } = render(<ListRow title="Row" selected onSelect={() => {}} />);
    let row = screen.getByRole("button", { name: "Row" });
    expect(row.getAttribute("aria-current")).toBe("true");
    expect(row.hasAttribute("aria-selected")).toBe(false);
    expect(row.dataset.selected).toBe("true");

    rerender(<ListRow title="Row" selected={false} onSelect={() => {}} />);
    row = screen.getByRole("button", { name: "Row" });
    expect(row.hasAttribute("aria-current")).toBe(false);
    expect(row.hasAttribute("data-selected")).toBe(false);

    rerender(<ListRow title="Row" role="option" selected onSelect={() => {}} />);
    row = screen.getByRole("option", { name: "Row" });
    expect(row.getAttribute("aria-selected")).toBe("true");
    expect(row.hasAttribute("aria-current")).toBe(false);

    rerender(<ListRow title="Row" role="option" onSelect={() => {}} />);
    expect(screen.getByRole("option", { name: "Row" }).getAttribute("aria-selected")).toBe("false");
  });

  it("is not focusable nor a button without onSelect", () => {
    render(<ListRow title="Static" data-testid="row" />);
    const row = screen.getByTestId("row");
    expect(row.hasAttribute("role")).toBe(false);
    expect(row.hasAttribute("tabindex")).toBe(false);
  });

  it("draws the icon, the subtitle, the accessory and the density", () => {
    render(
      <ListRow
        title="A very long title that should end in an ellipsis"
        subtitle="~/Projects/koecode"
        icon="folder"
        accessory={<span>dot</span>}
        density="compact"
        tooltip="Open"
        data-testid="row"
      />,
    );
    const row = screen.getByTestId("row");
    expect(row.dataset.density).toBe("compact");
    expect(row.title).toBe("Open");
    expect(row.querySelector(".koe-ui-list-row-leading svg")?.getAttribute("data-icon")).toBe("folder");
    expect(row.querySelector(".koe-ui-list-row-subtitle")?.textContent).toBe("~/Projects/koecode");
    expect(row.querySelector(".koe-ui-list-row-accessory")?.textContent).toBe("dot");
  });

  it("keeps an empty leading slot when asked, and none otherwise", () => {
    const { rerender } = render(<ListRow title="Row" iconSlot data-testid="row" />);
    const slot = screen.getByTestId("row").querySelector(".koe-ui-list-row-leading");
    expect(slot).not.toBeNull();
    expect(slot?.childNodes.length).toBe(0);
    rerender(<ListRow title="Row" data-testid="row" />);
    expect(screen.getByTestId("row").querySelector(".koe-ui-list-row-leading")).toBeNull();
  });

  it("prefers the caller's leading content over the icon", () => {
    render(<ListRow title="Row" icon="folder" leading={<span data-testid="mine" />} data-testid="row" />);
    const row = screen.getByTestId("row");
    expect(screen.getByTestId("mine")).toBeTruthy();
    expect(row.querySelector("svg")).toBeNull();
  });
});
