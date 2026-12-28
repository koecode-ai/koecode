// @vitest-environment jsdom
/*
 * The desktop's own tests of voice's parts of the chat bar and of the status bar's voice indicator: what each
 * state of voice mode paints, in Spanish, and where each control goes. The bar's model is the real one over a fake voice mode; {@link Bar} puts the parts together as the
 * chat bar does (the wave, or voice's row while voice holds the bar, and the notes above).
 */
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { StopTurnButton } from "@koe/sessions";
import { sessionRef } from "@koe/state";
import { settle } from "@koe/testing";
import { createTexts, TextsProvider } from "@koe/texts";
import { act, cleanup, fireEvent, render } from "@testing-library/react";
import { type ReactNode, useSyncExternalStore } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  type ModelCatalogIpc,
  type ModelEntry,
  type ModelState,
  StateValue,
  type VoiceEntry,
  VoiceError,
  type VoiceModeControls,
  VoiceModels,
  VoiceState,
  VoiceStatusIndicatorView,
  VoiceUiState,
  VoiceViewModel,
  voiceAudioSettings,
  VoiceBehaviorStore,
  holdsBar,
  ProvisionalMessageView,
  PROVISIONAL_FADE_MS,
  VoiceNotesView,
  VoiceSkipView,
  VoiceStartView,
  VoiceFinishView,
  WaveButtonView,
} from "../../src/index";
import { FakeTimerScheduler } from "../../testFixtures/index";
import { MemoryStore } from "../mode/fixtures";

