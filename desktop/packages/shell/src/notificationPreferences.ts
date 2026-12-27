/** Local notification sounds and the independent voice-mode tone. */
import type { FeatureStore } from "./feature";
import { onePerApp, StoredPreferences } from "./storedPreferences";

/** The sound of the notifications: the system's, none, or one of the app's tones by name. */
export type NotificationSound = string;

/** The system's own notification sound: what the app played before the setting existed. */
export const SYSTEM_NOTIFICATION_SOUND: NotificationSound = "system";
/** No sound. */
export const NO_NOTIFICATION_SOUND: NotificationSound = "none";

/**
 * The short list of Settings › Notifications, in its order: the system's, three tones of the system's sound
 * theme (the platform plays them; `koe-platform`'s `NotificationSound`) and none.
 */
export const NOTIFICATION_SOUNDS: readonly NotificationSound[] = [SYSTEM_NOTIFICATION_SOUND, "message", "bell", "complete", NO_NOTIFICATION_SOUND];

export interface NotificationPreferencesValue {
  readonly otherSound: NotificationSound;
  readonly sound: NotificationSound;
  /** In voice mode, a short tone when a session other than the voice's one finishes its turn. */
  readonly otherSessionTone: boolean;
}

/** A fresh install's. */
export const NOTIFICATION_DEFAULTS: NotificationPreferencesValue = Object.freeze({
  sound: "bell",
  otherSound: "complete",
  otherSessionTone: true,
});

/** The id of the store the preferences are kept in (`store/notifications.json`). */
export const NOTIFICATIONS_STORE_ID = "notifications";

/** Where each one is kept in {@link NOTIFICATIONS_STORE_ID}: by its own name. */
const KEYS: Readonly<Record<keyof NotificationPreferencesValue, string>> = {
  sound: "sound",
  otherSound: "otherSound",
  otherSessionTone: "otherSessionTone",
};

/** The notification preferences, read and changed; each change is kept at once. */
export class NotificationPreferences extends StoredPreferences<NotificationPreferencesValue> {
  constructor(store: FeatureStore) {
    super(store, NOTIFICATION_DEFAULTS, KEYS, readNotificationPreferences);
  }
}

function readNotificationPreferences(store: FeatureStore): NotificationPreferencesValue {
  const flag = (key: "otherSessionTone"): boolean => {
    const value = store.get(key);
    return typeof value === "boolean" ? value : NOTIFICATION_DEFAULTS[key];
  };
  const sound = store.get("sound");
  const otherSound = store.get("otherSound");
  return {
    sound: typeof sound === "string" && sound !== "" ? sound : NOTIFICATION_DEFAULTS.sound,
    otherSound: typeof otherSound === "string" && otherSound !== "" ? otherSound : NOTIFICATION_DEFAULTS.otherSound,
    otherSessionTone: flag("otherSessionTone"),
  };
}

/** The notification preferences of `app`: one per app, in its store {@link NOTIFICATIONS_STORE_ID}. */
export const notificationPreferencesOf = onePerApp((app) => new NotificationPreferences(app.store(NOTIFICATIONS_STORE_ID)));
