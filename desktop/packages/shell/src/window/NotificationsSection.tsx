import { useText } from "@koe/texts";
import { useEffect, useState, useSyncExternalStore } from "react";
import type { NotificationPermission, TextKey } from "../feature";
import { useApp, useAppContext } from "../hooks";
import { NOTIFICATION_SOUNDS, type NotificationSound, notificationPreferencesOf } from "../notificationPreferences";
import { Button } from "../ui/Button";
import { FormGroup, FormRow } from "../ui/Form";
import { Select } from "../ui/Select";
import { Slot } from "./Slot";

/** The id of the section «Notificaciones» in Settings › Notifications. */
export const NOTIFICATIONS_SECTION_ID = "core.notifications";

/** The id of the test notification: a second test replaces the first. */
export const TEST_NOTIFICATION_ID = "core.notifications.test";

/** The text of each sound of the list; a sound from a newer version shows its own name. */
const SOUND_TEXTS: Readonly<Record<string, TextKey>> = {
  system: "notification_sound_standard",
  message: "notification_sound_ping",
  bell: "notification_sound_chime",
  complete: "notification_sound_soft",
  none: "notification_sound_silent",
};

export function NotificationsSection() {
  const app = useAppContext();
  const os = useApp().windowChrome.os;
  const t = useText();
  const preferences = notificationPreferencesOf(app);
  const value = useSyncExternalStore(
    (changed) => preferences.state.subscribe(() => changed()),
    () => preferences.value,
  );
  const [permission, setPermission] = useState<NotificationPermission | null>(null);
  const windows = os === "windows";
  const blocked = windows && permission === "denied";
  const [failure, setFailure] = useState<"sound" | "otherSound" | "settings" | null>(null);

  useEffect(() => {
    if (!windows) return;
    let live = true;
    const refresh = () => {
      void app.notifications.permission?.().then((now) => {
        if (live) setPermission(now);
      }).catch(() => {});
    };
    refresh();
    window.addEventListener("focus", refresh);
    return () => {
      live = false;
      window.removeEventListener("focus", refresh);
    };
  }, [app, windows]);

  const [test, setTest] = useState<{ readonly outcome: "sent" | "failed"; readonly error?: string } | null>(null);
  const sendTest = () => {
    const notification = {
      id: TEST_NOTIFICATION_ID,
      title: t("app_name"),
      body: t("notifications_test_body"),
      target: { kind: "settings", category: "notifications" } as const,
    };
    const send = app.notifications.send?.(notification);
    if (send === undefined) {
      app.notifications.show(notification);
      setTest({ outcome: "sent" });
      return;
    }
    void send.then(
      () => setTest({ outcome: "sent" }),
      (e: unknown) => setTest({ outcome: "failed", error: String(e) }),
    );
  };
  function soundRow(key: "sound" | "otherSound", label: TextKey, detail: TextKey) {
    const current = value[key];
    const sounds = NOTIFICATION_SOUNDS.includes(current) ? NOTIFICATION_SOUNDS : [...NOTIFICATION_SOUNDS, current];
    return (
      <FormRow data-setting={key === "sound" ? "notifications-sound" : "notifications-other-sound"}
        style={blocked ? { opacity: 0.5 } : undefined} label={t(label)} detail={failure === key ? <span role="alert">{t("notice_preview_failed")}</span> : t(detail)}>
        <Select<NotificationSound> aria-label={t(label)} value={current} disabled={blocked}
          onChange={(sound) => {
            preferences.update({ [key]: sound });
            setFailure(null);
            setTest(null);
            void app.notifications.previewSound?.(sound).catch(() => setFailure(key));
          }}
          options={sounds.map((sound) => ({ value: sound, label: SOUND_TEXTS[sound] === undefined ? sound : t(SOUND_TEXTS[sound]) }))}
        />
      </FormRow>
    );
  }
  return (
    <>
      <FormGroup title={t("notice_computer")} icon="bell.badge">
        {windows && (
          <FormRow data-setting="notifications-permission" data-permission={blocked ? "denied" : "allowed"}
            label={t("settings_notifications")}
            detail={blocked ? <span style={{ color: "var(--koe-system-red)" }}>{t(failure === "settings" ? "notice_settings_failed" : "notice_windows_disabled")}</span> : undefined}>
            {blocked ? (
              <Button size="sm" data-action="notifications-permission" onClick={() => void app.notifications.openSettings?.().then(() => setFailure(null), () => setFailure("settings"))}>
                {t("notice_system")}
              </Button>
            ) : <span style={{ color: "var(--koe-system-green)" }}><span aria-hidden="true">● </span>{t("notifications_permission_allowed")}</span>}
          </FormRow>
        )}
        {soundRow("sound", "notice_waiting_sound", "notice_waiting_detail")}
        {soundRow("otherSound", "notice_other_sound", "notice_other_detail")}
        <FormRow data-setting="notifications-test" label={t("notice_check")} style={blocked ? { opacity: 0.5 } : undefined}
          detail={test?.outcome === "failed" ? <span role="alert" title={test?.error}>{t("notifications_test_failed")}</span> : t("notice_test_detail")}>
          <Button size="sm" disabled={blocked} data-action="notifications-test" onClick={() => { setFailure(null); sendTest(); }}>
            {t(test?.outcome === "sent" ? "notification_test_sent" : "notice_try")}
          </Button>
        </FormRow>
        <Slot id="settings.notificationTest" ctx={{}} />
      </FormGroup>
      <Slot id="settings.notifications" ctx={{}} />
    </>
  );
}
