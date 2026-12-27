// PanelHeader: the 36 px header of every panel, with its badge and back mode.
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { IconButton, PanelHeader } from "../../src/index";

afterEach(cleanup);

describe("PanelHeader", () => {
  it("draws the accent symbol, the title, a badge capped at 99 and the actions", () => {
    render(
      <PanelHeader
        title="Files"
        icon="folder"
        badge={120}
        actions={<IconButton icon="xmark" label="Close panel" size="sm" />}
        data-testid="header"
      />,
    );
    const header = screen.getByTestId("header");
    expect(header.querySelector(".koe-ui-panel-header-icon")?.getAttribute("data-icon")).toBe("folder");
    expect(header.querySelector(".koe-ui-panel-header-title")?.textContent).toBe("Files");
    expect(header.querySelector(".koe-ui-badge")?.textContent).toBe("99");
    expect(screen.getByRole("button", { name: "Close panel" }).closest(".koe-ui-panel-header-actions")).not.toBeNull();
    expect(header.hasAttribute("data-divider")).toBe(false);
  });

  it("shows no badge at zero", () => {
    render(<PanelHeader title="Git" icon="arrow.triangle.branch" badge={0} data-testid="header" />);
    expect(screen.getByTestId("header").querySelector(".koe-ui-badge")).toBeNull();
  });

  it("in back mode is one button named by the title that calls onBack", () => {
    const onBack = vi.fn();
    render(<PanelHeader title="Settings" icon="gearshape" onBack={onBack} data-testid="header" />);
    const back = screen.getByRole("button", { name: "Settings" });
    expect(back.title).toBe("Settings");
    expect(back.querySelector("svg")?.getAttribute("data-icon")).toBe("chevron.left");
    expect(screen.getByTestId("header").querySelector(".koe-ui-panel-header-icon")).toBeNull();
    fireEvent.click(back);
    expect(onBack).toHaveBeenCalledTimes(1);
  });

  it("drops its divider when asked and passes attributes through", () => {
    render(<PanelHeader title="Plain" divider={false} className="mine" id="h" data-testid="header" />);
    const header = screen.getByTestId("header");
    expect(header.dataset.divider).toBe("false");
    expect(header.className).toBe("koe-ui-panel-header mine");
    expect(header.id).toBe("h");
  });
});
