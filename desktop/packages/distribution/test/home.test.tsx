/*
 * What the guide gives the empty home: the voice card, «Talk to your agents», with the voice button drawn in its line
 * and named for screen readers, whose button opens the guide on «Talking to the agent»; and under the cards the guide's
 * links, the guide on its first page and «What Koe can do» on Koe's.
 */
import { AppProvider, HomeView } from "@koe/shell";
import { settle } from "@koe/testing";
import { TextsProvider } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, mount } from "../../shell/test/support";
import { DistributionDialogs, GUIDE_KOE, GUIDE_QUICKSTART, GUIDE_VOICE, distributionFeature, selectGuidePage, showDialog } from "../src/index";

afterEach(() => {
  cleanup();
  showDialog(null);
  selectGuidePage("quickstart");
});

/** The empty home beside the window, and the guide's dialog in its own root, as the app mounts it. */
async function home(): Promise<{ m: Mounted; view: HTMLElement }> {
  const m = await mount({ features: [distributionFeature] });
  const view = render(
    <AppProvider app={m.app}>
      <HomeView />
    </AppProvider>,
  ).container;
  render(
    <TextsProvider texts={m.app.texts}>
      <DistributionDialogs />
    </TextsProvider>,
  );
  await act(async () => settle());
  return { m, view };
}

/** The page the guide shows, once it is open. */
const shown = (): string | undefined => document.body.querySelector<HTMLElement>('[data-dialog="guide"] [data-guide-shown]')?.dataset["guideShown"];

async function press(element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await act(async () => settle());
}

describe("the empty home's voice card", () => {
  it("says where the voice button is, drawing it in the line with its name, and «Cómo funciona la voz» opens the guide on voice", async () => {
    const { m, view } = await home();
    const t = m.app.texts.t;
    const card = within(view).getByRole("group", { name: t("home_voice_title") });
    expect(card.dataset["card"]).toBe("voice");
    const line = card.querySelector<HTMLElement>(".koe-home-card-line")!;
    const [before, after] = t("home_voice_text", "{0}").split("{0}");
    expect(line.textContent).toBe(`${before}${after}`);
    expect(within(line).getByRole("img", { name: t("home_voice_button") })).toBeTruthy();
    expect(GUIDE_VOICE).toBe("voice");
    await press(within(card).getByRole("button", { name: t("home_voice_action") }));
    expect(shown()).toBe(GUIDE_VOICE);
  });
});

describe("the empty home's guide links", () => {
  it("open the guide on its first page and on Koe's", async () => {
    const { m, view } = await home();
    const t = m.app.texts.t;
    const links = within(view).getByRole("navigation", { name: t("guide_title") });
    expect(links.closest('.koe-slot[data-slot="window.homeFoot"]')).not.toBeNull();
    selectGuidePage(GUIDE_VOICE);
    await press(within(links).getByRole("button", { name: t("guide_title") }));
    expect(shown()).toBe(GUIDE_QUICKSTART);
    act(() => showDialog(null));
    await press(within(links).getByRole("button", { name: t("home_koe_link") }));
    expect(shown()).toBe(GUIDE_KOE);
  });
});
