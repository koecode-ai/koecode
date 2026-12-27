import type { WindowClosing } from "@koe/shell";
import { CLOSE_REQUESTED_EVENT, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/** The window's close button through the core (`ask_before_closing` and its event). */
export class TauriWindowClosing implements WindowClosing {
  private readonly ipc: PlatformIpc;

  constructor(ipc: PlatformIpc = tauriPlatformIpc) {
    this.ipc = ipc;
  }

  askBeforeClosing(enabled: boolean): Promise<void> {
    return this.ipc.invoke<void>(command("ask_before_closing"), { enabled });
  }

  onRequest(listener: () => void): () => void {
    let stopped = false;
    // A page that cannot hear the requests does not answer them, and the core closes the window.
    const listening = this.ipc.listen(CLOSE_REQUESTED_EVENT, () => {
      if (!stopped) listener();
    });
    listening.catch(() => {});
    return () => {
      stopped = true;
      void listening.then((stop) => stop()).catch(() => {});
    };
  }
}
