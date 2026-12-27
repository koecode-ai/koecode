/*
 * The agent half of voice mode against the fake engine of @koe/testing: a dictated prompt goes once through the
 * dispatcher's send queue with `voice {language}`, a permission or a question is answered once and only while it is
 * pending, by voice or by touch, «I didn't understand» sends nothing, and cancelling is `session.cancel`. No Android test of its own
 * (Android covers `AgentEffectsImpl` from `VoiceCoordinatorTest`); these are the desktop's.
 */
import { chatDrafts } from "@koe/sessions";
import { type SessionRef, refKey, sessionRef } from "@koe/state";
import { FakeHost, KoeWire, type StoreRig, settle, storeRig, requestIdOf } from "@koe/testing";
import { type PendingPermission, RpcMethods, type Session } from "@koecode/koewire";
import { beforeEach, describe, expect, it } from "vitest";
import {
  SessionAgentEffects,
  type SpokenPhrases,
  VoiceAgent,
  type VoiceError,
  VoiceEvent,
  VoicePhrases,
  VoiceSessionReader,
  VoiceState,
} from "../../src/index";
import { ManualExecutor, VoiceFsmRig } from "../../testFixtures/index";
import * as F from "./fixtures";

const ENGINE = "e1";

class Rig {
  readonly loop = new ManualExecutor();
  readonly fsm = new VoiceFsmRig();
  readonly spoken: string[] = [];
  readonly errors: VoiceError[] = [];
  readonly logged: string[] = [];
  language = "es-ES";
  readonly phrases: SpokenPhrases = new VoicePhrases({ voiceLocale: () => this.language, interfaceLanguage: () => "es" });
  readonly effects: SessionAgentEffects;
  readonly store: StoreRig;

  constructor(store: StoreRig) {
    this.store = store;
    this.effects = new SessionAgentEffects({
      agent: VoiceAgent.of(store.dispatcher),
      state: () => store.client.state.value,
      refOf: (controller) => (controller === this.fsm.controller ? this.ref : null),
      phrases: this.phrases,
      language: () => this.language,
      speak: (text) => this.spoken.push(text),
      report: (error) => this.errors.push(error),
      loop: this.loop,
      log: { log: (event) => this.logged.push(event) },
    });
  }

  get ref(): SessionRef {
    return sessionRef(ENGINE, KoeWire.S1);
  }

  get controller() {
    return this.fsm.controller;
  }

  /** The session as the engine has it now. */
  async show(session: Session): Promise<void> {
    this.store.link.current.emit(KoeWire.upsert(session));
    await settle();
    this.fsm.session = VoiceSessionReader.snapshot(this.store.client.state.value, this.ref, false, false);
  }

  /** The machine asks about `pending` (the reader's event), and waits for the spoken answer. */
  async ask(pending: PendingPermission): Promise<void> {
    await this.show(waiting(pending));
    this.fsm.goToListeningReady();
    this.fsm.send(VoiceEvent.AgentRequestedPermission(pending.tool, null, pending.allowAlways));
    this.fsm.send(VoiceEvent.TtsFinishedSpeaking);
    this.fsm.send(VoiceEvent.ReadyToneCompleted);
  }

  /**
   * Runs what was posted to the voice loop, and hands the machine's answer to the agent effects as the adapter does
   * (the rig's machine records its effects instead of running them).
   */
  drain(): void {
    const seen = this.fsm.effects.length;
    this.loop.drain();
    for (const effect of this.fsm.effects.slice(seen)) {
      if (effect.kind === "SpeakPermissionPrompt") this.spoken.push(this.effects.permissionPrompt(this.controller, effect.tool, effect.allowAlways));
      if (effect.kind === "SendPermissionResponse") this.effects.sendPermissionResponse(this.controller, effect.granted, effect.always, effect.requestId);
    }
  }

  answers() {
    return this.store.host.callsOf(RpcMethods.PermissionAnswer).map((call) => call.paramsOf(RpcMethods.PermissionAnswer));
  }

  questionAnswers() {
    return this.store.host.callsOf(RpcMethods.QuestionAnswer).map((call) => call.paramsOf(RpcMethods.QuestionAnswer));
  }
}

function waiting(pending: PendingPermission): Session {
  return { ...F.session(KoeWire.S1, { activity: "waiting_permission", pending }), rev: 2 };
}

