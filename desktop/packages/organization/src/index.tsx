/*
 * @koe/organization: how each engine's work is organized in the desktop app. Plans and their chips,
 * the project's tasks, context, knowledge and header, the MCP servers, and the Appearance settings. Everything
 * goes over KoeWire to each session's engine; the lists are held lists of the engine's state.
 */
import { type Feature, slot } from "@koe/shell";
import { RpcMethods } from "@koecode/koewire";
import { KnowledgeList, KnowledgeScopeRef, knowledgeLists } from "./knowledge/KnowledgeList";
import { ENGINE_POWER, type EnginePower, enginePowers } from "./plans/EnginePower";
import { PlanDetail, type PlanRef, planDetails } from "./plans/PlanDetail";
import { PlanList, type PlanScopeRef, planLists, planScope } from "./plans/PlanList";
import { PLAN_TARGET_ID, type PlanTargetData, planTarget } from "./plans/planTarget";
import { MAX_PLAN_CHIPS, PlanChips, chipTint, planChips } from "./plans/PlanChips";
import { ProjectBarName } from "./project/ProjectBarName";
import { followPlanBadge, sessionPlanBadge } from "./plans/planBadge";
import { PlanTab } from "./plans/PlanTab";
import { type PlanCalls, PlanTabModel, type PlanView, planSelection } from "./plans/PlanTabModel";
import { COLUMN_TITLES, TASK_COLUMNS, TaskBoard, TaskColumn } from "./tasks/TaskBoard";
import { AreaFilter, sameArea } from "./tasks/AreaFilter";
import { TaskList, TaskScopeRef, taskLists } from "./tasks/TaskList";
import { type TaskCalls, type TaskTexts, TasksModel } from "./tasks/TasksModel";
import { TasksTab } from "./tasks/TasksTab";
import { ContextPane, ContextTab } from "./context/ContextTab";
import { KnowledgeTab, followKnowledgeTab, knowledgeTabAvailable } from "./knowledge/KnowledgeTab";
import { McpTab } from "./mcp/McpTab";
import { USER_MCP_SECTION_ID, UserMcpSection } from "./mcp/UserMcpSection";
import { APPEARANCE_SECTION_ID, AppearanceSection } from "./appearance/AppearanceSection";
import { applyStoredTheme } from "./appearance/Appearance";
import { followTasksBadge, sessionTasksBadge, tasksBadgeOf, tasksBadgeTint } from "./tasks/tasksBadge";

export { KnowledgeList, KnowledgeScopeRef, knowledgeLists, PlanList, type PlanScopeRef, planLists, planScope, TaskList, TaskScopeRef, sameArea, taskLists };
export { AreaFilter, COLUMN_TITLES, TASK_COLUMNS, TaskBoard, TaskColumn, type TaskCalls, type TaskTexts, TasksModel, TasksTab };
export { ENGINE_POWER, type EnginePower, enginePowers, PlanDetail, type PlanRef, planDetails, PlanTab, type PlanCalls, PlanTabModel, type PlanView, planSelection };
export * as PlanFacts from "./plans/PlanFacts";
export { PLAN_TARGET_ID, type PlanTargetData, planTarget };
export { MAX_PLAN_CHIPS, PlanChips, chipTint, planChips };
export { openPlanTab, projectSessionRef } from "./plans/planNavigation";
export { Markdown, parseMarkdown } from "./common/Markdown";
export { HeldListLoader, type ListCalls, type ListClient } from "./common/HeldListLoader";
export { problemText } from "./common/problems";
export { areaColor } from "./tasks/areaColor";
export { ContextPane, ContextTab };
export * as ProjectFacts from "./project/ProjectFacts";
export { type EventClient, type KnowledgeCalls, KnowledgeEntryModel, KnowledgeModel } from "./knowledge/KnowledgeModel";
export * as KnowledgeFacts from "./knowledge/KnowledgeFacts";
export * as KnowledgeDraft from "./knowledge/KnowledgeDraft";
export { KnowledgeBrowser, type KnowledgePinned, NARROW_KNOWLEDGE_PX } from "./knowledge/KnowledgeBrowser";
export { KnowledgeTab, knowledgeTabAvailable };
export { followTasksBadge, sessionTasksBadge, tasksBadgeOf, tasksBadgeTint };
export { McpTab };
export { type McpCalls, type McpRestartState, type McpToolsView, type McpView, ProjectMcpModel, USER_SERVERS_RESTART, UserMcpModel, type UserMcpView, mcpRestart } from "./mcp/McpModel";
export { USER_MCP_SECTION_ID, UserMcpSection };
export { APPEARANCE_SECTION_ID, AppearanceSection };
export { APP_THEMES, type AppTheme, DEFAULT_THEME, THEME_KEY, WindowTheme, applyTheme, colorSchemeOf, themeOf } from "./appearance/Appearance";
export * as McpFacts from "./mcp/McpFacts";
export { McpEditor } from "./mcp/McpEditor";

