// @vitest-environment jsdom
/*
 * The desktop's own tests of the voice test's view (Android checks its screen on a device): what it paints in Spanish
 * in each phase over its model with a fake trial, where each button goes, the dialog «Probar la voz» opens over
 * Settings › Conversation, and its page in the welcome, which holds «Siguiente» only while the voice downloads.
 */
import { App, AppProvider, composeApp, coreFeature, FeatureStores, MemoryFiles, Window } from "@koe/shell";
import { FakeHost, settle, storeRig } from "@koe/testing";
import { createTexts, TextsProvider } from "@koe/texts";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import {
  MicUnavailableError,
  type MissingModel,
  type ModelEntry,
  type RecognitionResult,
  VOICE_TEST_WELCOME_ORDER,
  startVoiceMode,
  voiceFeature,
  voiceMode,
  VoiceTestView,
  VoiceTestViewModel,
  voiceTestOpen,
  type VoiceTrial,
} from "../../src/index";
import { ALL_INSTALLED, FakeCatalog } from "../settings/settingsRig";
import { StateValue } from "../../src/state/StateValue";

const es = createTexts("es", {
  onMissing: (key) => {
    throw new Error(`text key without a text: ${key}`);
  },
});

afterEach(cleanup);

const PARAKEET: ModelEntry = { id: "parakeet-tdt-0.6b-v3-int8", kind: "recognizer", downloadBytes: 487_000_000, installedBytes: 0, voices: [], state: { kind: "absent" } };
const DORA: ModelEntry = { id: "vits-piper-es_ES-dora", kind: "voice", downloadBytes: 350_000_000, installedBytes: 0, voices: ["dora"], state: { kind: "absent" } };

/** A trial whose every wait the test answers. */
class ScriptedTrial implements VoiceTrial {
  missing: readonly MissingModel[] = [];
  readonly said: string[] = [];
  released = false;
  private hear: { resolve: (result: RecognitionResult) => void; reject: (error: unknown) => void } | null = null;
  private level: (level: number) => void = () => {};
  private partial: (text: string) => void = () => {};

  locale = () => "es-ES";
  micPermission = async () => true;
  stopVoiceMode = () => {};
  missingModels = async () => this.missing;
  loadDetector = async () => {};
  prepareRecognizer = async () => true;
  warmUpSpeech = async () => {};
  say = async (text: string) => {
    this.said.push(text);
  };
  listen = (onLevel: (level: number) => void, onPartial: (text: string) => void) =>
    new Promise<RecognitionResult>((resolve, reject) => {
      this.level = onLevel;
      this.partial = onPartial;
      this.hear = { resolve, reject };
    });
  speakNow = () => "Habla ahora";
  response = (heard: string) => `Has dicho: ${heard}`;
  release = () => {
    this.released = true;
  };

  hears(text: string): void {
    this.hear?.resolve({ kind: "Transcribed", text });
  }

  fails(error: unknown): void {
    this.hear?.reject(error);
  }

  speaking(level: number, partial: string): void {
    this.level(level);
    this.partial(partial);
  }
}

async function mount(
  trial: ScriptedTrial,
  models = { entries: new StateValue<readonly ModelEntry[]>([]), download: (_id: string) => {}, cancel: (_id: string) => {} },
  openMicrophonePrivacy: (() => void) | null = null,
) {
  const viewModel = new VoiceTestViewModel(trial, models);
  const successes: boolean[] = [];
  const view = render(
    <TextsProvider texts={es}>
      <VoiceTestView setReady={(ready) => successes.push(ready)} viewModel={viewModel} openMicrophonePrivacy={openMicrophonePrivacy} />
    </TextsProvider>,
  );
  const flush = () =>
    act(async () => {
      await settle();
    });
  await act(async () => {
    viewModel.start();
    await settle();
  });
  const action = (name: string) => view.container.querySelector<HTMLButtonElement>(`[data-action="${name}"]`);
  const phase = () => view.container.querySelector("[data-phase]")!.getAttribute("data-phase");
  return { successes, viewModel, view, action, phase, flush };
}