async function rig(o: { connect?: boolean } = {}): Promise<Rig> {
  const host = new FakeHost(ENGINE);
  host.sessions = [F.session(KoeWire.S1, { activity: "working" })];
  host.seq = 10;
  return new Rig(await storeRig(host, o));
}

describe("SessionAgentEffects", () => {
  let r: Rig;

  beforeEach(async () => {
    r = await rig();
  });

  it("tells voice a blocked dictation stayed in the image draft", async () => {
    const drafts = chatDrafts(r.store.dispatcher);
    drafts.preparing.add(refKey(r.ref));
    r.fsm.goToWaitingForAgent();
    r.effects.sendToAgent(r.controller, "keep me");
    await settle();
    expect(drafts.draft(r.ref)).toBe("keep me");
    r.loop.drain();
    expect(r.fsm.state).toBe(VoiceState.ListeningReady);
    expect(r.logged).not.toContain("voice_sent");
    expect(r.store.host.callsOf(RpcMethods.SessionSend)).toHaveLength(0);
  });

  it("a dictated prompt goes once with the voice's language, and the chat marks it as dictated", async () => {
    r.effects.sendToAgent(r.controller, "¿Qué hay en el README?");
    await settle();
    const sends = r.store.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));
    expect(sends).toHaveLength(1);
    expect(sends[0]?.text).toBe("¿Qué hay en el README?");
    expect(sends[0]?.voice).toEqual({ language: "es-ES" });
    const prompt = r.store.store.state.value.chat(KoeWire.S1).get(sends[0]!.messageId);
    expect(prompt?.kind === "user" && prompt.voice).toBe(true);
    expect(r.logged).toContain("voice_sent");
  });

  it("a prompt dictated while its engine is down waits in the send queue like a typed one", async () => {
    r = await rig({ connect: false });
    r.effects.sendToAgent(r.controller, "sin conexión");
    await settle();
    expect(r.store.host.calls).toEqual([]);
    expect(r.errors).toEqual([]);
    expect(r.store.link.continuity.outbox.pending()).toHaveLength(1);
  });

  it("a dictated prompt the engine refused is retried with its voice", async () => {
    r.store.host.failing.set(RpcMethods.SessionSend.name, "internal");
    r.effects.sendToAgent(r.controller, "otra vez");
    await settle();
    const [first] = r.store.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));
    expect(first?.voice).toEqual({ language: "es-ES" });
    r.store.host.failing.clear();
    expect(r.store.dispatcher.retry(r.ref, first!.messageId)).toBe(true);
    await settle();
    const sends = r.store.host.callsOf(RpcMethods.SessionSend).map((call) => call.paramsOf(RpcMethods.SessionSend));
    expect(sends).toHaveLength(2);
    expect(sends[1]).toEqual(first);
  });

  it("a phrase nothing could be sent for is a failure for the bar", () => {
    r.effects.sendToAgent(r.controller, "   ");
    expect(r.errors).toEqual([{ kind: "action", problem: { kind: "unavailable" } }]);
  });

  it("a dictation a permission interrupted stays in the text field after what is written there, and is not sent", async () => {
    const drafts = chatDrafts(r.store.dispatcher);
    const shown: string[] = [];
    drafts.listeners.add((key) => shown.push(key));
    r.effects.keepDictation(r.controller, "y luego los tests");
    expect(drafts.draft(r.ref)).toBe("y luego los tests");
    drafts.setDraft(r.ref, "Escrito.");
    r.effects.keepDictation(r.controller, "y borra build");
    await settle();
    expect(drafts.draft(r.ref)).toBe("Escrito. y borra build");
    expect(shown).toEqual([refKey(r.ref), refKey(r.ref)]);
    expect(r.store.host.callsOf(RpcMethods.SessionSend)).toHaveLength(0);
    expect(r.store.store.state.value.chat(KoeWire.S1).entries).toEqual([]);
  });

  it("a dictation kept goes after what the session's text field already had, and is not sent", async () => {
    const drafts = chatDrafts(r.store.dispatcher);
    drafts.setDraft(r.ref, "Escrito.");
    r.effects.keepDictation(r.controller, "borra build");
    r.drain();
    await settle();
    expect(drafts.draft(r.ref)).toBe("Escrito. borra build");
    expect(r.store.host.callsOf(RpcMethods.SessionSend)).toHaveLength(0);
  });

  it("yes, no and always answer the permission once, with its tool use id", async () => {
    const pending = F.permission({ tool: "Bash", toolUseId: "toolu_1", allowAlways: true });
    await r.ask(pending);
    expect(r.fsm.state).toBe(VoiceState.AwaitingPermission);

    r.effects.processPermissionTranscription(r.controller, "sí, siempre");
    expect(r.loop.pending).toBe(1);
    r.drain();
    await settle();
    expect(r.answers()).toEqual([{ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_1"), decision: "allow_always" }]);

    // The same prompt answered again (by voice or by the card) sends nothing.
    r.effects.sendPermissionResponse(r.controller, true, false, requestIdOf("toolu_1"));
    await settle();
    expect(r.answers()).toHaveLength(1);
    expect(r.logged).toContain("voice_permission_skipped");
  });

  it("«sí» allows, «no» denies, and «siempre» allows once when always is not on offer", async () => {
    await r.ask(F.permission({ toolUseId: "toolu_1", allowAlways: false }));
    r.effects.processPermissionTranscription(r.controller, "siempre");
    r.drain();
    await settle();
    expect(r.answers()).toEqual([{ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_1"), decision: "allow" }]);

    r = await rig();
    await r.ask(F.permission({ toolUseId: "toolu_2" }));
    r.effects.processPermissionTranscription(r.controller, "Sí, adelante.");
    r.drain();
    await settle();
    expect(r.answers()).toEqual([{ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_2"), decision: "allow" }]);

    r = await rig();
    await r.ask(F.permission({ toolUseId: "toolu_3" }));
    r.effects.processPermissionTranscription(r.controller, "no");
    r.drain();
    await settle();
    expect(r.answers()).toEqual([{ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_3"), decision: "deny" }]);
  });

  it("what is not understood says «No entendí» and the options again, and sends nothing", async () => {
    await r.ask(F.permission({ allowAlways: true }));
    r.effects.processPermissionTranscription(r.controller, "el tiempo está nublado");
    expect(r.loop.pending).toBe(0);
    await settle();
    expect(r.answers()).toEqual([]);
    expect(r.spoken).toEqual(["No entendí. Di: permitir, cancelar, o siempre."]);
  });

  it("a prompt answered elsewhere, or another one come meanwhile, is not answered", async () => {
    await r.ask(F.permission({ toolUseId: "toolu_1" }));
    // Answered on another device: the session waits on nothing.
    await r.show({ ...F.session(KoeWire.S1, { activity: "working" }), rev: 3 });
    r.effects.sendPermissionResponse(r.controller, true, false, requestIdOf("toolu_1"));
    // A new prompt the machine did not ask about.
    await r.show({ ...waiting(F.permission({ toolUseId: "toolu_9" })), rev: 4 });
    r.effects.sendPermissionResponse(r.controller, true, false, requestIdOf("toolu_1"));
    await settle();
    expect(r.answers()).toEqual([]);
  });

  it("the same prompt asked again after it went is answered anew", async () => {
    const pending = F.permission({ toolUseId: "toolu_1" });
    await r.ask(pending);
    r.effects.sendPermissionResponse(r.controller, true, false, requestIdOf("toolu_1"));
    await r.show({ ...F.session(KoeWire.S1, { activity: "working" }), rev: 3 });
    r.effects.forgetGone(r.store.client.state.value);
    await r.show({ ...waiting(pending), rev: 4 });
    r.effects.sendPermissionResponse(r.controller, false, false, requestIdOf("toolu_1"));
    await settle();
    expect(r.answers().map((answer) => answer.decision)).toEqual(["allow", "deny"]);
  });

  it("a question is answered by number, by number in words and by label, and reads its next part itself", async () => {
    const items = [F.item("¿Qué base de datos?", "Postgres", "SQLite"), F.item("¿Con migraciones?", "Sí", "No"), F.item("¿Y el **puerto**?", "**5432**", "Otro")];
    await r.ask(F.question({ toolUseId: "toolu_q", items }));

    r.effects.processPermissionTranscription(r.controller, "la dos");
    r.drain();
    await settle();
    expect(r.questionAnswers()).toEqual([{ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_q"), questionIndex: 0, optionIndex: 1 }]);
    expect(r.spoken).toEqual(["¿Con migraciones?\n\n1. Sí.\n\n2. No."]);

    await r.show({ ...waiting(F.question({ toolUseId: "toolu_q", items, index: 1 })), rev: 3 });
    r.effects.processPermissionTranscription(r.controller, "1");
    await settle();
    expect(r.questionAnswers().at(-1)).toEqual({ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_q"), questionIndex: 1, optionIndex: 0 });

    // The last part, by its label: the question is done and the machine moves on.
    await r.show({ ...waiting(F.question({ toolUseId: "toolu_q", items, index: 2 })), rev: 4 });
    r.drain();
    r.effects.processPermissionTranscription(r.controller, "otro");
    expect(r.loop.pending).toBe(1);
    r.drain();
    await settle();
    expect(r.questionAnswers().at(-1)).toEqual({ sessionId: KoeWire.S1, requestId: requestIdOf("toolu_q"), questionIndex: 2, optionIndex: 1 });
    expect(r.fsm.state).not.toBe(VoiceState.AwaitingPermission);
    // Allow never answers a question.
    r.effects.sendPermissionResponse(r.controller, true, false, requestIdOf("toolu_q"));
    await settle();
    expect(r.answers()).toEqual([]);
  });

  it("a question not understood is read again, and «no» before any answer cancels it", async () => {
    const items = [F.item("¿Qué base de datos?", "Postgres", "SQLite")];
    await r.ask(F.question({ toolUseId: "toolu_q", items }));
    r.effects.processPermissionTranscription(r.controller, "el tiempo está nublado");
    expect(r.spoken).toEqual(["¿Qué base de datos?\n\n1. Postgres.\n\n2. SQLite."]);
    r.effects.processPermissionTranscription(r.controller, "no");
    r.drain();
    await settle();
    expect(r.questionAnswers()).toEqual([]);
    expect(r.fsm.state).not.toBe(VoiceState.AwaitingPermission);
  });

  it("a part answered by touch reads the next part, and the last one moves the machine on", async () => {
    const items = [F.item("¿Cuál?", "A", "B"), F.item("¿Seguro?", "Sí", "No")];
    await r.ask(F.question({ toolUseId: "toolu_q", items }));
    r.effects.questionAnsweredByTouch(r.controller, requestIdOf("toolu_q"), 0);
    r.drain();
    expect(r.spoken).toEqual(["¿Seguro?\n\n1. Sí.\n\n2. No."]);
    r.effects.questionAnsweredByTouch(r.controller, requestIdOf("toolu_q"), 1);
    r.drain();
    expect(r.fsm.state).not.toBe(VoiceState.AwaitingPermission);
    expect(r.questionAnswers()).toEqual([]);
  });

  it("the prompt read aloud is the question with its options, or the tool's in the voice's language", async () => {
    await r.show(waiting(F.question({ toolUseId: "toolu_q", items: [F.item("¿Cuál?", "A", "B")] })));
    expect(r.effects.permissionPrompt(r.controller, "AskUserQuestion", false)).toBe("¿Cuál?\n\n1. A.\n\n2. B.");
    await r.show({ ...waiting(F.permission({ tool: "Edit" })), rev: 5 });
    expect(r.effects.permissionPrompt(r.controller, "Edit", true)).toBe("Necesito permiso para editar. Di: permitir, cancelar, o siempre.");
    r.language = "en-US";
    expect(r.effects.permissionPrompt(r.controller, "Edit", false)).toBe("I need permission to edit. Say: allow or cancel.");
    expect(r.effects.compactingMessage(r.controller)).toBe("Compacting session.");
  });

  it("cancel is session.cancel of the voice's session, and a refused action is a failure for the bar", async () => {
    r.effects.cancelAgentOperation(r.controller);
    await settle();
    expect(r.store.host.callsOf(RpcMethods.SessionCancel).map((call) => call.paramsOf(RpcMethods.SessionCancel).sessionId)).toEqual([KoeWire.S1]);

    r.store.host.failing.set(RpcMethods.SessionCancel.name, "internal");
    r.effects.cancelAgentOperation(r.controller);
    await settle();
    expect(r.errors).toEqual([{ kind: "action", problem: { kind: "failed", code: "internal" } }]);
    r.effects.showError(r.controller, "No se pudo transcribir.");
    expect(r.errors.at(-1)).toEqual({ kind: "message", text: "No se pudo transcribir." });
  });

  it("a machine whose session is gone asks nothing of any engine", async () => {
    const other = new VoiceFsmRig();
    r.effects.sendToAgent(other.controller, "hola");
    r.effects.cancelAgentOperation(other.controller);
    r.effects.sendPermissionResponse(other.controller, true, true, requestIdOf("toolu_1"));
    await settle();
    expect(r.store.host.calls).toEqual([]);
  });
});
