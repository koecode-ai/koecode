import { Dialog, FormGroup, FormRow, Notice, Spinner, TextArea } from "@koe/shell";
import { useText } from "@koe/texts";
import type { McpServer } from "@koecode/koewire";
import { useState } from "react";
import { McpEditor } from "./McpEditor";
import { McpDraft, type McpProblem, summaryOf } from "./McpFacts";
import type { UserMcpModel } from "./McpModel";

export function McpImport({
  model,
  say,
  cancel,
}: {
  model: UserMcpModel;
  say: (problem: McpProblem) => string;
  cancel: () => void;
}) {
  const t = useText();
  const [text, setText] = useState("");
  const [servers, setServers] = useState<readonly McpServer[]>([]);
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  const [selected, choose] = useState<McpDraft | null>(null);
  const [added, setAdded] = useState<ReadonlySet<string>>(new Set());
  const review = (server: McpServer) => choose({ ...McpDraft.of(server, "user"), originalName: null });
  const preview = async () => {
    setWorking(true);
    const result = await model.parse(text.trim());
    setWorking(false);
    if (result.problem) setError(say(result.problem));
    else if (result.servers.length === 1) review(result.servers[0]!);
    else setServers(result.servers);
  };

  if (selected)
    return (
      <McpEditor
        initial={selected}
        model={model}
        say={say}
        onCancel={() => servers.length ? choose(null) : cancel()}
        onSave={async (draft) => {
          const problem = await model.save(draft);
          if (problem) {
            model.dismissProblem();
            return say(problem);
          }
          if (servers.length) {
            setAdded(previous => new Set(previous).add(selected.name));
            choose(null);
          } else cancel();
          return null;
        }}
      />
    );

  if (servers.length)
    return (
      <Dialog open title={t("mcp_import_title")} width={560} cancel={{ onAction: cancel }}>
        <div className="koe-mcp-editor-body" data-mcp-choices="">
          {t("mcp_import_choose")}
          <FormGroup>
            {servers.map((server) => (
              <FormRow
                key={server.name}
                label={server.name}
                detail={<span className="koe-mcp-address">{summaryOf(server.definition)}</span>}
                {...(added.has(server.name) ? { value: t("mcp_import_added") } : { onNavigate: () => review(server) })}
              />
            ))}
          </FormGroup>
        </div>
      </Dialog>
    );

  return (
    <Dialog
      open
      title={t("mcp_import_title")}
      width={560}
      cancel={{ onAction: cancel }}
      primary={{ label: t("mcp_import_next"), disabled: working || !text.trim(), onAction: () => void preview() }}
    >
      <div className="koe-mcp-editor-body">
        <label className="koe-mcp-field">
          {t("mcp_import_text")}
          <TextArea
            rows={6}
            className="koe-mcp-mono"
            data-mcp-paste=""
            value={text}
            placeholder={t("mcp_import_example")}
            spellCheck={false}
            autoComplete="off"
            disabled={working}
            onChange={(value) => {
              setError("");
              setText(value);
            }}
          />
        </label>
        {working && <Spinner />}
        {error && (
          <Notice role="alert" tone="error">
            {error}
          </Notice>
        )}
      </div>
    </Dialog>
  );
}
