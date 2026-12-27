/*
 * The KoeCode guide and What's new: the guide the build generates from its one source (assets/guide, target
 * `desktop`, module `virtual:koe-guide`) is the one the app packages, written for the desktop; the guide dialog and its «?», the Help menu's items with the guide's shortcut, and when the release notes
 * show (once after an update, at most three versions, never on a fresh install; Help › What's new the current or
 * latest).
 */
import { type FeatureStore, GUIDE_TARGET_ID, SETTINGS_CATEGORY_GUIDE_PAGES, type StoredValue, composeApp, coreFeature } from "@koe/shell";
import { settle } from "@koe/testing";
import { type Language, TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import {
  DistributionDialogs,
  GUIDE_KOE,
  GUIDE_LANGUAGES,
  GUIDE_PAGES,
  GUIDE_QUICKSTART,
  GUIDE_VOICE,
  MAX_RELEASES_SHOWN,
  UpdateFlow,
  Updates,
  type UpdatesStatus,
  WHATS_NEW_RELEASES,
  WHATS_NEW_SEEN_KEY,
  type WhatsNewRelease,
  compareVersions,
  distributionDialog,
  distributionFeature,
  guideEntry,
  guideIllustration,
  guidePageBody,
  guideSections,
  guideShortcut,
  latestRelease,
  presentLatest,
  presentWhatsNewAtLaunch,
  releasesOf,
  releasesToShow,
  selectGuidePage,
  showDialog,
  whatsNewShown,
} from "../src/index";
import { generateGuide } from "../vite/guide";

afterEach(() => {
  cleanup();
  showDialog(null);
  selectGuidePage("quickstart");
});

function memoryStore(): FeatureStore & { values: Map<string, StoredValue> } {
  const values = new Map<string, StoredValue>();
  return {
    values,
    get: <T extends StoredValue>(key: string) => values.get(key) as T | undefined,
    set: (key, value) => void values.set(key, value),
    delete: (key) => void values.delete(key),
  };
}

function texts(language: Language) {
  return createTexts(language);
}

async function showDialogs(language: Language = "es"): Promise<HTMLElement> {
  const { container } = render(
    <TextsProvider texts={texts(language)}>
      <DistributionDialogs />
    </TextsProvider>,
  );
  await act(async () => {
    await settle();
  });
  return container.ownerDocument.body;
}

/** Notes for versions, newest first, as the bundled ones. */
function notes(...versions: string[]): WhatsNewRelease[] {
  return releasesOf(Object.fromEntries(versions.flatMap((v) => [[`../whatsnew/whatsnew-${v}.en.md`, `# KoeCode ${v}`], [`../whatsnew/whatsnew-${v}.es.md`, `# KoeCode ${v} (es)`]])));
}

// ------------------------------------------------------------------------------------------- the pages

/** The pages with a body: every page but «Novedades», which the app builds from its release notes. */
const BODY_PAGES = GUIDE_PAGES.filter((page) => guideEntry(page, "en")?.hasBody !== false);

describe("the guide's pages", () => {
  it("packages exactly the pages of the generated index, in every language, and the index's sections", () => {
    const generated = generateGuide();
    const index = generated.index as { target: string; languages: string[]; sections: { id: string; pages: { id: string; body?: boolean }[] }[] };
    expect(index.target).toBe("desktop");
    expect(GUIDE_LANGUAGES).toEqual(["en", "es"]);
    expect(guideSections("en").map((section) => section.id)).toEqual(index.sections.map((section) => section.id));
    expect(GUIDE_PAGES).toEqual(index.sections.flatMap((section) => section.pages.map((page) => page.id)));
    // A packaged page that is not in the index, or a page of the index without its file, fails here.
    const expected = BODY_PAGES.flatMap((page) => GUIDE_LANGUAGES.map((language) => `${page}.${language}`)).sort();
    expect(Object.keys(generated.pages).sort()).toEqual(expected);
    for (const key of expected) {
      const [page, language] = key.split(".") as [string, string];
      expect(guidePageBody(page, language), key).toBe(generated.pages[key]);
    }
    // «Novedades» is the release notes, not a page.
    expect(guideEntry("whats-new", "es")?.hasBody).toBe(false);
    expect(guidePageBody("whats-new", "es")).toBeNull();
  });

  it("titles every section and page in en and es, from the index, with a desktop icon for each page's symbol", () => {
    for (const language of ["en", "es"]) {
      for (const section of guideSections(language)) {
        expect(section.title, `${language}: ${section.id}`).not.toBe("");
        for (const page of section.pages) {
          expect(page.title, `${language}: ${page.id}`).not.toBe("");
          expect(page.symbol, `${language}: ${page.id}`).toBeDefined();
        }
      }
    }
    expect(guideEntry("devices", "en")?.title).not.toMatch(/iPad|iPhone|Watch|Mac\b/);
    expect(guideEntry("devices", "es")?.title).not.toMatch(/iPad|iPhone|Watch|Mac\b/);
    // Another language reads the English titles and pages.
    expect(guideEntry("voice", "fr")?.title).toBe(guideEntry("voice", "en")?.title);
    expect(guidePageBody("voice", "fr")).toBe(guidePageBody("voice", "en"));
  });

  it("has every page the app's code and Settings link to", () => {
    for (const page of [GUIDE_QUICKSTART, GUIDE_VOICE, GUIDE_KOE, ...Object.values(SETTINGS_CATEGORY_GUIDE_PAGES)]) {
      expect(GUIDE_PAGES, page).toContain(page);
    }
  });

  it("every page has a body in en and es, bundled with the app", () => {
    for (const page of BODY_PAGES) {
      for (const language of ["en", "es"]) {
        const body = guidePageBody(page, language);
        expect(body, `${page}.${language}`).not.toBeNull();
        expect(body!.trim().length, `${page}.${language}`).toBeGreaterThan(200);
      }
      expect(guidePageBody(page, "es")).not.toBe(guidePageBody(page, "en"));
    }
  });

  it("is written for the desktop: no Finder, no «your Mac», no Mac-only features or keys, no other platform's blocks", () => {
    const macOnly = [/Finder/, /\byour Mac\b/i, /\btu Mac\b/i, /Apple Watch/, /\bMetal\b/, /⌘/, /\biPad\b/, /sf:/, /Sparkle/, /App Store/, /^:::/m];
    for (const page of BODY_PAGES) {
      for (const language of ["en", "es"]) {
        const body = guidePageBody(page, language) ?? "";
        for (const word of macOnly) expect(body, `${page}.${language} ${word}`).not.toMatch(word);
      }
    }
  });

  it("lists the desktop's real shortcuts, with Ctrl", () => {
    for (const language of ["en", "es"]) {
      const body = guidePageBody("shortcuts", language) ?? "";
      for (const keys of ["Ctrl+Tab", "Ctrl+Shift+Tab", "Ctrl+Shift+A", "Ctrl+Shift+W", "Ctrl+,", "Ctrl+Q", "F1"]) {
        expect(body, `${language}: ${keys}`).toContain(keys);
      }
    }
  });
});

// ------------------------------------------------------------------------------------------- the guide

describe("the guide", () => {
  it("opens from Help › Guía de KoeCode with its sections and pages, and shows a page when picked (es)", async () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const guide = composition.helpMenu.find((item) => item.id === "distribution.guide")!;
    const body = await showDialogs("es");
    act(() => guide.run({} as never));
    expect(distributionDialog.value).toBe("guide");
    const dialog = body.querySelector("[data-dialog=guide]")!;
    expect(dialog.textContent).toContain("Guía de KoeCode");
    const sections = [...dialog.querySelectorAll("[data-guide-section]")].map((s) => s.textContent);
    expect(sections).toEqual(guideSections("es").map((section) => section.title));
    expect(sections).toContain("Novedades");
    expect(dialog.querySelectorAll("[data-guide-page]")).toHaveLength(GUIDE_PAGES.length);
    expect(dialog.querySelector("[data-guide-shown]")?.getAttribute("data-guide-shown")).toBe("quickstart");

    act(() => fireEvent.click(dialog.querySelector("[data-guide-page=shortcuts]")!));
    const page = dialog.querySelector("[data-guide-shown]")!;
    expect(page.getAttribute("data-guide-shown")).toBe("shortcuts");
    expect(page.textContent).toContain("Ctrl+Shift+A");
    expect(dialog.querySelector("[data-guide-page=shortcuts]")?.getAttribute("aria-current")).toBe("page");

    // Each page of the index with its symbol, as the sidebar's rows (452ba6a6).
    expect([...dialog.querySelectorAll("[data-guide-page]")].map((row) => row.querySelector("[data-icon]")?.getAttribute("data-icon"))).toEqual(guideSections("es").flatMap((section) => section.pages.map((entry) => entry.symbol)));
    // The page under the Mac's illustration, its light and its dark drawing.
    const art = [...page.querySelectorAll<HTMLImageElement>(".koe-distribution-guide-art img")].map((img) => img.getAttribute("src"));
    expect(art).toHaveLength(2);
    expect(art[0]).toMatch(/guide-shortcuts-light\.svg/);
    expect(art[1]).toMatch(/guide-shortcuts-dark\.svg/);

    // «Novedades» shows the release notes, with no illustration.
    act(() => fireEvent.click(dialog.querySelector("[data-guide-page=whats-new]")!));
    expect(dialog.querySelectorAll("[data-release]").length).toBe(WHATS_NEW_RELEASES.length);
    expect(dialog.querySelectorAll(".koe-distribution-guide-art")).toHaveLength(0);
  });

  it("takes an illustration for every page the Mac draws one for", () => {
    const drawn = GUIDE_PAGES.filter((page) => guideIllustration(page) !== undefined);
    // The Mac draws none for agents, how a plan builds, engines, engine installation, the Settings pages and «Novedades».
    expect(GUIDE_PAGES.filter((page) => !drawn.includes(page))).toEqual([
      "agents", "plan-builds", "engines", "install-engine",
      "general", "account", "conversation", "notifications", "help", "whats-new",
    ]);
  });

  it("opens on a page from the project screens' «?» (the guide target), and only for a page it has", async () => {
    const target = composeApp([coreFeature, distributionFeature]).notificationTarget(GUIDE_TARGET_ID)!;
    expect(target.exists?.("mcp", {} as never)).toBe(true);
    expect(target.exists?.("nowhere", {} as never)).toBe(false);
    expect(target.open("nowhere", {} as never)).toBe(false);
    const body = await showDialogs("es");
    act(() => void target.open("mcp", {} as never));
    expect(distributionDialog.value).toBe("guide");
    const page = body.querySelector("[data-dialog=guide] [data-guide-shown]")!;
    expect(page.getAttribute("data-guide-shown")).toBe("mcp");
    expect(page.textContent).toContain("De este proyecto");
  });

  it("reads in English with the app in English", async () => {
    const body = await showDialogs("en");
    act(() => showDialog("guide"));
    const dialog = body.querySelector("[data-dialog=guide]")!;
    expect(dialog.textContent).toContain("KoeCode Guide");
    expect(dialog.querySelector("[data-guide-section=start]")?.textContent).toBe("Getting started");
  });

  it("puts a «?» at the foot of the session's rail", () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    expect(composition.slot("session.railFooter")?.map((slot) => slot.id)).toEqual(["guide"]);
  });

  it("F1 opens it on Linux and Windows, ⌘? on macOS", () => {
    expect(guideShortcut("linux")).toEqual({ accelerator: "F1", shortcut: { key: "f1", ctrl: false, meta: false, shift: false } });
    expect(guideShortcut("windows").accelerator).toBe("F1");
    expect(guideShortcut("macos").accelerator).toBe("Cmd+Shift+/");
  });
});

