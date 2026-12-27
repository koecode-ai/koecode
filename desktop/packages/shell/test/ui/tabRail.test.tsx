// TabRail: the session's vertical icon tabs, with their states, badges, keyboard and context menu.
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TabRail, type TabRailItem } from "../../src/index";

afterEach(cleanup);

const ITEMS: readonly TabRailItem[] = [
  { id: "agent", icon: "bubble.left.and.bubble.right", label: "Agent", state: "selected", badge: { count: 3 } },
  { id: "terminal", icon: "apple.terminal", label: "Terminal", badge: { count: 5, tint: "blue" } },
  { id: "git", icon: "arrow.triangle.branch", label: "Git", state: "side", badge: { count: 250 } },
  { id: "files", icon: "folder", label: "Files", badge: { count: 0 }, separatorBefore: true },
  { id: "tasks", icon: "checkmark.circle", label: "Tasks", badge: { count: -4 } },
];

function renderRail(props: Partial<Parameters<typeof TabRail>[0]> = {}) {
  const onSelect = vi.fn();
  const onContextMenu = vi.fn();
  render(<TabRail items={ITEMS} label="Session tabs" onSelect={onSelect} onContextMenu={onContextMenu} {...props} />);
  const tab = (name: string) => screen.getByRole("tab", { name });
  return { onSelect, onContextMenu, tab };
}

/** Base UI's tab list moves the focus a frame after the key: press it on the tab and let that frame run. */
async function press(tab: HTMLElement, key: string) {
  fireEvent.keyDown(tab, { key });
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
}

