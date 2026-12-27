/*
 * The panels' shortcuts in the window: the one table of commands (`PANEL_COMMANDS`) runs from the keyboard with the
 * focus anywhere, a terminal included, and only a shortcut gives the keyboard to the panel it leaves
 * focused: `document.activeElement` ends inside that leaf.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { refKey, sessionRef } from "@koe/state";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Feature, MemoryFiles, type SessionTabId, type TabContribution, type TextKey, panelLeaves, registerOverlay } from "../src/index";
import { type Mounted, SHARED, all, feature, mount, one } from "./support";

afterEach(() => cleanup());

const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);

/** A tab; with `terminal`, its view is a terminal's, with the text input the keyboard goes to. */
function testTab(id: SessionTabId, terminal = false): TabContribution {
  return {
    id,
    icon: "folder",
    title: "test_files" as TextKey,
    projectTab: false,
    render: () =>
      terminal ? (
        <div className="koe-terminal" data-content={id}>
          <textarea aria-label={id} />
        </div>
      ) : (
        <p data-content={id}>{id}</p>
      ),
  };
}
const tabsFeature = (): Feature => feature("test-tabs", { tabs: [testTab("files"), testTab("shell", true), testTab("git")] });

/** A saved layout of panels side by side, the focus on the leaf `focus` (1 is the first). */
function savedFiles(tabs: readonly SessionTabId[], focus = 1): MemoryFiles {
  const leaves = tabs.map((tab, index) => ({ type: "leaf", id: index + 1, tabs: [tab], active: tab }));
  const root = leaves.length === 1 ? leaves[0] : { type: "split", axis: "horizontal", children: leaves, sizes: leaves.map(() => 1 / leaves.length) };
  return new MemoryFiles({ "store/shell.json": JSON.stringify({ selected: refKey(OWN_MAIN), layouts: { [refKey(OWN_MAIN)]: { version: 1, root, focus } } }) });
}

const open = (tabs: readonly SessionTabId[], focus = 1): Promise<Mounted> => mount({ features: [tabsFeature()], files: savedFiles(tabs, focus) });
const panels = (m: Mounted): (string | undefined)[] => all(m.container, '.koe-panel').map((panel) => panel.dataset["tab"]);
const focusedTab = (m: Mounted): SessionTabId | undefined => {
  const layout = m.app.navigation.layout(OWN_MAIN);
  return layout === undefined ? undefined : panelLeaves(layout).find((leaf) => leaf.id === layout.focus)?.active;
};
const panelOf = (m: Mounted, tab: SessionTabId): HTMLElement => one(m.container, `.koe-panel[data-tab="${tab}"]`);

/** Sends `key` with Ctrl+Alt (and Shift) from `target`; whether something took it (its default prevented). */
function press(target: Element, key: string, o: { shift?: boolean; repeat?: boolean } = {}): boolean {
  let taken = false;
  act(() => {
    taken = !fireEvent.keyDown(target, { key, ctrlKey: true, altKey: true, shiftKey: o.shift === true, repeat: o.repeat === true });
  });
  return taken;
}

/** Counts the navigation's changes. */
function changes(m: Mounted): () => number {
  let count = 0;
  const stop = m.app.navigation.state.subscribe(() => void count++);
  return () => {
    stop();
    return count;
  };
}

