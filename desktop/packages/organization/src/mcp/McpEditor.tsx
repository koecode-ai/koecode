import { Button, Dialog, IconButton, Notice, Select, Spinner, TextArea, TextField } from "@koe/shell";
import { useText } from "@koe/texts";
import { type RefObject, useEffect, useRef, useState } from "react";
import type { UserMcpModel } from "./McpModel";
import { MASKED_VALUE, McpDraft, type McpProblem, type McpPair, destinationKey, rowId, summaryOf } from "./McpFacts";

// Mirrors the engine's destination boundary for the pre-save warning.
function host(address: string) {
  try {
    return new URL(address).host;
  } catch {
    return address;
  }
}

/** Both scopes share the sheet and credentials. Project entries retain explicit transport and argument controls. */
const MCP_EDITOR_WIDTH = 560;

export function McpEditor(props: {
  initial: McpDraft;
  model?: UserMcpModel;
  say?: (problem: McpProblem) => string;
  onRemove?: () => void;
  focusKey?: string | null;
  onCancel: () => void;
  onSave: (draft: McpDraft) => Promise<string | null>;
}) {
  const { initial, onCancel, onSave } = props;
  const focused = useRef<HTMLInputElement>(null);
  const t = useText();
  const [draft, setDraft] = useState(initial);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const change = (patch: Partial<McpDraft>) => setDraft((current) => ({ ...current, ...patch }));
  const user = props.model !== undefined;
  const fresh = user && initial.originalName === null;
  const original = summaryOf(McpDraft.definition(initial));
  const [line, setLine] = useState(original);
  const [checked, setChecked] = useState(original);
  const [parseError, setParseError] = useState("");
  const model = props.model;
  const report = useRef(props.say);
  report.current = props.say;

  // Keep the command unmodified while typing. The engine is the only tokenizer.
  useEffect(() => {
    if (!model || line === checked) return;
    let active = true;
    const timer = setTimeout(async () => {
      const result = await model.parse(line);
      if (!active) return;
      const server = result.servers?.length === 1 ? result.servers[0] : undefined;
      const def = server?.definition;
      if (!server || !def || def.env?.size || def.headers?.size) {
        setParseError(result.problem && report.current ? report.current(result.problem) : t("mcp_one_command"));
      } else {
        const next = McpDraft.of(server, "user");
        const type = initial.type !== "stdio" && next.type !== "stdio" ? initial.type : next.type;
        setDraft((current) => {
          const changed = current.type !== type || (type === "stdio" ? current.command !== next.command : host(current.url) !== host(next.url));
          const clear = (rows: readonly McpPair[]) => (changed ? rows.map((row) => ({ ...row, value: "" })) : rows);
          return { ...current, type, command: next.command, args: next.args, url: next.url, env: clear(current.env), headers: clear(current.headers) };
        });
        setParseError("");
      }
      setChecked(line);
    }, 250);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [model, line, checked, initial, t]);

  const invalid = McpDraft.problemKey(draft);
  const destinationChanged =
    user && (initial.type !== draft.type || (draft.type === "stdio" ? initial.command !== draft.command : host(initial.url) !== host(draft.url)));
  const rows = draft.type === "stdio" ? draft.env : draft.headers;
  const needsKeys = destinationChanged && rows.some((r) => r.key && (!r.value || r.value === MASKED_VALUE));
  const literal = draft.scope === "project" ? McpDraft.literalSecretKeys(draft) : [];
  const title = user
    ? fresh
      ? t("mcp_import_named", initial.name)
      : initial.name
    : t(initial.originalName === null ? "mcp_editor_new_title" : "mcp_editor_edit_title");

  const commit = () => {
    if (invalid !== null || saving || needsKeys || checked !== line || parseError) return;
    setSaving(true);
    setError(null);
    void onSave(draft).then((problem) => {
      setSaving(false);
      if (problem !== null) setError(problem);
    });
  };

  const failed = error !== null && invalid === null;
  return (
    <Dialog
      open
      title={title}
      width={MCP_EDITOR_WIDTH}
      className="koe-mcp-editor"
      primary={{
        label: t(fresh ? "mcp_import_add" : "save"),
        onAction: commit,
        disabled: invalid !== null || saving || needsKeys || checked !== line || !!parseError,
      }}
      cancel={{ onAction: onCancel }}
      initialFocus={focused}
      footerStart={
        invalid !== null || error !== null ? (
          <p className="koe-mcp-editor-error" role={failed ? "alert" : undefined} data-error={failed ? "true" : undefined}>
            {invalid !== null ? t(invalid) : error}
          </p>
        ) : saving ? (
          <Spinner />
        ) : props.onRemove ? (
          <Button className="koe-mcp-delete" variant="plain" onClick={props.onRemove}>
            {t("delete")}
          </Button>
        ) : undefined
      }
    >
      <div className="koe-mcp-editor-body">
        {fresh && <span>{t("mcp_import_review")}</span>}
        <div className={user ? "koe-mcp-card" : undefined}>
          <label className="koe-mcp-field">
            <span>{t("mcp_field_name")}</span>
            <TextField value={draft.name} autoComplete="off" spellCheck={false} onChange={(name) => change({ name })} />
          </label>
          {user && (
            <label className="koe-mcp-field">
              <span>{t(draft.type === "stdio" ? "mcp_field_command" : "mcp_address")}</span>
              <TextArea
                rows={3}
                data-mcp-line=""
                value={line}
                className="koe-mcp-mono"
                autoComplete="off"
                spellCheck={false}
                onChange={(value) => {
                  setLine(value);
                  setError(null);

                  if (value === original) {
                    change({
                      type: initial.type,
                      command: initial.command,
                      args: initial.args,
                      url: initial.url,
                      ...(destinationChanged ? { env: initial.env, headers: initial.headers } : {}),
                    });
                    setChecked(original);
                    setParseError("");
                  }
                }}
              />
            </label>
          )}
        </div>
        {parseError && (
          <Notice role="alert" tone="error">
            {parseError}
          </Notice>
        )}
        {needsKeys && (
          <Notice role="note" tone="warning">
            {t("mcp_change_keys")}
          </Notice>
        )}
        {!user && (
          <>
            <label className="koe-mcp-field">
              <span>{t("mcp_field_type")}</span>
              <Select<McpDraft["type"]>
                value={draft.type}
                options={[
                  { value: "stdio", label: t("mcp_type_stdio") },
                  { value: "http", label: t("mcp_type_http") },
                  { value: "sse", label: t("mcp_type_sse") },
                ]}
                onChange={(type) => change({ type })}
              />
            </label>
            <p className="koe-mcp-editor-note">{t(destinationKey(draft.scope))}</p>
          </>
        )}
        {draft.type === "stdio" ? (
          <>
            {!user && (
              <>
                <label className="koe-mcp-field">
                  <span>{t("mcp_field_command")}</span>
                  <TextField
                    className="koe-mcp-mono"
                    value={draft.command}
                    placeholder={t("mcp_command_placeholder")}
                    autoComplete="off"
                    spellCheck={false}
                    onChange={(command) => change({ command })}
                  />
                </label>
                <fieldset className="koe-mcp-rows" aria-label={t("mcp_field_args")}>
                  <legend>{t("mcp_field_args")}</legend>
                  {draft.args.map((arg, index) => (
                    <div key={arg.id} className="koe-mcp-row-edit">
                      <TextField
                        className="koe-mcp-mono"
                        aria-label={`${t("mcp_field_args")} ${index + 1}`}
                        value={arg.value}
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(value) => change({ args: draft.args.map((a) => (a.id === arg.id ? { ...a, value } : a)) })}
                      />
                      <RemoveRow onClick={() => change({ args: draft.args.filter((a) => a.id !== arg.id) })} />
                    </div>
                  ))}
                  <AddRow label={t("mcp_add_argument")} onClick={() => change({ args: [...draft.args, { id: rowId(), value: "" }] })} />
                </fieldset>
              </>
            )}
            <PairRows
              title={t(user ? "mcp_variables" : "mcp_field_env")}
              add={t("mcp_add_variable")}
              rows={draft.env}
              focusKey={props.focusKey ?? null}
              focused={focused}
              onChange={(env) => change({ env })}
            />
          </>
        ) : (
          <>
            {!user && (
              <label className="koe-mcp-field">
                <span>{t("mcp_field_url")}</span>
                <TextField
                  type="url"
                  className="koe-mcp-mono"
                  value={draft.url}
                  placeholder={t("mcp_url_placeholder")}
                  autoComplete="off"
                  spellCheck={false}
                  onChange={(url) => change({ url })}
                />
              </label>
            )}
            <PairRows
              title={t("mcp_field_headers")}
              add={t("mcp_add_header")}
              rows={draft.headers}
              focusKey={props.focusKey ?? null}
              focused={focused}
              onChange={(headers) => change({ headers })}
            />
          </>
        )}
        {literal.length > 0 && (
          <Notice tone="warning" icon="exclamationmark.triangle.fill" role="note" className="koe-mcp-literal">
            {t("mcp_literal_secrets_warning", literal.join(", "))}
          </Notice>
        )}
      </div>
    </Dialog>
  );
}

