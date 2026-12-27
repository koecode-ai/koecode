import { Button, Dialog, FormGroup, FormRow, NOTIFICATIONS_STORE_ID, notificationPreferencesOf, useAppContext, Progress, Select, Spinner, Switch, useStateValue } from "@koe/shell";
import { type Language, type TextKey, useText, useTexts } from "@koe/texts";
import { type ReactNode, useEffect, useId, useState } from "react";
import { formatBytes } from "../bar/VoiceBar";
import { modelFailureKey } from "../mode/VoiceFailureTexts";
import type { ModelEntry } from "../mode/VoiceModels";
import { type RunningVoice, runningVoice } from "../mode/running";
import { VoiceTestDialog } from "../trial/VoiceTestView";
import { languageName, voiceDisplayName } from "./VoiceCatalog";
import { BARGE_IN_AVAILABLE, TONE_VOLUMES, type ToneVolume, toneVolume, VoiceSilence, VoiceSpeed } from "./VoicePreferences";
import { VoiceSettingsState, type VoiceSettingsViewModel } from "./VoiceSettingsViewModel";
import { voiceBehaviorOf } from "./VoiceBehavior";
import "./settings.css";

/** The section in the running app: its model lives while the section is on screen. */
export function ConversationSettings({ diagnostics = false }: { diagnostics?: boolean }): ReactNode {
  const running = useStateValue(runningVoice);
  const factory = running?.settingsModel ?? null;
  const [viewModel, setViewModel] = useState<VoiceSettingsViewModel | null>(null);
  useEffect(() => {
    if (factory === null) {
      setViewModel(null);
      return;
    }
    const model = factory();
    setViewModel(model);
    return () => model.close();
  }, [factory]);
  if (viewModel === null) return null;
  return (
    <>
      {running && <SaveNotice running={running} />}
      {diagnostics ? <AudioDiagnostics viewModel={viewModel} /> : <ConversationSettingsView viewModel={viewModel} />}
      {!diagnostics && <VoiceTestDialog />}
    </>
  );
}

function SaveNotice({ running }: { running: RunningVoice }) {
  const t = useText();
  return useStateValue(running.saveFailed) ?
    <div role="alert" className="koe-voice-missing">{t("voice_settings_save_failed")}</div> : null;
}

const VOLUME_TEXTS: Readonly<Record<ToneVolume, TextKey>> = {
  feedback: "conversation_speech_volume",
  tool: "conversation_tool_volume",
  processing: "conversation_work_volume",
};

