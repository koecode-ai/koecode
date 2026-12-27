/*
 * The voice test (the iPhone's `VoiceTestView`, Android's `VoiceTestScreen`): its steps getting ready, the download of
 * the voice it lacks (one download, whatever models it is made of), «Empezar prueba», the phrase heard and read back,
 * and «Probar de nuevo». It is optional in the welcome and also available in Settings.
 */
import {
  Button,
  Dialog,
  type IconName,
  OnboardingPage,
  type OnboardingPageInset,
  Progress,
  type Tint,
  useStateValue,
} from "@koe/shell";
import { type TextKey, useText, useTexts } from "@koe/texts";
import { type ReactNode, useEffect, useState } from "react";
import { formatBytes, VoiceMeter } from "../bar/VoiceBar";
import { useVoiceState } from "../bar/useVoiceState";
import { captureFailureKey, modelFailureKey } from "../mode/VoiceFailureTexts";
import { runningVoice, voiceTestOpen } from "../mode/running";
import { VOICE_TEST_STEPS, VoiceTestFailure, type VoiceTestPhase, type VoiceTestViewModel } from "./VoiceTestViewModel";
import "./trial.css";

/** Where the welcome's «Probar la voz» goes: between the requirements (100) and remote access (300), as the engines' feature leaves it. */
export const VOICE_TEST_WELCOME_ORDER = 200;

/** The text of each failure; the microphone's says why when the engine said it (no device, busy…). */
function failureKey(phase: Extract<VoiceTestPhase, { kind: "Failed" }>): TextKey {
  switch (phase.failure) {
    case VoiceTestFailure.Playback:
      return "voice_error";
    case VoiceTestFailure.ModelLoad:
      return "model_load_error";
    case VoiceTestFailure.MicInUse:
      return "mic_in_use_by_other_app";
    case VoiceTestFailure.CouldNotTranscribe:
      return "could_not_transcribe";
    default:
      return phase.capture === null ? "voice_capture_failed" : captureFailureKey(phase.capture);
  }
}

/** What a page of the welcome is told about its «Siguiente» (`OnboardingStep.render`'s context). */
interface WelcomeForward {
  /** Only a successful trial completes this step. */
  setReady?: ((ready: boolean) => void) | undefined;
}

/** A voice test of the running app, alive while shown: it starts when it appears and frees the models when it goes. */
export function VoiceTest({ place = "page", setReady }: { place?: OnboardingPageInset } & WelcomeForward): ReactNode {
  const running = useStateValue(runningVoice);
  const factory = running?.testModel ?? null;
  const [viewModel, setViewModel] = useState<VoiceTestViewModel | null>(null);
  useEffect(() => {
    if (factory === null) {
      setViewModel(null);
      return;
    }
    const model = factory();
    setViewModel(model);
    model.start();
    return () => model.close();
  }, [factory]);
  return viewModel === null ? null : (
    <VoiceTestView viewModel={viewModel} openMicrophonePrivacy={running?.openMicrophonePrivacy ?? null} place={place} setReady={setReady} />
  );
}

export function VoiceTestWelcomeStep(forward: WelcomeForward): ReactNode {
  return <VoiceTest {...forward} />;
}

/**
 * The test as the shared dialog over Settings, while {@link voiceTestOpen} says so: the dialog's title, «Cerrar» and
 * Escape close it. Closing it leaves voice mode off.
 */
export function VoiceTestDialog(): ReactNode {
  const t = useText();
  const open = useStateValue(voiceTestOpen);
  return (
    <Dialog open={open} title={t("voice_test_title")} className="koe-voice-test-dialog" cancel={{ label: t("close"), onAction: () => voiceTestOpen.set(false) }}>
      <VoiceTest place="inset" />
    </Dialog>
  );
}

/** The large symbol over the test in each phase, and its colour (apple/Shared/Views/VoiceTestView.swift). */
const PHASE_SYMBOLS: Readonly<Record<VoiceTestPhase["kind"], { symbol: IconName; tint: Tint }>> = {
  Loading: { symbol: "mic.circle", tint: "blue" },
  NeedsModels: { symbol: "mic.circle", tint: "blue" },
  Ready: { symbol: "mic.circle", tint: "blue" },
  Listening: { symbol: "waveform.circle", tint: "blue" },
  Speaking: { symbol: "speaker.wave.2.circle", tint: "green" },
  Completed: { symbol: "checkmark.circle.fill", tint: "green" },
  Failed: { symbol: "exclamationmark.circle", tint: "red" },
  MicDenied: { symbol: "mic.slash.circle", tint: "var(--koe-text-secondary)" },
};

/**
 * The test over `viewModel`, as the Mac's onboarding draws it (apple/Shared/Views/VoiceTestView.swift): the
 * phase's symbol, the title, the phase's sentence as the subtitle, and what the phase shows under it.
 *
 * @param openMicrophonePrivacy opens the system's privacy settings of the microphone, offered when the system denies
 *   it (Windows and macOS); none where there are none.
 * @param place `page` in the welcome, with its title; `inset` in the dialog, whose title it already has.
 * @param setReady reports a successful round trip to the welcome.
 */
