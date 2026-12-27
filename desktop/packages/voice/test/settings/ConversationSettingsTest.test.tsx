// @vitest-environment jsdom
/*
 * The desktop's own tests of Settings › Conversation (Android checks its screen on a device): what the section paints
 * in Spanish over its model with a fake catalog and speech, where each control goes, and the section in the window's
 * Settings, composed by the shell's registry as the app composes it.
 */
import { App, AppProvider, composeApp, coreFeature, FeatureStores, MemoryFiles, NOTIFICATIONS_STORE_ID, Window } from "@koe/shell";
import { FakeHost, settle, storeRig } from "@koe/testing";
import { createTexts, TextsProvider } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it } from "vitest";
import { ConversationSettingsView, type VoiceEntry, voiceFeature } from "../../src/index";
import { ALL_INSTALLED, CATALOG_VOICES, FakeCatalog, KOKORO, model, PARAKEET, PIPER_ES, settingsRig } from "./settingsRig";
import { optionTexts, pickOption, selectValue } from "../selects";

const es = createTexts("es", {
  onMissing: (key) => {
    throw new Error(`text key without a text: ${key}`);
  },
});

afterEach(cleanup);

function wrap(node: ReactNode) {
  return <TextsProvider texts={es}>{node}</TextsProvider>;
}

async function mount(rig: ReturnType<typeof settingsRig>) {
  const host = await storeRig(new FakeHost("e1"));
  const composition = composeApp([coreFeature, voiceFeature]);
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", "voice", NOTIFICATIONS_STORE_ID]);
  const app = new App({ composition, client: host.client, dispatcher: host.dispatcher, stores, texts: es, logger: () => {} });
  const view = render(wrap(<AppProvider app={app}><ConversationSettingsView viewModel={rig.viewModel} /></AppProvider>));
  await act(async () => {
    await settle();
  });
  const group = (id: string) => view.container.querySelector<HTMLElement>(`[data-group="${id}"]`)!;
  const setting = (name: string) => view.container.querySelector<HTMLInputElement & HTMLSelectElement>(`[data-setting="${name}"]`)!;
  const action = (name: string, within: ParentNode = view.container) => within.querySelector<HTMLButtonElement>(`[data-action="${name}"]`)!;
  const row = (id: string) => view.container.querySelector<HTMLElement>(`[data-model="${id}"]`)!;
  const options = (name: string) => optionTexts(setting(name));
  return { view, group, setting, action, row, options, stores };
}

