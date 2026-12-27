// Android's adapter/VoiceThreadTest.kt: the adapter with a real voice loop. The engine's events come from outside it
// (here, from timers, as from the engine's threads through the plugin's channel), and every transition of both
// machines still happens inside a task of the voice loop.

import { expect, test } from "vitest";
import { MicrotaskVoiceLoop } from "../../src/adapter/VoiceLoop";
import { VoiceEvent } from "../../src/fsm/VoiceEvent";
import { VoiceState } from "../../src/fsm/VoiceState";
import { AudioRouteState } from "../../src/route/AudioRouteState";
import { AdapterRig } from "../../testFixtures/adapter/AdapterRig";

test("every callback reaches the controllers on the voice loop", async () => {
  const loop = new MicrotaskVoiceLoop((error) => {
    throw error;
  });
  const rig = new AdapterRig({ loop });
  rig.engine.deliver = (send) => setTimeout(send, 0);
  const onLoop: boolean[] = [];

  const voiceHandler = rig.adapter;
  rig.controller.handler = {
    onTransition: (controller, oldState, newState, event) => {
      onLoop.push(loop.isRunning);
      voiceHandler.onTransition(controller);
      void oldState;
      void newState;
      void event;
    },
    execute: (controller, effect) => voiceHandler.execute(controller, effect),
  };
  rig.routeController.handler = {
    execute: (controller, effect) => {
      onLoop.push(loop.isRunning);
      voiceHandler.execute(controller, effect);
    },
    onTimerFired: (controller, timer) => voiceHandler.onTimerFired(controller, timer),
    bluetoothInputIds: (controller) => voiceHandler.bluetoothInputIds(controller),
  };

  const onVoice = <T>(block: () => T): Promise<T> => new Promise((resolve) => loop.post(() => resolve(block())));
  const waitFor = async (what: string, condition: () => boolean): Promise<void> => {
    const deadline = Date.now() + 5_000;
    while (!(await onVoice(condition))) {
      if (Date.now() > deadline) throw new Error(`timed out waiting for ${what}`);
      // A yield to the other tasks (the engine's deliveries), not a wait: no timer of the machines is real.
      await new Promise((resolve) => setTimeout(resolve, 0));
    }
  };

  await onVoice(() => rig.controller.send(VoiceEvent.UserActivatedVoice));
  await waitFor("ready tone", () => rig.toneOutput.plays.length > 0);
  // The engine's output (here the test, outside the loop) reports the end of the tone.
  rig.toneOutput.end(0);
  await waitFor("capture", () => rig.routeState === AudioRouteState.Capturing);
  await onVoice(() => rig.timers.advanceBy(500));

  rig.speak();
  await waitFor("transcribing", () => rig.state === VoiceState.Transcribing);
  // The recognizer answers from its own callback.
  setTimeout(() => rig.recognizer.sessions[0]!.answer("desde otro hilo"), 0);
  await waitFor("sent", () => rig.state === VoiceState.WaitingForAgent);

  expect(await onVoice(() => [...rig.agent.calls])).toEqual(["send:desde otro hilo"]);
  expect(onLoop.length).toBeGreaterThan(0);
  expect(new Set(onLoop)).toEqual(new Set([true]));
});
