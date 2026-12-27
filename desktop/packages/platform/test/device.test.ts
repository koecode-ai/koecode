import { clearMocks, mockIPC } from "@tauri-apps/api/mocks";
import { emit } from "@tauri-apps/api/event";
import { describe, expect, it, vi } from "vitest";
import { PlatformError, copyText, listenImageDrops, openUrl, pastedContent } from "../src/index";
import { FakePlatformIpc } from "./fakeIpc";

describe("copyText", () => {
  it("puts the text in the system's clipboard through the core", async () => {
    const ipc = new FakePlatformIpc();
    await copyText("npm test", ipc);
    expect(ipc.calls).toEqual([{ command: "plugin:koe-platform|copy_text", args: { text: "npm test" } }]);
    expect(ipc.clipboard).toEqual(["npm test"]);
  });

  it("gives the core's refusal as a PlatformError with its kind", async () => {
    const error = await copyText("", new FakePlatformIpc()).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(PlatformError);
    expect((error as PlatformError).kind).toBe("invalid");
  });
});

describe("openUrl", () => {
  it("opens the page in the system's browser through the core", async () => {
    const ipc = new FakePlatformIpc();
    await openUrl("https://koecode.ai/docs", ipc);
    expect(ipc.calls).toEqual([{ command: "plugin:koe-platform|open_url", args: { url: "https://koecode.ai/docs" } }]);
    expect(ipc.browsed).toEqual(["https://koecode.ai/docs"]);
  });

  it("gives `invalid` for what is not a web page and `unavailable` when the system cannot open it", async () => {
    const ipc = new FakePlatformIpc();
    expect(((await openUrl("file:///etc/passwd", ipc).catch((e: unknown) => e)) as PlatformError).kind).toBe("invalid");
    ipc.browserWorks = false;
    expect(((await openUrl("http://localhost:3000", ipc).catch((e: unknown) => e)) as PlatformError).kind).toBe("unavailable");
    expect(ipc.browsed).toEqual([]);
  });
});

it.each([1, 2])("keeps the native page coordinates at display scale %i", async scale => {
  vi.stubGlobal("devicePixelRatio", scale);
  vi.stubGlobal("isTauri", true);
  mockIPC(() => undefined, { shouldMockEvents: true });
  try {
    const receive = vi.fn();
    const stop = await listenImageDrops(receive);
    await emit("koe-platform:drop", [7, 120, 180]);
    expect(receive).toHaveBeenCalledWith(7, 120, 180);
    stop();
  } finally {
    clearMocks();
    vi.unstubAllGlobals();
  }
});

it("hears no dropped images outside the app", async () => {
  const stop = await listenImageDrops(() => {});
  expect(stop()).toBeUndefined();
});

describe("a paste, by the system's web view", () => {
  const paste = (text: string, types: readonly string[], files = 0) =>
    ({ getData: (type: string) => (type === "text/plain" ? text : ""), types, files: { length: files } }) as unknown as DataTransfer;
  const TEXT = { kind: "text" };

  it("text is text everywhere, also a path written as text", () => {
    for (const [inApp, system] of [[false, "Win32"], [true, "Win32"], [true, "Linux x86_64"]] as const) {
      expect(pastedContent(paste("hola", ["text/plain"]), inApp, system)).toEqual(TEXT);
      expect(pastedContent(paste("/tmp/a.png", ["text/plain"]), inApp, system)).toEqual(TEXT);
      expect(pastedContent(paste("a\tb", ["text/plain", "Files"], 1), inApp, system)).toEqual(TEXT);
    }
  });

  it("in a browser the page's files are all there is", () => {
    expect(pastedContent(paste("", ["Files"], 1), false, "Linux x86_64")).toEqual({ kind: "files" });
    expect(pastedContent(paste("", []), false, "Linux x86_64")).toEqual(TEXT);
  });

  it("on Linux the core reads every image", () => {
    expect(pastedContent(paste("", []), true, "Linux x86_64")).toEqual({ kind: "native", known: false });
    expect(pastedContent(paste("", ["Files"], 1), true, "Linux x86_64")).toEqual({ kind: "native", known: true });
    expect(pastedContent(paste("/tmp/a.png", ["text/plain", "text/uri-list"]), true, "Linux x86_64")).toEqual({ kind: "native", known: true });
  });

  it("on Windows the page gives an image, and the core a file copied in the Explorer", () => {
    expect(pastedContent(paste("", ["Files"], 1), true, "Win32")).toEqual({ kind: "files" });
    expect(pastedContent(paste("", ["Files"]), true, "Win32")).toEqual({ kind: "native", known: false });
    expect(pastedContent(paste("C:\\fotos\\a.JPG", ["text/plain", "Files"], 1), true, "Win32")).toEqual({ kind: "native", known: true });
  });
});
