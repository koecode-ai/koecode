/*
 * The voice tag of the Agent tab's status bar (the Mac's `SharedStatusBarView.voiceModeIndicator`,
 * apple/Shared/Views/SharedStatusBarView.swift): the wave and «Modo voz» in green on green at 10 %, shown only
 * while voice is on in that session; otherwise it paints nothing and takes no space. The voice state is the colour
 * of «Finalizar» in the chat bar; here it is only the tooltip.
 */
import { Icon, useStateValue } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { type TextKey, useText } from "@koe/texts";
import { voiceBar } from "../mode/running";
import { VoiceState } from "../fsm/VoiceState";
import type { ReadonlyState } from "../state/StateValue";
import { voiceStateLabelKey } from "../mode/VoiceStateLabels";
import type { VoiceUiState } from "../mode/VoiceUiState";
import { voiceIn } from "../mode/VoiceViewModel";
import { useVoiceState } from "./useVoiceState";
import "./voice.css";

/** The px size of the tag's wave: the Mac's 10 pt. */
const TAG_ICON_SIZE = 10;

/** The text key of what the indicator says for `sessionRef`; null when voice is not on there. */
export function voiceIndicatorLabel(ui: VoiceUiState, sessionRef: SessionRef): TextKey | null {
  if (!ui.running || !voiceIn(ui, sessionRef)) return null;
  // Asked of the other devices: it is starting.
  if (ui.state === VoiceState.Inactive) return ui.claiming ? voiceStateLabelKey(VoiceState.Initializing) : null;
  return voiceStateLabelKey(ui.state, ui.micMuted);
}

/** The indicator over the bar's state (`ui`); the tests give their own. */
export function VoiceStatusIndicatorView({ ui, sessionRef }: { ui: ReadonlyState<VoiceUiState>; sessionRef: SessionRef }) {
  const t = useText();
  const state = useVoiceState(ui);
  const label = voiceIndicatorLabel(state, sessionRef);
  if (label === null) return null;
  return (
    <span className="koe-voice-indicator" data-voice-state={state.state.rawValue} title={t(label)}>
      <Icon name="waveform" size={TAG_ICON_SIZE} />
      <span className="koe-voice-indicator-mode">{t("voice_mode")}</span>
    </span>
  );
}

/** The indicator of `sessionRef` in the running app. */
export function VoiceStatusIndicator({ sessionRef }: { sessionRef: SessionRef }) {
  const viewModel = useStateValue(voiceBar);
  if (viewModel === null) return null;
  return <VoiceStatusIndicatorView ui={viewModel.ui} sessionRef={sessionRef} />;
}
