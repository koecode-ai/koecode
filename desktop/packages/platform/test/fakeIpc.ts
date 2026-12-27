import type { PlatformIpc } from "../src/index";

/** The core's koe-platform commands over maps, with its rules (paths, `not_found`, `.corrupt`), for the tests. */
export class FakePlatformIpc implements PlatformIpc {
  readonly roots = { data: new Map<string, Uint8Array>(), cache: new Map<string, Uint8Array>() };
  readonly calls: { command: string; args: unknown; headers?: Record<string, string> }[] = [];
  readonly listeners = new Map<string, Set<(payload: unknown) => void>>();
  system: unknown = {
    os: "linux",
    language: "es",
    locale: "es_ES.UTF-8",
    hostname: "dev-laptop",
    windowEffect: "none",
    windowButtons: { left: [], right: ["close"] },
    windowResizeEdges: false,
  };
  /** What `window_corners` answers: the radius of the window's corners. */
  cornerRadius: unknown = 12;
  exits = 0;
  /** This computer's home folder, as Tauri's path plugin answers it. */
  home = "/home/ana";
  /** What the system's folder picker answers: a folder, or null (cancelled). */
  pickedFolder: string | null = null;
  /** The texts put in the clipboard, in order. */
  readonly clipboard: string[] = [];
  /** The pages opened in the browser, in order. */
  readonly browsed: string[] = [];
  /** Whether the system has a browser that opens pages. */
  browserWorks = true;
  /** Whether the desktop shows tray icons (`tray_available`). */
  hasTray = true;
  /** What `keep_in_tray` was told last: closing the window hides it. */
  keepsInTray = false;
  /** What `ask_before_closing` was told last. */
  asksBeforeClosing = false;
  notificationPermission: unknown = "allowed";

  invoke<T>(command: string, args?: Record<string, unknown> | Uint8Array, options?: { headers: Record<string, string> }): Promise<T> {
    this.calls.push({ command, args, ...(options === undefined ? {} : { headers: options.headers }) });
    // Tauri's own path plugin, not koe-platform: only the home folder is asked of it.
    if (command === "plugin:path|resolve_directory") return Promise.resolve(this.home as T);
    try {
      return Promise.resolve(this.run(command.replace("plugin:koe-platform|", ""), args, options?.headers ?? {}) as T);
    } catch (e) {
      return Promise.reject(e);
    }
  }

  listen(event: string, handler: (payload: unknown) => void): Promise<() => void> {
    const set = this.listeners.get(event) ?? new Set();
    set.add(handler);
    this.listeners.set(event, set);
    return Promise.resolve(() => set.delete(handler));
  }

  emit(event: string, payload: unknown): void {
    for (const handler of this.listeners.get(event) ?? []) handler(payload);
  }

  text(root: "data" | "cache", path: string): string | undefined {
    const bytes = this.roots[root].get(path);
    return bytes === undefined ? undefined : new TextDecoder().decode(bytes);
  }

  private run(name: string, args: Record<string, unknown> | Uint8Array | undefined, headers: Record<string, string>): unknown {
    const fields = (args instanceof Uint8Array ? {} : (args ?? {})) as Record<string, string>;
    const files = (root: string | undefined) => {
      if (root !== "data" && root !== "cache") throw { kind: "bad_request", message: `no root ${root}` };
      return this.roots[root];
    };
    const checked = (path: string) => {
      if (path === "" || path.startsWith("/") || path.split("/").some((part) => part === "" || part === "." || part === "..")) {
        throw { kind: "bad_path", message: `not a path of the app's files: ${path}` };
      }
      return path;
    };
    switch (name) {
      case "system":
        return this.system;
      case "window_corners":
        return this.cornerRadius;
      case "read_file": {
        const bytes = files(fields["root"]).get(checked(fields["path"] ?? ""));
        if (bytes === undefined) throw { kind: "not_found", message: "no file" };
        return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength);
      }
      case "write_file":
        files(headers["koe-root"]).set(checked(decodeURIComponent(headers["koe-path"] ?? "")), Uint8Array.from(args as Uint8Array));
        return null;
      case "set_aside": {
        const map = files(fields["root"]);
        const path = checked(fields["path"] ?? "");
        const bytes = map.get(path);
        if (bytes === undefined) return false;
        map.delete(path);
        map.set(`${path}.corrupt`, bytes);
        return true;
      }
      case "exit":
        this.exits++;
        return null;
      case "pick_folder":
        return this.pickedFolder;
      case "copy_text": {
        const text = fields["text"] ?? "";
        if (text === "") throw { kind: "invalid", message: "empty text" };
        this.clipboard.push(text);
        return null;
      }
      case "open_url": {
        const url = fields["url"] ?? "";
        if (!/^https?:\/\/[^/\s]/i.test(url)) throw { kind: "invalid", message: "not an http or https url" };
        if (!this.browserWorks) throw { kind: "unavailable", message: "no browser" };
        this.browsed.push(url);
        return null;
      }
      case "tray_available":
        return this.hasTray;
      case "keep_in_tray":
        this.keepsInTray = (args as { enabled: boolean }).enabled;
        return null;
      case "ask_before_closing":
        this.asksBeforeClosing = (args as { enabled: boolean }).enabled;
        return null;
      case "notification_permission":
        return this.notificationPermission;
      case "notify":
      case "withdraw":
      case "focus":
      case "open_notification_settings":
        return null;
      default:
        throw { kind: "unknown_command", message: name };
    }
  }
}