const es = createTexts("es");
const S1 = sessionRef("e1", "s1");
const S2 = sessionRef("e2", "s1");
/** Voice's style sheet without its comments, for what a component test cannot lay out. */
const voiceCss = readFileSync(resolve(import.meta.dirname, "../../src/bar/voice.css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

afterEach(cleanup);

class FakeControls implements VoiceModeControls {
  readonly calls: string[] = [];
  activate(ref: { engineId: string; sessionId: string }): void {
    this.calls.push(`activate ${ref.engineId}/${ref.sessionId}`);
  }
  deactivate(): void {
    this.calls.push("deactivate");
  }
  toggleMicMute(): void {
    this.calls.push("mic");
  }
  toggleSpeakerMute(): void {
    this.calls.push("speaker");
  }
  skip(): void {
    this.calls.push("skip");
  }
  cancel(): void {
    this.calls.push("cancel");
  }
  permissionTapped(): void {}
  questionTapped(): void {}
  dismissError(): void {
    this.calls.push("dismiss");
  }
}

function wrap(node: ReactNode) {
  return <TextsProvider texts={es}>{node}</TextsProvider>;
}

function rig(o: { models?: VoiceModels | null; voiceId?: string | null; openMicrophonePrivacy?: (() => void) | null; behavior?: VoiceBehaviorStore } = {}) {
  const voiceUi = new StateValue<VoiceUiState>(VoiceUiState.Initial);
  const controls = new FakeControls();
  const settings = voiceAudioSettings("es-ES", { speech: { locale: "es-ES", voiceId: o.voiceId ?? null, speed: 1 } });
  const viewModel = new VoiceViewModel({
    voiceUi,
    controls: () => controls,
    models: o.models ?? null,
    settings: () => settings,
    openMicrophonePrivacy: o.openMicrophonePrivacy ?? null,
    ...(o.behavior === undefined ? {} : { behavior: o.behavior.state }),
  });
  return { voiceUi, controls, viewModel };
}

function on(fields: Partial<VoiceUiState>): VoiceUiState {
  return { ...VoiceUiState.Initial, session: S1, running: true, state: VoiceState.ListeningReady, ...fields };
}

/** A turn's stop, as `useStopTurn` gives it. */
function turnOf(canStop: boolean, stop: () => void = () => {}) {
  return { canStop, stopping: false, stop };
}
const IDLE = turnOf(false);

/**
 * The parts as the chat bar puts them: the notes; on the left, while voice holds the bar, its mic and speaker, the
 * turn's stop and «Saltar»; nothing in the middle; on the right «Finalizar», or the wave without voice.
 */
function Bar({ viewModel, sessionRef, turn = IDLE }: { viewModel: VoiceViewModel; sessionRef: typeof S1; turn?: ReturnType<typeof turnOf> }) {
  const ui = useSyncExternalStore(
    (listener) => viewModel.ui.subscribe(listener),
    () => viewModel.ui.value,
  );
  const voiceOn = holdsBar(ui, sessionRef);
  return (
    <div className="koe-chat-bar" data-session={`${sessionRef.engineId}/${sessionRef.sessionId}`}>
      <div className="koe-chat-bar-notes">
        <VoiceNotesView viewModel={viewModel} sessionRef={sessionRef} />
      </div>
      {voiceOn && (
        <span className="koe-chat-bar-start">
          <VoiceStartView viewModel={viewModel} />
          {turn.canStop && <StopTurnButton turn={turn} />}
          <VoiceSkipView viewModel={viewModel} />
        </span>
      )}
      <span className="koe-chat-bar-end">{voiceOn ? <VoiceFinishView viewModel={viewModel} /> : <WaveButtonView viewModel={viewModel} sessionRef={sessionRef} />}</span>
    </div>
  );
}

const actions = (container: Element): string[] => [...container.querySelectorAll<HTMLElement>("[data-action]")].map((each) => each.dataset["action"] ?? "");

const q = (container: Element, selector: string) => container.querySelector<HTMLElement>(selector);
const action = (container: Element, name: string) => q(container, `[data-action="${name}"]`);

describe("voice's parts of the chat bar", () => {
  it("without voice, the wave, a circle of the control background as on the Mac, turns it on in its session", async () => {
    const r = rig();
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    const wave = action(container, "activate-voice")!;
    expect(wave.getAttribute("aria-label")).toBe("Activar modo voz");
    expect(wave.classList.contains("koe-voice-wave")).toBe(true);
    expect(wave.classList.contains("koe-chat-bar-main")).toBe(false);
    expect(action(container, "finish-voice")).toBeNull();
    fireEvent.click(wave);
    await act(settle);
    expect(r.controls.calls).toEqual(["activate e1/s1"]);
  });

  it("the wave's glyph is the Mac's `waveform` at 16 pt, its stroke the regular 1.5 px, in the middle of its circle", () => {
    const r = rig();
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    const wave = action(container, "activate-voice")!;
    const glyph = wave.querySelector("svg")!;
    expect(glyph.getAttribute("data-icon")).toBe("waveform");
    expect(glyph.getAttribute("width")).toBe("16");
    // 1.5 px in the 20 units the 16 px box shows.
    expect(Number(glyph.getAttribute("stroke-width"))).toBeCloseTo((1.5 * 20) / 16);
    // Only the bar's button rules and the wave's own place it: the live waveform's rule (bars spread from the start)
    // once shared its class and pinned the glyph to the circle's left.
    const selectors = [...voiceCss.matchAll(/([^{}]+)\{[^{}]*\}/g)].flatMap((rule) => rule[1]!.split(",").map((each) => each.trim()));
    const styling = selectors.filter((selector) => wave.matches(selector));
    expect(styling.length).toBeGreaterThan(0);
    for (const selector of styling) expect(selector).toMatch(/^\.koe-chat-bar-button\.koe-voice-wave\b/);
  });

  it("while voice is asked of the other devices or starts, the wave spins and takes no tap", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Inactive, claiming: true }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(action(container, "activate-voice")!.hasAttribute("disabled")).toBe(true);
    expect(q(container, ".koe-voice-spinner")).not.toBeNull();
    act(() => r.voiceUi.set(on({ state: VoiceState.Initializing })));
    expect(q(container, ".koe-voice-spinner")).not.toBeNull();
    // Another session's bar: no spinner, its own wave.
    const other = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S2} />));
    expect(action(other.container, "activate-voice")!.hasAttribute("disabled")).toBe(false);
  });

  it("a typed prompt uses the voice locale and skips only playback, leaving capture alone", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "otra frase" }));
    const prompt = r.viewModel.typedPrompt();
    expect(prompt.language).toBe("es-ES");
    prompt.sent();
    expect(r.controls.calls).toEqual([]);
    r.voiceUi.set(on({ state: VoiceState.Speaking }));
    r.viewModel.typedPrompt().sent();
    expect(r.controls.calls).toEqual(["skip"]);
  });

  it("with voice on, its row: mic and speaker on the left, «Finalizar» with its meter in the state's colour on the right, and no word of what is happening; each reaches voice mode", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.ListeningReady }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(action(container, "activate-voice")).toBeNull();
    expect(actions(q(container, ".koe-chat-bar-start")!)).toEqual(["toggle-mic", "toggle-speaker"]);
    expect(actions(q(container, ".koe-chat-bar-end")!)).toEqual(["finish-voice"]);
    const finish = action(container, "finish-voice")!;
    expect(finish.textContent).toBe("Finalizar");
    expect(finish.getAttribute("aria-label")).toBe("Finalizar modo voz");
    expect(finish.dataset["tone"]).toBe("ready");
    expect(container.querySelectorAll(".koe-voice-meter-bar")).toHaveLength(4);
    expect(action(container, "toggle-mic")!.getAttribute("aria-label")).toBe("Silenciar micrófono");
    expect(action(container, "toggle-speaker")!.getAttribute("aria-label")).toBe("Altavoz");
    // No status text: «Finalizar»'s colour and meter say it.
    expect(q(container, '[data-field="voice-status"]')).toBeNull();
    expect(container.textContent).not.toContain("Te escucho");
    // Neither the stop (the agent is idle) nor skip (nothing is read).
    expect(action(container, "stop")).toBeNull();
    expect(action(container, "skip")).toBeNull();

    fireEvent.click(action(container, "toggle-mic")!);
    fireEvent.click(action(container, "toggle-speaker")!);
    fireEvent.click(finish);
    expect(r.controls.calls).toEqual(["mic", "speaker", "deactivate"]);

    act(() => r.voiceUi.set(on({ state: VoiceState.Capturing })));
    expect(action(container, "finish-voice")!.dataset["tone"]).toBe("hearing");
    act(() => r.voiceUi.set(on({ state: VoiceState.Transcribing })));
    expect(action(container, "finish-voice")!.dataset["tone"]).toBe("busy");
  });

  it("the meter moves with the level while the user can speak", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Capturing }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    const heights = () => [...container.querySelectorAll<HTMLElement>(".koe-voice-meter-bar")].map((bar) => bar.style.height);
    expect(heights()).toEqual(["28%", "28%", "28%", "28%"]);
    act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, level: 1 })));
    expect(heights()).toEqual(["68%", "100%", "86%", "60%"]);
    // Speaking: the user cannot speak, the meter rests.
    act(() => r.voiceUi.set(on({ state: VoiceState.Speaking, level: 1 })));
    expect(heights()).toEqual(["28%", "28%", "28%", "28%"]);
  });

  it("in a turn, while a reply is read: the stop and «Saltar» join the mic and the speaker on the left; «Finalizar» stays alone on the right", () => {
    const r = rig();
    const stopped: string[] = [];
    r.voiceUi.set(on({ state: VoiceState.Speaking }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} turn={turnOf(true, () => stopped.push("stop"))} />));
    expect(actions(q(container, ".koe-chat-bar-start")!)).toEqual(["toggle-mic", "toggle-speaker", "stop", "skip"]);
    expect(actions(q(container, ".koe-chat-bar-end")!)).toEqual(["finish-voice"]);
    expect(action(container, "stop")!.getAttribute("aria-label")).toBe("Detener");
    expect(action(container, "skip")!.getAttribute("aria-label")).toBe("Saltar");
    fireEvent.click(action(container, "skip")!);
    fireEvent.click(action(container, "stop")!);
    expect(r.controls.calls).toEqual(["skip"]);
    expect(stopped).toEqual(["stop"]);
    expect(action(container, "finish-voice")!.dataset["tone"]).toBe("busy");
    expect(container.textContent).not.toContain("Leyendo");
  });

  it("«Finalizar» takes the state's colour: blue waiting for speech, green hearing, orange thinking or speaking, gray muted", () => {
    const r = rig();
    r.voiceUi.set(on({}));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    const tone = (ui: VoiceUiState): string | undefined => {
      act(() => r.voiceUi.set(ui));
      return action(container, "finish-voice")!.dataset["tone"];
    };
    expect(tone(on({ state: VoiceState.ListeningReady }))).toBe("ready");
    expect(tone(on({ state: VoiceState.Capturing }))).toBe("hearing");
    expect(tone(on({ state: VoiceState.WaitingForAgent }))).toBe("busy");
    expect(tone(on({ state: VoiceState.Speaking }))).toBe("busy");
    expect(tone(on({ state: VoiceState.ListeningReady, micMuted: true }))).toBe("off");
  });

  it("a muted mic is red and offers to unmute; a muted speaker is red; «Finalizar» goes gray", () => {
    const r = rig();
    r.voiceUi.set(on({ micMuted: true, speakerMuted: true }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    const mic = action(container, "toggle-mic")!;
    expect(mic.dataset["alert"]).toBe("true");
    expect(mic.getAttribute("aria-label")).toBe("Activar micrófono");
    expect(action(container, "toggle-speaker")!.dataset["alert"]).toBe("true");
    expect(action(container, "toggle-speaker")!.getAttribute("aria-label")).toBe("Sin Voz");
    expect(action(container, "finish-voice")!.dataset["tone"]).toBe("off");
  });

  it("a mic that hears only silence is red with its «?», and the bar says why", () => {
    const r = rig();
    r.voiceUi.set(on({ hearingSilence: true }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(action(container, "toggle-mic")!.dataset["alert"]).toBe("true");
    expect(q(container, ".koe-voice-badge")).not.toBeNull();
    expect(q(container, '[data-note="hearing-silence"]')!.textContent).toBe("No te oigo. ¿Micrófono silenciado o tapa cerrada?");
  });

  it("a failure shows its localized text and a button that closes it", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Error, error: VoiceError.message("No se pudieron cargar los servicios de voz") }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="error"] .koe-voice-note-text')!.textContent).toBe("No se pudieron cargar los servicios de voz");
    // In error the wave is back, to try again.
    expect(action(container, "activate-voice")).not.toBeNull();
    const close = action(container, "dismiss-error")!;
    expect(close.getAttribute("aria-label")).toBe("Cerrar");
    fireEvent.click(close);
    expect(r.controls.calls).toEqual(["dismiss"]);
  });

  it("an action on the session that did not go through is told as the chat tells it", () => {
    const r = rig();
    r.voiceUi.set(on({ error: VoiceError.action({ kind: "not_connected" }) }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="error"] .koe-voice-note-text')!.textContent).toBe(es.t("engine_action_not_connected"));
  });

  it("with voice on and its session's engine down, the bar says the engine is not connected and voice goes on", () => {
    const r = rig();
    r.voiceUi.set(on({ engineDown: true }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="engine-down"]')!.textContent).toBe("El motor de esta sesión no está conectado: lo que dictes espera a que vuelva.");
    // Voice goes on listening: its row stays.
    expect(action(container, "finish-voice")).not.toBeNull();

    act(() => r.voiceUi.set(on({ engineDown: false })));
    expect(q(container, '[data-note="engine-down"]')).toBeNull();
  });

  it("an engine down is voice's note only while its row holds the bar: before (starting), the bar says it itself", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Initializing, engineDown: true }));
    const { container } = render(wrap(<VoiceNotesView viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="engine-down"]')).toBeNull();
    // Holding the bar, the field and the agent's line are gone: voice says it.
    act(() => r.voiceUi.set(on({ engineDown: true })));
    expect(q(container, '[data-note="engine-down"]')).not.toBeNull();
  });

  it("an engine down is not said with voice off, nor in another session's bar", () => {
    const r = rig();
    r.voiceUi.set({ ...VoiceUiState.Initial, session: S1, engineDown: true });
    const { container } = render(
      wrap(
        <>
          <Bar viewModel={r.viewModel} sessionRef={S1} />
          <Bar viewModel={r.viewModel} sessionRef={S2} />
        </>,
      ),
    );
    expect(q(container, '[data-note="engine-down"]')).toBeNull();
    act(() => r.voiceUi.set(on({ engineDown: true })));
    expect(container.querySelectorAll('[data-note="engine-down"]')).toHaveLength(1);
    expect(q(container, '[data-session="e2/s1"] [data-note="engine-down"]')).toBeNull();
  });

  it("the headphones gone with the setting on: voice is off and the bar says why", () => {
    const r = rig();
    r.voiceUi.set({ ...VoiceUiState.Initial, session: S1, error: VoiceError.message(es.t("voice_headphones_lost")) });
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="error"] .koe-voice-note-text')!.textContent).toBe("Se han desconectado los auriculares: el modo voz se ha parado.");
    expect(action(container, "activate-voice")).not.toBeNull();
  });

  it("macOS: a microphone the system denies offers «Abrir Ajustes», which opens its privacy settings", () => {
    const opened: string[] = [];
    const r = rig({ openMicrophonePrivacy: () => opened.push("privacy") });
    r.voiceUi.set(on({ state: VoiceState.Error, error: VoiceError.message(es.t("voice_capture_permission_denied"), "microphonePrivacy") }));
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    expect(q(container, '[data-note="error"] .koe-voice-note-text')!.textContent).toBe(es.t("voice_capture_permission_denied"));
    const open = action(container, "open-microphone-privacy")!;
    expect(open.textContent).toBe("Abrir Ajustes");
    fireEvent.click(open);
    expect(opened).toEqual(["privacy"]);
    expect(r.controls.calls).toEqual([]);
  });

  it("Linux, or any other failure: no «Abrir Ajustes»", () => {
    const linux = rig({ openMicrophonePrivacy: null });
    linux.voiceUi.set(on({ state: VoiceState.Error, error: VoiceError.message(es.t("voice_capture_permission_denied"), "microphonePrivacy") }));
    const first = render(wrap(<Bar viewModel={linux.viewModel} sessionRef={S1} />));
    expect(q(first.container, '[data-note="error"]')).not.toBeNull();
    expect(action(first.container, "open-microphone-privacy")).toBeNull();
    cleanup();

    const mac = rig({ openMicrophonePrivacy: () => {} });
    mac.voiceUi.set(on({ state: VoiceState.Error, error: VoiceError.message(es.t("voice_capture_no_device")) }));
    const second = render(wrap(<Bar viewModel={mac.viewModel} sessionRef={S1} />));
    expect(action(second.container, "open-microphone-privacy")).toBeNull();
  });
});

