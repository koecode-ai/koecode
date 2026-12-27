import { Button, CodeInput, FormFooter, FormGroup, FormRow, Notice, Spinner, type TextKey, TextField, useAppContext, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import { type FormEvent, type ReactNode, useState } from "react";
import { type Account, type AccountFailure, type AccountView, CODE_DIGITS, looksLikeAnAddress } from "./Account";
import { Offer, Benefits, money } from "./Offer";
import { Sessions, Replace } from "./Sessions";
import { useAccount } from "./bound";
import "./account.css";

const FAILURE_TEXTS: Readonly<Record<Exclude<AccountFailure, "installation_limit">, TextKey>> = {
  address: "account_error_address",
  wrong_code: "account_error_wrong_code",
  unreachable: "account_error_unreachable",
  clock_wrong: "account_error_clock",
  rate_limited: "account_error_rate_limited",
  already_entitled: "buying_error_already_entitled",
  unknown_plan: "buying_error_unknown_plan",
  stripe_unavailable: "buying_error_stripe_unavailable",
  untrusted_page: "buying_error_untrusted_page",
  no_payment: "buying_error_no_payment",
  no_store: "account_error_no_store",
  other: "account_error_other",
};

export function AccountSection(): ReactNode {
  const account = useAccount();
  if (account === null) return null;
  return <AccountSettings account={account} />;
}

type Props = { account: Account; view: AccountView };

function AccountSettings({ account }: { account: Account }) {
  const view = useStateValue(account.view);
  const t = useText();
  const failure = view.failure;
  const verified = view.state === "pro" || view.state === "no_pro";
  return (
    <div className="koe-account" data-state={view.state} aria-busy={view.busy}>
      <PlanCard account={account} view={view} />
      {failure && failure !== "installation_limit" && failure !== "no_store" && (
        <FormFooter role="alert" className="koe-account-failure" data-failure={failure}>
          {t(FAILURE_TEXTS[failure])}
        </FormFooter>
      )}
      {view.noStore ? (
        <Notice tone="warning" data-failure="no_store">
          {t("account_error_no_store")}
        </Notice>
      ) : view.state === "signed_out" ? (
        <SignIn account={account} view={view} />
      ) : view.state === "no_pro" ? (
        <Offer account={account} view={view} key={view.email} />
      ) : null}
      {verified && <Sessions account={account} view={view} />}
    </div>
  );
}

function SignIn({ account, view }: Props) {
  const t = useText();
  const [mode, setMode] = useState<"new" | "existing" | null>(view.step.kind === "code" ? "existing" : null);
  const [address, setAddress] = useState(view.step.kind === "code" ? view.step.email : "");
  const [code, save] = useState("");
  const [generation, reset] = useState(0);
  const [legacy, warn] = useState(false);
  const change = () => {
    account.restartSignIn();
    save("");
    warn(false);
  };
  const cancel = () => {
    change();
    setMode(null);
  };
  const submit = (event: FormEvent) => {
    event.preventDefault();
    if (!view.busy && looksLikeAnAddress(address.trim())) void account.startSignIn(address);
  };
  const finish = async (value: string, replacement?: string) => {
    await account.finishSignIn(value, replacement);
    if (account.view.value.limit) save(value);
    else {
      save("");
      reset((n) => n + 1);
      warn(!!replacement && account.view.value.state === "signed_out");
    }
  };
  const own = mode === "existing";
  return (
    <FormGroup icon="star.circle" title={t(own ? "pro_desktop_activate" : "pro_desktop_upgrade")} data-account="sign-in">
      {!own && <Benefits />}
      {view.step.kind === "code" ? (
        <>
          <FormRow
            label={t("pro_desktop_address")}
            data-account="code-sent"
            value={
              <>
                {view.step.email}{" "}
                <Button disabled={view.busy} onClick={change}>
                  {t("pro_desktop_change")}
                </Button>
              </>
            }
          />
          <div className="koe-pro-code">
            <span>{t("account_code_placeholder")}</span>
            <CodeInput
              key={generation}
              length={CODE_DIGITS}
              rejectOverflow
              label={t("account_code_placeholder")}
              disabled={view.busy}
              autoFocus
              invalid={view.failure === "wrong_code"}
              onComplete={(value) => void finish(value)}
            />
            <FormFooter>{t("pro_desktop_sent")}</FormFooter>
          </div>
          {legacy && <FormFooter>{t("pro_desktop_legacy")}</FormFooter>}
          <div className="koe-account-actions">
            <Button
              disabled={view.busy}
              onClick={() => {
                reset(generation + 1);
                warn(false);
                void account.askCodeAgain();
              }}
            >
              {t("account_send_code_again")}
            </Button>
            <Button disabled={view.busy} onClick={cancel}>
              {t("cancel")}
            </Button>
          </div>
          {view.limit && code && <Replace limit={view.limit} confirm={(id) => void finish(code, id)} cancel={change} />}
        </>
      ) : mode ? (
        <form className="koe-account-form" onSubmit={submit}>
          <FormRow label={t("pro_desktop_address")} detail={t(own ? "pro_desktop_existing" : "pro_desktop_new")}>
            <TextField type="email" autoComplete="email" autoFocus value={address} disabled={view.busy} onChange={setAddress} />
          </FormRow>
          <div className="koe-account-actions">
            <Button variant="primary" type="submit" disabled={view.busy || !looksLikeAnAddress(address.trim())}>
              {t("account_send_code")}
            </Button>
            <Button type="button" disabled={view.busy} onClick={cancel}>
              {t("cancel")}
            </Button>
          </div>
        </form>
      ) : (
        <div className="koe-account-actions">
          <Button variant="primary" onClick={() => setMode("new")}>
            {t("pro_desktop_upgrade")}
          </Button>
          <Button onClick={() => setMode("existing")}>{t("pro_desktop_own")}</Button>
        </div>
      )}
    </FormGroup>
  );
}

function calendarDay(date: Date) {
  return Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86400000;
}

function PlanCard({ account, view }: Props) {
  const t = useText();
  const { language } = useAppContext();
  const date = (seconds: number) => new Intl.DateTimeFormat(language, { dateStyle: "long" }).format(seconds * 1000);
  const [checking, check] = useState(false);
  const { state, details, endsAt, renewsAt } = view;
  const ending = !!endsAt || details?.subscription === "canceling";
  const trial = !ending && details?.subscription === "trialing";
  const end = details?.trialEnds;
  const days = end ? calendarDay(new Date(end * 1000)) - calendarDay(new Date()) : null;
  const status = ending ? (endsAt ? t("account_state_pro_ends", date(endsAt)) : t("pro_desktop_cancel")) : t(trial ? "pro_desktop_trial" : "account_state_pro");
  const unknown = state === "clock_wrong" || state === "unreachable";
  const manage = () => void account.manage();
  return (
    <FormGroup icon="star.circle" title={t("pro_desktop_plan")} data-account="state">
      {unknown ? (
        <FormRow
          label={t("account_pro_title")}
          value={t("pro_desktop_unknown")}
          detail={t(state === "clock_wrong" ? "account_state_clock_wrong" : "pro_desktop_offline")}
        />
      ) : state === "pro" ? (
        <FormRow
          label={t("account_pro_title")}
          detail={ending ? t("pro_desktop_cancelled") : undefined}
          value={
            <span className="koe-pro-status" data-phase={ending ? "ending" : trial ? "trial" : "active"}>
              <span aria-hidden="true">● </span>
              {status}
            </span>
          }
        />
      ) : (
        <FormRow
          label={t("pro_desktop_free")}
          detail={
            state === "signed_out" ? (
              t("pro_desktop_intro")
            ) : details?.ended ? (
              <span className="koe-account-failure">{t("pro_desktop_ended", date(details.ended))}</span>
            ) : undefined
          }
        />
      )}
      {view.email && <FormRow label={t("pro_desktop_email")} value={view.email} />}
      {unknown && (
        <div className="koe-account-actions">
          {checking && <Spinner />}
          <Button
            disabled={checking}
            onClick={() => {
              check(true);
              void account.refresh().finally(() => check(false));
            }}
          >
            {t("retry")}
          </Button>
        </div>
      )}
      {state === "pro" && (
        <>
          {trial && end && days !== null && days >= 0 ? (
            <FormRow
              label={t("pro_desktop_period")}
              value={days > 1 ? t("pro_desktop_days", String(days)) : t(days ? "pro_desktop_day" : "pro_desktop_today")}
              detail={details.charge ? t("pro_desktop_charge", date(end), money(details.charge, language)) : date(end)}
            />
          ) : !ending && !trial && renewsAt ? (
            <FormRow label={t("pro_desktop_renew")} value={date(renewsAt)} />
          ) : null}
          <div className="koe-account-actions" data-account="manage">
            {ending && (
              <Button disabled={view.busy} variant="primary" onClick={manage}>
                {t("pro_desktop_continue")}
              </Button>
            )}
            <Button disabled={view.busy} onClick={manage}>
              {t("pro_desktop_manage")}
            </Button>
          </div>
        </>
      )}
    </FormGroup>
  );
}