/**
 * `env` or `headers`: the key in clear, the value hidden (`••••`) until its eye button shows it. The value of
 * `focusKey`'s row is `focused`, which the dialog gives the focus when it opens.
 */
function PairRows(props: {
  title: string;
  add: string;
  rows: readonly McpPair[];
  focusKey: string | null;
  focused: RefObject<HTMLInputElement | null>;
  onChange: (rows: McpPair[]) => void;
}) {
  const { title, add, rows, onChange } = props;
  const focusRow = props.focusKey === null ? undefined : rows.find((row) => row.key === props.focusKey)?.id;
  const t = useText();
  const [shown, setShown] = useState<ReadonlySet<number>>(new Set());
  const set = (id: number, patch: Partial<McpPair>) => onChange(rows.map((row) => (row.id === id ? { ...row, ...patch } : row)));
  const toggle = (id: number) =>
    setShown((current) => {
      const next = new Set(current);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  return (
    <fieldset className="koe-mcp-rows" aria-label={title}>
      <legend>{title}</legend>
      {rows.map((row) => {
        const visible = row.value !== MASKED_VALUE && shown.has(row.id);
        return (
          <div key={row.id} className="koe-mcp-row-edit" data-pair="true">
            <TextField
              className="koe-mcp-mono koe-mcp-key"
              aria-label={t("mcp_field_key")}
              placeholder={t("mcp_field_key")}
              value={row.key}
              autoComplete="off"
              spellCheck={false}
              onChange={(key) => set(row.id, { key })}
            />
            <TextField
              {...(row.id === focusRow ? { ref: props.focused } : {})}
              className="koe-mcp-mono"
              type={visible ? "text" : "password"}
              aria-label={t("mcp_field_value")}
              placeholder={row.value === MASKED_VALUE ? MASKED_VALUE : t("mcp_field_value")}
              value={row.value === MASKED_VALUE ? "" : row.value}
              autoComplete="off"
              spellCheck={false}
              onChange={(value) => set(row.id, { value })}
            />
            <IconButton
              disabled={row.value === MASKED_VALUE}
              icon={visible ? "eye.slash" : "eye"}
              size="sm"
              label={t(visible ? "mcp_hide_value" : "mcp_reveal_value")}
              onClick={() => toggle(row.id)}
            />
            <RemoveRow onClick={() => onChange(rows.filter((r) => r.id !== row.id))} />
          </div>
        );
      })}
      <AddRow label={add} onClick={() => onChange([...rows, { id: rowId(), key: "", value: "" }])} />
    </fieldset>
  );
}

/** The Mac's borderless «Añadir …» button led by `plus`. */
function AddRow({ label, onClick }: { label: string; onClick: () => void }) {
  return (
    <Button variant="plain" size="sm" icon="plus" className="koe-mcp-add-row" onClick={onClick}>
      {label}
    </Button>
  );
}

function RemoveRow({ onClick }: { onClick: () => void }) {
  const t = useText();
  return <IconButton icon="minus.circle" size="sm" label={t("mcp_remove_row")} onClick={onClick} />;
}
