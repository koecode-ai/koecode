/*
 * Android's `fsm/VoiceFsmLifecycleTest.kt`: turning voice on and off around errors and suspends, beyond the iPhone's
 * tests (VoiceFsmTest): two gaps the iPhone's table also has, closed here.
 */
import { beforeEach, describe, expect, it } from "vitest";
import { VoiceEffect, VoiceEvent, VoiceState } from "../../src/index";
import { permission, VoiceFsmRig } from "../../testFixtures/index";

const { InitializeServices, StopAllServices } = VoiceEffect;
const { AudioRecoveryFailed, ReadyToneCompleted, ServicesReady, SessionSuspended, UserActivatedVoice, UserDeactivatedVoice } =
  VoiceEvent;

describe("VoiceFsmLifecycleTest", () => {
  let rig: VoiceFsmRig;

  beforeEach(() => {
    rig = new VoiceFsmRig();
  });

  it("turning voice off from an audio error frees the services the error only paused", () => {
    rig.goToListeningReady();
    rig.send(AudioRecoveryFailed("Sin micrófono"));
    expect(rig.state).toBe(VoiceState.Error);
    rig.clearEffects();

    rig.send(UserDeactivatedVoice);

    expect(rig.state).toBe(VoiceState.Inactive);
    expect(rig.effects).toContainEqual(StopAllServices);
  });

  it("a suspend while initializing does not leave the next activation suspended", () => {
    rig.send(UserActivatedVoice);
    rig.send(SessionSuspended);
    expect(rig.state).toBe(VoiceState.Inactive);

    rig.send(UserActivatedVoice);
    expect(rig.effects).toContainEqual(InitializeServices);
    expect(rig.context.isSuspended).toBe(false);

    // Listening again, a permission is read aloud, not held as if the user were elsewhere.
    rig.send(ServicesReady);
    rig.send(ReadyToneCompleted);
    rig.clearEffects();
    rig.send(permission("Bash"));
    expect(rig.state).toBe(VoiceState.Speaking);
  });
});
