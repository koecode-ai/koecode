import { Button, Icon, MenuItem, MenuSeparator, Notice, ScreenHeader, Spinner, Switch, useApp, useCanCall, useClientState, useEngine, useStateValue } from "@koe/shell";
import type { SessionRef } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type AnyRpcMethod, type McpServer, RpcMethods } from "@koecode/koewire";
import { type ReactNode, useEffect, useMemo, useState } from "react";
import { MCP_GUIDE_PAGE } from "../common/guidePages";
import { problemText } from "../common/problems";
import { ConfirmDialog } from "../plans/planPieces";
import { McpEditor } from "./McpEditor";
import { BuiltInServerRow, McpInfoButton, McpProblemNotice, RestartBanner, ServerActions, ServerLine, ServerSummary } from "./McpPieces";
import { McpDraft, type McpEditorRequest, type McpProblem, actionsOf, agentsSkippingText, editorOn, inClaudeCodeConfig, isMasked, mcpGroups, mcpProblemText, noteIsWarning, noteKey, projectScopeText, restartable, toolsStatusKey, transportKey } from "./McpFacts";
import { type McpToolsView, ProjectMcpModel, mcpRestart } from "./McpModel";
import "../common/organization.css";
import "./mcp.css";

/**
 * The MCP tab of every session of a project (the Mac's `ProjectMCPView`): under the project screens'
 * header, the servers its sessions get at the project's root, grouped by scope from the narrowest to the widest
 * (the project's own, the repository's, the global ones, the built-in one), each with its type and switch, the
 * actions its scope allows, its tools with allow/deny; each group's «Añadir servidor» creates in that group, the
 * global ones are edited in Settings; after a change, the offer to restart the project's running sessions. The first
 * group is «De este proyecto», where the header's «Añadir servidor» creates, and the local ones of Claude Code left
 * there say so. What each group means is in the guide, behind the header's «?»; the first two groups also say it
 * behind their «i», and the tab's tip says once at the top that the sessions get them when they start. What `canCall`
 * refuses (a `device` connection) is not offered: the tab is read only and says why.
 */
export function McpTab({ sessionRef }: { sessionRef: SessionRef }) {
  const t = useText();
  const state = useClientState();
  const session = state.session(sessionRef);
  const projectId = session?.projectId;
  if (projectId === undefined)
    return (
      <div className="koe-mcp-tab" data-state="loading">
        <p className="koe-mcp-loading">
          <Spinner />
          {t("loading")}
        </p>
      </div>
    );
  return <McpServers key={`${sessionRef.engineId}/${projectId}`} engineId={sessionRef.engineId} projectId={projectId} />;
}

