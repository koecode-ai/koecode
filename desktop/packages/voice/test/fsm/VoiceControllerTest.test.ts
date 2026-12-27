/*
 * What the desktop adds to the tests of Android's `VoiceController`: Swift's "stay" rule, which the table never triggers today, so it is checked with a table that does; the
 * bounded history; the shorthands; the order of the handler's calls and its default `executeEffects`.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  type VoiceEffect,
  VoiceController,
  type VoiceEffectHandler,
  VoiceEffect as Effects,
  VoiceEvent,
  VoiceSessionSnapshot,
  VoiceState,
  VoiceTransition,
  VoiceTransitions,
} from "../../src/index";
import { FakeClock, VoiceFsmRig } from "../../testFixtures/index";

describe("VoiceControllerTest", () => {
  let rig: VoiceFsmRig;

  beforeEach(() => {
    rig = new VoiceFsmRig();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  /** From now on the table answers every event with an Inactive and one effect. */
  function tableAlwaysAsksForInactive(): void {
    vi.spyOn(VoiceTransitions, "transition").mockImplementation(
      () => new VoiceTransition(VoiceState.Inactive, [Effects.StopTts]),
    );
  }

  it("an Inactive from an active state on any other event keeps the state (Swift's stay)", () => {
    rig.goToListeningReady();
    tableAlwaysAsksForInactive();
    const before = rig.context.transitionCount;

    for (const event of [VoiceEvent.SpeechStarted, VoiceEvent.UserCancelled, VoiceEvent.AgentProcessingFinished]) {
      expect(rig.send(event)).toBe(true);
      expect(rig.state).toBe(VoiceState.ListeningReady);
    }
    // Still a transition: recorded, counted and its effects run.
    expect(rig.context.transitionCount).toBe(before + 3);
    expect(rig.controller.history.transitions.at(-1)?.toState).toBe(VoiceState.ListeningReady);
    expect(rig.effects.at(-1)).toEqual(Effects.StopTts);
  });

  it("UserDeactivatedVoice, SessionEnded and SessionSuspended do reach Inactive from an active state", () => {
    for (const event of [VoiceEvent.UserDeactivatedVoice, VoiceEvent.SessionEnded, VoiceEvent.SessionSuspended]) {
      const each = new VoiceFsmRig();
      each.goToListeningReady();
      const spy = vi.spyOn(VoiceTransitions, "transition").mockReturnValue(new VoiceTransition(VoiceState.Inactive));
      expect(each.send(event)).toBe(true);
      expect(each.state).toBe(VoiceState.Inactive);
      spy.mockRestore();
    }
  });

  it("an Inactive from Error keeps the state too (Error is not Inactive)", () => {
    rig.send(VoiceEvent.UserActivatedVoice);
    rig.send(VoiceEvent.InitializationFailed("x"));
    expect(rig.state).toBe(VoiceState.Error);
    tableAlwaysAsksForInactive();

    rig.send(VoiceEvent.RetryRequested);
    expect(rig.state).toBe(VoiceState.Error);
  });

  it("the real table reaches Inactive only through the three events", () => {
    // Every state, every event without payload: an Inactive the controller would turn into "stay" never comes.
    const events = Object.values(VoiceEvent).filter((value) => typeof value === "object") as VoiceEvent[];
    for (const state of VoiceState.entries) {
      if (state === VoiceState.Inactive) continue;
      for (const event of events) {
        const result = VoiceTransitions.transition(state, event, rig.context, VoiceSessionSnapshot.None);
        if (result?.newState === VoiceState.Inactive) {
          expect(["UserDeactivatedVoice", "SessionEnded", "SessionSuspended"]).toContain(event.kind);
        }
      }
    }
  });

  it("a disabled controller ignores every event and records nothing", () => {
    rig.controller.isEnabled = false;
    expect(rig.send(VoiceEvent.UserActivatedVoice)).toBe(false);
    expect(rig.state).toBe(VoiceState.Inactive);
    expect(rig.controller.history.transitions).toHaveLength(0);
    expect(rig.controller.history.ignored).toHaveLength(0);
  });

  it("an ignored event is recorded with its state, and the context does not move", () => {
    const before = rig.context;
    expect(rig.send(VoiceEvent.SpeechStarted)).toBe(false);
    expect(rig.context).toBe(before);
    expect(rig.controller.history.ignored).toEqual([
      { timestampMs: 0, state: VoiceState.Inactive, event: VoiceEvent.SpeechStarted },
    ]);
  });

  it("the history keeps the newest 100 transitions and 50 ignored events, stamped by the clock", () => {
    const clock = new FakeClock(1_000);
    const controller = new VoiceController(clock);
    controller.isEnabled = true;
    controller.send(VoiceEvent.UserActivatedVoice);
    for (let i = 0; i < 120; i++) {
      clock.timeMs += 1;
      controller.send(VoiceEvent.ServicesReady);
      controller.send(VoiceEvent.SpeechStarted); // ignored while initializing
    }
    expect(controller.history.transitions).toHaveLength(100);
    expect(controller.history.ignored).toHaveLength(50);
    expect(controller.history.transitions.at(-1)?.timestampMs).toBe(1_120);
  });

  it("the shorthands send their events", () => {
    rig.goToSpeaking();
    rig.isMicMuted = true;
    expect(rig.controller.toggleMute()).toBe(true);
    expect(rig.recorder.transitions.at(-1)?.event).toEqual(VoiceEvent.UserToggledMute);

    expect(rig.controller.skipTTS()).toBe(true);
    expect(rig.recorder.transitions.at(-1)?.event).toEqual(VoiceEvent.UserSkippedTts);

    expect(rig.controller.cancel()).toBe(false); // listeningReady ignores it
  });

  it("the handler hears the transition first, then the effects in order, one by one by default", () => {
    const calls: string[] = [];
    const handler: VoiceEffectHandler = {
      onTransition: (_controller, from, to, event) => calls.push(`${from.name}->${to.name} on ${event.kind}`),
      execute: (_controller, effect) => calls.push(effect.kind),
    };
    const controller = new VoiceController(new FakeClock(), undefined, handler);
    controller.isEnabled = true;
    controller.send(VoiceEvent.UserActivatedVoice);
    controller.send(VoiceEvent.ServicesReady);
    controller.send(VoiceEvent.ReadyToneCompleted);
    expect(calls).toEqual([
      "Inactive->Initializing on UserActivatedVoice",
      "InitializeServices",
      "Initializing->Initializing on ServicesReady",
      "PlayReadyTone",
      "Initializing->ListeningReady on ReadyToneCompleted",
      "StartVad",
      "ResumeVad",
    ]);
  });

  it("a handler with its own executeEffects gets the whole list at once", () => {
    const batches: (readonly VoiceEffect[])[] = [];
    const handler: VoiceEffectHandler = {
      onTransition: () => {},
      execute: () => {
        throw new Error("not called");
      },
      executeEffects: (_controller, effects) => batches.push(effects),
    };
    const controller = new VoiceController(new FakeClock(), undefined, handler);
    controller.isEnabled = true;
    controller.send(VoiceEvent.UserActivatedVoice);
    controller.send(VoiceEvent.SessionReady); // initializing ignores it: no batch
    expect(batches).toEqual([[Effects.InitializeServices]]);
  });

  it("state and context are observable", () => {
    const states: VoiceState[] = [];
    const stop = rig.controller.state.subscribe((state) => states.push(state));
    let contexts = 0;
    rig.controller.context.subscribe(() => contexts++);
    rig.goToListeningReady();
    stop();
    rig.send(VoiceEvent.SpeechStarted);
    // A self-transition sets the same state: nobody hears it.
    expect(states).toEqual([VoiceState.Initializing, VoiceState.ListeningReady]);
    expect(contexts).toBe(4);
  });

  it("the session is read at each event", () => {
    let rigSession = VoiceSessionSnapshot.None;
    const controller = new VoiceController(new FakeClock(), () => rigSession);
    controller.isEnabled = true;
    controller.send(VoiceEvent.UserActivatedVoice);
    controller.send(VoiceEvent.ServicesReady);
    rigSession = VoiceSessionSnapshot.of({ isProcessing: true });
    controller.send(VoiceEvent.ReadyToneCompleted);
    expect(controller.state.value).toBe(VoiceState.WaitingForAgent);
  });

  it("transitions are equal by state and effects, not by their context change", () => {
    const a = new VoiceTransition(VoiceState.Speaking, [Effects.SpeakResponse("x")], (it) => it.withProcessing(true));
    const b = new VoiceTransition(VoiceState.Speaking, [Effects.SpeakResponse("x")]);
    expect(a.equals(b)).toBe(true);
    expect(a.equals(new VoiceTransition(VoiceState.Speaking, [Effects.SpeakResponse("y")]))).toBe(false);
    expect(a.equals(new VoiceTransition(VoiceState.Capturing, [Effects.SpeakResponse("x")]))).toBe(false);
    expect(a.toString()).toBe("VoiceTransition(speaking, [speak])");
  });
});