describe("the panels' shortcuts", () => {
  it("move the focus to the panel on the right, and give that panel's view the keyboard", async () => {
    const m = await open(["agent", "git"]);
    expect(focusedTab(m)).toBe("agent");
    expect(press(document.body, "ArrowRight")).toBe(true);
    expect(focusedTab(m)).toBe("git");
    // Git's view has no text input: its panel takes the keyboard, so Tab goes on into the view.
    expect(panelOf(m, "git").contains(document.activeElement)).toBe(true);
    expect(panelOf(m, "git").dataset["focused"]).toBe("");
    press(document.body, "ArrowLeft");
    expect(focusedTab(m)).toBe("agent");
    expect(panelOf(m, "agent").contains(document.activeElement)).toBe(true);
  });

  it("run with the keyboard inside a terminal, which does not get the keys, and give the new panel's terminal the keyboard", async () => {
    const m = await open(["shell", "files", "agent"], 1);
    const terminal = one(m.container, '.koe-terminal[data-content="shell"] textarea');
    terminal.focus();
    const reached: string[] = [];
    terminal.addEventListener("keydown", (event) => reached.push(event.key));
    expect(press(terminal, "ArrowRight")).toBe(true);
    expect(focusedTab(m)).toBe("files");
    expect(reached).toEqual([]);
    expect(panelOf(m, "files").contains(document.activeElement)).toBe(true);
    // Back to the shell: the keyboard goes to its terminal's input.
    press(document.activeElement as HTMLElement, "ArrowLeft");
    expect(focusedTab(m)).toBe("shell");
    expect(document.activeElement).toBe(terminal);
    // «Cerrar panel» from inside the terminal: its panel closes and the keyboard goes to the panel that takes its room.
    expect(press(terminal, "w")).toBe(true);
    expect(panels(m)).toEqual(["files", "agent"]);
    expect(focusedTab(m)).toBe("files");
    expect(panelOf(m, "files").contains(document.activeElement)).toBe(true);
  });

  it("split the focused panel with the first rail tab off screen, in the rail's order, and close it again", async () => {
    const m = await open(["agent"]);
    const rail = all(m.container, '[role="tab"]').map((tab) => tab.dataset["tab"]);
    expect(rail).toEqual(["agent", "files", "shell", "git"]);
    press(document.body, "ArrowRight", { shift: true });
    expect(panels(m)).toEqual(["agent", "files"]);
    expect(focusedTab(m)).toBe("files");
    expect(panelOf(m, "files").contains(document.activeElement)).toBe(true);
    // Below Files: the shell, the next one off screen; its terminal gets the keyboard.
    press(document.body, "ArrowDown", { shift: true });
    expect(panels(m)).toEqual(["agent", "files", "shell"]);
    expect(one(m.container, ".koe-panels > .koe-split").dataset["axis"]).toBe("horizontal");
    expect(focusedTab(m)).toBe("shell");
    expect(document.activeElement).toBe(one(m.container, '.koe-terminal[data-content="shell"] textarea'));
    // A held key splits once.
    press(document.body, "ArrowRight", { shift: true });
    expect(panels(m)).toEqual(["agent", "files", "shell", "git"]);
    // No tab is left off screen: the split is disabled and takes the key, with nothing changed.
    const count = changes(m);
    expect(press(document.body, "ArrowDown", { shift: true })).toBe(true);
    expect(count()).toBe(0);
    press(document.body, "w");
    press(document.body, "w");
    press(document.body, "w");
    expect(panels(m)).toHaveLength(1);
    // The last panel never closes.
    const none = changes(m);
    expect(press(document.body, "w")).toBe(true);
    expect(press(document.body, "ArrowRight")).toBe(true);
    expect(none()).toBe(0);
  });

  it("act once for a held split or close, and keep moving the focus while an arrow is held", async () => {
    const m = await open(["agent", "files", "git"]);
    press(document.body, "ArrowRight", { repeat: true });
    press(document.body, "ArrowRight", { repeat: true });
    expect(focusedTab(m)).toBe("git");
    press(document.body, "w", { repeat: true });
    expect(panels(m)).toEqual(["agent", "files", "git"]);
  });

  it("do nothing while a dialog covers the window, and leave the keys to it", async () => {
    const m = await open(["agent", "git"]);
    let handle: ReturnType<typeof registerOverlay> | undefined;
    act(() => {
      handle = registerOverlay("window");
    });
    expect(press(document.body, "ArrowRight")).toBe(false);
    expect(focusedTab(m)).toBe("agent");
    act(() => handle?.close());
    press(document.body, "ArrowRight");
    expect(focusedTab(m)).toBe("git");
  });

  it("are not Ctrl+Alt with another key, nor the arrows with Ctrl alone", async () => {
    const m = await open(["agent", "git"]);
    let taken = true;
    act(() => {
      taken = !fireEvent.keyDown(document.body, { key: "ArrowRight", ctrlKey: true });
    });
    expect(taken).toBe(false);
    expect(press(document.body, "1")).toBe(false);
    expect(focusedTab(m)).toBe("agent");
  });
});