function McpServers({ engineId, projectId }: { engineId: string; projectId: string }) {
  const t = useText();
  const texts = useTexts();
  const app = useApp();
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  const connected = engine?.isConnected === true;
  const can = (method: AnyRpcMethod) => connected && canCall(engineId, method.name);
  const model = useMemo(() => new ProjectMcpModel(app.dispatcher, engineId, projectId, mcpRestart(app.client, engineId, projectId)), [app, engineId, projectId]);
  const view = useStateValue(model.view);
  const restart = useStateValue(model.restart);
  const [editor, setEditor] = useState<McpEditorRequest | null>(null);
  const [confirming, setConfirming] = useState<McpServer | null>(null);

  // Read when the tab opens and again whenever the engine comes back (KoeWire has no event for MCP).
  useEffect(() => {
    if (connected) void model.load();
  }, [model, connected]);

  const say = (found: McpProblem) => mcpProblemText(t, (problem) => problemText(texts, problem), found);
  const config = view.config;
  const servers = config?.servers ?? [];
  const masked = servers.some((server) => isMasked(server.definition));
  const readOnly = engine?.state.role === "device" || !canCall(engineId, RpcMethods.McpConfigSave.name) || masked;
  const writable = (method: AnyRpcMethod) => !readOnly && can(method) && !view.working;
  const running = restartable(engine?.state.sessions.values() ?? [], projectId);

  const openEditor = (draft: McpDraft) => setEditor({ draft, focusKey: null });
  const customize = (server: McpServer) =>
    void model.customize(server).then((problem) => {
      if (problem === null) openEditor(McpDraft.of(server, "local"));
    });

  const groups = mcpGroups(servers, view.userNames);
  const scope = config === null ? null : projectScopeText(t, texts.language, config.folders);
  const row = (server: McpServer) => (
    <ServerRow
      key={server.name}
      server={server}
      userNames={view.userNames}
      tools={view.tools.get(server.name)}
      expanded={view.expanded.has(server.name)}
      canToggle={writable(RpcMethods.McpConfigSetEnabled)}
      canDenyTools={writable(RpcMethods.McpConfigSetToolDenied)}
      writable={writable}
      canListTools={can(RpcMethods.McpConfigListTools)}
      say={say}
      onToggle={(enabled) => void model.setEnabled(server, enabled)}
      onCustomize={() => customize(server)}
      onEdit={(request) => setEditor(request)}
      onSaveToProject={() => void model.saveToProject(server)}
      onRemove={() => setConfirming(server)}
      onTools={() => model.toggleTools(server.name)}
      onRefreshTools={() => void model.listTools(server.name, true)}
      onDenyTool={(tool, denied) => void model.setToolDenied(server, tool, denied)}
    />
  );
  // The repository's «Añadir servidor»: each one creates in its own group, there is no scope to pick.
  const add = readOnly ? null : (
    <Button
      variant="link"
      size="sm"
      icon="plus"
      className="koe-mcp-add"
      data-scope="project"
      title={t("mcp_add_project")}
      disabled={!writable(RpcMethods.McpConfigSave)}
      onClick={() => openEditor(McpDraft.empty("project"))}
    >
      {t("mcp_add_server")}
    </Button>
  );

  return (
    <div className="koe-mcp-tab" data-project={projectId} data-offline={connected ? undefined : "true"} aria-busy={view.working}>
      <ScreenHeader
        icon="puzzlepiece.extension"
        title={t("mcp_servers_title")}
        subtitle={t("mcp_project_subtitle")}
        guidePage={MCP_GUIDE_PAGE}
        actions={
          <>
            {view.working && <Spinner />}
            {!readOnly && config !== null && (
              <Button variant="primary" size="sm" icon="plus" className="koe-mcp-add" data-scope="engine" title={t("mcp_add_engine")} disabled={!writable(RpcMethods.McpConfigSave)} onClick={() => openEditor(McpDraft.empty("engine"))}>
                {t("mcp_add_server")}
              </Button>
            )}
          </>
        }
      />
      {scope !== null && <p className="koe-mcp-explanation">{scope}</p>}
      {readOnly && config !== null && (
        <Notice tone="info" role="note" className="koe-mcp-read-only">
          {t("mcp_read_only")}
        </Notice>
      )}
      {restart.pending && (running.length > 0 || restart.skipped.length > 0) && (
        <RestartBanner
          running={running}
          skipped={restart.skipped}
          restarting={restart.restarting}
          canRestart={can(RpcMethods.SessionClose) && can(RpcMethods.SessionStart)}
          onRestart={() => void model.restartSessions(running)}
          onLater={() => model.dismissRestart()}
        />
      )}
      {view.problem !== null && <McpProblemNotice text={say(view.problem)} onClose={() => model.dismissProblem()} />}
      {config !== null ? (
        <>
          <McpSection scope="engine" title={t("mcp_section_engine")} info={t("mcp_project_footer")}>
            <GroupRows servers={groups.own} customized={[]} row={row} />
          </McpSection>
          <McpSection scope="project" title={t("mcp_section_repository")} info={t("mcp_section_repository_info")} trailing={add}>
            <GroupRows servers={groups.project} customized={groups.customizedProject} row={row} />
          </McpSection>
          <McpSection
            scope="user"
            title={t("mcp_section_user_all_projects")}
            trailing={
              <Button variant="link" size="sm" className="koe-mcp-edit-user" onClick={() => app.navigate({ kind: "settings", category: "mcp", engineId })}>
                {t("mcp_edit_user_servers")}
              </Button>
            }
          >
            <GroupRows servers={groups.user} customized={groups.customizedUser} row={row} />
          </McpSection>
        </>
      ) : (
        !view.loaded && (
          <p className="koe-mcp-loading" role="status">
            <Spinner />
            {t("mcp_loading")}
          </p>
        )
      )}
      <McpSection scope="built_in" title={t("mcp_section_built_in")}>
        <BuiltInServerRow />
      </McpSection>
      {editor !== null && (
        <McpEditor
          initial={editor.draft}
          focusKey={editor.focusKey}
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
          message={t(confirming.overrides ? "mcp_revert_confirm" : "mcp_remove_confirm", confirming.name)}
          action={t(confirming.overrides ? "mcp_revert_to_global" : "mcp_remove")}
          onCancel={() => setConfirming(null)}
          onConfirm={() => {
            const server = confirming;
            setConfirming(null);
            void model.revertOrRemove(server);
          }}
        />
      )}
    </div>
  );
}

