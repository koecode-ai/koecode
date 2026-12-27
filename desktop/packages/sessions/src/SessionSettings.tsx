import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { FormGroup, FormRow, Select, type SettingsSection, Switch, useAppContext } from "@koe/shell";
import { useText } from "@koe/texts";
import { useState } from "react";
import { CommonProblem } from "./agents/AgentsCommon";
import { pendingKey } from "./agents/agentSettings";
import { useAgentSettings } from "./agents/useAgentSettings";
import { type OpeningView, openingView, setOpeningView } from "./openingView";

function SessionSettings() {
  const t = useText();
  const app = useAppContext();
  const [view, setView] = useState(() => openingView(app));
  const data = useAgentSettings(OWN_ENGINE_ID);
  const restore = data.settings?.restoreSessions;
  const restoring = data.model.shown(pendingKey("restore_sessions"), restore ?? true);
  const onUse = data.settings?.startOnUse;
  return (
    <>
      <FormGroup>
        <FormRow label={t("open_sessions_in")} detail={t("open_sessions_in_computer_description")} data-setting="opening-view">
          <Select<OpeningView>
            aria-label={t("open_sessions_in")}
            value={view}
            options={[
              { value: "terminal", label: t("open_sessions_in_terminal") },
              { value: "chat", label: t("open_sessions_in_chat") },
            ]}
            onChange={(chosen) => {
              setOpeningView(app, chosen);
              setView(chosen);
            }}
          />
        </FormRow>
        <FormRow label={t("restore_sessions")} detail={t("restore_sessions_description")} data-setting="restore-sessions">
          <Switch
            checked={restoring}
            disabled={!data.canWrite || restore === undefined}
            onChange={(value) => void data.model.changeCommon({ field: "restore_sessions", value }, data.held)}
          />
        </FormRow>
        {restoring && restore !== undefined && onUse !== undefined && (
          <FormRow label={t("start_on_use")} detail={t("start_on_use_description")} data-setting="start-on-use">
            <Switch
              checked={data.model.shown(pendingKey("start_on_use"), onUse)}
              disabled={!data.canWrite}
              onChange={(value) => void data.model.changeCommon({ field: "start_on_use", value }, data.held)}
            />
          </FormRow>
        )}
      </FormGroup>
      <CommonProblem data={data} />
    </>
  );
}

export const sessionSettingsSection: SettingsSection = {
  id: "sessions.opening",
  category: "general",
  order: 110,
  title: "sessions_section",
  icon: "square.stack",
  scope: "app",
  render: () => <SessionSettings />,
};