describe("the voice test's view", () => {
  it("shows «Empezar prueba»; the phrase heard and read back; and «Probar de nuevo»", async () => {
    const trial = new ScriptedTrial();
    const m = await mount(trial);
    expect(m.view.getByRole("heading").textContent).toBe("Prueba de voz");
    expect(m.phase()).toBe("Ready");

    fireEvent.click(m.action("start-test")!);
    await m.flush();
    expect(trial.said).toEqual(["Habla ahora"]);
    expect(m.phase()).toBe("Listening");
    expect(m.view.container.textContent).toContain("Escuchando...");
    expect(m.view.container.querySelector(".koe-voice-meter")).not.toBeNull();
    await act(async () => trial.speaking(0.5, "hola"));
    expect(m.successes).toEqual([]);
    expect(m.view.container.querySelector(".koe-voice-test-heard")?.textContent).toBe("«hola»");

    await act(async () => {
      trial.hears("hola mundo");
      await settle();
    });
    expect(trial.said).toEqual(["Habla ahora", "Has dicho: hola mundo"]);
    expect(m.phase()).toBe("Completed");
    expect(m.successes).toEqual([true]);
    expect(m.view.container.textContent).toContain("Perfecto, la voz funciona correctamente");
    expect(m.view.container.querySelector(".koe-voice-test-heard")?.textContent).toBe("«hola mundo»");
    // What was heard is in the voice's language.
    expect(m.view.container.querySelector(".koe-voice-test-heard")?.getAttribute("lang")).toBe("es-ES");

    expect(m.action("retry-test")?.textContent).toBe("Probar de nuevo");
    fireEvent.click(m.action("retry-test")!);
    await m.flush();
    expect(m.phase()).toBe("Listening");
  });

  it("reports preparation progress", async () => {
    const trial = new ScriptedTrial();
    let release: () => void = () => {};
    trial.loadDetector = () => new Promise<void>((resolve) => (release = resolve));
    const m = await mount(trial);
    expect(m.phase()).toBe("Loading");
    expect(m.view.getAllByRole("progressbar")).toHaveLength(1);
    await act(async () => {
      release();
      await settle();
    });
    expect(m.phase()).toBe("Ready");
  });

  it("offers the voice's download in one sentence with its whole size and «Descargar», naming no model and with no list of them", async () => {
    const trial = new ScriptedTrial();
    trial.missing = [
      { model: PARAKEET, voiceName: null },
      { model: DORA, voiceName: "Dora" },
    ];
    const downloads: string[] = [];
    const entries = new StateValue<readonly ModelEntry[]>([PARAKEET, DORA]);
    const m = await mount(trial, { entries, download: (id) => downloads.push(id), cancel: () => {} });
    expect(m.phase()).toBe("NeedsModels");
    const page = m.view.container.querySelector<HTMLElement>(".koe-voice-test")!;
    expect(page.dataset["download"]).toBe("absent");
    // The size is the sum of what is missing (487 + 350 MB), worked out, not written in the text.
    expect(page.textContent).not.toContain("Parakeet");
    expect(page.textContent).not.toContain("Dora");
    expect(page.querySelector(".koe-voice-test-card")).toBeNull();
    expect(page.querySelector("[role=progressbar]")).toBeNull();
    const download = m.action("download-models")!;
    expect(download.textContent).toContain("837 MB");
    expect(m.action("cancel-models")).toBeNull();
    fireEvent.click(download);
    expect(downloads).toEqual([PARAKEET.id, DORA.id]);
  });

  // The voice (350 MB) comes in before the recognizer (487 MB): its line must not go back to «falta descargar la voz
  // Dora» while the recognizer still downloads and installs.
  it("downloads them as one: one bar over the whole size and one state, and a model in before the other never reads as missing again", async () => {
    const trial = new ScriptedTrial();
    trial.missing = [
      { model: PARAKEET, voiceName: null },
      { model: DORA, voiceName: "Dora" },
    ];
    const cancels: string[] = [];
    const entries = new StateValue<readonly ModelEntry[]>([PARAKEET, DORA]);
    const m = await mount(trial, { entries, download: () => {}, cancel: (id) => cancels.push(id) });
    fireEvent.click(m.action("download-models")!);
    const page = () => m.view.container.querySelector<HTMLElement>(".koe-voice-test")!;
    const shown = () => ({
      download: page().dataset["download"],
      status: page().querySelector("[role=status]")?.textContent,
      bars: [...page().querySelectorAll("[role=progressbar]")].map((bar) => [bar.getAttribute("aria-valuenow"), bar.getAttribute("aria-valuemax")]),
      offered: m.action("download-models") !== null,
    });
    const set = (parakeet: ModelEntry["state"], dora: ModelEntry["state"]) =>
      act(async () => {
        entries.set([
          { ...PARAKEET, state: parakeet },
          { ...DORA, state: dora },
        ]);
        await settle();
      });

    await set({ kind: "downloading", bytes: 100_000_000, totalBytes: 487_000_000 }, { kind: "downloading", bytes: 50_000_000, totalBytes: 350_000_000 });
    expect(shown()).toEqual({ download: "downloading", status: "Descargando la voz… 150 MB de 837 MB", bars: [["150000000", "837000000"]], offered: false });

    // The voice is in; the recognizer goes on.
    await set({ kind: "downloading", bytes: 300_000_000, totalBytes: 487_000_000 }, { kind: "installed" });
    expect(shown()).toEqual({ download: "downloading", status: "Descargando la voz… 650 MB de 837 MB", bars: [["650000000", "837000000"]], offered: false });
    expect(page().textContent).not.toContain("falta descargar");

    await set({ kind: "installing" }, { kind: "installed" });
    expect(shown()).toEqual({ download: "installing", status: "Instalando la voz…", bars: [[null, null]], offered: false });
    expect(page().textContent).not.toContain("falta descargar");
    fireEvent.click(m.action("cancel-models")!);
    // What is in stays: only what is on its way stops.
    expect(cancels).toEqual([PARAKEET.id]);

    trial.missing = [];
    await set({ kind: "installed" }, { kind: "installed" });
    expect(m.phase()).toBe("Ready");
  });

  it("a download that stops says why, once, and offers it again", async () => {
    const trial = new ScriptedTrial();
    trial.missing = [{ model: PARAKEET, voiceName: null }];
    const downloads: string[] = [];
    const entries = new StateValue<readonly ModelEntry[]>([PARAKEET]);
    const m = await mount(trial, { entries, download: (id) => downloads.push(id), cancel: () => {} });
    await act(async () => entries.set([{ ...PARAKEET, state: { kind: "failed", error: "network", partialBytes: 200_000_000 } }]));
    expect(m.view.container.querySelector("[role=alert]")?.textContent).toBe("Se interrumpió la descarga de la voz. Vuelve a intentarlo para reanudarla.");
    expect(m.view.container.querySelector("[role=progressbar]")).toBeNull();
    fireEvent.click(m.action("download-models")!);
    expect(downloads).toEqual([PARAKEET.id]);
  });

  it("says why the microphone failed: none on Linux, busy, denied by the system", async () => {
    const trial = new ScriptedTrial();
    const m = await mount(trial);
    const failWith = async (error: MicUnavailableError) => {
      fireEvent.click((m.action("start-test") ?? m.action("retry"))!);
      await m.flush();
      await act(async () => {
        trial.fails(error);
        await settle();
      });
      return m.view.container.querySelector("[role=alert]")?.textContent;
    };
    expect(await failWith(new MicUnavailableError("no_device", false))).toBe("No se encuentra ningún micrófono. Conecta uno para usar el modo voz.");
    expect(await failWith(new MicUnavailableError("busy", true))).toBe("Otra app está usando el micrófono");
    await failWith(new MicUnavailableError("permission_denied", false));
    // Without the system's privacy settings (Linux), nothing to open.
    expect(m.action("open-microphone-privacy")).toBeNull();
  });

  it("macOS: a microphone the system denies offers «Abrir Ajustes», which opens its privacy settings; no other failure does", async () => {
    const trial = new ScriptedTrial();
    const opened: string[] = [];
    const m = await mount(trial, undefined, () => opened.push("privacy"));
    const failWith = async (error: MicUnavailableError) => {
      fireEvent.click((m.action("start-test") ?? m.action("retry"))!);
      await m.flush();
      await act(async () => {
        trial.fails(error);
        await settle();
      });
    };
    await failWith(new MicUnavailableError("no_device", false));
    expect(m.action("open-microphone-privacy")).toBeNull();

    await failWith(new MicUnavailableError("permission_denied", false));
    expect(m.phase()).toBe("MicDenied");
    const open = m.action("open-microphone-privacy")!;
    expect(open.textContent).toBe("Abrir Ajustes");
    fireEvent.click(open);
    expect(opened).toEqual(["privacy"]);
  });
});