describe("Settings › Conversation", () => {
  it("offers the installed voices and uses the device defaults", async () => {
    const r = settingsRig({ system: "es-ES", catalog: new FakeCatalog({ entries: ALL_INSTALLED }) });
    const { view, group, setting, options, action } = await mount(r);
    // Only languages with a voice in the catalog that Parakeet transcribes.
    expect(options("language")).toHaveLength(2);
    expect(selectValue(setting("language"))).toBe("es-ES");
    // The voices of the language, best first; the first is the one in use.
    expect(options("voice")).toEqual(["Dora", "Alex", "Carlfm"]);
    expect(selectValue(setting("voice"))).toBe("kokoro-ef_dora");
    expect(options("koe-voice")).toEqual(["La misma", "Dora", "Alex", "Carlfm"]);
    expect(selectValue(setting("koe-voice"))).toBe("");
    expect(within(group("voice")).getByText("1,0×")).toBeTruthy();
    expect(setting("speed").min).toBe("0.5");
    expect(setting("speed").max).toBe("2");
    expect(setting("speed").step).toBe("0.1");

    expect(setting("tones").getAttribute("aria-checked")).toBe("true");
    expect([setting("volume-feedback").value, setting("volume-tool").value, setting("volume-processing").value]).toEqual(["0.8", "0.7", "0.7"]);
    expect(setting("silence").value).toBe("1.5");
    expect([setting("silence").min, setting("silence").max]).toEqual(["0.5", "3"]);
    expect(within(group("detection")).getByText("1,5 s")).toBeTruthy();
    expect(setting("headphones").getAttribute("aria-checked")).toBe("true");
    // Talking over Koe is hidden while the desktop does not cancel its own voice's echo (BARGE_IN_AVAILABLE).
    expect(view.container.querySelector('[data-setting="barge-in"]')).toBeNull();

    expect(action("voice-test").disabled).toBe(false);
  });

  it("manages downloads, progress, cancellation, failure and confirmed deletion", async () => {
    const catalog = new FakeCatalog();
    const r = settingsRig({ catalog, system: "es-ES" });
    const { row, action, setting } = await mount(r);
    fireEvent.click(action("manage"));
    const voiceRow = (id: string) => document.querySelector<HTMLElement>(`[data-voice="${id}"]`)!;
    expect(setting("silence").disabled).toBe(true);
    expect(action("voice-test").disabled).toBe(true);
    expect(setting("speed").disabled).toBe(false);

    // A voice is downloaded from its row.
    fireEvent.click(action("download", voiceRow("kokoro-em_alex")));

    fireEvent.click(action("download", row(PARAKEET)));
    await act(async () => {
      catalog.set(PARAKEET, { kind: "downloading", bytes: 335_000_000, totalBytes: 670_000_000 });
      r.models!.modelChanged(PARAKEET, { kind: "downloading", bytes: 335_000_000, totalBytes: 670_000_000 });
      await settle();
    });
    expect(row(PARAKEET).textContent).toContain("Descargando… 335 MB de 670 MB");
    expect(row(PARAKEET).querySelector('[role="progressbar"]')?.getAttribute("aria-valuenow")).toBe("335000000");
    fireEvent.click(action("cancel", row(PARAKEET)));
    await act(async () => {
      catalog.set(PARAKEET, { kind: "absent", partialBytes: 335_000_000 });
      r.models!.modelChanged(PARAKEET, { kind: "absent", partialBytes: 335_000_000 });
      await settle();
    });
    expect(row(PARAKEET).textContent).toContain("Descarga detenida: 335 MB de 670 MB");
    expect(action("download", row(PARAKEET)).textContent).toBe("Reanudar");
    await act(async () => {
      catalog.set(PARAKEET, { kind: "failed", error: "disk_full" });
      r.models!.modelChanged(PARAKEET, { kind: "failed", error: "disk_full" });
      await settle();
    });
    expect(row(PARAKEET).textContent).toContain("No hay espacio suficiente para el reconocedor de voz.");

    // Delete asks first, with what it frees.
    fireEvent.click(action("delete", voiceRow(PIPER_ES)));
    expect(voiceRow(PIPER_ES).textContent).toContain("¿Eliminar Carlfm? Libera 28 MB.");
    fireEvent.click(action("cancel-delete", voiceRow(PIPER_ES)));
    expect(action("confirm-delete", voiceRow(PIPER_ES))).toBeNull();
    fireEvent.click(action("delete", voiceRow(PIPER_ES)));
    fireEvent.click(action("confirm-delete", voiceRow(PIPER_ES)));
    await act(async () => {
      await settle();
    });
    expect(catalog.calls.filter((call) => !call.startsWith("voices"))).toEqual([`download ${KOKORO}`, `download ${PARAKEET}`, `cancel ${PARAKEET}`, `delete ${PIPER_ES}`]);
  });

  it("another language shows its own voices; deleting a voice of a shared download says the others go too", async () => {
    const SIWIS: VoiceEntry = { id: "kokoro-ff_siwis", name: "kokoro-ff_siwis", locale: "fr-FR", quality: 400, model: KOKORO, installed: true };
    const RDH: VoiceEntry = { id: "piper-nl_BE-rdh-medium", name: "piper-nl_BE-rdh-medium", locale: "nl-BE", quality: 300, model: "piper-nl_BE-rdh-medium", installed: false };
    const entries = [
      ...ALL_INSTALLED.map((entry) => (entry.id === KOKORO ? { ...entry, voices: [...entry.voices, SIWIS.id] } : entry)),
      model(RDH.id, "voice", { kind: "absent" }, [RDH.id], 63_000_000),
    ];
    const catalog = new FakeCatalog({ entries, voices: [...CATALOG_VOICES, SIWIS, RDH] });
    const r = settingsRig({ catalog, system: "es-ES" });
    const { setting, action, options } = await mount(r);
    const voiceRow = (id: string) => document.querySelector<HTMLElement>(`[data-voice="${id}"]`)!;
    expect(options("language")).toHaveLength(4);
    pickOption(setting("language"), "fr-FR");
    await act(async () => {
      await settle();
    });
    expect(options("voice")).toEqual(["Siwis"]);
    fireEvent.click(action("manage"));
    fireEvent.click(action("delete", voiceRow(SIWIS.id)));
    const warning = voiceRow(SIWIS.id).querySelector('[role="alertdialog"]')!.textContent;
    expect(warning).toMatch(/Dora \(Español.*Alex \(Español.*Heart \(Inglés/);
    expect(catalog.calls).not.toContain("delete " + KOKORO);
    fireEvent.click(action("confirm-delete", voiceRow(SIWIS.id)));
    expect(catalog.calls).toContain("delete " + KOKORO);
  });

  it("every change is stored at once and painted", async () => {
    const r = settingsRig({ system: "es-ES", catalog: new FakeCatalog({ entries: ALL_INSTALLED }) });
    const { setting, group } = await mount(r);
    fireEvent.change(setting("speed"), { target: { value: "1.3" } });
    pickOption(setting("voice"), "kokoro-em_alex");
    pickOption(setting("koe-voice"), "kokoro-ef_dora");
    fireEvent.change(setting("silence"), { target: { value: "2.2" } });
    fireEvent.click(setting("headphones"));
    fireEvent.change(setting("volume-tool"), { target: { value: "0.35" } });
    expect(r.store.preferences.value).toMatchObject({
      voiceId: "kokoro-em_alex",
      koeVoiceId: "kokoro-ef_dora",
      speed: 1.3,
      silenceSec: 2.2,
      stopOnHeadphonesLost: false,
    });
    expect(r.store.preferences.value.tones.toolVolume).toBe(0.35);
    expect(within(group("voice")).getByText("1,3×")).toBeTruthy();
    expect(within(group("tones")).getByText("35 %")).toBeTruthy();

    // Without tones, their volumes go.
    fireEvent.click(setting("tones"));
    expect(r.store.preferences.value.tones.enabled).toBe(false);
    expect(setting("volume-tool")).toBeNull();

    // The other language has its own choices.
    pickOption(setting("language"), "en-US");
    expect(r.store.preferences.value).toMatchObject({ languageTag: "en-US", voiceId: null, koeVoiceId: null });
    expect(selectValue(setting("voice"))).toBe("kokoro-af_heart");
  });

  it("keeps a removed choice but offers only installed voices and restores the choice after download", async () => {
    const r = settingsRig({ system: "es-ES" });
    r.store.setVoiceId("kokoro-ef_dora");
    r.store.setKoeVoiceId("kokoro-em_alex");
    const { setting, action, options } = await mount(r);
    expect(options("voice")).toEqual(["Carlfm"]);
    expect(options("koe-voice")).toEqual(["La misma", "Carlfm"]);
    act(() => r.models!.modelChanged(PIPER_ES, { kind: "absent" }));
    expect(setting("speed").disabled).toBe(true);
    expect(action("test-koe").disabled).toBe(true);
    expect(action("manage").disabled).toBe(false);
    act(() => r.models!.modelChanged(KOKORO, { kind: "installed" }));
    expect(selectValue(setting("voice"))).toBe("kokoro-ef_dora");
    expect(selectValue(setting("koe-voice"))).toBe("kokoro-em_alex");
    expect(action("test-voice").disabled).toBe(false);
  });

  it("«Probar» turns into «Detener» while it speaks, and with voice mode on the tests wait", async () => {
    const r = settingsRig({ system: "es-ES", catalog: new FakeCatalog({ entries: ALL_INSTALLED }) });
    const { action, view } = await mount(r);
    fireEvent.click(action("test-voice"));
    expect(action("test-koe").disabled).toBe(true);
    fireEvent.click(action("test-voice"));
    await act(async () => {
      await settle();
    });
    expect(r.speech.stops).toBe(1);

    act(() => r.voiceModeOn.set(true));
    expect(action("test-voice").disabled).toBe(true);
    expect(action("test-koe").disabled).toBe(true);
    expect(view.getByText("Finaliza el modo voz para probar las voces.")).toBeTruthy();
  });

  it("says it is loading the voices until the catalog answers", async () => {
    const catalog = new FakeCatalog({ hold: true });
    const r = settingsRig({ catalog });
    const { view, setting } = await mount(r);
    expect(view.getByRole("status")).toBeTruthy();
    expect(setting("voice")).toBeNull();
    await act(async () => {
      catalog.release();
      await settle();
    });
    expect(setting("voice")).not.toBeNull();
  });
});

describe("Settings › Conversation in the window", () => {
  it("is a section of the Conversation category, with no engine picker, and paints with voice mode running", async () => {
    const host = new FakeHost("e1");
    const rig = await storeRig(host);
    const composition = composeApp([coreFeature, voiceFeature]);
    const texts = createTexts("es", {
      onMissing: (key) => {
        throw new Error(`text key without a text: ${key}`);
      },
    });
    const files = new MemoryFiles();
    const stores = await FeatureStores.open(files, ["shell", NOTIFICATIONS_STORE_ID, ...composition.features.map((feature) => feature.id)]);
    const app = new App({ composition, client: rig.client, dispatcher: rig.dispatcher, stores, texts, logger: () => {} });
    const stop = app.start();
    try {
      const view = render(
        <AppProvider app={app}>
          <Window />
        </AppProvider>,
      );
      await act(async () => {
        app.navigate({ kind: "settings", category: "conversation" });
        await settle();
      });
      const section = view.getByRole("region", { name: "Modo voz" });
      expect(section.getAttribute("data-scope")).toBe("app");
      expect(view.container.querySelector("[data-settings-engine]")).toBeNull();
      // Outside Tauri there is no catalog: no voices nor models, and the rest of the section.
      expect(within(section).getByText("Velocidad")).toBeTruthy();
      expect(within(section).getByText("No hay voces para este idioma.")).toBeTruthy();
      // A change goes to this computer's store, the voice feature's.
      fireEvent.click(section.querySelector('[data-setting="auto-activate-voice"]')!);
      expect(stores.store("voice").get("auto_activate_voice")).toBe(true);
      fireEvent.click(section.querySelector('[data-setting="other-session-tone"]')!);
      expect(stores.store(NOTIFICATIONS_STORE_ID).get("otherSessionTone")).toBe(false);
      await act(() => stores.flush());
      files.write = async () => { throw new Error("disk full"); };
      const launch = section.querySelector<HTMLInputElement>('[data-setting="auto-activate-voice"]')!;
      fireEvent.click(launch);
      await act(() => stores.flush());
      expect(launch.getAttribute("aria-checked")).toBe("true");
      expect(within(section).getByRole("alert")).toBeTruthy();
      expect(section.querySelector('[data-setting="keep-audio"]')).toBeNull();
      await act(async () => {
        app.navigate({ kind: "settings", category: "help" });
        await settle();
      });
      expect(view.container.querySelector<HTMLButtonElement>('[data-setting="keep-audio"]')?.disabled).toBe(true);
    } finally {
      stop();
    }
  });
});
