/* The window's close button through the core: what is told to it, and the requests heard. */
import { describe, expect, it } from "vitest";
import { CLOSE_REQUESTED_EVENT, TauriWindowClosing } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

describe("TauriWindowClosing", () => {
  it("tells the core whether to ask, and hears the closes that wait until it stops", async () => {
    const ipc = new FakePlatformIpc();
    const closing = new TauriWindowClosing(ipc);
    await closing.askBeforeClosing(true);
    expect(ipc.asksBeforeClosing).toBe(true);
    let requests = 0;
    const stop = closing.onRequest(() => requests++);
    ipc.emit(CLOSE_REQUESTED_EVENT, null);
    expect(requests).toBe(1);
    stop();
    ipc.emit(CLOSE_REQUESTED_EVENT, null);
    expect(requests).toBe(1);
  });
});