/** One group of servers (the Mac's `section`): its subheadline with its «i» if it has one, what it offers at the end, and its rows. */
function McpSection({ scope, title, info, trailing, children }: { scope: string; title: string; info?: string | undefined; trailing?: ReactNode; children: ReactNode }) {
  return (
    <section className="koe-mcp-section" data-scope={scope} aria-label={title}>
      <div className="koe-mcp-section-header">
        <div className="koe-mcp-section-title">
          <h3>{title}</h3>
          {info !== undefined && <McpInfoButton text={info} />}
        </div>
        {trailing}
      </div>
      <ul className="koe-mcp-list">{children}</ul>
    </section>
  );
}

/** A group's servers, then the ones a local copy replaces here, dimmed; «Ninguno» when there is neither. */
function GroupRows({ servers, customized, row }: { servers: readonly McpServer[]; customized: readonly string[]; row: (server: McpServer) => ReactNode }) {
  const t = useText();
  if (servers.length === 0 && customized.length === 0) return <li className="koe-mcp-server koe-mcp-none">{t("mcp_section_empty")}</li>;
  return (
    <>
      {servers.map(row)}
      {customized.map((name) => (
        <li key={name} className="koe-mcp-server koe-mcp-customized" data-server={name} data-customized="true">
          <div className="koe-mcp-server-line">
            <span className="koe-mcp-transport" aria-hidden="true">
              <Icon name="arrow.uturn.up" />
            </span>
            <div className="koe-mcp-server-text">
              <span className="koe-mcp-name">{name}</span>
              <span className="koe-mcp-customized-note">{t("mcp_customized_here")}</span>
            </div>
          </div>
        </li>
      ))}
    </>
  );
}

interface RowProps {
  server: McpServer;
  userNames: ReadonlySet<string> | null;
  tools: McpToolsView | undefined;
  expanded: boolean;
  canToggle: boolean;
  canDenyTools: boolean;
  canListTools: boolean;
  writable: (method: AnyRpcMethod) => boolean;
  say: (problem: McpProblem) => string;
  onToggle: (enabled: boolean) => void;
  onCustomize: () => void;
  onEdit: (request: McpEditorRequest) => void;
  onSaveToProject: () => void;
  onRemove: () => void;
  onTools: () => void;
  onRefreshTools: () => void;
  onDenyTool: (tool: string, denied: boolean) => void;
}

/**
 * One server: transport, name, origin, folders that differ, the line it runs, where a local one is kept, its note,
 * a value it lacks, the agents that skip it, its switch and its menu.
 */
function ServerRow(props: RowProps) {
  const { server, expanded, writable } = props;
  const t = useText();
  const { language } = useTexts();
  const note = noteKey(server, props.userNames);
  const actions = actionsOf(server);
  const edit = editorOn(server);
  const skipping = agentsSkippingText(t, language, server);
  const differing = server.differingFolders ?? [];
  const customizable = actions.customize && writable(RpcMethods.McpConfigCustomize);
  const editable = edit !== null && writable(RpcMethods.McpConfigSave);
  const savable = actions.saveToProject && writable(RpcMethods.McpConfigSaveToProject);
  const revertible = actions.revert && writable(RpcMethods.McpConfigRevert);
  const removable = actions.remove !== null && writable(RpcMethods.McpConfigRemove);
  // A global server's switch turns it off here only.
  const enabledHelp = server.origin === "user" ? "mcp_user_enabled_help" : "mcp_enabled_help";
  return (
    <li className="koe-mcp-server" data-server={server.name} data-enabled={server.enabled ? "true" : "false"}>
      <ServerLine
        type={server.definition.type}
        controls={
          <>
            <Switch className="koe-mcp-switch" aria-label={t(enabledHelp)} title={t(enabledHelp)} checked={server.enabled} disabled={!props.canToggle || server.disabledByUser === true} onChange={props.onToggle} />
            <ServerActions>
              {savable && <MenuItem label={t("mcp_save_to_project")} icon="square.and.arrow.down" onSelect={props.onSaveToProject} />}
              {customizable && <MenuItem label={t("mcp_customize")} icon="slider.horizontal.3" onSelect={props.onCustomize} />}
              {editable && <MenuItem label={t("edit")} icon="pencil" onSelect={() => props.onEdit({ ...edit, focusKey: null })} />}
              {revertible && <MenuItem label={t("mcp_revert_to_global")} icon="arrow.uturn.backward" onSelect={props.onRemove} />}
              {removable && <MenuItem label={t("mcp_remove")} icon="trash" destructive onSelect={props.onRemove} />}
              {(savable || customizable || editable || revertible || removable) && <MenuSeparator />}
              <MenuItem label={t(expanded ? "mcp_hide_tools" : "mcp_show_tools")} icon="list.bullet" onSelect={props.onTools} />
            </ServerActions>
          </>
        }
      >
        <div className="koe-mcp-server-title">
          <span className="koe-mcp-name">{server.name}</span>
          <span className="koe-mcp-type">{t(transportKey(server.definition.type))}</span>
          {differing.length > 0 && (
            <span className="koe-mcp-differs" role="img" aria-label={t("mcp_differs_in", differing.join(", "))} title={t("mcp_differs_in", differing.join(", "))}>
              <Icon name="exclamationmark.triangle" />
            </span>
          )}
        </div>
        <ServerSummary server={server} />
        {server.disabledByUser && <p className="koe-mcp-note">{t("mcp_global_off")}</p>}
        {inClaudeCodeConfig(server) && <p className="koe-mcp-note koe-mcp-local-note">{t("mcp_local_in_claude_config")}</p>}
        {note !== null && (
          <p className="koe-mcp-note" data-warning={noteIsWarning(server) ? "true" : undefined}>
            {t(note)}
          </p>
        )}
        {(server.missingValues?.length ?? 0) > 0 &&
          (editable ? (
            <Button variant="link" size="sm" icon="exclamationmark.circle" className="koe-mcp-missing" onClick={() => props.onEdit(edit!)}>
              {t("mcp_missing_value")}
            </Button>
          ) : (
            <p className="koe-mcp-note koe-mcp-missing" data-warning="true">
              {t("mcp_missing_value")}
            </p>
          ))}
        {skipping !== null && <p className="koe-mcp-note koe-mcp-skipping">{skipping}</p>}
      </ServerLine>
      {expanded && <ToolsList server={server} tools={props.tools} canDeny={props.canDenyTools} canList={props.canListTools} say={props.say} onRefresh={props.onRefreshTools} onDeny={props.onDenyTool} />}
    </li>
  );
}

