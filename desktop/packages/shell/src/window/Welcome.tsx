import { useText } from "@koe/texts";
import { type ReactNode, useCallback, useMemo, useState } from "react";
import { useContextMenuGuard } from "../contextMenuGuard";
import type { OnboardingStep } from "../feature";
import { useApp } from "../hooks";
import { Button } from "../ui/Button";
import { Icon } from "../icons/Icon";
import { KoeAppTile } from "../ui/KoeAppTile";
import { OnboardingBar, type OnboardingDirection, OnboardingFrame, OnboardingPage } from "../ui/Onboarding";
import { ContributionGuard } from "./Slot";

/**
 * The welcome of a first launch: its first page, the registered steps in their order, and its
 * last page, over the Mac's navigation bar (apple/macOS/Views/OnboardingView.swift): [Anterior], one dot per
 * page and the page's forward action. A step that says it is not ready (`setReady(false)`) holds «Siguiente»; one
 * with a primary action of its own (`setForwardProminent(false)`) has «Siguiente» as a default button.
 * Finishing it marks it completed in the window's store: it does not show again.
 */
export function Welcome() {
  const app = useApp();
  const t = useText();
  useContextMenuGuard();
  const steps = app.composition.onboardingSteps;
  const last = steps.length + 1;
  const summary = steps.find((s) => s.renderSummary)?.renderSummary;
  const [page, setPage] = useState(0);
  const [direction, setDirection] = useState<OnboardingDirection | undefined>(undefined);
  // Optional steps stay pending until they actually succeed.
  const [notReady, setNotReady] = useState<ReadonlySet<string>>(() => new Set(steps.filter((s) => s.skippable).map((s) => s.id)));
  // Each step's «Siguiente» is primary unless it says otherwise.
  const [quiet, setQuiet] = useState<ReadonlySet<string>>(new Set());
  const step: OnboardingStep | undefined = page >= 1 && page <= steps.length ? steps[page - 1] : undefined;
  const ready = step === undefined || !notReady.has(step.id);
  const skip = step?.skippable === true && !ready;
  const prominent = step === undefined || !quiet.has(step.id);

  const setReady = useCallback((id: string, isReady: boolean) => setNotReady((current) => toggled(current, id, !isReady)), []);
  const setForwardProminent = useCallback((id: string, isProminent: boolean) => setQuiet((current) => toggled(current, id, !isProminent)), []);

  const go = (to: number) => {
    setDirection(to > page ? "forward" : "back");
    setPage(to);
  };

  let body: ReactNode;
  if (page === 0) {
    // The Mac's welcome opens with the app icon and Koe over it (OnboardingView.swift, `KoeAppTileView`).
    body = (
      <OnboardingPage key="start" className="koe-welcome-page" data-page="start" art={<KoeAppTile />} title={t("onboarding_title_headphones")} subtitle={t("onboarding_subtitle")}>
        <ul className="koe-welcome-features">
          <li><Icon name="waveform" size={22} />{t("onboarding_feature_1")}</li>
          <li><Icon name="bubble.left.and.bubble.right" size={22} />{t("onboarding_feature_2")}</li>
          <li><Icon name="iphone" size={22} />{t("onboarding_feature_3")}</li>
        </ul>
        {steps.find((s) => s.renderCompatibility)?.renderCompatibility?.()}
      </OnboardingPage>
    );
  } else if (step !== undefined) {
    body = (
      <div key={step.id} className="koe-welcome-page" data-page={step.id}>
        <ContributionGuard what={`onboarding:${step.id}`} log={app.log}>
          <StepContent step={step} setReady={setReady} setForwardProminent={setForwardProminent} />
        </ContributionGuard>
      </div>
    );
  } else {
    const trials = steps.filter((s) => s.skippable);
    const complete = trials.length > 0 && trials.every((s) => !notReady.has(s.id));
    const finish = (available: boolean, content?: ReactNode) => {
      const result = !available ? "agent" : complete ? "ready" : "voice";
      return (
        <OnboardingPage
          key="finish"
          className="koe-welcome-page"
          data-page="finish"
          data-result={result}
          symbol={available ? "checkmark.circle.fill" : "exclamationmark.circle.fill"}
          symbolTint={available ? "green" : "orange"}
          title={available ? t("all_setup") : t("welcome_almost_ready")}
          subtitle={!available ? t("welcome_without_agent") : complete ? t("all_setup_subtitle") : t("welcome_summary_start")}
        >
          {content}
          {result === "voice" && <p className="koe-welcome-summary-hint">{t("welcome_summary_hint")}</p>}
        </OnboardingPage>
      );
    };
    body = summary ? summary(complete, finish) : finish(true);
  }

  let forward: ReactNode;
  if (page === 0) {
    forward = (
      <Button variant="primary" data-action="start" onClick={() => go(1)}>
        {t("start")}
      </Button>
    );
  } else if (page < last) {
    forward = (
      <Button variant={!skip && prominent ? "primary" : "default"} data-action="next" disabled={!skip && !ready} onClick={() => go(page + 1)}>
        {skip ? t("skip") : t("next")}
      </Button>
    );
  } else {
    forward = (
      <Button variant="primary" data-action="finish" onClick={() => app.completeWelcome()}>
        {t("start")}
      </Button>
    );
  }

  return (
    <OnboardingFrame
      className="koe-welcome"
      role="dialog"
      aria-modal="true"
      aria-label={t("welcome_title")}
      direction={direction}
      bar={
        <OnboardingBar
          pages={last + 1}
          current={page}
          pageLabel={t("welcome_page_indicator", String(page + 1), String(last + 1))}
          previous={
            page > 0 ? (
              <Button data-action="previous" onClick={() => go(page - 1)}>
                {t("previous")}
              </Button>
            ) : null
          }
          forward={forward}
        />
      }
    >
      {body}
    </OnboardingFrame>
  );
}

/** `set` with `id` in it when `on`, without it otherwise; `set` itself when nothing changes. */
function toggled(set: ReadonlySet<string>, id: string, on: boolean): ReadonlySet<string> {
  if (set.has(id) === on) return set;
  const next = new Set(set);
  if (on) next.add(id);
  else next.delete(id);
  return next;
}

function StepContent({
  step,
  setReady,
  setForwardProminent,
}: {
  step: OnboardingStep;
  setReady: (id: string, ready: boolean) => void;
  setForwardProminent: (id: string, prominent: boolean) => void;
}): ReactNode {
  const context = useMemo(
    () => ({ setReady: (ready: boolean) => setReady(step.id, ready), setForwardProminent: (prominent: boolean) => setForwardProminent(step.id, prominent) }),
    [step.id, setReady, setForwardProminent],
  );
  return step.render(context);
}
