import { Button, Dialog, FormGroup, FormRow, Icon, useAppContext } from "@koe/shell";
import { useText, type Translate } from "@koe/texts";
import { useState } from "react";
import type { Account, AccountView } from "./Account";
import type { AccountDevice } from "./AccountClient";
import { useHiddenEnginesNotice } from "./bound";
import type { TextKey } from "@koe/shell";
const PLATFORM_TEXTS: Readonly<Record<string, TextKey>> = {
  macos: "account_platform_macos",
  ios: "account_platform_ios",
  ipados: "account_platform_ipados",
  android: "account_platform_android",
  linux: "account_platform_linux",
  windows: "account_platform_windows",
};
function useRelativeTime(): (seconds: number) => string {
  const { language } = useAppContext();
  return (seconds) => {
    const format = new Intl.RelativeTimeFormat(language, { numeric: "auto" });
    const ago = seconds - Date.now() / 1000;
    const units: [Intl.RelativeTimeFormatUnit, number][] = [
      ["year", 365 * 86400],
      ["month", 30 * 86400],
      ["week", 7 * 86400],
      ["day", 86400],
      ["hour", 3600],
      ["minute", 60],
    ];
    for (const [unit, size] of units) if (Math.abs(ago) >= size) return format.format(Math.round(ago / size), unit);
    return format.format(0, "minute");
  };
}

function name(device: AccountDevice, t: Translate) {
  const key = PLATFORM_TEXTS[device.platform];
  const platform = key ? t(key) : device.platform;
  return device.label && device.label !== platform ? [device.label, platform].join(" · ") : platform;
}

export function Replace({ limit, confirm, cancel }: { limit: NonNullable<AccountView["limit"]>; confirm(id: string): void; cancel(): void }) {
  const t = useText();
  const relative = useRelativeTime();
  const devices = [...limit.devices].sort((a, b) => (a.lastActive ?? Infinity) - (b.lastActive ?? Infinity));
  const [selected, select] = useState(devices[0]?.id);
  return (
    <Dialog
      open
      title={t("pro_desktop_limit", String(limit.count))}
      cancel={{ onAction: cancel }}
      primary={{ label: t("pro_desktop_replace"), disabled: !selected, onAction: () => selected && confirm(selected) }}
    >
      <p>{t("pro_desktop_choose")}</p>
      {devices.map((d) => (
        <label className="koe-pro-choice" key={d.id}>
          <input type="radio" name="replacement" checked={selected === d.id} onChange={() => select(d.id)} />
          <span>
            {name(d, t)}
            {d.lastActive && <small>{t("account_device_active", relative(d.lastActive))}</small>}
          </span>
        </label>
      ))}
      <p>{t("pro_desktop_remote")}</p>
    </Dialog>
  );
}

export function Sessions({ account, view }: { account: Account; view: AccountView }) {
  const t = useText();
  const relative = useRelativeTime();
  const { language } = useAppContext();
  const notice = useHiddenEnginesNotice();
  const [target, ask] = useState<AccountDevice | "all" | null>(null);
  const pro = view.state === "pro";
  const all = target === "all";
  const remote = target && target !== "all" && !target.self ? target : null;
  const names = pro && !remote ? (notice?.namesAfterSignOut() ?? []) : [];
  const submit = () => {
    ask(null);
    if (all) void account.signOutEverywhere();
    else if (remote) void account.removeDevice(remote.id);
    else void account.signOut();
  };
  if (!view.devices?.length) return null;
  return (
    <FormGroup icon="desktopcomputer" title={t("pro_desktop_sessions")} data-account="devices" footer={pro ? t("pro_desktop_used") : view.details?.subscription === "ended" ? t("pro_desktop_free_apps") : undefined}>
      {[...view.devices]
        .sort((a, b) => Number(b.self) - Number(a.self))
        .map((d) => (
          <FormRow
            key={d.id}
            data-device={d.self ? "self" : "other"}
            label={name(d, t)}
            detail={d.self ? t("engines_this_computer") : d.lastActive ? t("account_device_active", relative(d.lastActive)) : undefined}
            value={
              <Button size="sm" disabled={view.busy} onClick={() => ask(d)}>
                {t("pro_desktop_leave")}
              </Button>
            }
          />
        ))}
      <div className="koe-account-actions">
        <Button disabled={view.busy} onClick={() => ask("all")}>
          {t("pro_desktop_all")}
        </Button>
      </div>
      {target && (
        <Dialog
          open
          role="alertdialog"
          title={remote ? t("pro_desktop_ask", name(remote, t)) : t(all ? "pro_desktop_ask_all" : "pro_desktop_ask_here")}
          cancel={{ onAction: () => ask(null) }}
          primary={{ label: t("account_sign_out"), destructive: true, onAction: submit }}
        >
          {all && (
            <p className="koe-pro-choice">
              <Icon name="desktopcomputer" />
              {t("account_sign_out_everywhere_note")}
            </p>
          )}
          {remote && <p>{t(pro ? "pro_desktop_remote" : "pro_desktop_remote_free")}</p>}
          {!remote && !pro && (
            <p className="koe-pro-choice">
              <Icon name="person.crop.circle" />
              {t("pro_desktop_again")}
            </p>
          )}
          {names.length > 0 && (
            <p className="koe-pro-choice">
              <Icon name="server.rack" />
              {t("pro_desktop_hidden", new Intl.ListFormat(language).format(names))}
            </p>
          )}
          {all && pro && (
            <p className="koe-pro-choice">
              <Icon name="bell.badge" />
              {t("pro_desktop_push")}
            </p>
          )}
          {pro && !remote && (
            <p className="koe-pro-choice">
              <Icon name="star.circle" />
              {t(view.endsAt || view.details?.subscription === "canceling" ? "pro_desktop_until" : "pro_desktop_keep")}
            </p>
          )}
        </Dialog>
      )}
    </FormGroup>
  );
}
