/*
 * A process's state in words and its dot: the Mac's `L10n.processState` and
 * `ProjectProcessStateStyle`, the same in every place that shows one. «En marcha» and «Parado» are @koe/shell's
 * texts; the rest are imported by @koe/project.
 */
import { TextsProvider, createTexts } from "@koe/texts";
import type { ProjectProcess, ProjectProcessState } from "@koecode/koewire";
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { ProcessStateDot, ProcessStateLabel, processStateView } from "../src/index";

afterEach(cleanup);

function process(state: ProjectProcessState, exitCode?: number): ProjectProcess {
  return {
    id: "w",
    projectId: "c56a4180-65aa-42ec-a945-5fd21dec0538",
    rev: 1,
    name: "Web",
    command: "npm run dev",
    createdAt: 0,
    state,
    ...(exitCode === undefined ? {} : { exitCode }),
  };
}

function shown(item: ProjectProcess, language: "es" | "en" = "es"): { text: string; dot: string | null } {
  const texts = createTexts(language, { onMissing: (key) => expect.fail(`missing text ${key}`) });
  const { container } = render(
    <TextsProvider texts={texts}>
      <ProcessStateLabel process={item} />
    </TextsProvider>,
  );
  const label = container.querySelector(".koe-process-state");
  const text = label?.textContent ?? "";
  const dot = label?.querySelector(".koe-process-dot")?.getAttribute("data-color") ?? null;
  cleanup();
  return { text, dot };
}

describe("processState", () => {
  it("each state reads as the Mac's, with its dot: running green, stopping orange, failed red, the rest grey", () => {
    expect(shown(process("idle"))).toEqual({ text: "Sin arrancar", dot: "gray" });
    expect(shown(process("running"))).toEqual({ text: "En marcha", dot: "green" });
    expect(shown(process("stopping"))).toEqual({ text: "Parando…", dot: "orange" });
    expect(shown(process("stopped"))).toEqual({ text: "Parado", dot: "gray" });
    expect(shown(process("exited", 0))).toEqual({ text: "Terminado", dot: "gray" });
    expect(shown(process("failed", 2))).toEqual({ text: "Falló (código 2)", dot: "red" });
    expect(shown(process("failed", 1), "en")).toEqual({ text: "Failed (exit 1)", dot: "red" });
  });

  it("a run that could not be launched fails with -1, a code is never grouped, and a state not known reads as stopped", () => {
    expect(shown(process("failed")).text).toBe("Falló (código -1)");
    expect(shown(process("failed", 13_000)).text).toBe("Falló (código 13000)");
    expect(shown(process("hibernating" as ProjectProcessState))).toEqual({ text: "Parado", dot: "gray" });
  });

  it("the dot alone is the label's, and the view names the phase", () => {
    const { container } = render(<ProcessStateDot process={process("running")} />);
    expect(container.querySelector(".koe-process-dot")?.getAttribute("data-color")).toBe("green");
    expect(processStateView(process("exited", 0))).toEqual({ phase: "finished", text: "process_state_finished", args: [], color: "gray" });
    expect(processStateView(process("failed", 3))).toEqual({ phase: "failed", text: "process_state_failed", args: ["3"], color: "red" });
  });
});
