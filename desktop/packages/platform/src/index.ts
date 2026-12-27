/*
 * @koe/platform: the platform's services of the desktop app, over the crate koe-platform:
 * the system's language and OS, the window's chrome and the radius of its corners, the app's own files (data and cache), the system notifications
 * with their double, the system's folder picker and the home folder, the clipboard and the browser an engine may ask for, and the
 * context menus shown over the window.
 * Only this package calls koe-platform's commands.
 */
export { TauriWindowClosing } from "./closing";
export { CLOSE_REQUESTED_EVENT, NOTIFICATION_CLICKED_EVENT, PLATFORM_PLUGIN, PlatformError, type PlatformIpc, WINDOW_CORNERS_EVENT, tauriPlatformIpc } from "./ipc";
export {
  DEFAULT_WINDOW_BUTTONS,
  type SystemInfo,
  type WindowButton,
  type WindowButtons,
  type WindowCorners,
  type WindowEffect,
  exitApp,
  systemInfo,
  windowCorners,
} from "./system";
export { type FilesRoot, PlatformFiles, engineStoreOf } from "./files";
export { type PickFolderOptions, abbreviateHome, homeFolder, pickFolder } from "./folders";
export { type PastedContent, pastedContent, listenImageDrops, clipboardImages, copyText, openFolder, openUrl } from "./device";
export {
  FakeNotificationSystem,
  NotificationService,
  type NotificationSystem,
  type NotificationButton,
  type SystemNotification,
  TauriNotificationSystem,
} from "./notifications";
export { FakeTray, TRAY_ID, TauriTray } from "./tray";
export { followNetwork } from "./network";