describe("what the user is saying, as a provisional message", () => {
  const message = (container: Element) => q(container, ".koe-voice-provisional");

  it("while the user speaks: the meter gives way to words in the same bubble, in its session only", () => {
    const r = rig();
    const { container } = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} />));
    expect(message(container)).toBeNull();
    act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, level: 0.8 })));
    const preview = message(container)!;
    expect(q(preview, ".koe-voice-meter")?.dataset["active"]).toBe("true");
    act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, level: 0.8, partial: "abre el fichero" })));
    const bubble = message(container)!;
    expect(bubble).toBe(preview);
    expect(q(bubble, ".koe-voice-meter")).toBeNull();
    expect(bubble.dataset["kind"]).toBe("user");
    expect(bubble.dataset["provisional"]).toBe("speaking");
    expect(q(bubble, ".koe-voice-provisional-text")!.textContent).toBe("abre el fichero");
    // No «Hablando…» and no waveform: only the words.
    expect(q(bubble, ".koe-chat-footer")).toBeNull();
    expect(bubble.textContent).toBe("abre el fichero");
    const other = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S2} />));
    expect(message(other.container)).toBeNull();
  });

  it("finishing: the words and «Transcribiendo…» where the time goes, after a small waveform; with no words, nothing", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Transcribing }));
    const { container } = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} />));
    expect(message(container)).toBeNull();
    act(() => r.voiceUi.set(on({ state: VoiceState.Transcribing, partial: "abre el fichero" })));
    expect(message(container)!.dataset["provisional"]).toBe("transcribing");
    expect(q(container, ".koe-voice-provisional-text")!.textContent).toBe("abre el fichero");
    expect(q(container, ".koe-voice-provisional .koe-chat-time")!.textContent).toBe("Transcribiendo…");
    // Upright, after a small waveform.
    expect(q(container, ".koe-voice-provisional-label > svg")).not.toBeNull();
  });

  it("the chat goes down to it when it appears, and again when «Transcribiendo…» shows under it", () => {
    const scrolled = vi.fn();
    const before = HTMLElement.prototype.scrollIntoView;
    HTMLElement.prototype.scrollIntoView = scrolled;
    try {
      const r = rig();
      render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} />));
      act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "abre el fichero" })));
      expect(scrolled).toHaveBeenCalledTimes(1);
      act(() => r.voiceUi.set(on({ state: VoiceState.Transcribing, partial: "abre el fichero" })));
      expect(scrolled).toHaveBeenCalledTimes(2);
    } finally {
      HTMLElement.prototype.scrollIntoView = before;
    }
  });

  it("sent, it goes at once (the user's message takes its place); dropped, it fades out", () => {
    vi.useFakeTimers();
    try {
      const r = rig();
      r.voiceUi.set(on({ state: VoiceState.Transcribing, partial: "abre el fichero" }));
      const { container } = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} />));
      act(() => r.voiceUi.set(on({ state: VoiceState.WaitingForAgent })));
      expect(message(container)).toBeNull();

      act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "abre el fichero" })));
      const speaking = message(container);
      expect(speaking!.dataset["provisional"]).toBe("speaking");
      // The same element stays and fades: from «speaking» to «leaving», so the stylesheet's fade plays.
      act(() => r.voiceUi.set(on({ state: VoiceState.ListeningReady })));
      expect(message(container)).toBe(speaking);
      expect(speaking!.dataset["provisional"]).toBe("leaving");
      act(() => void vi.advanceTimersByTime(PROVISIONAL_FADE_MS - 1));
      expect(message(container)).toBe(speaking);
      act(() => void vi.advanceTimersByTime(1));
      expect(message(container)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });

  it("away from the chat it floats over the tab, just above the bar", () => {
    const r = rig();
    r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "abre el fichero" }));
    const { container } = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} floating />));
    expect(q(container, ".koe-voice-floating > .koe-voice-provisional")).not.toBeNull();
  });

  it("with «Mostrar la transcripción mientras hablo» off, neither the message in the chat nor the floating one shows", () => {
    vi.useFakeTimers();
    try {
      const behavior = new VoiceBehaviorStore(new MemoryStore());
      behavior.update({ showLiveTranscript: false });
      const r = rig({ behavior });
      r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "abre el fichero" }));
      const inChat = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} />));
      const floating = render(wrap(<ProvisionalMessageView viewModel={r.viewModel} sessionRef={S1} floating />));
      expect(message(inChat.container)).toBeNull();
      expect(message(floating.container)).toBeNull();
      // Nor while the utterance is decoded.
      act(() => r.voiceUi.set(on({ state: VoiceState.Transcribing, partial: "abre el fichero" })));
      expect(message(inChat.container)).toBeNull();
      expect(message(floating.container)).toBeNull();
      // On (as it comes): both show, as before.
      act(() => behavior.update({ showLiveTranscript: true }));
      expect(q(inChat.container, ".koe-voice-provisional-text")!.textContent).toBe("abre el fichero");
      expect(q(floating.container, ".koe-voice-floating > .koe-voice-provisional")).not.toBeNull();
      // Turned off while the user speaks: both fade out as a message not sent does, and stay away while they speak on.
      act(() => behavior.update({ showLiveTranscript: false }));
      expect(message(inChat.container)!.dataset["provisional"]).toBe("leaving");
      act(() => void vi.advanceTimersByTime(PROVISIONAL_FADE_MS));
      act(() => r.voiceUi.set(on({ state: VoiceState.Capturing, partial: "abre el fichero de ajustes" })));
      expect(message(inChat.container)).toBeNull();
      expect(message(floating.container)).toBeNull();
    } finally {
      vi.useRealTimers();
    }
  });
});

