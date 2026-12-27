import { isTauri } from "@tauri-apps/api/core";
import { listen } from "@tauri-apps/api/event";
import { PlatformError, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/**
 * Puts `text` in the system's clipboard (the core's `copy_text`; the engine's `clipboard.copy`), with the window in front
 * or not. A {@link PlatformError} `invalid` for an empty text, `unavailable` when the system has no clipboard.
 */
export async function copyText(text: string, ipc: PlatformIpc = tauriPlatformIpc): Promise<void> {
  try {
    await ipc.invoke<void>(command("copy_text"), { text });
  } catch (e) {
    throw PlatformError.from(e);
  }
}

/**
 * Opens the folder at `path` (absolute, existing) in the system's file manager: Finder, Explorer or the desktop's own
 * (the core's `open_folder`). A {@link PlatformError} `invalid` for anything else, `unavailable` when it cannot.
 */
export async function openFolder(path: string, ipc: PlatformIpc = tauriPlatformIpc): Promise<void> {
  try {
    await ipc.invoke<void>(command("open_folder"), { path });
  } catch (e) {
    throw PlatformError.from(e);
  }
}

/**
 * Opens `url` in the system's browser (the core's `open_url`; the engine's `browser.open_url`). Only `http` and `https`:
 * anything else is a {@link PlatformError} `invalid`; `unavailable` when the system cannot open it.
 */
export async function openUrl(url: string, ipc: PlatformIpc = tauriPlatformIpc): Promise<void> {
  try {
    await ipc.invoke<void>(command("open_url"), { url });
  } catch (e) {
    throw PlatformError.from(e);
  }
}

/** Paths are never accepted as IPC input. Only the native event can grant a drop. */
export async function clipboardImages(dropId?: number, ipc: PlatformIpc = tauriPlatformIpc): Promise<File[]> {
  const data = await ipc.invoke<ArrayBuffer>(command("clipboard_images"), { dropId });
  const view = new DataView(data);
  const files: File[] = [];
  for (let offset = 0; offset < data.byteLength;) {
    const length = view.getUint32(offset, true);
    offset += 4;
    files.push(new File([data.slice(offset, offset + length)], "clipboard", {type:"image/*"}));
    offset += length;
  }
  return files;
}

/** What is in a paste, and who reads its images. */
export type PastedContent =
  /** Text, or nothing the app takes: the field's own paste. */
  | { readonly kind: "text" }
  /** Files the page was given. */
  | { readonly kind: "files" }
  /** Images only the core can read ({@link clipboardImages}); `known`: the page knows there is one, so the field must not paste it as text. */
  | { readonly kind: "native"; readonly known: boolean };

const IMAGE_PATH = /\.(png|jpe?g|webp|heic|heif|gif|bmp)\s*$/im;

/**
 * Reads a paste as each system's web view describes it. WebKitGTK gives no files and hides `file:` values but
 * advertises `text/uri-list`; WebView2 gives an image as a file, and a file copied in the file manager may come only
 * as its path. A path copied as plain text is still text.
 */
export function pastedContent(data: Pick<DataTransfer, "getData" | "types" | "files">, inApp = isTauri(), system = navigator.platform): PastedContent {
  const text = data.getData("text/plain");
  const namesFile = data.types.includes("text/uri-list") || (data.types.includes("Files") && /^(?:[a-z]:|file:|\/)/i.test(text));
  const copiedImage = namesFile && IMAGE_PATH.test(text);
  if (text !== "" && !copiedImage) return { kind: "text" };
  const hasFiles = data.files.length > 0;
  if (inApp && (system.startsWith("Linux") || copiedImage || !hasFiles)) return { kind: "native", known: copiedImage || hasFiles };
  return hasFiles ? { kind: "files" } : { kind: "text" };
}

/** Hears the images dropped on the window, with the place in the page. Nothing outside the app: the core tells them. */
export function listenImageDrops(receive: (id: number, x: number, y: number) => void): Promise<() => void> {
  if (!isTauri()) return Promise.resolve(() => {});
  return listen<[number,number,number]>("koe-platform:drop", ({payload:[id,x,y]}) => {
    receive(id, x, y);
  }, {target:{kind:"Webview",label:"main"}});
}
