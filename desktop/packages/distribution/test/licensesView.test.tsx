/*
 * «Licencias»: each entry with its name, license and copyright, as the Mac's LicensesView, and the full text of each
 * of its licenses inside the app, without a connection.
 */
import { settle } from "@koe/testing";
import { type Language, TextsProvider, createTexts } from "@koe/texts";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type LicenseList, LicensesView, loadLicenses } from "../src/index";

const LIST: LicenseList = {
  format: "koe-licenses/1",
  entries: [
    { name: "KoeCode engine (koecode)", version: "", license: "GPL-3.0-or-later", copyright: "© 2026 Think Big Labs", origin: "engine", source: "engine/LICENSE", texts: ["gpl"] },
    {
      name: "serde",
      version: "1.0.229",
      license: "MIT OR Apache-2.0",
      copyright: "Copyright (c) David Tolnay\nCopyright (c) Erick Tryzelaar",
      origin: "rust",
      source: "Cargo.lock",
      url: "https://github.com/serde-rs/serde",
      texts: ["mit", "apache"],
    },
    {
      name: "Parakeet TDT 0.6B v3 int8",
      version: "v3",
      license: "CC-BY-4.0",
      copyright: "",
      attribution: "NVIDIA Parakeet TDT 0.6B v3, by NVIDIA, licensed under CC BY 4.0.",
      origin: "attribution",
      source: "crates/koe-voice/third-party.json",
      delivery: "downloaded",
      texts: ["ccby"],
    },
  ],
  texts: {
    gpl: { title: "GPL-3.0", text: "GNU GENERAL PUBLIC LICENSE\nVersion 3, 29 June 2007\n" },
    mit: { title: "MIT", text: "Permission is hereby granted, free of charge, …\n" },
    apache: { title: "Apache-2.0", text: "Apache License\nVersion 2.0, January 2004\n" },
    ccby: { title: "CC-BY-4.0", text: "Attribution 4.0 International\n" },
  },
};

async function show(load: () => Promise<LicenseList>, language: Language = "es", onClose = () => {}): Promise<HTMLElement> {
  render(
    <TextsProvider texts={createTexts(language)}>
      <LicensesView load={load} onClose={onClose} />
    </TextsProvider>,
  );
  await act(async () => {
    await settle();
  });
  // The shared dialog renders in the overlay layer, under document.body.
  return document.body;
}

async function click(element: Element | null): Promise<void> {
  if (element === null) throw new Error("nothing to click");
  await act(async () => {
    fireEvent.click(element);
    await settle();
  });
}

