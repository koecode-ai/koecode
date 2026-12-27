/*
 * The empty home (window/Home.tsx): Koe waving, the title and the line, the cards and the foot the features put in it,
 * in their order; a card's names for the keyboard and screen readers and its press; the drawings, every one of
 * assets/home, at 1:1; and the window's centre showing it once the engines said there is no session.
 */
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { readFileSync, readdirSync } from "node:fs";
import { resolve } from "node:path";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AppProvider, HOME_ART, HOME_ART_SIZE, HomeArt, HomeCard, HomeTextSymbol, HomeView, slot } from "../src/index";
import { type Mounted, feature, mount, twoEngines } from "./support";

afterEach(() => cleanup());

function paint(m: Mounted, node: React.ReactNode) {
  return render(<AppProvider app={m.app}>{node}</AppProvider>);
}

describe("the empty home", () => {
  it("greets with Koe waving, the title and the line, then the features' cards in their order and the foot", async () => {
    const card = (id: string) => () => <HomeCard id={id} art="voice" title={`Card ${id}`} text="A line." action={{ label: "Go", icon: "plus", onClick: () => {} }} />;
    const mounted = await mount({
      features: [
        feature("home-test", {
          slots: [
            slot("window.homeCards", { id: "second", order: 20, render: card("second") }),
            slot("window.homeCards", { id: "first", order: 10, render: card("first") }),
            slot("window.homeFoot", { id: "foot", order: 10, render: () => <p className="foot">Under the cards</p> }),
          ],
        }),
      ],
    });
    const view = paint(mounted, <HomeView />);
    const home = view.container.querySelector<HTMLElement>('.koe-home[data-view="home"]')!;
    // The fox that waves, with its paws, in the wider box of its wave.
    expect(home.querySelector(".koe-fox")?.getAttribute("viewBox")).toBe("-6 0 28 17");
    expect(home.querySelector("h1")?.textContent).toBe("Empecemos");
    expect(home.querySelector(".koe-home-lede")?.textContent).toBe("Tus agentes de código, con tu voz. Elige por dónde empezar.");
    expect([...home.querySelectorAll(".koe-home-card")].map((element) => element.getAttribute("data-card"))).toEqual(["first", "second"]);
    // The foot comes after the cards.
    const foot = home.querySelector('.koe-slot[data-slot="window.homeFoot"]')!;
    expect(home.querySelector('.koe-slot[data-slot="window.homeCards"]')!.compareDocumentPosition(foot) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(foot.textContent).toBe("Under the cards");
  });

  it("is the window's centre once the engines said there is no session, Koe's own not counting", async () => {
    const engines = await twoEngines({ connectRemote: false });
    await act(async () => engines.own.link.drop());
    for (const each of [engines.own, engines.remote]) {
      each.host.projects = [];
      each.host.sessions = [];
    }
    await act(async () => {
      engines.own.link.connect();
      engines.remote.link.connect({ transport: "tcp" });
    });
    const mounted = await mount({ engines });
    await mounted.settle();
    expect(mounted.container.querySelector('.koe-session[data-empty="home"] .koe-home h1')?.textContent).toBe("Empecemos");
  });
});

describe("a card of the empty home", () => {
  function card(onClick = vi.fn(), extra: Partial<Parameters<typeof HomeCard>[0]> = {}) {
    return (
      <HomeCard id="phone" art="phone" title="Pair your phone" text="Carry on from your phone." action={{ label: "Show QR code", icon: "qrcode", onClick }} {...extra}>
        <div className="elsewhere">
          <span>painted after it</span>
        </div>
      </HomeCard>
    );
  }

  it("is a group named by its title; its button, its one stop, is named by its label and described by the card", async () => {
    const mounted = await mount();
    const view = paint(mounted, card());
    const group = view.getByRole("group", { name: "Pair your phone" });
    const button = within(group).getByRole("button", { name: "Show QR code" });
    expect(button.getAttribute("data-action")).toBe("home-phone");
    const described = button
      .getAttribute("aria-describedby")!
      .split(" ")
      .map((id) => view.container.ownerDocument.getElementById(id)?.textContent);
    expect(described).toEqual(["Pair your phone", "Carry on from your phone."]);
    // Nothing else of the card takes the focus.
    expect(group.querySelectorAll("[tabindex], a, input, button")).toHaveLength(1);
  });

  it("runs its action from its button, and from a press anywhere on it, once; never from what it paints after it", async () => {
    const mounted = await mount();
    const onClick = vi.fn();
    const view = paint(mounted, card(onClick));
    fireEvent.click(view.getByRole("button", { name: "Show QR code" }));
    expect(onClick).toHaveBeenCalledTimes(1);
    fireEvent.click(view.container.querySelector(".koe-home-card-line")!);
    fireEvent.click(view.container.querySelector(".koe-home-card-art")!);
    expect(onClick).toHaveBeenCalledTimes(3);
    const after = view.container.querySelector(".elsewhere")!;
    expect(view.container.querySelector(".koe-home-card")!.contains(after)).toBe(false);
    fireEvent.click(after);
    expect(onClick).toHaveBeenCalledTimes(3);
  });

  it("marks the main way in, and a done one with the green mark before its title", async () => {
    const mounted = await mount();
    const view = paint(mounted, card(vi.fn(), { main: true, done: true, action: { label: "Pair another device", icon: "qrcode", onClick: () => {}, primary: true } }));
    const element = view.container.querySelector<HTMLElement>(".koe-home-card")!;
    expect(element.dataset["main"]).toBe("true");
    expect(element.querySelector(".koe-home-card-title .koe-home-card-done")).not.toBeNull();
    expect(element.querySelector(".koe-ui-button")?.getAttribute("data-variant")).toBe("primary");
  });

  it("cuts short only the name in its title, keeping whole what comes around it, and is named by the whole title", async () => {
    const mounted = await mount();
    const view = paint(mounted, card(vi.fn(), { title: "Sam's phone and 2 more", titleName: "Sam's phone" }));
    const title = view.container.querySelector(".koe-home-card-title")!;
    expect(title.querySelector(".koe-home-card-title-name")?.textContent).toBe("Sam's phone");
    expect([...title.querySelectorAll("[data-name] > span")].map((part) => part.textContent)).toEqual(["Sam's phone", "\u00a0and 2 more"]);
    expect(view.getByRole("group", { name: "Sam's phone and 2 more" })).toBeDefined();
    cleanup();
    // Without a name, or one not in it, the whole title is the one part.
    const plain = paint(mounted, card(vi.fn(), { titleName: "elsewhere" })).container.querySelector(".koe-home-card-title")!;
    expect(plain.querySelector(".koe-home-card-title-name")).toBeNull();
    expect(plain.textContent).toBe("Pair your phone");
  });

  it("draws a button in a line of its text, named for screen readers", async () => {
    const mounted = await mount();
    const view = paint(mounted, <HomeTextSymbol icon="waveform" label="the voice button" />);
    expect(view.getByRole("img", { name: "the voice button" }).querySelector("svg")).not.toBeNull();
  });
});

describe("the drawings of the empty home", () => {
  it("are every file of assets/home, the one source, none missing and none left over", () => {
    const source = readdirSync(resolve(import.meta.dirname, "../../../../assets/home"))
      .filter((file) => file.endsWith(".svg"))
      .sort();
    const used = Object.entries(HOME_ART)
      .flatMap(([name, sizes]) => Object.entries(sizes).flatMap(([size, themes]) => Object.keys(themes).map((theme) => `${name}${size === "compact" ? "-compact" : ""}-${theme}.svg`)))
      .sort();
    expect(used).toEqual(source);
    // Each its own file (Vite gives a small one inline, as a data URL).
    const urls = Object.values(HOME_ART).flatMap((sizes) => Object.values(sizes).flatMap((themes) => Object.values(themes)));
    expect(new Set(urls).size).toBe(source.length);
  });

  it("shows both sizes and both appearances at 1:1, decorative, for the style sheet to choose", () => {
    const view = render(<HomeArt name="project" />);
    const art = view.container.querySelector(".koe-home-art")!;
    expect(art.getAttribute("aria-hidden")).toBe("true");
    const images = [...art.querySelectorAll<HTMLElement>(".koe-home-art-image")];
    expect(images.map((image) => image.dataset["size"])).toEqual(["full", "compact"]);
    for (const image of images) {
      const size = HOME_ART_SIZE[image.dataset["size"] as "full" | "compact"];
      const imgs = [...image.querySelectorAll("img")];
      expect(imgs.map((img) => img.className)).toEqual(["koe-icon-image koe-icon-light", "koe-icon-image koe-icon-dark"]);
      for (const img of imgs) expect([img.getAttribute("width"), img.getAttribute("height"), img.getAttribute("alt")]).toEqual([String(size.width), String(size.height), ""]);
    }
    expect(HOME_ART_SIZE).toEqual({ full: { width: 240, height: 128 }, compact: { width: 120, height: 64 } });
  });
});

describe("the empty home's layout", () => {
  const css = readFileSync(resolve(import.meta.dirname, "../src/window/Home.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  const rules = (selector: string) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter(([, at]) => at!.trim() === selector).map(([, , body]) => body!);

  it("gives the cards one column each, as many as show, so a feature that shows none leaves no empty column", () => {
    const [wide, narrow] = rules('.koe-slot[data-slot="window.homeCards"]');
    expect(wide).toContain("grid-auto-flow: column");
    expect(wide).toContain("grid-auto-columns: 1fr");
    expect(wide).not.toContain("grid-template-columns");
    // In a narrow page, one card per row.
    expect(narrow).toContain("grid-auto-flow: row");
    expect(narrow).toContain("grid-template-columns: 1fr");
  });
});
