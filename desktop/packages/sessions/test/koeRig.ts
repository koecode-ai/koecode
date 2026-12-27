/*
 * The pieces the tests of Koe's screens share: the double installed on a fake
 * engine of the window's tests, Koe appearing on an engine, and a click that waits for the window.
 */
import type { Session } from "@koecode/koewire";
import { act, fireEvent } from "@testing-library/react";
import type { Engine, Mounted } from "../../shell/test/support";
import { KoeEngineDouble, installKoeDouble } from "../src/testing";

/** The ids of the Koe of each of the two engines. */
export const OWN_KOE = "0a0a0a0a-0000-4000-8000-00000000000a";
export const REMOTE_KOE = "0b0b0b0b-0000-4000-8000-00000000000b";

/** A new double on `engine`, its events sent through the engine's link; `newKoeId` is the Koe `koe.ensure` creates. */
export function installKoe(engine: Engine, o: { newKoeId?: string } = {}): KoeEngineDouble {
  const double = new KoeEngineDouble();
  if (o.newKoeId !== undefined) double.newKoeId = o.newKoeId;
  return installKoeDouble(engine.host, double, (frame) => engine.link.current.emit(frame));
}

/** Koe appears (or changes) on the engine of `double`, and the window has seen it. */
export async function addKoe(m: Mounted, double: KoeEngineDouble, koe: Session): Promise<void> {
  act(() => double.upsertSession(koe));
  await m.settle();
}

export async function click(m: Mounted, element: HTMLElement): Promise<void> {
  fireEvent.click(element);
  await m.settle();
}