/** The server's tools, listed on demand, each with its allow switch; or why they could not be listed. */
function ToolsList(props: { server: McpServer; tools: McpToolsView | undefined; canDeny: boolean; canList: boolean; say: (problem: McpProblem) => string; onRefresh: () => void; onDeny: (tool: string, denied: boolean) => void }) {
  const { server, tools, canDeny, canList } = props;
  const t = useText();
  const denied = new Set(server.deniedTools ?? []);
  const refresh = (
    <Button variant="link" size="sm" icon="arrow.clockwise" className="koe-mcp-tools-refresh" disabled={!canList || tools?.loading === true} onClick={props.onRefresh}>
      {t("mcp_tools_refresh")}
    </Button>
  );
  let content;
  if (tools === undefined || (tools.loading && tools.result === undefined)) {
    content = (
      <p className="koe-mcp-tools-state koe-mcp-loading" role="status">
        <Spinner />
        {t("mcp_tools_loading")}
      </p>
    );
  } else if (tools.result === undefined) {
    content = (
      <>
        <p className="koe-mcp-tools-state">{t("mcp_tools_failed", tools.problem === undefined ? "" : props.say(tools.problem))}</p>
        {refresh}
      </>
    );
  } else {
    const { status, message } = tools.result;
    const key = toolsStatusKey(status);
    const list = tools.result.tools ?? [];
    content =
      key !== null ? (
        <>
          <p className="koe-mcp-tools-state" data-status={status}>
            {key === "mcp_tools_failed" ? t(key, message ?? "") : t(key)}
          </p>
          {status !== "needs_auth" && status !== "not_listable" && refresh}
        </>
      ) : (
        <>
          {list.length === 0 && <p className="koe-mcp-tools-state">{t("mcp_tools_empty")}</p>}
          <ul className="koe-mcp-tool-list">
            {list.map((tool) => {
              const isDenied = denied.has(tool.name) || tool.denied === true;
              return (
                <li key={tool.name} className="koe-mcp-tool" data-denied={isDenied ? "true" : undefined}>
                  <span className="koe-mcp-tool-text">
                    <code className="koe-mcp-tool-name">{tool.name}</code>
                    {tool.description !== undefined && tool.description !== "" && (
                      <span className="koe-mcp-tool-description" title={tool.description}>
                        {tool.description}
                      </span>
                    )}
                  </span>
                  <Switch className="koe-mcp-switch" aria-label={tool.name} title={t("mcp_tools_allowed_help")} checked={!isDenied} disabled={!canDeny} onChange={(allowed) => props.onDeny(tool.name, !allowed)} />
                </li>
              );
            })}
          </ul>
          {refresh}
        </>
      );
  }
  return (
    <div className="koe-mcp-tools" aria-busy={tools?.loading === true}>
      {content}
    </div>
  );
}