// --- A model voice needs is missing --------------------------------------------------------------------------------

const PARAKEET = "parakeet-tdt-0.6b-v3-int8";
const PIPER_ES = "piper-es_ES-carlfm-x_low";

class FakeCatalog implements ModelCatalogIpc {
  entries: ModelEntry[] = [
    { id: PARAKEET, kind: "recognizer", downloadBytes: 640_000_000, installedBytes: 670_000_000, voices: [], state: { kind: "absent" } },
    { id: PIPER_ES, kind: "voice", downloadBytes: 25_000_000, installedBytes: 60_000_000, voices: [PIPER_ES], state: { kind: "absent" } },
  ];
  readonly downloads: string[] = [];
  models(): Promise<readonly ModelEntry[]> {
    return Promise.resolve(this.entries);
  }
  voices(): Promise<readonly VoiceEntry[]> {
    return Promise.resolve([{ id: PIPER_ES, name: "Carlfm", locale: "es-ES", quality: 200, model: PIPER_ES, installed: false }]);
  }
  download(id: string): Promise<void> {
    this.downloads.push(id);
    return Promise.resolve();
  }
  cancel(): Promise<void> {
    return Promise.resolve();
  }
  remove(): Promise<void> {
    return Promise.resolve();
  }
  set(id: string, state: ModelState): void {
    this.entries = this.entries.map((entry) => (entry.id === id ? { ...entry, state } : entry));
  }
}

