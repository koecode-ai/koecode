/*
 * Voice's parts of the chat bar, the same
 * on every tab of the session:
 *
 * - The wave at the bar's right, always out of voice mode (slot `session.barButton`), filled with the accent, that
 *   starts voice mode in the session; the shared spinner, and no tap, while voice is asked of the other devices or
 *   starts.
 * - Voice's parts while voice mode holds the bar (slot `session.barVoice`): on the left mic (red when
 *   muted, with a «?» when it hears only silence) and speaker (part `start`), then the turn's stop, then «Saltar»
 *   while a reply is read (part `skip`), glyphs alone; on the right «Finalizar» (part `end`), a pill
 *   in the state's colour with the level meter. No status text. The stop is the sessions' (`StopTurnButton`); with
 *   voice on, voice mode stops the turn (`stopHandlers`).
 * - What floats above the bar (slot `session.barNotes`), always painted with the bar: the models voice lacks (with
 *   their size, their download's progress and «Descargar»), a failure with a button to close it (and, for a microphone
 *   the system denies on macOS, «Abrir Ajustes» to its privacy settings), the mic hearing only silence, the session's
 *   engine not connected; and, where the session's chat is not on screen, what the user is saying. It also tells voice
 *   mode which session is on screen (voice follows the session shown) and holds the bar for voice's row while voice is
 *   on and past its start there (`barVoice`): the field stays in the chat.
 * - What the user is saying (slot `session.chatTail`, and floating above the bar away from the chat), as on the Mac: a
 *   provisional message of the user's, a pale tint of their bubble with a thin border, holding the words recognized so
 *   far, with «Transcribiendo…» where the time goes while the utterance is finished; the text sent then lands as the
 *   user's message in the same place. The meter shows until the first words arrive.
 *   An utterance that is not sent (noise, a voice command, a cancel) fades out.
 */
