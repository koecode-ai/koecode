/*
 * What the sessions feature puts in the empty home: «Create your first project», the main way in, whose button and
 * card open the new project form (painted by the card while the sidebar is collapsed, never twice); and «Or just ask
 * Koe», which opens the foot engine's Koe, made first when it has none, with the example already in its chat's field.
 * Over the app's window with two fake engines and the Koe double of `src/testing/`.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { AppProvider, HomeView } from "../../shell/src/index";
import { type Mounted, mount, twoEngines } from "../../shell/test/support";
import { chatDrafts, newProjectForm, sessionsFeature } from "../src/index";
import { koeSession } from "../src/testing";
import { OWN_KOE, addKoe, installKoe } from "./koeRig";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const es = createTexts("es").t;

/** The window over two engines, the own one with its Koe, unless `koe` is false. */
async function rig(o: { koe?: boolean } = {}): Promise<Mounted> {
  const engines = await twoEngines();
  const own = installKoe(engines.own, { newKoeId: OWN_KOE });
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  if (o.koe !== false) await addKoe(m, own, koeSession(OWN_KOE));
  return m;
}

/** The empty home painted beside the window, over the same app. */
function home(m: Mounted) {
  return render(
    <AppProvider app={m.app}>
      <HomeView />
    </AppProvider>,
  );
}

const forms = (): number => document.body.querySelectorAll(".koe-new-project").length;

describe("HomeTest: «Create your first project»", () => {
  it("is the main way in: its drawing, its title and line, and «Nuevo proyecto…» filled in the accent", async () => {
    const m = await rig();
    const view = home(m);
    const card = view.getByRole("group", { name: es("home_project_title") });
    expect(card.dataset["card"]).toBe("project");
    expect(card.dataset["main"]).toBe("true");
    expect(card.querySelector(".koe-home-card-line")?.textContent).toBe(es("home_project_text"));
    const button = within(card).getByRole("button", { name: es("new_project_ellipsis") });
    expect(button.getAttribute("data-variant")).toBe("primary");
    // The first card of the home.
    expect(view.container.querySelector(".koe-home-card")).toBe(card);
  });

  it("opens the new project form from its button and from the card, once, with the sidebar shown or collapsed", async () => {
    const m = await rig();
    const view = home(m);
    expect(forms()).toBe(0);
    fireEvent.click(view.getByRole("button", { name: es("new_project_ellipsis") }));
    await m.settle();
    expect(newProjectForm(m.app.client).state.value).toEqual({});
    expect(forms()).toBe(1);
    act(() => newProjectForm(m.app.client).hide());
    await m.settle();

    // Collapsed, the sidebar's header and the form it paints are gone: the card paints it.
    act(() => m.app.navigation.setSidebarCollapsed(true));
    await m.settle();
    fireEvent.click(view.container.querySelector('[data-card="project"] .koe-home-card-art')!);
    await m.settle();
    expect(forms()).toBe(1);
  });
});

describe("HomeTest: «Or just ask Koe»", () => {
  const tip = (view: ReturnType<typeof home>): HTMLElement | null => view.container.querySelector<HTMLElement>('[data-action="ask-koe"]');

  it("says it with the example in the app's quotes, under the cards", async () => {
    const m = await rig();
    const view = home(m);
    const button = tip(view)!;
    expect(button.closest('.koe-slot[data-slot="window.homeFoot"]')).not.toBeNull();
    expect(button.textContent).toBe(`${es("home_ask_koe_lead")} «${es("home_ask_koe_request")}»`);
    expect(button.querySelector(".koe-fox")).not.toBeNull();
  });

  it("opens the foot engine's Koe with the example in its chat's field, without starting it", async () => {
    const m = await rig();
    const view = home(m);
    fireEvent.click(tip(view)!);
    await m.settle();
    const koe = sessionRef(OWN_ENGINE_ID, OWN_KOE);
    expect(m.app.navigation.state.value.selected).toEqual(koe);
    expect(chatDrafts(m.app.dispatcher).draft(koe)).toBe(es("home_ask_koe_request"));
    expect(m.engines.own.host.callsOf(RpcMethods.KoeEnsure)).toEqual([]);
    expect(m.engines.own.host.callsOf(RpcMethods.SessionStart)).toEqual([]);
  });

  it("keeps what the user had written in Koe's field instead of the example", async () => {
    const m = await rig();
    const view = home(m);
    const koe = sessionRef(OWN_ENGINE_ID, OWN_KOE);
    chatDrafts(m.app.dispatcher).setDraft(koe, "Mi borrador");
    fireEvent.click(tip(view)!);
    await m.settle();
    expect(m.app.navigation.state.value.selected).toEqual(koe);
    expect(chatDrafts(m.app.dispatcher).draft(koe)).toBe("Mi borrador");
  });

  it("makes Koe first when the engine has none (`koe.ensure`), then opens it the same way", async () => {
    const m = await rig({ koe: false });
    const view = home(m);
    fireEvent.click(tip(view)!);
    await m.settle();
    expect(m.engines.own.host.callsOf(RpcMethods.KoeEnsure)).toHaveLength(1);
    const koe = sessionRef(OWN_ENGINE_ID, OWN_KOE);
    expect(m.app.navigation.state.value.selected).toEqual(koe);
    expect(chatDrafts(m.app.dispatcher).draft(koe)).toBe(es("home_ask_koe_request"));
  });

  it("is not there while the engine is not connected", async () => {
    const m = await rig();
    act(() => m.engines.own.link.drop());
    await m.settle();
    expect(tip(home(m))).toBeNull();
  });
});