// ------------------------------------------------------------------------------------------- the Help menu

describe("the Help menu", () => {
  it("starts with «Guía de KoeCode» (with its shortcut) and «Novedades», in es and en", () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const es = createTexts("es").t;
    const en = createTexts("en").t;
    expect(composition.helpMenu.map((item) => es(item.title))).toEqual(["Guía de KoeCode", "Novedades", "Buscar actualizaciones…", "Acerca de KoeCode", "Licencias"]);
    expect(composition.helpMenu.map((item) => en(item.title))).toEqual(["KoeCode Guide", "What's New", "Check for Updates…", "About KoeCode", "Licenses"]);
    expect(composition.helpMenu[0]?.shortcut?.("linux")?.accelerator).toBe("F1");
    expect(composition.helpMenu[1]?.shortcut).toBeUndefined();
  });

  it("«Novedades» shows the current version's notes, or the latest's", async () => {
    const composition = composeApp([coreFeature, distributionFeature]);
    const item = composition.helpMenu.find((entry) => entry.id === "distribution.whats-new")!;
    const saved = Updates.flow;
    const status: UpdatesStatus = { enabled: false, off: "not_packaged", version: "99.0.0", test: false, installed: "not_packaged" };
    Updates.flow = new UpdateFlow({ status: () => Promise.resolve(status), check: () => Promise.resolve({ outcome: "up_to_date" }), download: () => Promise.resolve({ outcome: "nothing_to_install" }), install: () => Promise.resolve({ outcome: "nothing_to_install" }), onProgress: () => () => {} });
    try {
      const body = await showDialogs("es");
      await act(async () => {
        item.run({} as never);
        await settle();
      });
      expect(distributionDialog.value).toBe("whats_new");
      expect(whatsNewShown.value.releases.map((r) => r.version)).toEqual([WHATS_NEW_RELEASES[0]?.version]);
      expect(whatsNewShown.value.ownNotes).toBe(false);
      const dialog = body.querySelector("[data-dialog=whats_new]")!;
      expect(dialog.querySelector("[data-whats-new=latest]")).not.toBeNull();
      expect(dialog.querySelectorAll("[data-release]")).toHaveLength(1);
    } finally {
      Updates.flow = saved;
    }
  });
});