/** The app as the app composes it, outside Tauri: no voice engine answers, so the test stays getting ready. */
async function appRig(welcome: boolean) {
  const host = new FakeHost("e1");
  const rig = await storeRig(host);
  const catalog = new FakeCatalog({ entries: ALL_INSTALLED });
  const composition = composeApp([coreFeature, {
    ...voiceFeature,
    start: app => startVoiceMode(app, undefined, catalog),
  }]);
  const texts = createTexts("es", {
    onMissing: (key) => {
      throw new Error(`text key without a text: ${key}`);
    },
  });
  const stores = await FeatureStores.open(new MemoryFiles(), ["shell", ...composition.features.map((feature) => feature.id)]);
  const app = new App({ composition, client: rig.client, dispatcher: rig.dispatcher, stores, texts, logger: () => {}, welcome });
  const stop = app.start();
  const view = render(
    <AppProvider app={app}>
      <Window />
    </AppProvider>,
  );
  await act(async () => {
    await settle();
  });
  return { app, view, stop, composition };
}

describe("the voice test in the app", () => {
  it("«Comprobar que te entiende» in Settings › Conversation opens it over the settings, and closing it leaves voice mode off", async () => {
    const { app, view, stop } = await appRig(false);
    try {
      await act(async () => {
        app.navigate({ kind: "settings", category: "conversation" });
        await settle();
      });
      expect(view.queryByRole("dialog", { name: "Prueba de voz" })).toBeNull();
      const open = view.container.querySelector<HTMLButtonElement>('[data-action="voice-test"]')!;
      expect(open.disabled).toBe(false);
      await act(async () => {
        fireEvent.click(open);
        await settle();
      });
      const dialog = view.getByRole("dialog", { name: "Prueba de voz" });
      expect(dialog.querySelector('[data-phase="Loading"]')).not.toBeNull();
      await act(async () => {
        fireEvent.click(within(dialog).getByRole("button", { name: "Cerrar" }));
        await settle();
      });
      expect(view.queryByRole("dialog", { name: "Prueba de voz" })).toBeNull();
      expect(voiceTestOpen.value).toBe(false);
      expect(voiceMode.value?.ui.value.running).toBe(false);

      // Escape closes it too.
      await act(async () => {
        voiceTestOpen.set(true);
        await settle();
      });
      expect(view.getByRole("dialog", { name: "Prueba de voz" })).toBeTruthy();
      await act(async () => {
        fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });
        await settle();
      });
      expect(view.queryByRole("dialog", { name: "Prueba de voz" })).toBeNull();
    } finally {
      stop();
    }
  });

  it("advancing without speaking leaves the voice pending", async () => {
    const { view, stop, composition } = await appRig(true);
    try {
      expect(composition.onboardingSteps.map((step) => [step.id, step.order])).toEqual([["voice-test", VOICE_TEST_WELCOME_ORDER]]);
      // The engines' feature puts its requirements at 100 and linking at 300.
      expect(VOICE_TEST_WELCOME_ORDER).toBeGreaterThan(100);
      expect(VOICE_TEST_WELCOME_ORDER).toBeLessThan(300);
      await act(async () => {
        fireEvent.click(view.container.querySelector('[data-action="start"]')!);
        await settle();
      });
      // Still getting ready (no voice engine answers here), and skipping leaves the trial pending.
      const next = view.container.querySelector<HTMLButtonElement>('[data-action="next"]')!;
      expect(next.disabled).toBe(false);
      expect(view.container.querySelector("[data-phase=Loading]")).not.toBeNull();
      await act(async () => {
        fireEvent.click(next);
        await settle();
      });
      expect(view.container.querySelector('.koe-welcome-page[data-page="finish"]')?.getAttribute("data-result")).toBe("voice");
    } finally {
      stop();
    }
  });
});
