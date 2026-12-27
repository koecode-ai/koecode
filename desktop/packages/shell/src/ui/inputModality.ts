/*
 * Which input the user moved last, the keyboard or the pointer: a menu highlights its first item when the keyboard
 * opened it, and nothing when the pointer did, as the system's menus do (NSMenu, Win32 and Fluent, GTK). Listened to
 * once, on the document's capture phase, so no handler of the page can hide it.
 */
type Modality = "keyboard" | "pointer";

let last: Modality = "keyboard";
let listening = false;

function listen(): void {
  if (listening || typeof document === "undefined") return;
  listening = true;
  document.addEventListener("keydown", () => (last = "keyboard"), true);
  document.addEventListener("pointerdown", () => (last = "pointer"), true);
}

/** Whether the last input was the keyboard (also before any input). */
export function lastInputWasKeyboard(): boolean {
  listen();
  return last === "keyboard";
}

listen();