describe("the chat bar without a model voice needs", () => {
  it("voice does not start: the bar says what is missing and its size, offers the download, shows its progress and starts voice once done", async () => {
    const catalog = new FakeCatalog();
    const models = new VoiceModels(catalog, new FakeTimerScheduler());
    const r = rig({ models });
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    fireEvent.click(action(container, "activate-voice")!);
    await act(settle);
    expect(r.controls.calls).toEqual([]);
    const lines = () => [...container.querySelectorAll(".koe-voice-model .koe-voice-note-text")].map((line) => line.textContent);
    expect(lines()).toEqual([
      "Para usar el modo voz falta descargar el reconocedor de voz Parakeet (640 MB).",
      "Para usar el modo voz falta descargar la voz Carlfm (25 MB).",
    ]);

    fireEvent.click(action(container, "download-models")!);
    await act(settle);
    expect(catalog.downloads).toEqual([PARAKEET, PIPER_ES]);
    act(() => {
      models.modelChanged(PARAKEET, { kind: "downloading", bytes: 320_000_000, totalBytes: 640_000_000 });
      models.modelChanged(PIPER_ES, { kind: "installing" });
    });
    expect(lines()).toEqual(["Descargando el reconocedor de voz Parakeet… 320 MB de 640 MB", "Instalando la voz Carlfm…"]);
    expect(q(container, "[role=progressbar]")!.getAttribute("aria-valuenow")).toBe("320000000");
    expect(action(container, "download-models")).toBeNull();

    act(() => models.modelChanged(PIPER_ES, { kind: "installed" }));
    expect(lines()).toEqual(["Descargando el reconocedor de voz Parakeet… 320 MB de 640 MB"]);
    act(() => models.modelChanged(PARAKEET, { kind: "installed" }));
    expect(q(container, '[data-note="models"]')).toBeNull();
    expect(r.controls.calls).toEqual(["activate e1/s1"]);
  });

  it("a failed download says why, offers it again, and the note closes", async () => {
    const catalog = new FakeCatalog();
    catalog.set(PIPER_ES, { kind: "installed" });
    const models = new VoiceModels(catalog, new FakeTimerScheduler());
    const r = rig({ models, voiceId: PIPER_ES });
    const { container } = render(wrap(<Bar viewModel={r.viewModel} sessionRef={S1} />));
    fireEvent.click(action(container, "activate-voice")!);
    await act(settle);
    act(() => models.modelChanged(PARAKEET, { kind: "failed", error: "disk_full" }));
    expect(q(container, ".koe-voice-model .koe-voice-note-text")!.textContent).toBe("No hay espacio suficiente para el reconocedor de voz Parakeet.");
    expect(action(container, "download-models")).not.toBeNull();
    fireEvent.click(action(container, "dismiss-models")!);
    expect(q(container, '[data-note="models"]')).toBeNull();
    act(() => models.modelChanged(PARAKEET, { kind: "installed" }));
    expect(r.controls.calls).toEqual([]);
  });
});