describe("TabRail", () => {
  it("is a vertical tablist of named tabs whose tooltip is their name", () => {
    const { tab } = renderRail();
    const list = screen.getByRole("tablist", { name: "Session tabs" });
    expect(list.getAttribute("aria-orientation")).toBe("vertical");
    expect(within(list).getAllByRole("tab")).toHaveLength(5);
    for (const item of ITEMS) {
      const button = tab(item.label);
      expect(button.title).toBe(item.label);
      expect(button.getAttribute("aria-label")).toBe(item.label);
    }
  });

  it("marks only the selected tab as selected and exposes the side state", () => {
    const { tab } = renderRail();
    expect(tab("Agent").getAttribute("aria-selected")).toBe("true");
    expect(tab("Git").getAttribute("aria-selected")).toBe("false");
    expect(tab("Git").dataset.state).toBe("side");
    expect(tab("Terminal").hasAttribute("data-state")).toBe(false);
  });

  it("draws the symbol semibold when selected or side, regular at rest", () => {
    const { tab } = renderRail();
    const stroke = (name: string) => Number(tab(name).querySelector("svg")?.getAttribute("stroke-width"));
    expect(stroke("Agent")).toBe(stroke("Git"));
    expect(stroke("Agent")).toBeGreaterThan(stroke("Terminal"));
    expect(stroke("Files")).toBe(stroke("Terminal"));
  });

  it("shows the badge capped at 99 with its tint, and hides it when selected, at 0 and below", () => {
    const { tab } = renderRail();
    const badge = (name: string) => tab(name).querySelector<HTMLElement>(".koe-ui-badge");
    expect(badge("Terminal")?.textContent).toBe("5");
    expect(badge("Terminal")?.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-blue)");
    expect(badge("Git")?.textContent).toBe("99");
    expect(badge("Git")?.style.getPropertyValue("--koe-ui-tint")).toBe("var(--koe-system-orange)");
    expect(badge("Agent")).toBeNull();
    expect(badge("Files")).toBeNull();
    expect(badge("Tasks")).toBeNull();
  });

  it("keeps the badge of a selected tab that asks for it", () => {
    const { container } = render(
      <TabRail
        label="Session tabs"
        onSelect={() => {}}
        items={[
          { id: "plan", icon: "folder", label: "Plan", state: "selected", badge: { count: 2, whileOpen: true } },
          { id: "files", icon: "folder", label: "Files", badge: { count: 0, whileOpen: true } },
        ]}
      />,
    );
    expect([...container.querySelectorAll(".koe-ui-badge")].map((badge) => badge.textContent)).toEqual(["2"]);
  });

  it("draws the group divider before the tab that asks for it", () => {
    renderRail();
    const list = screen.getByRole("tablist");
    const separator = list.querySelector(".koe-ui-tab-rail-separator");
    expect(separator).not.toBeNull();
    expect(separator?.nextElementSibling?.getAttribute("aria-label")).toBe("Files");
  });

  it("makes the selected tab the only tab stop, or the first one without a selection", () => {
    const { tab } = renderRail();
    expect(tab("Agent").tabIndex).toBe(0);
    expect(screen.getAllByRole("tab").filter((t) => t.tabIndex === 0)).toHaveLength(1);
    cleanup();
    const rest = ITEMS.map(({ state: _state, ...item }) => item);
    const { tab: restTab } = renderRail({ items: rest });
    expect(restTab("Agent").tabIndex).toBe(0);
    expect(restTab("Terminal").tabIndex).toBe(-1);
  });

  it("moves the focus with Up/Down (wrapping) and Home/End, and selects with Enter and Space", async () => {
    const { tab, onSelect } = renderRail();
    tab("Agent").focus();
    await press(tab("Agent"), "ArrowDown");
    expect(document.activeElement).toBe(tab("Terminal"));
    expect(tab("Terminal").tabIndex).toBe(0);
    expect(tab("Agent").tabIndex).toBe(-1);
    await press(tab("Terminal"), "ArrowUp");
    await press(tab("Agent"), "ArrowUp");
    expect(document.activeElement).toBe(tab("Tasks"));
    await press(tab("Tasks"), "ArrowDown");
    expect(document.activeElement).toBe(tab("Agent"));
    await press(tab("Agent"), "End");
    expect(document.activeElement).toBe(tab("Tasks"));
    await press(tab("Tasks"), "Home");
    expect(document.activeElement).toBe(tab("Agent"));
    expect(onSelect).not.toHaveBeenCalled();

    await press(tab("Agent"), "ArrowDown");
    fireEvent.keyDown(tab("Terminal"), { key: "Enter" });
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(onSelect.mock.calls[0]?.[0]).toBe("terminal");
    expect(onSelect.mock.calls[0]?.[1].key).toBe("Enter");
    fireEvent.keyDown(tab("Terminal"), { key: " " });
    fireEvent.keyDown(tab("Terminal"), { key: "Enter", repeat: true });
    expect(onSelect).toHaveBeenCalledTimes(2);
    expect(onSelect.mock.calls[1]?.[0]).toBe("terminal");
  });

  it("selects on click and passes the event with its modifiers", () => {
    const { tab, onSelect } = renderRail();
    fireEvent.click(tab("Git"), { metaKey: true });
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(onSelect.mock.calls[0]?.[0]).toBe("git");
    expect(onSelect.mock.calls[0]?.[1].metaKey).toBe(true);
  });

  it("lets the caller's onKeyDown run first and cancel the rail's keys", async () => {
    const { tab, onSelect } = renderRail({ onKeyDown: (event) => event.preventDefault() });
    tab("Agent").focus();
    await press(tab("Agent"), "ArrowDown");
    fireEvent.keyDown(tab("Agent"), { key: "Enter" });
    expect(document.activeElement).toBe(tab("Agent"));
    expect(onSelect).not.toHaveBeenCalled();
  });

  it("asks for the context menu on right-click at the pointer, and on Shift+F10 or ContextMenu at the tab", () => {
    const { tab, onContextMenu } = renderRail();
    const event = fireEvent.contextMenu(tab("Git"), { clientX: 12, clientY: 80 });
    expect(event).toBe(false);
    expect(onContextMenu).toHaveBeenLastCalledWith("git", { x: 12, y: 80 });

    fireEvent.keyDown(tab("Files"), { key: "F10", shiftKey: true });
    expect(onContextMenu).toHaveBeenCalledTimes(2);
    expect(onContextMenu.mock.calls[1]?.[0]).toBe("files");
    // The contextmenu event a browser sends after the key does not open it twice.
    fireEvent.contextMenu(tab("Files"));
    expect(onContextMenu).toHaveBeenCalledTimes(2);

    fireEvent.keyDown(tab("Terminal"), { key: "ContextMenu" });
    expect(onContextMenu).toHaveBeenCalledTimes(3);
    expect(onContextMenu.mock.calls[2]?.[0]).toBe("terminal");
    fireEvent.keyDown(tab("Terminal"), { key: "F10" });
    expect(onContextMenu).toHaveBeenCalledTimes(3);
  });

  it("leaves the native context menu alone without a handler", () => {
    const { tab } = renderRail({ onContextMenu: undefined });
    expect(fireEvent.contextMenu(tab("Git"))).toBe(true);
  });

  it("passes className and attributes to the root", () => {
    renderRail({ className: "mine", id: "rail", "data-testid": "rail" } as Partial<Parameters<typeof TabRail>[0]>);
    const root = screen.getByTestId("rail");
    expect(root.className).toBe("koe-ui-tab-rail mine");
    expect(root.id).toBe("rail");
  });

  it("puts each item's data attributes on its button, and never lets them replace the rail's own", () => {
    const items: TabRailItem[] = [
      { id: "agent", icon: "sparkles", label: "Agent", state: "selected", data: { "data-tab": "agent", "data-panel": "primary" } },
      { id: "git", icon: "arrow.triangle.branch", label: "Git", data: { "data-tab": "git", "data-panel": undefined, "data-rail-tab": "other" } },
    ];
    render(<TabRail items={items} label="Session tabs" onSelect={vi.fn()} />);
    const agent = screen.getByRole("tab", { name: "Agent" });
    expect(agent.dataset["tab"]).toBe("agent");
    expect(agent.dataset["panel"]).toBe("primary");
    const git = screen.getByRole("tab", { name: "Git" });
    expect(git.dataset["tab"]).toBe("git");
    expect(git.hasAttribute("data-panel")).toBe(false);
    expect(git.dataset["railTab"]).toBe("git");
  });
});