/** The dialog's Close, its default button. */
const closeButton = (container: HTMLElement) => container.querySelector(".koe-ui-dialog-primary");
const row = (container: HTMLElement, name: string) => container.querySelector(`[data-license-entry='${name}']`);
const field = (element: Element | null, which: string) => element?.querySelector(`[data-license=${which}]`)?.textContent;

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("«Licencias»", () => {
  it("lists each entry with its name, license and copyright, between the header and the footer", async () => {
    const container = await show(() => Promise.resolve(LIST));
    expect(container.querySelectorAll("[data-licenses=list] [data-license-entry]")).toHaveLength(3);
    const serde = row(container, "serde");
    expect(field(serde, "name")).toBe("serde 1.0.229");
    expect(field(serde, "license")).toBe("MIT OR Apache-2.0");
    // The first copyright line in the list; all of them in the entry.
    expect(field(serde, "copyright")).toBe("Copyright (c) David Tolnay");
    expect(field(row(container, "KoeCode engine (koecode)"), "name")).toBe("KoeCode engine (koecode)");
    // Without a copyright, its attribution.
    expect(field(row(container, "Parakeet TDT 0.6B v3 int8"), "attribution")).toBe("NVIDIA Parakeet TDT 0.6B v3, by NVIDIA, licensed under CC BY 4.0.");
    expect(container.textContent).toContain(createTexts("es").t("licenses_header"));
    expect(container.textContent).toContain(createTexts("es").t("licenses_footer"));
  });

  it("shows the full text of each license of an entry, and goes back to the list", async () => {
    const container = await show(() => Promise.resolve(LIST), "en");
    await click(row(container, "serde"));
    const detail = container.querySelector("[data-licenses=detail]");
    expect(container.querySelector("[data-licenses=list]")).toBeNull();
    expect(field(detail, "name")).toBe("serde 1.0.229");
    expect(field(detail, "copyright")).toBe("Copyright (c) David Tolnay\nCopyright (c) Erick Tryzelaar");
    // A dual license: the texts of both.
    expect([...container.querySelectorAll("[data-license-text]")].map((pre) => pre.textContent)).toEqual([LIST.texts.mit!.text, LIST.texts.apache!.text]);
    expect([...container.querySelectorAll(".koe-distribution-license-text .koe-ui-form-group-title")].map((h) => h.textContent)).toEqual(["MIT", "Apache-2.0"]);

    const back = container.querySelector("[data-action=back]");
    expect(back?.textContent).toBe("All licenses");
    await click(back);
    expect(container.querySelector("[data-licenses=detail]")).toBeNull();
    expect(container.querySelectorAll("[data-licenses=list] [data-license-entry]")).toHaveLength(3);
  });

  it("says when a model is downloaded by the app, with its attribution", async () => {
    const container = await show(() => Promise.resolve(LIST));
    await click(row(container, "Parakeet TDT 0.6B v3 int8"));
    expect(field(container, "attribution")).toBe("NVIDIA Parakeet TDT 0.6B v3, by NVIDIA, licensed under CC BY 4.0.");
    expect(container.textContent).toContain("La app lo descarga cuando hace falta: no va dentro del paquete.");
    expect(container.querySelector("[data-license-text=ccby]")?.textContent).toBe("Attribution 4.0 International\n");
  });

  it("says it is reading, and a localized error when the list cannot be read", async () => {
    let fail: (error: Error) => void = () => {};
    const container = await show(() => new Promise((_, reject) => (fail = reject)), "en");
    expect(container.textContent).toContain("Reading the licenses…");
    await act(async () => {
      fail(new Error("broken"));
      await settle();
    });
    expect(container.querySelector("[role=alert]")?.textContent).toBe("The list of licenses could not be read.");
  });

  it("closes", async () => {
    const onClose = vi.fn();
    const container = await show(() => Promise.resolve(LIST), "es", onClose);
    await click(closeButton(container));
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("is the shared dialog: titled, Close takes the focus, and Escape closes", async () => {
    const onClose = vi.fn();
    const container = await show(() => Promise.resolve(LIST), "en", onClose);
    const dialog = container.querySelector<HTMLElement>("[role=dialog][data-dialog=licenses]");
    expect(document.getElementById(dialog?.getAttribute("aria-labelledby") ?? "")?.textContent).toBe("Licenses");
    expect(document.activeElement).toBe(closeButton(container));
    await act(async () => {
      fireEvent.keyDown(document.activeElement ?? document, { key: "Escape" });
      await settle();
    });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("reads the app's own list without the network: the engine, the crates and npm packages, every text there", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new Error("no network in this test"))));
    const list = await loadLicenses();
    expect(list.format).toBe("koe-licenses/1");
    expect(list.entries[0]).toMatchObject({ name: "KoeCode engine (koecode)", license: "GPL-3.0-or-later" });
    expect(list.entries.some((e) => e.origin === "rust" && e.name === "tauri")).toBe(true);
    expect(list.entries.some((e) => e.origin === "npm" && e.name === "react")).toBe(true);
    for (const e of list.entries) for (const key of e.texts) expect(list.texts[key]?.text).toBeTruthy();

    const container = await show(loadLicenses);
    await act(async () => {
      await loadLicenses();
      await settle();
    });
    expect(container.querySelectorAll("[data-licenses=list] [data-license-entry]")).toHaveLength(list.entries.length);
    await click(row(container, "KoeCode engine (koecode)"));
    expect(container.querySelector("[data-license-text]")?.textContent).toContain("GNU GENERAL PUBLIC LICENSE");
  });

  it("has the engine's remote access: Tailcat's entry with its BSD-3-Clause text", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new Error("no network in this test"))));
    const container = await show(loadLicenses, "en");
    await act(async () => {
      await loadLicenses();
      await settle();
    });
    const tailcat = row(container, "github.com/tailscale/tailcat");
    expect(field(tailcat, "license")).toBe("BSD-3-Clause");
    expect(field(tailcat, "copyright")).toContain("Tailscale Inc");
    await click(tailcat);
    expect(container.querySelector("[data-license-text]")?.textContent).toContain("Redistribution and use in source and binary forms");
  });
});