describe("VoiceStatusIndicatorView", () => {
  function indicator(state: StateValue<VoiceUiState>, ref = S1) {
    return render(wrap(<VoiceStatusIndicatorView ui={state} sessionRef={ref} />));
  }

  it("without voice in the session it paints nothing", () => {
    const state = new StateValue<VoiceUiState>(VoiceUiState.Initial);
    expect(indicator(state).container.innerHTML).toBe("");
    state.set(on({ session: S2 }));
    expect(indicator(state).container.innerHTML).toBe("");
  });

  it("with voice on, only «Modo voz» with the wave, as the Mac's tag; the state's name is its tooltip (muted listening says the mic is muted)", () => {
    const state = new StateValue<VoiceUiState>(on({ state: VoiceState.ListeningReady }));
    const { container } = indicator(state);
    const tag = (): HTMLElement => q(container, ".koe-voice-indicator")!;
    expect(tag().textContent).toBe("Modo voz");
    expect(tag().querySelector("svg")).not.toBeNull();
    expect(tag().title).toBe("Escuchando");
    act(() => state.set(on({ state: VoiceState.ListeningReady, micMuted: true })));
    expect(tag().title).toBe("Micrófono silenciado");
    act(() => state.set(on({ state: VoiceState.WaitingForAgent })));
    expect(tag().title).toBe("Pensando");
    act(() => state.set(on({ state: VoiceState.Inactive, claiming: true })));
    expect(tag().title).toBe("Iniciando…");
    act(() => state.set(VoiceUiState.Initial));
    expect(container.innerHTML).toBe("");
  });
});