function useFormats(language: Language) {
  return {
    speed: (value: number) => new Intl.NumberFormat(language, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(value),
    percent: (value: number) => new Intl.NumberFormat(language, { style: "percent", maximumFractionDigits: 0 }).format(value),
    seconds: (value: number) =>
      new Intl.NumberFormat(language, { style: "unit", unit: "second", unitDisplay: "short", minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(value),
  };
}

/** A slider's value, kept to the decimals of its step (0.1 → one, 0.05 → two). */
function stepped(value: string, step: number): number {
  const decimals = String(step).split(".")[1]?.length ?? 0;
  return Number(Number(value).toFixed(decimals));
}


export function ConversationSettingsView({ viewModel }: { viewModel: VoiceSettingsViewModel }): ReactNode {
  const t = useText();
  const { language } = useTexts();
  const state = useStateValue(viewModel.state);
  const formats = useFormats(language);
  const { preferences } = state;
  const voices = VoiceSettingsState.voices(state);
  const voice = VoiceSettingsState.voice(state);
  const koeVoice = VoiceSettingsState.koeVoice(state);
  const languages = VoiceSettingsState.languages(state);
  const app = useAppContext();
  const behavior = voiceBehaviorOf(app);
  const flags = useStateValue(behavior.state);
  const notifications = notificationPreferencesOf(app);
  const notices = useStateValue(notifications.state);
  const [toneFailed, setToneFailed] = useState(false);
  useEffect(() => app.store(NOTIFICATIONS_STORE_ID).onSave?.(saved => {
    if (!saved) notifications.reload();
    setToneFailed(!saved);
  }), [app, notifications]);
  const [managing, setManaging] = useState(false);
  const pickerId = useId();
  const recognizer = VoiceSettingsState.parakeet(state);
  const inputOff = recognizer?.state.kind !== "installed";
  const available = VoiceSettingsState.available(state);
  const replyOff = available.length === 0;
  const options = available.map(each => ({ value: each.id, label: voiceDisplayName(each) }));
  const picker = (koe: boolean) => {
    const kind = koe ? "koe" : "voice";
    const id = pickerId + kind;
    return (
      <FormRow controlId={id} label={t(koe ? "koe_voice" : "voice")} detail={koe ? t("conversation_koe_hint") : undefined}>
        <div className="koe-voice-model-actions">
          <Select
            id={id}
            data-setting={koe ? "koe-voice" : "voice"}
            disabled={replyOff}
            value={(koe ? koeVoice : voice)?.id ?? ""}
            options={koe ? [{ value: "", label: t("conversation_same") }, ...options] : replyOff ? [{ value: "", label: t("none") }] : options}
            onChange={(value) => koe ? viewModel.setKoeVoice(value || null) : viewModel.setVoice(value)}
          />
          <TestButton kind={kind} label={t(koe ? "test_koe_voice" : "test_voice")} speaking={state.speaking}
            disabled={state.voiceModeOn || replyOff} onClick={() => viewModel.test(kind)} />
        </div>
      </FormRow>
    );
  };
  if (state.allVoices === null) return (
    <div className="koe-voice-settings-line" role="status"><Spinner />{t("loading_voices")}</div>
  );
  return (
    <>
      <FormGroup data-group="language" title={t("voice_mode")} icon="waveform">
        <FormRow label={t("language_header")} detail={t("conversation_language_hint")}>
          <Select data-setting="language" value={state.locale} disabled={!languages.length}
            options={languages.map(tag => ({ value: tag, label: languageName(tag, language) }))}
            onChange={value => viewModel.setLanguage(value)} />
        </FormRow>
        <FormRow label={t("conversation_transfer")} detail={t("conversation_transfer_hint")}>
          <Switch data-setting="voice-handoff" checked={flags.voiceHandoff} onChange={voiceHandoff => behavior.update({ voiceHandoff })} />
        </FormRow>
        <FormRow label={t("conversation_headphones")} detail={t("conversation_headphones_hint")}>
          <Switch data-setting="headphones" checked={preferences.stopOnHeadphonesLost} onChange={on => viewModel.setStopOnHeadphonesLost(on)} />
        </FormRow>
        <FormRow label={t("conversation_launch")} detail={t("conversation_launch_hint")}>
          <Switch data-setting="auto-activate-voice" checked={flags.autoActivateVoice} onChange={autoActivateVoice => behavior.update({ autoActivateVoice })} />
        </FormRow>
      </FormGroup>

      <FormGroup data-group="detection" title={t("conversation_input")} icon="mic" data-unavailable={inputOff}>
        {recognizer ? <ModelRow model={recognizer} name={t("voice_settings_recognizer")} viewModel={viewModel} /> :
          <FormRow label={t("voice_settings_recognizer")} detail={t("voice_recognizer_checking")}><Spinner /></FormRow>}
        <SliderRow setting="silence" disabled={inputOff} label={t("conversation_silence")} detail={t("conversation_silence_hint")}
          min={VoiceSilence.MIN_SEC} max={VoiceSilence.MAX_SEC} step={VoiceSilence.STEP_SEC} value={preferences.silenceSec}
          shown={formats.seconds(preferences.silenceSec)} onChange={value => viewModel.setSilence(value)} />
        <FormRow label={t("conversation_transcript")} detail={t("conversation_transcript_hint")}>
          <Switch data-setting="show-live-transcript" disabled={inputOff} checked={flags.showLiveTranscript}
            onChange={showLiveTranscript => behavior.update({ showLiveTranscript })} />
        </FormRow>
        <FormRow label={t("conversation_check")} detail={t("conversation_check_hint")}>
          <Button data-action="voice-test" disabled={inputOff || !viewModel.canOpenVoiceTest} onClick={() => viewModel.openVoiceTest()}>
            {t("conversation_try")}
          </Button>
        </FormRow>
        {BARGE_IN_AVAILABLE ? (
          <FormRow label={t("voice_barge_in")} detail={t("voice_barge_in_description")}>
            <Switch data-setting="barge-in" disabled={inputOff} checked={preferences.bargeIn} onChange={on => viewModel.setBargeIn(on)} />
          </FormRow>
        ) : null}
      </FormGroup>

      <FormGroup data-group="voice" title={t("conversation_reply")} icon="speaker.wave.2.fill" data-unavailable={replyOff}
        footer={state.voiceModeOn ? t("voice_settings_test_busy") : undefined}>
        <FormRow label={t("conversation_voices")} detail={replyOff ?
          <span className="koe-voice-missing">{t(voices.length ? "conversation_need_voice" : "voice_settings_no_voices")}</span> : t("conversation_manage_hint")}>
          <Button data-action="manage" disabled={!voices.length} onClick={() => setManaging(true)}>
            {t(replyOff ? "conversation_download" : "conversation_manage")}
          </Button>
        </FormRow>
        {picker(false)}
        {picker(true)}
        <SliderRow setting="speed" label={t("speed")} disabled={replyOff}
          min={VoiceSpeed.MIN} max={VoiceSpeed.MAX} step={VoiceSpeed.STEP} value={preferences.speed}
          shown={t("voice_settings_speed_value", formats.speed(preferences.speed))} onChange={value => viewModel.setSpeed(value)} />
        <FormRow label={t("conversation_read")} detail={t("conversation_read_hint")}>
          <Switch data-setting="auto-read-last-message" disabled={replyOff} checked={flags.autoReadLastMessage}
            onChange={autoReadLastMessage => behavior.update({ autoReadLastMessage })} />
        </FormRow>
      </FormGroup>

      <FormGroup data-group="tones" title={t("conversation_sounds")} icon="bell.badge"
        footer={toneFailed ? <span role="alert" className="koe-voice-missing">{t("voice_settings_save_failed")}</span> : undefined}>
        <FormRow label={t("conversation_tones")} detail={t("conversation_tones_hint")}>
          <Switch data-setting="tones" checked={preferences.tones.enabled} onChange={on => viewModel.setTonesEnabled(on)} />
        </FormRow>
        {preferences.tones.enabled ? TONE_VOLUMES.map(kind => {
          const value = toneVolume(preferences.tones, kind);
          return <SliderRow key={kind} setting={`volume-${kind}`} label={t(VOLUME_TEXTS[kind])}
            min={0} max={1} step={0.05} value={value} shown={formats.percent(value)} onChange={next => viewModel.setVolume(kind, next)} />;
        }) : null}
        <FormRow label={t("conversation_notify")} detail={t("conversation_notify_hint")}>
          <Switch data-setting="other-session-tone" checked={notices.otherSessionTone}
            onChange={otherSessionTone => notifications.update({ otherSessionTone })} />
        </FormRow>
      </FormGroup>

      <Dialog open={managing} title={t("conversation_voices")} cancel={{ label: t("close"), onAction: () => setManaging(false) }}>
        <FormGroup footer={t("conversation_offline")}>
          {voices.map(each => {
            const model = state.models.find(entry => entry.id === each.model);
            if (!model) return null;
            const shared = model.voices.filter(id => id !== each.id).map(id => {
              const other = state.allVoices?.find(v => v.id === id);
              const name = voiceDisplayName(other ?? { id, name: id });
              // Some names occur in two languages in the same download.
              return other && other.locale !== each.locale ? name + " (" + languageName(other.locale, language) + ")" : name;
            });
            return <ModelRow key={each.id} model={model} voiceId={each.id} name={voiceDisplayName(each)} shared={shared} viewModel={viewModel} />;
          })}
        </FormGroup>
      </Dialog>
    </>
  );
}

/**
 * A slider on its row: the label (and its detail) on the left, the slider and its value right-aligned in secondary
 * text on the right, as the Mac's `HStack { Text; Slider; Text }` (SharedConversationSettingsView.swift).
 */
function SliderRow(props: {
  setting: string;
  disabled?: boolean;
  label: string;
  detail?: string;
  min: number;
  max: number;
  step: number;
  value: number;
  shown: string;
  onChange: (value: number) => void;
}): ReactNode {
  const id = useId();
  return (
    <FormRow label={props.label} detail={props.detail} controlId={id}>
      <div className="koe-voice-slider">
        <input
          id={id}
          type="range"
          disabled={props.disabled}
          className="koe-voice-slider-control"
          data-setting={props.setting}
          min={props.min}
          max={props.max}
          step={props.step}
          value={props.value}
          onChange={(event) => props.onChange(stepped(event.target.value, props.step))}
        />
        <output htmlFor={id} className="koe-voice-slider-value">
          {props.shown}
        </output>
      </div>
    </FormRow>
  );
}

function TestButton(props: { kind: "voice" | "koe"; label: string; speaking: "voice" | "koe" | null; disabled: boolean; onClick: () => void }): ReactNode {
  const t = useText();
  const mine = props.speaking === props.kind;
  return (
    <Button
      icon={mine ? "stop.fill" : "play.fill"}
      data-action={`test-${props.kind}`}
      data-speaking={mine}
      disabled={props.disabled || (props.speaking !== null && !mine)}
      onClick={props.onClick}
      aria-label={mine ? t("stop") : props.label}
      title={mine ? t("stop") : props.label}
    />
  );
}

/**
 * One model: its name over its state and size, and on the right its small buttons (download, cancel, delete with a
 * confirmation). A running download shows the shared progress bar beside «Cancelar», so the row keeps its height.
 */
function ModelRow({
  model,
  name,
  voiceId,
  shared = [],
  viewModel,
}: {
  model: ModelEntry;
  /** The voice's name, or Parakeet's. */
  name: string;
  /** The voice the row is for; none for the recognizer. */
  voiceId?: string;
  shared?: string[];
  viewModel: VoiceSettingsViewModel;
}): ReactNode {
  const t = useText();
  const { language } = useTexts();
  const [confirming, setConfirming] = useState(false);
  const size = (bytes: number) => formatBytes(bytes, language);
  const state = model.state;
  const partial = (state.kind === "absent" || state.kind === "failed") && (state.partialBytes ?? 0) > 0 ? (state.partialBytes ?? 0) : 0;
  let status: string;
  let action: ReactNode = null;
  const download = (
    <Button size="sm" data-action="download" onClick={() => viewModel.download(model.id)}>
      {partial > 0 ? t("plan_resume") : t("voice_model_download")}
    </Button>
  );
  switch (state.kind) {
    case "downloading":
      status = t("voice_settings_model_downloading", size(state.bytes), size(state.totalBytes || model.downloadBytes));
      action = (
        <>
          <Progress className="koe-voice-model-progress" value={state.bytes} total={state.totalBytes || model.downloadBytes} aria-label={name} />
          <Button size="sm" data-action="cancel" onClick={() => viewModel.cancel(model.id)}>
            {t("cancel")}
          </Button>
        </>
      );
      break;
    case "installing":
      status = t("voice_settings_model_installing");
      break;
    case "installed":
      status = state.localCopy
        ? t("voice_settings_model_local_copy", state.dir ?? size(model.installedBytes))
        : t("voice_settings_model_installed", size(model.installedBytes));
      if (state.localCopy !== true) {
        action = (
          <Button size="sm" data-action="delete" onClick={() => setConfirming(true)}>
            {t(model.kind === "recognizer" ? "parakeet_delete" : "delete")}
          </Button>
        );
      }
      break;
    case "failed":
      status = t(modelFailureKey(state.error), model.kind === "recognizer" ? t("conversation_recognizer_name") : name);
      action = download;
      break;
    default:
      status = partial > 0 ? t("voice_settings_model_partial", size(partial), size(model.downloadBytes)) : t("voice_settings_model_absent", size(model.downloadBytes));
      action = download;
  }
  if (model.kind === "recognizer" && state.kind === "absent" && !partial) {
    status = t("conversation_need_recognizer") + " · " + size(model.downloadBytes);
  }
  return (
    <div className="koe-voice-model" data-model={model.id} data-voice={voiceId} data-state={state.kind}>
      <FormRow label={name} detail={<span data-role="status">{status}</span>}>
        <div className="koe-voice-model-actions">{action}</div>
      </FormRow>
      {confirming && state.kind === "installed" ? (
        <div className="koe-voice-model-confirm" role="alertdialog" aria-label={t("delete")}>
          <span className="koe-voice-model-confirm-text">
            {t("voice_settings_delete_confirm", name, size(model.installedBytes))}
            {shared.length > 0 && " " + t(shared.length === 1 ? "conversation_shared_one" : "conversation_shared_many",
              new Intl.ListFormat(language).format(shared))}
          </span>
          <Button size="sm" data-action="cancel-delete" onClick={() => setConfirming(false)}>
            {t("cancel")}
          </Button>
          <Button
            size="sm"
            variant="destructive"
            data-action="confirm-delete"
            onClick={() => {
              setConfirming(false);
              viewModel.remove(model.id);
            }}
          >
            {t("delete")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

function AudioDiagnostics({ viewModel }: { viewModel: VoiceSettingsViewModel }) {
  const t = useText();
  const state = useStateValue(viewModel.state);
  const inputOff = VoiceSettingsState.parakeet(state)?.state.kind !== "installed";
  return (
    <FormGroup>
      <FormRow label={t("voice_keep_audio")} detail={t("voice_keep_audio_description")}>
        <Switch data-setting="keep-audio" disabled={inputOff} checked={state.preferences.keepAudio} onChange={on => viewModel.setKeepAudio(on)} />
      </FormRow>
    </FormGroup>
  );
}
