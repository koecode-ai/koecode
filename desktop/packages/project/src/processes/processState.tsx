import { StatusDot } from "@koe/shell";
import { type TextArguments, type TextKey, useText } from "@koe/texts";
import type { ProjectProcess } from "@koecode/koewire";
import { type ProcessPhase, processPhase } from "./ProcessDraft";
import "./processes.css";

/** The colour of a process's dot (the Mac's `ProjectProcessStateStyle`): running green, stopping orange, failed red, the rest grey. */
export type ProcessDotColor = "green" | "orange" | "red" | "gray";

/** A process's state as every place that shows one tells it: its phase, its words and its dot. */
export interface ProcessStateView {
  readonly phase: ProcessPhase;
  /** The text key of the state in words (the Mac's `L10n.processState`). */
  readonly text: TextKey;
  /** Its arguments: the exit code of «Falló (código N)», as a string so that it is never grouped (`%d` on the Mac). */
  readonly args: TextArguments[TextKey];
  readonly color: ProcessDotColor;
}

const TEXTS: Readonly<Record<ProcessPhase, TextKey>> = {
  idle: "process_state_idle",
  running: "process_state_running",
  stopping: "process_state_stopping",
  stopped: "process_state_stopped",
  finished: "process_state_finished",
  failed: "process_state_failed",
};

const COLORS: Readonly<Record<ProcessPhase, ProcessDotColor>> = {
  idle: "gray",
  running: "green",
  stopping: "orange",
  stopped: "gray",
  finished: "gray",
  failed: "red",
};

/** How `process`'s state reads: «Sin arrancar», «En marcha», «Parando…», «Parado», «Terminado», «Falló (código N)». */
export function processStateView(process: ProjectProcess): ProcessStateView {
  const phase = processPhase(process);
  // As Android: a failure without a code (never seen) reads as -1, the code of a run that could not be launched.
  const args: TextArguments[TextKey] = phase === "failed" ? [String(process.exitCode ?? -1)] : [];
  return { phase, text: TEXTS[phase], args, color: COLORS[phase] };
}

/** The shared status dot in a state's colour: grey is the Mac's `.secondary` at 50 %, the stopped dot. */
function StateDot({ color }: { color: ProcessDotColor }) {
  return color === "gray" ? (
    <StatusDot state="stopped" className="koe-process-dot" data-color={color} />
  ) : (
    <StatusDot tint={color} className="koe-process-dot" data-color={color} />
  );
}

/** The dot of `process`'s state, alone (the chips of the project bar and the dock's tabs). */
export function ProcessStateDot({ process }: { process: ProjectProcess }) {
  return <StateDot color={processStateView(process).color} />;
}

/** `process`'s state in words with its dot before them (the panel's rows). */
export function ProcessStateLabel({ process }: { process: ProjectProcess }) {
  const t = useText();
  const view = processStateView(process);
  return (
    <span className="koe-process-state" data-phase={view.phase}>
      <StateDot color={view.color} />
      <span className="koe-process-state-text">{t(view.text, ...view.args)}</span>
    </span>
  );
}
