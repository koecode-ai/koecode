// Toolbar and StatusBar: the bars over and under a panel, with their groups and sizes.
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { IconButton, StatusBar, Toolbar, ToolbarSeparator } from "../../src/index";

afterEach(cleanup);

describe("Toolbar", () => {
  it("groups its controls at the start and the end, with the middle between them", () => {
    render(
      <Toolbar
        role="toolbar"
        aria-label="Diff"
        start={
          <>
            <IconButton icon="arrow.clockwise" label="Refresh" size="sm" />
            <ToolbarSeparator />
          </>
        }
        end={<IconButton icon="xmark" label="Close" size="sm" />}
      >
        <span>middle</span>
      </Toolbar>,
    );
    const toolbar = screen.getByRole("toolbar", { name: "Diff" });
    const [start, middle, end] = Array.from(toolbar.children);
    expect(start?.className).toBe("koe-ui-toolbar-start");
    expect(middle?.className).toBe("koe-ui-toolbar-middle");
    expect(middle?.textContent).toBe("middle");
    expect(end?.className).toBe("koe-ui-toolbar-end");
    expect(screen.getByRole("separator").getAttribute("aria-orientation")).toBe("vertical");
  });

  it("leaves out empty groups and can drop its divider", () => {
    render(<Toolbar divider={false} data-testid="bar" />);
    const bar = screen.getByTestId("bar");
    expect(bar.children).toHaveLength(1);
    expect(bar.dataset.divider).toBe("false");
  });
});

describe("StatusBar", () => {
  it("is regular unless said, with start, middle and end groups", () => {
    render(
      <StatusBar start={<span>main</span>} end={<span>idle</span>} data-testid="bar">
        <span>tokens</span>
      </StatusBar>,
    );
    const bar = screen.getByTestId("bar");
    expect(bar.dataset.size).toBe("regular");
    expect(bar.querySelector(".koe-ui-status-bar-start")?.textContent).toBe("main");
    expect(bar.querySelector(".koe-ui-status-bar-middle")?.textContent).toBe("tokens");
    expect(bar.querySelector(".koe-ui-status-bar-end")?.textContent).toBe("idle");
  });

  it("has a compact size for the project bar", () => {
    render(<StatusBar size="compact" className="mine" data-testid="bar" />);
    const bar = screen.getByTestId("bar");
    expect(bar.dataset.size).toBe("compact");
    expect(bar.className).toBe("koe-ui-status-bar mine");
  });
});