export function VoiceTestView({
  viewModel,
  openMicrophonePrivacy = null,
  place = "page",
  setReady,
}: {
  viewModel: VoiceTestViewModel;
  openMicrophonePrivacy?: (() => void) | null;
  place?: OnboardingPageInset;
} & WelcomeForward): ReactNode {
  const t = useText();
  const { language } = useTexts();
  const phase = useVoiceState(viewModel.phase);
  const download = phase.kind === "NeedsModels" ? phase.download.state : null;
  useEffect(() => {
    if (phase.kind === "Completed") setReady?.(true);
  }, [phase.kind, setReady]);
  let subtitle: ReactNode;
  let body: ReactNode = null;
  switch (phase.kind) {
    case "Loading":
      subtitle = t("welcome_voice_permission");
      body = <Progress className="koe-voice-test-progress" total={VOICE_TEST_STEPS.length} value={VOICE_TEST_STEPS.indexOf(phase.step) + 1} />;
      break;
    case "MicDenied":
      subtitle = <span role="alert">{openMicrophonePrivacy === null ? t("welcome_voice_linux") : t("microphone_permission_denied")}</span>;
      body = (
        <Actions>
          {openMicrophonePrivacy !== null && <Button variant="primary" data-action="open-microphone-privacy" onClick={openMicrophonePrivacy}>{t("open_settings")}</Button>}
          <Action id="retry" label={t("retry")} onClick={() => viewModel.start()} />
        </Actions>
      );
      break;
    case "NeedsModels": {
      const { bytes, totalBytes, error } = phase.download;
      const voice = t("voice_test_the_voice");
      const cancel = (
        <Actions>
          <Action id="cancel-models" label={t("cancel")} onClick={() => viewModel.cancelModels()} />
        </Actions>
      );
      switch (phase.download.state) {
        case "absent":
          subtitle = t("welcome_voice_permission");
          body = (
            <Actions>
              <Button variant="primary" data-action="download-models" onClick={() => viewModel.downloadModels()}>
                {t("voice_model_download")} <span>{formatBytes(totalBytes, language)}</span>
              </Button>
            </Actions>
          );
          break;
        case "downloading":
          subtitle = <span role="status">{t("voice_model_downloading", voice, formatBytes(bytes, language), formatBytes(totalBytes, language))}</span>;
          body = (
            <>
              <Progress className="koe-voice-test-progress" total={totalBytes} value={bytes} />
              {cancel}
            </>
          );
          break;
        case "installing":
          subtitle = <span role="status">{t("voice_model_installing", voice)}</span>;
          body = (
            <>
              <Progress className="koe-voice-test-progress" />
              {cancel}
            </>
          );
          break;
        case "failed":
          subtitle = <span role="alert">{t(modelFailureKey(error ?? ""), voice)}</span>;
          body = (
            <Actions>
              <Action id="download-models" label={t("retry")} onClick={() => viewModel.downloadModels()} />
            </Actions>
          );
          break;
      }
      break;
    }
    case "Ready":
      subtitle = t("voice_test_ready");
      body = (
        <Actions>
          <Button variant="primary" size="lg" icon="mic.fill" data-action="start-test" onClick={() => viewModel.startTest()}>
            {t("start_test")}
          </Button>
        </Actions>
      );
      break;
    case "Listening":
      subtitle = <span role="status">{t("listening")}</span>;
      body = (
        <>
          <span className="koe-voice-test-meter">
            <VoiceMeter level={viewModel.level} active />
          </span>
          {phase.partial !== "" && <Heard locale={viewModel.locale} text={t("voice_test_heard", phase.partial)} />}
          <p className="koe-voice-test-hint">{t("will_detect_automatically")}</p>
        </>
      );
      break;
    case "Speaking":
      subtitle = <span role="status">{t("playing_response")}</span>;
      body = <Heard locale={viewModel.locale} text={t("voice_test_heard", phase.heard)} />;
      break;
    case "Completed":
      subtitle = <span role="status">{t("voice_test_success")}</span>;
      body = (
        <>
          <Heard locale={viewModel.locale} text={t("voice_test_heard", phase.heard)} />
          <Actions>
            <Action id="retry-test" label={t("retry_test")} onClick={() => viewModel.retry()} />
          </Actions>
        </>
      );
      break;
    case "Failed":
      subtitle = <span role="alert">{t(failureKey(phase))}</span>;
      body = (
        <Actions>
          <Action id="retry" label={t("retry")} onClick={() => viewModel.retry()} />
        </Actions>
      );
      break;
  }
  const { symbol, tint } = PHASE_SYMBOLS[phase.kind];
  return (
    <OnboardingPage
      place={place}
      className="koe-voice-test"
      data-phase={phase.kind}
      data-download={download ?? undefined}
      symbol={symbol}
      symbolTint={tint}
      title={place === "inset" ? undefined : phase.kind === "Loading" || phase.kind === "NeedsModels" ? t("welcome_voice_preparing") : t("voice_test_title")}
      subtitle={subtitle}
    >
      {body}
    </OnboardingPage>
  );
}

/** What was heard, in the voice's language, on the card the Mac shows it on (VoiceTestView.swift). */
function Heard({ locale, text }: { locale: string; text: string }): ReactNode {
  return (
    <p className="koe-voice-test-card koe-voice-test-heard" lang={locale}>
      {text}
    </p>
  );
}

function Actions({ children }: { children: ReactNode }): ReactNode {
  return <div className="koe-voice-test-actions">{children}</div>;
}

function Action({ id, label, onClick }: { id: string; label: string; onClick: () => void }): ReactNode {
  return (
    <Button data-action={id} onClick={onClick}>
      {label}
    </Button>
  );
}
