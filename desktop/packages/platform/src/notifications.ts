import type { ConnectionLogger } from "@koe/koewire-client";
import { type AppNotification, type AppNotificationAction, type NavTarget, NO_NOTIFICATION_SOUND, type NotificationPermission, type NotificationSound, type Notifications } from "@koe/shell";
import { NOTIFICATION_CLICKED_EVENT, PlatformError, type PlatformIpc, command, tauriPlatformIpc } from "./ipc";

/**
 * A notification as the system shows it: an id and its texts, already translated, its sound (the system's when
 * absent) and its buttons, if any.
 */
export interface SystemNotification {
  readonly id: string;
  readonly title: string;
  readonly body: string;
  /** `system`, `none` or a tone of the list (`NOTIFICATION_SOUNDS`). */
  readonly sound?: NotificationSound;
  /** Its buttons, in order; the core shows them only where the notification server has them, else it only opens. */
  readonly actions?: readonly NotificationButton[];
}

/** A button of a notification: the id a press tells, and its text, already translated. */
export interface NotificationButton {
  readonly id: string;
  readonly label: string;
}

/** The system's notifications and its window: what {@link NotificationService} drives. */
export interface NotificationSystem {
  previewSound?(sound: string): Promise<void>;
  show(notification: SystemNotification): Promise<void>;
  withdraw(id: string): Promise<void>;
  /** Brings the app's window to the front. */
  focus(): Promise<void>;
  /**
   * Hears the clicks on notifications, by id, and the buttons pressed (`action`, the button's id). The function
   * returned stops it.
   */
  onClick(handler: (id: string, action?: string) => void): () => void;
  /** The system's permission for the app's notifications. */
  permission(): Promise<NotificationPermission>;
  /** Opens the system's notification settings (nothing to open on Linux). */
  openSettings(): Promise<void>;
}

const PERMISSIONS: readonly NotificationPermission[] = ["allowed", "denied"];

/** A permission the core answered; anything else (an older core) is `allowed`, as it was. */
function permissionOf(answer: unknown): NotificationPermission {
  return PERMISSIONS.find((p) => p === answer) ?? "allowed";
}

/**
 * The system's: the plugin `koe-platform` (commands `notify`, `withdraw`, `focus`, the permission's three and its
 * click event, `{ id }` for a click and `{ id, action }` for a button).
 */
export class TauriNotificationSystem implements NotificationSystem {
  private readonly ipc: PlatformIpc;

  constructor(ipc: PlatformIpc = tauriPlatformIpc) {
    this.ipc = ipc;
  }

  async previewSound(sound: string): Promise<void> {
    await this.call("preview_notification_sound", { sound });
  }

  async show(notification: SystemNotification): Promise<void> {
    await this.call("notify", {
      id: notification.id,
      title: notification.title,
      body: notification.body,
      ...(notification.sound === undefined ? {} : { sound: notification.sound }),
      ...(notification.actions === undefined || notification.actions.length === 0
        ? {}
        : { actions: notification.actions.map(({ id, label }) => ({ id, label })) }),
    });
  }

  async permission(): Promise<NotificationPermission> {
    return permissionOf(await this.call("notification_permission"));
  }

  async withdraw(id: string): Promise<void> {
    await this.call("withdraw", { id });
  }

  async openSettings(): Promise<void> {
    await this.call("open_notification_settings");
  }

  async focus(): Promise<void> {
    await this.call("focus");
  }

  onClick(handler: (id: string, action?: string) => void): () => void {
    let stopped = false;
    const unlisten = this.ipc.listen(NOTIFICATION_CLICKED_EVENT, (payload) => {
      const event = payload as { id?: unknown; action?: unknown } | null;
      const id = event?.id;
      if (stopped || typeof id !== "string") return;
      if (typeof event?.action === "string") handler(id, event.action);
      else handler(id);
    });
    // Without the core (a page outside the app) there is nothing to hear.
    unlisten.catch(() => {});
    return () => {
      stopped = true;
      void unlisten.then((stop) => stop()).catch(() => {});
    };
  }

  private async call(name: string, args?: Record<string, unknown>): Promise<unknown> {
    try {
      return await this.ipc.invoke<unknown>(command(name), args);
    } catch (e) {
      throw PlatformError.from(e);
    }
  }
}

/** The double of the system's notifications, for the tests: it keeps what is shown and lets a test click. */
export class FakeNotificationSystem implements NotificationSystem {
  /** The notifications on screen, in the order shown. */
  readonly shown: SystemNotification[] = [];
  /** Every notification ever shown. */
  readonly history: SystemNotification[] = [];
  /** The ids withdrawn, in order. */
  readonly withdrawn: string[] = [];
  /** How many times the window was brought to the front. */
  focused = 0;
  /** The system's permission, as a test sets it (Linux's `allowed` unless said). */
  permissionState: NotificationPermission = "allowed";
  settingsOpened = 0;
  /**
   * Whether the notification server has buttons (freedesktop's `actions` capability), as a test sets it. Without
   * them the buttons are dropped, as the core does: the notification only opens.
   */
  actionsSupported = true;
  private readonly handlers = new Set<(id: string, action?: string) => void>();

  show(notification: SystemNotification): Promise<void> {
    this.remove(notification.id);
    const { actions, ...rest } = notification;
    const shown = this.actionsSupported && actions !== undefined && actions.length > 0 ? { ...rest, actions } : rest;
    this.shown.push(shown);
    this.history.push(shown);
    return Promise.resolve();
  }

  withdraw(id: string): Promise<void> {
    this.withdrawn.push(id);
    this.remove(id);
    return Promise.resolve();
  }

