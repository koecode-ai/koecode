import { engineName, Button, Dialog, FormGroup, FormRow, Notice, Spinner, Switch, useApp, useCanCall, useEngine, useStateValue } from "@koe/shell";
import { useText, useTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { useEffect, useMemo, useState } from "react";
import { problemText } from "../common/problems";
import { ConfirmDialog } from "../plans/planPieces";
import { McpImport } from "./McpImport";
import { McpEditor } from "./McpEditor";
import { McpDraft, type McpProblem, agentsSkippingText, isBusy, mcpProblemText, summaryOf } from "./McpFacts";
import { USER_SERVERS_RESTART, UserMcpModel, mcpRestart } from "./McpModel";
import { McpProblemNotice } from "./McpPieces";
import "../common/organization.css";
import "./mcp.css";

/** Settings › MCP servers. */
export const USER_MCP_SECTION_ID = "organization.mcp-user-servers";

export function UserMcpSection({ engineId }: { engineId: string }) {
  const t = useText();
  const texts = useTexts();
  const app = useApp();
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  const connected = engine?.isConnected === true;
  const model = useMemo(() => new UserMcpModel(app.dispatcher, engineId, mcpRestart(app.client, engineId, USER_SERVERS_RESTART)), [app, engineId]);
  const view = useStateValue(model.view);
  const restart = useStateValue(model.restart);
  const [adding, setAdding] = useState(false);
  const [editor, setEditor] = useState<McpDraft | null>(null);
  const [confirming, setConfirming] = useState<string | null>(null);

  const [confirmRestart, setConfirmRestart] = useState(false);
  const sessions = engine?.state.sessions;
  const pending = view.pending.flatMap((id) => sessions?.get(id) ?? []).filter((session) => session.status === "running");
  const busy = pending.filter(isBusy);
  const canLoad = connected && canCall(engineId, RpcMethods.McpConfigUserServers.name);
  useEffect(() => {
    if (!canLoad) return;
    const refresh = () => {
      if (!model.view.value.working && !model.restart.value.restarting) void model.load();
    };
    refresh();
    window.addEventListener("focus", refresh);
    return () => window.removeEventListener("focus", refresh);
  }, [model, canLoad]);

  if (!canLoad)
    return (
      <Notice tone="info" role="note">
        {t("engine_offline")}
      </Notice>
    );

  const say = (found: McpProblem) => mcpProblemText(t, (problem) => problemText(texts, problem), found);
  const blocked = view.working || restart.restarting;
  return (
    <div className="koe-mcp-user" data-engine={engineId} aria-busy={blocked}>
      {pending.length > 0 && (
        <FormGroup title={t("mcp_pending")} icon="arrow.clockwise">
          <FormRow
            label={t("mcp_pending_title")}
            detail={
              <>
                {t("mcp_pending_detail")}
                {busy.length > 0 && <span className="koe-mcp-caution">{t("mcp_pending_busy")}</span>}
              </>
            }
          >
            <Button
              aria-label={t("mcp_pending_action")}
              disabled={
                blocked ||
                pending.length === busy.length ||
                !canCall(engineId, RpcMethods.SessionClose.name) ||
                !canCall(engineId, RpcMethods.SessionStart.name)
              }
              onClick={() => setConfirmRestart(true)}
            >
              {t(restart.restarting ? "mcp_restarting" : "mcp_pending_action")}
            </Button>
          </FormRow>
        </FormGroup>
      )}
      {confirmRestart && (
        <Dialog
          open
          title={t("mcp_pending_question")}
          cancel={{ onAction: () => setConfirmRestart(false) }}
          primary={{
            label: t("mcp_pending_restart"),
            onAction: () => {
              setConfirmRestart(false);
              void model.restartSessions(pending, (id) => app.client.state.value.engine(engineId)?.state.sessions.get(id));
            },
          }}
        >
          {t("mcp_pending_busy")}
        </Dialog>
      )}
      {view.problem !== null && <McpProblemNotice text={say(view.problem)} onClose={() => model.dismissProblem()} />}
      {!view.loaded && <Spinner />}
      {view.servers && (
        <FormGroup
          icon="powerplug"
          title={engine ? t("settings_engine_title", t("mcp_servers_title"), engineName(engine, t)) : t("mcp_servers_title")}
          footer={t("mcp_global_footer")}>
          <FormRow data-server="koecode" label={t("app_name")} detail={t("mcp_builtin_services")} value={t("mcp_builtin_active")} />
          {view.servers.map((server) => (
            <FormRow
              key={server.name}
              data-server={server.name}
              label={server.name}
              detail={
                <>
                  <span className="koe-mcp-address">{summaryOf(server.definition)}</span>
                  {!!server.missingValues?.length && <span className="koe-mcp-caution">{t("mcp_missing_value")}</span>}
                  {!!server.agentsSkipping?.length && <span className="koe-mcp-caution">{agentsSkippingText(t, texts.language, server)}</span>}
                </>
              }
            >
              <div className="koe-mcp-controls">
                <Button size="sm" disabled={blocked} onClick={() => setEditor(McpDraft.of(server, "user"))}>
                  {t("mcp_global_edit")}
                </Button>
                <Switch aria-label={server.name} checked={server.enabled} disabled={blocked} onChange={() => void model.toggle(server)} />
              </div>
            </FormRow>
          ))}
          <FormRow
            label={
              <Button variant="plain" icon="plus" disabled={blocked} onClick={() => setAdding(true)}>
                {t("mcp_global_add")}
              </Button>
            }
          />
        </FormGroup>
      )}
      {adding && (
        <McpImport
          model={model}
          say={say}
          cancel={() => setAdding(false)}
        />
      )}
      {editor !== null && (
        <McpEditor
          initial={editor}
          model={model}
          say={say}
          {...(editor.originalName ? { onRemove: () => setConfirming(editor.originalName) } : {})}
          onCancel={() => setEditor(null)}
          onSave={async (draft) => {
            const problem = await model.save(draft);
            if (problem === null) {
              setEditor(null);
              return null;
            }
            model.dismissProblem();
            return say(problem);
          }}
        />
      )}
      {confirming !== null && (
        <ConfirmDialog
          message={t("mcp_global_remove", confirming)}
          detail={t("mcp_global_remove_detail")}
          action={t("mcp_remove")}
          onCancel={() => setConfirming(null)}
          onConfirm={() => {
            const name = confirming;
            setConfirming(null);
            setEditor(null);
            void model.remove(name);
          }}
        />
      )}
    </div>
  );
}