/** The feature of the organization: one line in `app/src/features.ts`. */
export const organizationFeature: Feature = {
  id: "organization",
  heldLists: [planLists, planDetails, enginePowers, taskLists, knowledgeLists],
  // The project's badge and name, then the plans' chips, before the processes (the Mac's
  // `ProjectBarView` order).
  slots: [
    slot("session.projectBar", { id: "project", order: 0, render: ({ engineId, projectId }) => <ProjectBarName engineId={engineId} projectId={projectId} /> }),
    slot("session.projectBar", { id: "plans", order: 10, render: ({ engineId, projectId }) => <PlanChips engineId={engineId} projectId={projectId} /> }),
  ],
  // The destination «plan»: where a click on an engine's alert about a plan goes.
  notificationTargets: [planTarget],
  // Global MCP definitions belong to the selected engine.
  settingsSections: [
    { id: APPEARANCE_SECTION_ID, category: "general", order: 10, title: "appearance", icon: "paintbrush", scope: "app", render: () => <AppearanceSection /> },
    {
      id: USER_MCP_SECTION_ID,
      category: "mcp",
      order: 20,
      title: "mcp_servers_title",
      scope: "engine",
      render: ({ engineId }) => (engineId === undefined ? null : <UserMcpSection engineId={engineId} />),
    },
  ],
  start: (app) => {
    // The theme kept in the app's data, applied at launch.
    applyStoredTheme(app.store("organization"));
    return followKnowledgeTab(app.canCall, app.client.state);
  },
  tabs: [
    // A view of the project; plans are created by asking an agent. Its badge: the stops that wait for the person.
    {
      id: "plan",
      icon: "point.3.connected.trianglepath.dotted",
      title: "project_tab_plan",
      projectTab: true,
      available: ({ ref, canCall }) => canCall(ref.engineId, RpcMethods.PlanList.name),
      follow: followPlanBadge,
      badge: ({ ref, app }) => sessionPlanBadge(app.client.state.value, ref),
      render: ({ ref }) => <PlanTab sessionRef={ref} />,
    },
    // The board of the session's project; hidden without one, as the Mac's `hiddenTabs` (the shell's rule).
    // Its badge: the pending tasks it shows, coloured by the highest priority.
    {
      id: "tasks",
      icon: "checklist",
      title: "tasks",
      projectTab: false,
      available: ({ ref, canCall }) => canCall(ref.engineId, RpcMethods.TaskList.name),
      follow: followTasksBadge,
      badge: ({ ref, app }) => sessionTasksBadge(app.client.state.value, ref),
      render: ({ ref }) => <TasksTab sessionRef={ref} />,
    },
    // A view of the project; its header, its context and its knowledge.
    {
      id: "context",
      icon: "text.book.closed",
      title: "project_tab_context",
      projectTab: true,
      available: ({ ref, canCall }) => canCall(ref.engineId, RpcMethods.ProjectSetContext.name) || canCall(ref.engineId, RpcMethods.KnowledgeList.name),
      render: ({ ref }) => <ContextTab sessionRef={ref} />,
    },
    // Only on Koe's session; the global knowledge of its engine.
    {
      id: "knowledge",
      icon: "books.vertical",
      title: "knowledge_tab",
      projectTab: false,
      available: knowledgeTabAvailable,
      render: ({ ref }) => <KnowledgeTab sessionRef={ref} />,
    },
    // A view of the project; the servers its sessions get. Read only where `canCall` refuses the writes.
    {
      id: "mcp",
      icon: "puzzlepiece.extension",
      title: "project_tab_mcp",
      projectTab: true,
      available: ({ ref, canCall }) => canCall(ref.engineId, RpcMethods.McpConfigGet.name),
      render: ({ ref }) => <McpTab sessionRef={ref} />,
    },
  ],
};
