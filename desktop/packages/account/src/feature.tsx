/*
 * The account's feature: Settings › KoeCode Pro, its own category after General, and the
 * notice of engines out of view. The account and the notice are the boot's, handed over with `bindAccount` and
 * `bindHiddenEnginesNotice`.
 */
import { type Feature, slot } from "@koe/shell";
import { AccountSection } from "./AccountSection";
import { HiddenEnginesDialog } from "./HiddenEnginesDialog";

export const ACCOUNT_FEATURE_ID = "account";

export const accountFeature: Feature = {
  id: ACCOUNT_FEATURE_ID,
  settingsSections: [
    {
      id: "account",
      category: "account",
      order: 0,
      title: "account_pro_title",
      scope: "app",
      titledGroups: true,
      render: () => <AccountSection />,
    },
  ],
  // Under the sidebar's foot, which both sidebars keep: the notice is a dialog over the window.
  slots: [slot("sidebar.footer", { id: "hidden-engines", order: 1001, render: () => <HiddenEnginesDialog /> })],
};
