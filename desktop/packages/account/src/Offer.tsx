import { Button, FormGroup, FormRow, Segmented, Spinner, useAppContext } from "@koe/shell";
import { useText } from "@koe/texts";
import { useEffect, useState } from "react";
import type { Account, AccountView } from "./Account";
import type { Money, Plan, Prices } from "./AccountClient";

export function money(value: Money, language: string) {
  const format = new Intl.NumberFormat(language, { style: "currency", currency: value.currency });
  return format.format(value.amount / 10 ** (format.resolvedOptions().maximumFractionDigits ?? 2));
}

export function Benefits() {
  const t = useText();
  return (
    <>
      <FormRow label={t("pro_desktop_many")} detail={t("pro_desktop_many_info")} />
      <FormRow label={t("pro_desktop_alerts")} detail={t("pro_desktop_alerts_info")} />
    </>
  );
}

export function purchaseAction(available: boolean | null | undefined) {
  return available === true ? "pro_desktop_try" : "pro_desktop_buy";
}

export function Offer({ account, view }: { account: Account; view: AccountView }) {
  const t = useText();
  const { language } = useAppContext();
  const [plan, select] = useState<Plan>("yearly");
  const [prices, set] = useState<Prices | null>();
  const [attempt, retry] = useState(0);
  useEffect(() => {
    let current = true;
    set(undefined);
    void account.prices().then(
      (p) => current && set(p),
      () => current && set(null),
    );
    return () => {
      current = false;
    };
  }, [account, attempt]);
  const trial = view.details?.trialAvailable;
  const terms = [trial && t("pro_desktop_terms"), prices?.tax === "exclusive" && t("pro_desktop_tax")].filter(Boolean).join(" ");
  return (
    <FormGroup icon="star.circle" title={t(view.details?.subscription === "ended" ? "pro_desktop_return" : "pro_desktop_upgrade")} data-account="get-pro">
      <Benefits />
      {prices ? (
        <FormRow label={t("pro_desktop_price")} detail={terms || undefined}>
          <Segmented<Plan>
            aria-label={t("pro_desktop_price")}
            value={plan}
            onChange={select}
            disabled={view.busy || view.waitingPayment}
            items={[
              { value: "monthly", label: t("pro_desktop_month", money(prices.monthly, language)) },
              { value: "yearly", label: t("pro_desktop_year", money(prices.yearly, language)) },
            ]}
          />
        </FormRow>
      ) : null}
      {view.waitingPayment && <FormRow label={t("pro_desktop_browser")} detail={t("pro_desktop_wait")} value={<Spinner />} />}
      <div className="koe-account-actions" data-account={view.waitingPayment ? "waiting" : undefined}>
        {view.waitingPayment ? (
          <>
            <Button disabled={view.busy} onClick={() => void account.reopen()}>
              {t("pro_desktop_reopen")}
            </Button>
            <Button onClick={() => account.stopWaiting()}>{t("cancel")}</Button>
          </>
        ) : prices ? (
          <Button variant="primary" disabled={view.busy} onClick={() => void account.getPro(plan)}>
            {t(purchaseAction(trial))}
          </Button>
        ) : prices === null ? (
          <>
            <span role="alert">{t("pro_desktop_missing")}</span>
            <Button onClick={() => retry(attempt + 1)}>{t("retry")}</Button>
          </>
        ) : (
          <Spinner />
        )}
      </div>
    </FormGroup>
  );
}
