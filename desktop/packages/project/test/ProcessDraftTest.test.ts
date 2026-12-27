/*
 * Android's `ProcessDraftTest`, case by case with the same names: the editor's checks, the Mac's
 * (`ProjectProcessesPanel.validate`), and what `process.define` gets. Then what this app adds: the Mac's
 * `process_error_*` text of each check, and why a `process.define` the engine answered did not go.
 *
 * What changes: Kotlin's `copy` is `ProcessDraft.with`, `ProcessDraft.new()` is `ProcessDraft.create()`, and the
 * draft's error is a tagged object (`{ kind: "name_taken", name }`), not a sealed class.
 */
import { CallError } from "@koe/koewire-client";
import { ActionResult } from "@koe/state";
import { createTexts } from "@koe/texts";
import type { ProjectProcess } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { ProcessDraft, ProcessDraftError, ProcessPhase, processDraftErrorText } from "../src/index";

const P1 = "c56a4180-65aa-42ec-a945-5fd21dec0538";
const web: ProjectProcess = { id: "w", projectId: P1, rev: 1, name: "Web", command: "npm run dev", createdAt: 0, state: "idle" };

function draft(name: string, command = "make", id = "n"): ProcessDraft {
  return new ProcessDraft({ id, isNew: id === "n", name, command });
}

describe("ProcessDraftTest", () => {
  it("name and command must not be blank once trimmed, the name first", () => {
    expect(draft("  \n", "").validate([])).toEqual(ProcessDraftError.nameRequired);
    expect(draft("Docs", " \t ").validate([])).toEqual(ProcessDraftError.commandRequired);
    expect(draft("Docs").validate([])).toBeNull();
  });

  it("the name is unique in the project regardless of case, except for the process itself", () => {
    expect(draft(" WEB ").validate([web])).toEqual(ProcessDraftError.nameTaken("WEB"));
    // Its own name.
    expect(draft("web", "make", "w").validate([web])).toBeNull();
    expect(draft("Website").validate([web])).toBeNull();
  });

  it("process define gets the fields trimmed, a blank folder or URL as none, and the draft's id", () => {
    const params = new ProcessDraft({ id: "n", isNew: true, name: " Docs ", command: " npm run docs ", folder: " site ", url: "   " }).params(P1);
    expect(params).toEqual({ projectId: P1, processId: "n", name: "Docs", command: "npm run docs", folder: "site" });
  });

  it("an edited process keeps its fields and id, and each new one gets its own id", () => {
    const edited = ProcessDraft.of({ ...web, folder: "app", url: "http://localhost:4200" });
    expect(edited).toEqual(new ProcessDraft({ id: "w", isNew: false, name: "Web", command: "npm run dev", folder: "app", url: "http://localhost:4200" }));
    expect(ProcessDraft.create().id).not.toBe(ProcessDraft.create().id);
    expect(ProcessDraft.create().isNew).toBe(true);
  });

  it("the states read as the iPhone's", () => {
    expect(ProcessPhase.of("exited")).toBe("finished");
    expect(ProcessPhase.of("failed")).toBe("failed");
    expect(ProcessPhase.of("paused" as ProjectProcess["state"])).toBe("stopped");
    expect(new Set(ProcessPhase.all.filter((phase) => ProcessPhase.isAlive(phase)))).toEqual(new Set(["running", "stopping"]));
  });

  // --- Beyond Android -------------------------------------------------------------------------------

  it("each check made here shows the Mac's process_error text, and nothing of the engine's", () => {
    const es = createTexts("es").t;
    const shown = (error: ProcessDraftError | null): string | undefined => {
      const text = error === null ? undefined : processDraftErrorText(error);
      return text === undefined ? undefined : es(text.key, ...text.args);
    };
    expect(shown(draft("").validate([]))).toBe("Ponle un nombre al proceso.");
    expect(shown(draft("Docs", "").validate([]))).toBe("Escribe el comando que hay que ejecutar.");
    expect(shown(draft("web ").validate([web]))).toBe("Ya hay un proceso llamado «web» en este proyecto.");
    expect(processDraftErrorText({ kind: "problem", problem: "failed" })).toBeUndefined();
  });

  it("a process define that did not go is the engine's reason, or how it ended", () => {
    const detail = { code: "process_error_name_taken", text: "There is already a process called “Web” in this project." };
    const define = "process.define";
    expect(ProcessDraftError.of(ActionResult.done(undefined))).toBeNull();
    expect(ProcessDraftError.of(ActionResult.notConnected)).toEqual({ kind: "problem", problem: "not_connected" });
    expect(ProcessDraftError.of(ActionResult.unavailable)).toEqual({ kind: "problem", problem: "unavailable" });
    expect(ProcessDraftError.of(ActionResult.failed(CallError.remote(define, { code: "conflict", message: "taken", detail })))).toEqual({ kind: "engine", detail });
    // A refusal without a reason, or no answer: «no se pudo».
    expect(ProcessDraftError.of(ActionResult.failed(CallError.remote(define, { code: "internal", message: "boom" })))).toEqual({ kind: "problem", problem: "failed" });
    expect(ProcessDraftError.of(ActionResult.failed(CallError.timeout(define, 10_000)))).toEqual({ kind: "problem", problem: "failed" });
  });

  it("a draft takes what is typed and keeps its id", () => {
    const typed = ProcessDraft.of(web).with({ name: "Web 2", url: "http://localhost:3000" });
    expect([typed.id, typed.isNew, typed.name, typed.command, typed.url]).toEqual(["w", false, "Web 2", "npm run dev", "http://localhost:3000"]);
  });
});
