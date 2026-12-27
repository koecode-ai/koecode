import { copyText } from "@koe/platform";
import { invoke } from "@tauri-apps/api/core";

/** The plugin of this feature's crate (crates/koe-project). */
export const PROJECT_PLUGIN = "koe-project";

/**
 * What the Files tab's menu asks of this computer: the clipboard (the core's `copy_text`), and for the own
 * engine's files the crate's `open_path` (the default app) and `reveal` (the file manager). The tests put their own
 * functions in place, so nothing reaches the system. An error of the crate is
 * `{ kind: 'not_absolute' | 'not_found' | 'opener', message }`.
 */
export const FilesSystem = {
  copy: (text: string): Promise<void> => copyText(text),
  open: (path: string): Promise<void> => invoke<void>(`plugin:${PROJECT_PLUGIN}|open_path`, { path }),
  reveal: (path: string): Promise<void> => invoke<void>(`plugin:${PROJECT_PLUGIN}|reveal`, { path }),
};
