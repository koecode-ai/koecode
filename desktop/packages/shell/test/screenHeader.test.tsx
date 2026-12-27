/*
 * The project screens' header (the Mac's `ScreenHeader`): the tab's symbol, title, line and actions, and
 * the «?» that opens the guide on the screen's page through the target GUIDE_TARGET_ID.
 */
import { cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { AppProvider, GUIDE_TARGET_ID, ScreenHeader } from "../src/index";
import { type Mounted, feature, mount } from "./support";

afterEach(() => cleanup());

function header(m: Mounted) {
  return render(
    <AppProvider app={m.app}>
      <ScreenHeader icon="puzzlepiece.extension" title="Servidores MCP" subtitle="Una línea." guidePage="mcp" actions={<button type="button">Hecho</button>} />
    </AppProvider>,
  );
}

describe("the project screens' header", () => {
  it("has the symbol, the title, its line and the actions, and the «?» opens the guide on the screen's page", async () => {
    const opened: unknown[] = [];
    const mounted = await mount({ features: [feature("guide", { notificationTargets: [{ id: GUIDE_TARGET_ID, open: (page) => (opened.push(page), true) }] })] });
    const view = header(mounted);
    const element = view.container.querySelector(".koe-screen-header") as HTMLElement;
    expect(element.dataset.guidePage).toBe("mcp");
    expect(element.querySelector(".koe-screen-header-symbol svg")).not.toBeNull();
    expect(element.querySelector("h2")?.textContent).toBe("Servidores MCP");
    expect(element.querySelector(".koe-screen-header-subtitle")?.textContent).toBe("Una línea.");
    expect(element.querySelector(".koe-screen-header-actions")?.textContent).toBe("Hecho");
    const help = view.getByRole("button", { name: "Abrir «Servidores MCP» en la guía" });
    fireEvent.click(help);
    expect(opened).toEqual(["mcp"]);
  });

  it("has no «?» while nothing opens the guide", async () => {
    const mounted = await mount();
    const view = header(mounted);
    expect(view.queryByRole("button", { name: /en la guía/ })).toBeNull();
    expect(view.container.querySelector(".koe-screen-header-subtitle")?.textContent).toBe("Una línea.");
  });
});
