/*
 * «Agente del proyecto» of a project's menu (the Mac's `ProjectAgentMenu`): the agent its new sessions and its plans'
 * agents run, or none of its own, which is the engine's default, and, with one, its model. Each choice is sent at once
 * (`project.update`) and shows with the project's `project.upsert`; the sessions there are do not change. A dialog and
 * not a submenu: what it lists is the engine's to say, and is loaded when it opens.
 */
import { Dialog, Select, modelName, useApp, useEngine } from "@koe/shell";
import type { EngineId } from "@koe/koewire-client";
import { useText } from "@koe/texts";
import { type Project, type ProjectUpdateParams, RpcMethods } from "@koecode/koewire";
import { useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { agentLabel, modelLabel, useEngineAgents } from "./AgentPicker";
import { Field } from "./Field";
import { projectAgentMenu } from "./agentForm";

/** The select's value for «no agent (or model) of its own», which `project.update` takes as an empty one. */
const NONE = "";

export function ProjectAgentDialog({ engineId, project, onClose }: { engineId: EngineId; project: Project; onClose(): void }) {
  const t = useText();
  const app = useApp();
  const problemText = useActionProblemText();
  const { options, settings, startingIn, loading } = useEngineAgents(useEngine(engineId));
  const [problem, setProblem] = useState<string | null>(null);
  const menu = projectAgentMenu(options, settings, startingIn(), project.agent);

  const update = (change: Pick<ProjectUpdateParams, "agent" | "model">) => {
    setProblem(null);
    void app.dispatcher.request(engineId, RpcMethods.ProjectUpdate, { projectId: project.id, ...change }).then((result) => setProblem(problemText(result)));
  };

  return (
    <Dialog open className="koe-project-agent" title={t("project_agent")} aria-busy={loading} cancel={{ onAction: onClose, buttonless: true }} primary={{ label: t("close"), onAction: onClose }}>
      <div className="koe-new-session-form">
        <Field label={t("agent")}>
          <Select
            data-field="project-agent"
            className="koe-agent-select"
            value={project.agent ?? NONE}
            // One the engine no longer lists is named by its id.
            placeholder={project.agent ?? ""}
            disabled={loading}
            icon={menu.agents.find((agent) => agent.id === project.agent)?.icon}
            options={[
              { value: NONE, label: menu.byDefault === undefined ? t("model_default") : t("model_default_named", menu.byDefault.name) },
              ...menu.agents.map((agent) => ({ value: agent.id, label: agentLabel(agent, t), icon: agent.icon })),
            ]}
            onChange={(agent) => {
              // Another agent, or none, takes the model with it: the engine removes it.
              if (agent !== (project.agent ?? NONE)) update({ agent });
            }}
          />
        </Field>
        {menu.models.length > 0 && (
          <Field label={t("usage_model")}>
            <Select
              data-field="project-model"
              className="koe-agent-select"
              value={project.model ?? NONE}
              placeholder={modelName(options.find((agent) => agent.id === project.agent)?.models, project.model ?? "")}
              options={menu.models.map((choice) => ({ value: choice.value ?? NONE, label: modelLabel(choice, t) }))}
              onChange={(model) => {
                if (model !== (project.model ?? NONE)) update({ model });
              }}
            />
          </Field>
        )}
        <p className="koe-form-note koe-agent-fields-note">{t("project_agent_note")}</p>
        {problem !== null && (
          <p className="koe-form-error" role="alert">
            {problem}
          </p>
        )}
      </div>
    </Dialog>
  );
}