import { barVoice, barWave, problemText, shownChats, stopHandlers, useHeld } from "@koe/sessions";
import { Button, Icon, IconButton, type IconName, Notice, type NoticeTone, Progress, Spinner, useApp, useStateValue } from "@koe/shell";
import { refKey, sameRef, type SessionRef } from "@koe/state";
import { type Language, type Translate, useText, useTexts } from "@koe/texts";
import { type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { voiceBar, voiceMode } from "../mode/running";
import type { ReadonlyState } from "../state/StateValue";
import type { VoiceError } from "../mode/VoiceError";
import { modelFailureKey } from "../mode/VoiceFailureTexts";
import type { MissingModel } from "../mode/VoiceModels";
import { VoiceUiState } from "../mode/VoiceUiState";
import { canSpeak, showsControls, type Spoken, spoken, voiceIn, voiceTone, type VoiceViewModel } from "../mode/VoiceViewModel";
import { VoiceState } from "../fsm/VoiceState";
import { useVoiceState } from "./useVoiceState";
import "./voice.css";

/** A size in bytes as the settings and the bar show it: «640 MB», «1,2 GB». */
export function formatBytes(bytes: number, language: Language): string {
  const giga = bytes >= 1e9;
  return new Intl.NumberFormat(language, {
    style: "unit",
    unit: giga ? "gigabyte" : "megabyte",
    unitDisplay: "short",
    maximumFractionDigits: giga ? 1 : 0,
  }).format(bytes / (giga ? 1e9 : 1e6));
}

/** The text of a failure of the bar, in the interface's language. */
function useErrorText(): (error: VoiceError) => string {
  const t = useText();
  const { language } = useTexts();
  return (error) => {
    if (error.kind === "message") return error.text;
    return problemText({ t, language }, error.problem);
  };
}

/**
 * The px size of the symbols: in voice's 32 px controls, 16 for the mic and the speaker, 14 for
 * «Saltar», 11 for the mic's «?»; 16 for the wave in its 32 px circle, the Mac's `waveform` at 16 pt medium
 * (apple/Shared/Views/ChatBar.swift, `Metrics.voiceGlyph`).
 */
const SYMBOL_SIZE = 16;
const SKIP_SYMBOL_SIZE = 14;
const BADGE_SIZE = 11;
const WAVE_SYMBOL_SIZE = 16;
/**
 * The wave's stroke: the regular 1.5 px, the closest to the Mac's medium at 16 pt (1.4); semibold's 2 px with its
 * bars 2.7 apart leaves gaps of under a pixel, and the wave reads as a block.
 */
const WAVE_SYMBOL_WEIGHT = "regular";
/** The px size of the waveform before «Transcribiendo…», as small as the label's text. */
const LABEL_SYMBOL_SIZE = 10;

/** Voice holds the bar of `ref`: it is on there and past its start. */
export function holdsBar(ui: VoiceUiState, ref: SessionRef): boolean {
  return voiceIn(ui, ref) && showsControls(ui);
}

// --- The running app's pieces, one per slot ------------------------------------------------------------------------

/**
 * The slot `session.barButton`: the wave of the running app's voice, once voice runs. While it shows, the bar knows
 * (`barWave`) and drops its disabled send; before, the bar keeps that send.
 */
export function VoiceBarButton({ sessionRef }: { sessionRef: SessionRef }) {
  const viewModel = useStateValue(voiceBar);
  if (viewModel === null) return null;
  return <RunningWave viewModel={viewModel} sessionRef={sessionRef} />;
}

function RunningWave({ viewModel, sessionRef }: { viewModel: VoiceViewModel; sessionRef: SessionRef }) {
  const app = useApp();
  const key = refKey(sessionRef);
  // `key` stands for `sessionRef`.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useLayoutEffect(() => barWave(app.dispatcher).hold(sessionRef), [app, key]);
  return <WaveButtonView viewModel={viewModel} sessionRef={sessionRef} />;
}

/** The slot `session.barVoice`: one of voice's parts of the bar in the running app. */
export function VoiceBarRow({ part }: { sessionRef: SessionRef; part: "start" | "skip" | "end" }) {
  const viewModel = useStateValue(voiceBar);
  if (viewModel === null) return null;
  if (part === "start") return <VoiceStartView viewModel={viewModel} />;
  return part === "skip" ? <VoiceSkipView viewModel={viewModel} /> : <VoiceFinishView viewModel={viewModel} />;
}

/**
 * The slot `session.barNotes` in the running app: tells voice mode the session is on screen, holds the bar and the
 * turn's stop for voice while it is on there, and paints the notes and, away from the chat, the provisional message.
 */
export function VoiceBarNotes({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useApp();
  const coordinator = useStateValue(voiceMode);
  const viewModel = useStateValue(voiceBar);
  const chatShown = useHeld(shownChats(app.dispatcher), sessionRef);
  const key = refKey(sessionRef);
  useEffect(() => {
    // Only a committed, still-visible bar can request launch voice, including under StrictMode.
    let visible = true;
    let shown = false;
    queueMicrotask(() => {
      if (!visible) return;
      shown = true;
      coordinator?.show(sessionRef);
    });
    return () => {
      visible = false;
      if (shown) coordinator?.show(null);
    };
    // `key` stands for `sessionRef`: the same session in a new object is the same.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [coordinator, key]);
  if (viewModel === null) return null;
  return (
    <>
      <VoiceHold viewModel={viewModel} sessionRef={sessionRef} />
      <VoiceNotesView viewModel={viewModel} sessionRef={sessionRef} />
      {!chatShown && <ProvisionalMessageView viewModel={viewModel} sessionRef={sessionRef} floating />}
    </>
  );
}

/** The slot `session.chatTail`: what the user is saying, at the end of the session's chat. */
export function VoiceChatTail({ sessionRef }: { sessionRef: SessionRef }) {
  const viewModel = useStateValue(voiceBar);
  if (viewModel === null) return null;
  return <ProvisionalMessageView viewModel={viewModel} sessionRef={sessionRef} />;
}

/** While voice holds `sessionRef`'s bar: its controls flank the chat field, and the turn's stop goes through voice mode. */
function VoiceHold({ viewModel, sessionRef }: { viewModel: VoiceViewModel; sessionRef: SessionRef }) {
  const app = useApp();
  const ui = useVoiceState(viewModel.ui);
  const on = holdsBar(ui, sessionRef);
  const key = refKey(sessionRef);
  useLayoutEffect(() => {
    if (!on) return undefined;
    const release = barVoice(app.dispatcher).hold(sessionRef, () => viewModel.typedPrompt());
    const stop = stopHandlers(app.dispatcher).set(sessionRef, () => viewModel.cancel());
    return () => {
      stop();
      release();
    };
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, viewModel, key, on]);
  return null;
}

// --- The views, over the bar's model -------------------------------------------------------------------------------

/** The wave that turns voice on in `sessionRef`; a spinner, and no tap, while voice starts there. */
export function WaveButtonView({ viewModel, sessionRef }: { viewModel: VoiceViewModel; sessionRef: SessionRef }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  const initializing = voiceIn(ui, sessionRef) && VoiceUiState.isInitializing(ui);
  return (
    <button
      type="button"
      className="koe-chat-bar-button koe-voice-wave"
      data-action="activate-voice"
      data-initializing={initializing ? "true" : undefined}
      title={t("activate_voice_mode")}
      aria-label={t("activate_voice_mode")}
      aria-busy={initializing}
      disabled={initializing}
      onClick={() => void viewModel.wave(sessionRef)}
    >
      {initializing ? <Spinner className="koe-voice-spinner" /> : <Icon name="waveform" size={WAVE_SYMBOL_SIZE} weight={WAVE_SYMBOL_WEIGHT} />}
    </button>
  );
}

/**
 * Voice's controls at the bar's left, as the voice bar had them: mic (red when muted, with a «?» when it hears only
 * silence) and speaker. The turn's stop follows them, the bar's own, then «Saltar» ({@link VoiceSkipView}). No status
 * text: the colour of «Finalizar» and its meter say what voice is doing.
 */
export function VoiceStartView({ viewModel }: { viewModel: VoiceViewModel }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  // Red: «I can't hear you». Slashed, the user muted it; a «?», the source is silent (a muted mic, a closed lid).
  const silent = ui.hearingSilence && !ui.micMuted;
  const micLabel = t(ui.micMuted ? "voice_unmute_microphone" : "mute_microphone");
  const speakerLabel = t(ui.speakerMuted ? "speaker_off" : "speaker");
  return (
    <span className="koe-voice-start" data-state={ui.state.rawValue}>
      <button
        type="button"
        className="koe-chat-bar-button koe-voice-control"
        data-action="toggle-mic"
        data-alert={ui.micMuted || silent ? "true" : undefined}
        aria-pressed={ui.micMuted}
        title={micLabel}
        aria-label={micLabel}
        onClick={() => viewModel.toggleMic()}
      >
        <Icon name={ui.micMuted ? "mic.slash.fill" : "mic.fill"} size={SYMBOL_SIZE} />
        {silent && <Icon name="questionmark.circle.fill" size={BADGE_SIZE} className="koe-voice-badge" />}
      </button>
      <button
        type="button"
        className="koe-chat-bar-button koe-voice-control"
        data-action="toggle-speaker"
        data-alert={ui.speakerMuted ? "true" : undefined}
        aria-pressed={ui.speakerMuted}
        title={speakerLabel}
        aria-label={speakerLabel}
        onClick={() => viewModel.toggleSpeaker()}
      >
        <Icon name={ui.speakerMuted ? "speaker.slash.fill" : "speaker.wave.2.fill"} size={SYMBOL_SIZE} />
      </button>
    </span>
  );
}

/** «Saltar» while a reply is read, after the turn's stop: skipping coming or going never moves the stop. */
export function VoiceSkipView({ viewModel }: { viewModel: VoiceViewModel }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  if (ui.state !== VoiceState.Speaking) return null;
  return (
    <button type="button" className="koe-chat-bar-button" data-action="skip" title={t("skip")} aria-label={t("skip")} onClick={() => viewModel.skip()}>
      <Icon name="forward.fill" size={SKIP_SYMBOL_SIZE} />
    </button>
  );
}

/** «Finalizar» at the bar's right, in voice's place: a pill in the state's colour with the level meter. */
export function VoiceFinishView({ viewModel }: { viewModel: VoiceViewModel }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  return (
    <button
      type="button"
      className="koe-voice-finish"
      data-action="finish-voice"
      data-tone={voiceTone(ui)}
      data-state={ui.state.rawValue}
      title={t("finish_voice_mode")}
      aria-label={t("finish_voice_mode")}
      onClick={() => viewModel.finish()}
    >
      <VoiceMeter level={viewModel.level} active={canSpeak(ui)} />
      <span className="koe-voice-finish-text">{t("finish")}</span>
    </button>
  );
}

/**
 * The notes over `sessionRef`'s bar: the models voice lacks, a failure, a silent mic, the engine down. The engine down
 * only while voice's row holds the bar: otherwise the bar says it itself (the field's glyph and hint, or «Sin
 * conexión» on the other tabs), and voice does not say it again.
 */
export function VoiceNotesView({ viewModel, sessionRef }: { viewModel: VoiceViewModel; sessionRef: SessionRef }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  const needed = useVoiceState(viewModel.needed);
  const errorText = useErrorText();
  const mine = voiceIn(ui, sessionRef);
  const missing = needed !== null && sameRef(needed.ref, sessionRef) ? needed.missing : null;
  const error = mine ? ui.error : null;
  const silent = holdsBar(ui, sessionRef) && ui.hearingSilence && !ui.micMuted;
  // Voice on in this session and its engine down: voice goes on listening, and what is dictated waits for it.
  const engineDown = ui.engineDown && holdsBar(ui, sessionRef);
  const privacy = error !== null && error.kind === "message" && error.help === "microphonePrivacy" && viewModel.canOpenMicrophonePrivacy;
  return (
    <>
      {missing !== null && <ModelsNote missing={missing} onDownload={() => viewModel.downloadNeeded()} onClose={() => viewModel.dismissNeeded()} />}
      {error !== null ? (
        <Note
          tone="error"
          note="error"
          text={errorText(error)}
          onClose={() => viewModel.dismissError()}
          closeAction="dismiss-error"
          actions={
            privacy && (
              <Button variant="primary" size="sm" data-action="open-microphone-privacy" onClick={() => viewModel.openMicrophonePrivacy()}>
                {t("open_settings")}
              </Button>
            )
          }
        />
      ) : (
        silent && <Note tone="warning" note="hearing-silence" icon="mic.slash.fill" text={t("voice_hearing_silence")} />
      )}
      {engineDown && <Note tone="warning" note="engine-down" role="status" text={t("remote_dictation_waits")} />}
    </>
  );
}

/** How long an utterance that was not sent takes to fade out (ms); the stylesheet's fade lasts as long. */
export const PROVISIONAL_FADE_MS = 200;

/**
 * What the user is saying in `sessionRef`, as a provisional message of theirs: at the end of the chat, or `floating`
 * just above the bar where the chat is not on screen.
 */
export function ProvisionalMessageView({ viewModel, sessionRef, floating = false }: { viewModel: VoiceViewModel; sessionRef: SessionRef; floating?: boolean }) {
  const t = useText();
  const ui = useVoiceState(viewModel.ui);
  const behavior = useVoiceState(viewModel.behavior);
  const now = spoken(ui, sessionRef, behavior);
  const on = now !== null;
  // Sent, the agent takes it and the user's message lands in its place: it goes at once. Dropped, it fades out.
  const sent = voiceIn(ui, sessionRef) && ui.state === VoiceState.WaitingForAgent;
  // What it showed the last time it was on, kept while it fades.
  const [last, setLast] = useState<Spoken | null>(now);
  if (now !== null && (last === null || now.text !== last.text || now.transcribing !== last.transcribing)) setLast(now);
  // Going off, decided in the same paint: the same element stays and fades, unless it was sent.
  const [wasOn, setWasOn] = useState(on);
  const [leaving, setLeaving] = useState(false);
  if (on !== wasOn) {
    setWasOn(on);
    setLeaving(!on && !sent);
  }
  useEffect(() => {
    if (!leaving) return undefined;
    const timer = setTimeout(() => setLeaving(false), PROVISIONAL_FADE_MS);
    return () => clearTimeout(timer);
  }, [leaving]);
  const element = useRef<HTMLDivElement>(null);
  const transcribing = now?.transcribing === true;
  useLayoutEffect(() => {
    // The chat goes down to it when it appears and as the words and transcription label grow the bubble.
    if (on && !floating) element.current?.scrollIntoView?.({ block: "end" });
  }, [on, floating, transcribing, now?.text]);
  const shown = now ?? (leaving ? last : null);
  if (shown === null) return null;

  const message = (
    <div
      ref={element}
      className="koe-chat-entry koe-chat-message koe-voice-provisional"
      data-kind="user"
      data-outgoing="true"
      data-provisional={!on ? "leaving" : shown.transcribing ? "transcribing" : "speaking"}
    >
      <div className="koe-chat-bubble">
        {shown.text ? (
          <span className="koe-chat-plain koe-voice-provisional-text">{shown.text}</span>
        ) : (
          <span role="img" aria-label={t("content_overlay_status_speaking")}>
            <VoiceMeter level={viewModel.level} active={on} />
          </span>
        )}
      </div>
      {shown.transcribing && (
        <div className="koe-chat-footer">
          <span className="koe-chat-time koe-voice-provisional-label">
            <Icon name="waveform" size={LABEL_SYMBOL_SIZE} />
            {t("chat_bar_transcribing")}
          </span>
        </div>
      )}
    </div>
  );
  return floating ? <div className="koe-voice-floating">{message}</div> : message;
}

/** How much of the level each bar of the meter takes, so they do not move together. */
const METER_SHARES = [0.55, 1, 0.8, 0.45] as const;

/**
 * The level meter (the iPhone's `VUMeterView`): four bars that move with the mic's level while the user can speak. It
 * reads `level` itself, so only it is drawn again as the level changes.
 */
export function VoiceMeter({ level, active }: { level: ReadonlyState<number>; active: boolean }) {
  const value = Math.min(1, Math.max(0, useVoiceState(level)));
  const moving = active && value > 0.05;
  return (
    <span className="koe-voice-meter" data-active={moving ? "true" : undefined} aria-hidden="true">
      {METER_SHARES.map((share, i) => (
        <span key={i} className="koe-voice-meter-bar" style={{ height: `${Math.round(28 + (moving ? value * share : 0) * 72)}%` }} />
      ))}
    </span>
  );
}

/** What a missing model is and its size, its download's progress, or why its download failed. */
export function missingModelText({ model, voiceName }: MissingModel, t: Translate, language: Language): string {
  const name = voiceName === null ? t("voice_model_parakeet") : t("voice_model_voice", voiceName);
  const state = model.state;
  switch (state.kind) {
    case "downloading":
      return t("voice_model_downloading", name, formatBytes(state.bytes, language), formatBytes(state.totalBytes || model.downloadBytes, language));
    case "installing":
      return t("voice_model_installing", name);
    case "failed":
      return t(modelFailureKey(state.error), name);
    default:
      return t("voice_model_missing", name, formatBytes(model.downloadBytes, language));
  }
}

/**
 * One note over the bar: the shared notice in its tone, its text, the caller's actions and, when it can be closed,
 * the close button.
 */
function Note({
  tone,
  note,
  text,
  icon,
  role,
  actions,
  onClose,
  closeAction,
}: {
  tone: NoticeTone;
  note: string;
  text: string;
  icon?: IconName;
  role?: "status";
  actions?: ReactNode;
  onClose?: () => void;
  closeAction?: string;
}) {
  const t = useText();
  return (
    <Notice tone={tone} icon={icon} role={role} className="koe-chat-bar-note" data-note={note} actions={actions || undefined}>
      <span className="koe-voice-note-line">
        <span className="koe-voice-note-text">{text}</span>
        {onClose !== undefined && <IconButton icon="xmark" size="sm" label={t("close")} data-action={closeAction} className="koe-voice-note-close" onClick={onClose} />}
      </span>
    </Notice>
  );
}

/** The models voice lacks: what each is and its size, its download's progress or failure, «Descargar» and close. */
function ModelsNote({ missing, onDownload, onClose }: { missing: readonly MissingModel[]; onDownload: () => void; onClose: () => void }) {
  const t = useText();
  const { language } = useTexts();
  const pending = missing.filter((each) => each.model.state.kind !== "installed");
  const downloadable = pending.some((each) => each.model.state.kind === "absent" || each.model.state.kind === "failed");
  return (
    <Notice
      tone="info"
      icon="arrow.down.circle"
      role="status"
      className="koe-chat-bar-note"
      data-note="models"
      actions={
        downloadable && (
          <Button variant="primary" size="sm" data-action="download-models" onClick={onDownload}>
            {t("voice_model_download")}
          </Button>
        )
      }
    >
      <span className="koe-voice-note-line">
        <span className="koe-voice-models">
          {pending.map(({ model, voiceName }) => {
            const state = model.state;
            const text = missingModelText({ model, voiceName }, t, language);
            return (
              <span key={model.id} className="koe-voice-model" data-model={model.id} data-state={state.kind}>
                <span className="koe-voice-note-text">{text}</span>
                {state.kind === "downloading" && <Progress className="koe-voice-progress" total={state.totalBytes || model.downloadBytes} value={state.bytes} />}
              </span>
            );
          })}
        </span>
        <IconButton icon="xmark" size="sm" label={t("close")} data-action="dismiss-models" className="koe-voice-note-close" onClick={onClose} />
      </span>
    </Notice>
  );
}