// ------------------------------------------------------------------------------------------- what's new

describe("What's new", () => {
  it("bundles this version's notes in en and es", () => {
    expect(WHATS_NEW_RELEASES.length).toBeGreaterThan(0);
    for (const release of WHATS_NEW_RELEASES) {
      expect(release.notes.en.trim()).not.toBe("");
      expect(release.notes.es?.trim() ?? "").not.toBe("");
    }
  });

  it("compares dotted versions part by part", () => {
    expect(compareVersions("0.1.0", "0.1")).toBe(0);
    expect(compareVersions("0.10.0", "0.9.9")).toBeGreaterThan(0);
    expect(compareVersions("1.0.0-beta.1", "1.0.0")).toBe(0);
    expect(compareVersions("dev", "1.0.0")).toBeNull();
  });

  it("shows nothing on a fresh install, and records the version", () => {
    const store = memoryStore();
    const shown: WhatsNewRelease[][] = [];
    expect(presentWhatsNewAtLaunch(store, "0.2.0", true, (r) => void shown.push([...r]), notes("0.2.0", "0.1.0"))).toEqual([]);
    expect(shown).toEqual([]);
    expect(store.values.get(WHATS_NEW_SEEN_KEY)).toBe("0.2.0");
  });

  it("after an update shows once the notes of the versions since the last one seen, newest first", () => {
    const releases = notes("0.4.0", "0.3.0", "0.2.0", "0.1.0");
    const store = memoryStore();
    store.set(WHATS_NEW_SEEN_KEY, "0.2.0");
    const shown: string[][] = [];
    presentWhatsNewAtLaunch(store, "0.4.0", false, (r) => void shown.push(r.map((x) => x.version)), releases);
    expect(shown).toEqual([["0.4.0", "0.3.0"]]);
    expect(store.values.get(WHATS_NEW_SEEN_KEY)).toBe("0.4.0");
    // The next launch shows nothing.
    presentWhatsNewAtLaunch(store, "0.4.0", false, (r) => void shown.push(r.map((x) => x.version)), releases);
    expect(shown).toHaveLength(1);
  });

  it("shows at most three versions, and never notes of versions after the current one", () => {
    const releases = notes("0.6.0", "0.5.0", "0.4.0", "0.3.0", "0.2.0");
    const store = memoryStore();
    store.set(WHATS_NEW_SEEN_KEY, "0.1.0");
    expect(releasesToShow(store, "0.5.0", false, releases).map((r) => r.version)).toEqual(["0.5.0", "0.4.0", "0.3.0"]);
    expect(MAX_RELEASES_SHOWN).toBe(3);
  });

  it("an update to a version without notes shows nothing and counts as seen", () => {
    const store = memoryStore();
    store.set(WHATS_NEW_SEEN_KEY, "0.2.0");
    expect(releasesToShow(store, "0.2.1", false, notes("0.2.0", "0.1.0"))).toEqual([]);
    expect(store.values.get(WHATS_NEW_SEEN_KEY)).toBe("0.2.1");
  });

  it("an update from a version before the notes (welcome done, nothing seen) shows the newest only", () => {
    const store = memoryStore();
    expect(releasesToShow(store, "0.3.0", false, notes("0.3.0", "0.2.0")).map((r) => r.version)).toEqual(["0.3.0"]);
  });

  it("an unreadable version shows nothing", () => {
    const store = memoryStore();
    expect(releasesToShow(store, null, false, notes("0.1.0"))).toEqual([]);
    expect(releasesToShow(store, "dev", false, notes("0.1.0"))).toEqual([]);
  });

  it("Help › What's new: the current version's notes, or the latest that has some", () => {
    const releases = notes("0.3.0", "0.2.0");
    expect(latestRelease("0.2.0", releases)?.version).toBe("0.2.0");
    expect(latestRelease("0.2.5", releases)?.version).toBe("0.2.0");
    expect(latestRelease("9.0.0", releases)?.version).toBe("0.3.0");
    expect(latestRelease(null, releases)?.version).toBe("0.3.0");
    presentLatest("0.2.0", releases);
    expect(whatsNewShown.value).toMatchObject({ ownNotes: true });
    presentLatest("0.2.5", releases);
    expect(whatsNewShown.value).toMatchObject({ ownNotes: false });
  });

  it("the dialog shows the notes in the app's language, and Continue closes it", async () => {
    const body = await showDialogs("es");
    act(() => {
      presentLatest("0.2.0", notes("0.2.0"));
      showDialog("whats_new");
    });
    const dialog = body.querySelector("[data-dialog=whats_new]")!;
    expect(dialog.textContent).toContain("KoeCode 0.2.0 (es)");
    act(() => fireEvent.click([...dialog.querySelectorAll("button")].find((b) => b.textContent === "Continuar")!));
    expect(distributionDialog.value).toBeNull();
  });
});