  focus(): Promise<void> {
    this.focused++;
    return Promise.resolve();
  }

  onClick(handler: (id: string, action?: string) => void): () => void {
    this.handlers.add(handler);
    return () => this.handlers.delete(handler);
  }

  permission(): Promise<NotificationPermission> {
    return Promise.resolve(this.permissionState);
  }


  /** The system's settings open. */
  openSettings(): Promise<void> {
    this.settingsOpened++;
    return Promise.resolve();
  }

  /** The user clicks notification `id` (the system takes it away, as it does). */
  click(id: string): void {
    this.remove(id);
    for (const handler of [...this.handlers]) handler(id);
  }

  /** The user presses button `action` of notification `id`, which must be on screen with it (the system takes it away). */
  press(id: string, action: string): void {
    const notification = this.shown.find((n) => n.id === id);
    if (notification?.actions?.some((a) => a.id === action) !== true) throw new Error(`no button ${action} on notification ${id}`);
    this.remove(id);
    for (const handler of [...this.handlers]) handler(id, action);
  }

  private remove(id: string): void {
    const index = this.shown.findIndex((n) => n.id === id);
    if (index >= 0) this.shown.splice(index, 1);
  }
}

/**
 * The app's notifications (`AppContext.notifications`): show with an id, a title, a text and a
 * destination; withdraw by id; and a click brings the window to the front and goes to the destination (a
 * `SessionRef`, or a target of the registry of targets) with `app.navigate`. Where there is nowhere to go (a
 * session that is gone, a target nobody registered) the window only comes to the front. A notification with buttons
 * shows them where the system's server has them; pressing one runs it and nothing else (no window, no destination).
 *
 * Built before the app (the app takes it), it is {@link attach}ed to the app's navigation once there is one, with
 * the sound the notifications play (Settings › Notifications).
 */
export class NotificationService implements Notifications {
  private readonly system: NotificationSystem;
  private readonly logger: ConnectionLogger;
  private readonly targets = new Map<string, NavTarget>();
  /** The buttons of each notification shown, by its id. */
  private readonly actions = new Map<string, readonly AppNotificationAction[]>();
  private navigate: ((target: NavTarget) => boolean) | null = null;
  private sound: ((informational: boolean) => NotificationSound) | null = null;
  private readonly stopClicks: () => void;

  constructor(system: NotificationSystem, options: { logger?: ConnectionLogger } = {}) {
    this.system = system;
    this.logger = options.logger ?? (() => {});
    this.stopClicks = system.onClick((id, action) => this.clicked(id, action));
  }

  /**
   * Where a click goes: the app's `navigate`; and `sound`, the sound of each notification as it is shown (the
   * system's without it). The function returned detaches them.
   */
  attach(navigate: (target: NavTarget) => boolean, options: { sound?: (informational: boolean) => NotificationSound } = {}): () => void {
    this.navigate = navigate;
    const sound = options.sound ?? null;
    this.sound = sound;
    return () => {
      if (this.navigate === navigate) this.navigate = null;
      if (this.sound === sound) this.sound = null;
    };
  }

  async previewSound(sound: string): Promise<void> {
    if (sound !== NO_NOTIFICATION_SOUND) await this.system.previewSound?.(sound);
  }

  show(notification: AppNotification): void {
    this.send(notification).catch(() => {});
  }

  /** Shows `notification`; settles when the system took it, or fails with why (the test button says which). */
  async send(notification: AppNotification): Promise<void> {
    this.targets.set(notification.id, notification.target);
    const buttons = notification.actions ?? [];
    if (buttons.length > 0) this.actions.set(notification.id, buttons);
    else this.actions.delete(notification.id);
    const sound = notification.silent === true ? NO_NOTIFICATION_SOUND : this.sound?.(notification.informational === true);
    const shown = {
      id: notification.id,
      title: notification.title,
      body: notification.body,
      ...(sound === undefined ? {} : { sound }),
      ...(buttons.length === 0 ? {} : { actions: buttons.map(({ id, label }) => ({ id, label })) }),
    };
    try {
      await this.system.show(shown);
    } catch (e) {
      this.logger("notification_not_shown", { id: notification.id, error: String(e) });
      throw e;
    }
  }

  openSettings(): Promise<void> {
    return this.system.openSettings();
  }

  withdraw(id: string): void {
    this.targets.delete(id);
    this.actions.delete(id);
    this.system.withdraw(id).catch((e: unknown) => this.logger("notification_not_withdrawn", { id, error: String(e) }));
  }

  permission(): Promise<NotificationPermission> {
    return this.system.permission();
  }

  /** Stops hearing the clicks. */
  close(): void {
    this.stopClicks();
    this.navigate = null;
  }

  private clicked(id: string, action?: string): void {
    const target = this.targets.get(id);
    const button = action === undefined ? undefined : this.actions.get(id)?.find((each) => each.id === action);
    this.targets.delete(id);
    this.actions.delete(id);
    // A button answers where the user is: neither the window nor the destination.
    if (button !== undefined) {
      try {
        button.run();
      } catch (e) {
        this.logger("notification_action_failed", { id, action: button.id, error: String(e) });
      }
      return;
    }
    // A button the app does not know (one of a notification shown again since) is a click.
    this.system.focus().catch((e: unknown) => this.logger("window_not_focused", { error: String(e) }));
    if (target === undefined || this.navigate === null) return;
    let went = false;
    try {
      went = this.navigate(target);
    } catch (e) {
      this.logger("notification_target_failed", { id, error: String(e) });
    }
    if (!went) this.logger("notification_nowhere_to_go", { id, target: target.kind });
  }
}
