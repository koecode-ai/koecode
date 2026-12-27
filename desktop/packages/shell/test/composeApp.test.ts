/*
 * `composeApp`: every registry from the features, and a failure that names the id registered twice.
 */
import { OWN_ENGINE_ID, deviceMethod } from "@koe/koewire-client";
import type { HeldListKind } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { CompositionError, type Feature, type SlotId, type TextKey, composeApp, coreFeature, slot, viewOverride } from "../src/index";
import { feature } from "./support";

/** A title for what is never shown: a fake key of the test texts (support.tsx). */
const TITLE = "test_section" as TextKey;

const copy = deviceMethod(RpcMethods.ClipboardCopy, async () => ({}));
const openUrl = deviceMethod(RpcMethods.BrowserOpenUrl, async () => ({}));

function tab(id: "files" | "git" | "plan" | "agent"): NonNullable<Feature["tabs"]>[number] {
  return { id, icon: "folder", title: `test_${id}` as TextKey, projectTab: id === "plan", render: () => null };
}

function list(id: string): HeldListKind {
  return { id, method: RpcMethods.TaskList, keyOf: (key: string) => key, params: () => ({}) as never, fromResult: (result: unknown) => result };
}

describe("composeApp", () => {
  it("joins what two features bring to the protocol: capabilities without repeats, device_rpc only with methods", () => {
    const composition = composeApp([
      coreFeature,
      feature("project", { deviceCapabilities: ["clipboard"], deviceMethods: [copy] }),
      feature("git", { deviceCapabilities: ["open_url"], deviceMethods: [openUrl] }),
    ]);
    expect([...composition.protocol.capabilities].sort()).toEqual(["deflate", "device_rpc", "localhost_tunnel"]);
    expect(composition.protocol.deviceCapabilities).toEqual(["clipboard", "open_url"]);
    expect(composeApp([coreFeature]).protocol.capabilities).toEqual(["localhost_tunnel", "deflate"]);
  });

  it("orders tabs as the Mac's SessionTab, slots and sections by their order, steps and Help items too", () => {
    const composition = composeApp([
      feature("b", {
        tabs: [tab("plan"), tab("git")],
        slots: [slot("session.statusBar", { id: "git", order: 20, render: () => null }), slot("sidebar.footer", { id: "devices", order: 1, render: () => null })],
        settingsSections: [
          { id: "b.help", category: "help", order: 5, title: TITLE, scope: "app", render: () => null },
          { id: "b.general-late", category: "general", order: 30, title: TITLE, scope: "app", render: () => null },
        ],
        onboardingSteps: [{ id: "voice", order: 20, render: () => null }],
        helpMenu: [{ id: "licenses", order: 20, title: TITLE, run: () => {} }],
      }),
      feature("a", {
        tabs: [tab("files")],
        slots: [slot("session.statusBar", { id: "state", order: 10, render: () => null })],
        settingsSections: [{ id: "a.general", category: "general", order: 10, title: TITLE, scope: "engine", render: () => null }],
        onboardingSteps: [{ id: "pair", order: 10, render: () => null }],
        helpMenu: [{ id: "about", order: 10, title: TITLE, run: () => {} }],
        heldLists: [list("tasks")],
        notificationTargets: [{ id: "plan", open: () => true }],
      }),
    ]);
    expect(composition.tabs.map((t) => t.id)).toEqual(["files", "git", "plan"]);
    expect(composition.tab("git")?.title).toBe("test_git");
    expect(composition.tab("shell")).toBeUndefined();
    expect(composition.slot("session.statusBar").map((c) => c.id)).toEqual(["state", "git"]);
    expect(composition.slot("sidebar.footer").map((c) => c.id)).toEqual(["devices"]);
    expect(composition.slot("sidebar.top")).toEqual([]);
    expect(composition.settingsSections.map((s) => s.id)).toEqual(["a.general", "b.general-late", "b.help"]);
    expect(composition.settingsCategories).toEqual(["general", "help"]);
    expect(composition.onboardingSteps.map((s) => s.id)).toEqual(["pair", "voice"]);
    expect(composition.helpMenu.map((i) => i.id)).toEqual(["about", "licenses"]);
    expect(composition.heldLists.get("tasks")?.id).toBe("tasks");
    expect(composition.notificationTarget("plan")).toBeDefined();
    expect(composition.notificationTarget("nobody")).toBeUndefined();
  });

  it("allows the same contribution id in two different slots", () => {
    const composition = composeApp([
      feature("a", { slots: [slot("session.statusBar", { id: "git", order: 1, render: () => null }), slot("sidebar.sessionRowAccessory", { id: "git", order: 1, render: () => null })] }),
    ]);
    expect(composition.slot("sidebar.sessionRowAccessory")).toHaveLength(1);
  });

  describe("fails naming the id registered twice", () => {
    const twice: Record<string, [Omit<Feature, "id">, RegExp]> = {
      "a device method": [{ deviceMethods: [copy] }, /device method registered twice: clipboard\.copy \(features a and b\)/],
      "a tab": [{ tabs: [tab("files")] }, /tab registered twice: files \(features a and b\)/],
      "a contribution within one slot": [
        { slots: [slot("session.statusBar", { id: "git", order: 1, render: () => null })] },
        /slot contribution in session\.statusBar registered twice: git \(features a and b\)/,
      ],
      "a view override": [{ views: [viewOverride("sidebar.sessionRow", () => null)] }, /view override registered twice: sidebar\.sessionRow \(features a and b\)/],
      "a settings section": [
        { settingsSections: [{ id: "voice.model", category: "general", order: 1, title: TITLE, scope: "app", render: () => null }] },
        /settings section registered twice: voice\.model \(features a and b\)/,
      ],
      "an onboarding step": [{ onboardingSteps: [{ id: "pair", order: 1, render: () => null }] }, /onboarding step registered twice: pair \(features a and b\)/],
      "a notification target": [{ notificationTargets: [{ id: "plan", open: () => true }] }, /notification target registered twice: plan \(features a and b\)/],
      "a Help item": [{ helpMenu: [{ id: "about", order: 1, title: TITLE, run: () => {} }] }, /help menu item registered twice: about \(features a and b\)/],
      "a kind of held list": [{ heldLists: [list("tasks")] }, /held list registered twice: tasks \(features a and b\)/],
    };
    for (const [what, [parts, message]] of Object.entries(twice)) {
      it(what, () => {
        expect(() => composeApp([feature("a", parts), feature("b", parts)])).toThrow(message);
        expect(() => composeApp([feature("a", parts), feature("b", parts)])).toThrow(CompositionError);
        // Once is fine.
        expect(() => composeApp([feature("a", parts), feature("b")])).not.toThrow();
      });
    }

    it("a feature id", () => {
      expect(() => composeApp([feature("sessions"), feature("sessions")])).toThrow(/feature registered twice: sessions/);
    });

    it("the same id twice within one feature", () => {
      expect(() => composeApp([feature("a", { tabs: [tab("git"), tab("git")] })])).toThrow(/tab registered twice: git \(features a and a\)/);
    });
  });

  it("rejects a slot, a view, a tab or a category that does not exist", () => {
    const bad = { slot: "sidebar.nowhere" as SlotId, id: "x", order: 1, render: () => null };
    expect(() => composeApp([feature("a", { slots: [bad] })])).toThrow(/unknown slot: sidebar\.nowhere \(feature a\)/);
    expect(() => composeApp([feature("a", { views: [{ view: "nope" as never, render: () => null }] })])).toThrow(/unknown view: nope/);
    expect(() => composeApp([feature("a", { tabs: [{ ...tab("git"), id: "runs" as never }] })])).toThrow(/unknown tab: runs/);
    expect(() =>
      composeApp([feature("a", { settingsSections: [{ id: "s", category: "billing" as never, order: 1, title: TITLE, scope: "app", render: () => null }] })]),
    ).toThrow(/unknown settings category: billing/);
  });

  it("the core feature: loopback tunnels and compressed replies", () => {
    expect(coreFeature.id).toBe("core");
    expect(coreFeature.capabilities).toEqual(["localhost_tunnel", "deflate"]);
    expect(OWN_ENGINE_ID).toBe("own");
  });
});
