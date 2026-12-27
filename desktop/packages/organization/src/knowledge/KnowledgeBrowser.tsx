import { type ReadonlyState, StateValue } from "@koe/koewire-client";
import {
  Button,
  EmptyState,
  Icon,
  type IconName,
  IconButton,
  Menu,
  MenuItem,
  MenuSeparator,
  Notice,
  Pill,
  Segmented,
  Spinner,
  TextArea,
  TextField,
  type Tint,
  useApp,
  useCanCall,
  useClientState,
  useEngine,
  useStateValue,
} from "@koe/shell";
import { actionProblem, type ActionResult, CreationId } from "@koe/state";
import { type TextKey, type Translate, useText, useTexts } from "@koe/texts";
import { type KnowledgeEntry, type KnowledgeKind, RpcMethods } from "@koecode/koewire";
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { HeldListLoader } from "../common/HeldListLoader";
import { Markdown } from "../common/Markdown";
import { problemText } from "../common/problems";
import { useNarrow } from "../common/useNarrow";
import { ConfirmDialog, useNow } from "../plans/planPieces";
import { relativeTime } from "../project/ProjectFacts";
import { KNOWLEDGE_KINDS, KnowledgeBrowserState, KnowledgeEntryDraft, KnowledgeFields, KnowledgeNavigation, KnowledgeSelection, knowledgeBrowser, slugFrom } from "./KnowledgeDraft";
import { type KnowledgeEntryContent, type KnowledgeEntryPage, KnowledgeWriter, changedAt, skillName } from "./KnowledgeFacts";
import { type KnowledgeScopeRef, knowledgeLists } from "./KnowledgeList";
import { KnowledgeEntryModel } from "./KnowledgeModel";
import "../common/organization.css";
import "./knowledge.css";

/** Below this the list and the detail no longer fit side by side (the Mac's `compactWidth`). */
export const NARROW_KNOWLEDGE_PX = 640;

/** A row and a detail shown first in the list, before the entries (the project's context). */
export interface KnowledgePinned {
  /** The row's class, besides `koe-knowledge-row`. */
  readonly className: string;
  readonly row: ReactNode;
  readonly detail: ReactNode;
}

const KIND_LABEL: Readonly<Record<string, TextKey>> = { procedure: "knowledge_kind_procedure", note: "knowledge_kind_note" };
const NEW_LABEL: Readonly<Record<string, TextKey>> = { procedure: "knowledge_new_procedure", note: "knowledge_new_note" };
const CONVERT_LABEL: Readonly<Record<string, TextKey>> = { procedure: "knowledge_make_procedure", note: "knowledge_make_note" };

const kindLabel = (t: Translate, kind: KnowledgeKind) => t(KIND_LABEL[kind] ?? "knowledge_kind_note");

/** A kind's symbol and colour (the Mac's `KnowledgeKind.symbol` and `.tint`): `list.number` blue, `note.text` purple. */
const KIND_SYMBOL: Readonly<Record<string, IconName>> = { procedure: "list.number", note: "note.text" };
const KIND_TINT: Readonly<Record<string, Tint>> = { procedure: "blue", note: "purple" };
const kindSymbol = (kind: KnowledgeKind): IconName => KIND_SYMBOL[kind] ?? "note.text";
const kindTint = (kind: KnowledgeKind): Tint => KIND_TINT[kind] ?? "purple";

/**
 * The knowledge base of one scope (the Mac's `KnowledgeBrowserView`): a list, led by
 * `pinned` when given, and the selected item's reader or editor beside it, or instead of it in a panel
 * narrower than {@link NARROW_KNOWLEDGE_PX}. The list is the held list of `knowledge.list`, kept by
 * `knowledge.upsert` and `.removed`. The selection and the open editor live outside the tab
 * ({@link knowledgeBrowser}), so unsaved changes survive a change of tab or of session.
 */
export function KnowledgeBrowser({ engineId, scope, pinned }: { engineId: string; scope: KnowledgeScopeRef; pinned?: KnowledgePinned }) {
  const t = useText();
  const app = useApp();
  const state = useClientState();
  const root = useRef<HTMLDivElement>(null);
  const narrow = useNarrow(root, NARROW_KNOWLEDGE_PX);
  const store = knowledgeBrowser(app.client, engineId, scope);
  const browser = useStateValue(store);
  // Without its engine: the last it had, readable and without actions.
  const connected = useEngine(engineId)?.isConnected === true;
  const [pending, setPending] = useState<KnowledgeNavigation | null>(null);

  const [loader, setLoader] = useState<HeldListLoader<KnowledgeScopeRef> | null>(null);
  useEffect(() => {
    const next = new HeldListLoader(app.client, app.dispatcher, engineId, knowledgeLists);
    next.follow(() => scope);
    setLoader(next);
    return () => next.dispose();
  }, [app, engineId, scope.scope, scope.projectId]); // eslint-disable-line react-hooks/exhaustive-deps
  const failed = useStateValue(loader?.failed ?? NOT_FAILED);

  const entries = state.held(engineId, knowledgeLists, scope)?.entries;
  const ids = useMemo(() => (entries ?? []).map((entry) => entry.id), [entries]);
  const shown = KnowledgeBrowserState.selection(browser, ids, pinned !== undefined);
  const newDraft = browser.draft !== null && browser.draft.entryId === null ? browser.draft : null;

  const navigate = (navigation: KnowledgeNavigation) => {
    const next = KnowledgeNavigation.apply(store.value, shown, navigation);
    if (next === "confirm") setPending(navigation);
    else store.set(next);
  };
  const finished = (selection: KnowledgeSelection | null) => store.set({ ...store.value, selection, ...(selection === null ? { showsDetail: false } : {}) });

  const status: "loading" | "failed" | null = entries !== undefined ? null : failed ? "failed" : "loading";

  const list = (
    <div className="koe-knowledge-side">
      <ul className="koe-knowledge-list koe-knowledge-pinned-list" aria-label={t("knowledge_section_title")} hidden={pinned === undefined}>
        {pinned !== undefined && (
          <Row className={pinned.className} selected={shown?.kind === "pinned"} pinned onSelect={() => navigate({ kind: "select", selection: KnowledgeSelection.PINNED })}>
            {pinned.row}
          </Row>
        )}
      </ul>
      <div className="koe-knowledge-section-title">
        <h3>{t("knowledge_section_title")}</h3>
        <NewMenu engineId={engineId} onNew={(kind) => navigate({ kind: "new", entryKind: kind })} />
      </div>
      {status !== null && newDraft === null ? (
        status === "loading" ? (
          <p className="koe-knowledge-status">
            <Spinner />
            <span>{t("loading")}</span>
          </p>
        ) : (
          <div className="koe-knowledge-status" role="alert">
            <p className="koe-knowledge-warning">
              <Icon name="exclamationmark.triangle.fill" size={14} />
              <span>{t("knowledge_list_failed")}</span>
            </p>
            <Button size="sm" onClick={() => void loader?.retry(scope)}>
              {t("retry")}
            </Button>
          </div>
        )
      ) : (entries ?? []).length === 0 && newDraft === null ? (
        <p className="koe-knowledge-status koe-knowledge-list-empty">{t("knowledge_list_none")}</p>
      ) : (
        <ul className="koe-knowledge-list koe-knowledge-entries" aria-label={t("knowledge_section_title")}>
          {newDraft !== null && (
            <Row className="koe-knowledge-new-row" selected={shown?.kind === "new"} onSelect={() => navigate({ kind: "select", selection: KnowledgeSelection.NEW })}>
              <NewEntryRow draft={newDraft} />
            </Row>
          )}
          {(entries ?? []).map((entry) => (
            <Row key={entry.id} className="koe-knowledge-entry" entryId={entry.id} selected={shown?.kind === "entry" && shown.id === entry.id} onSelect={() => navigate({ kind: "select", selection: KnowledgeSelection.entry(entry.id) })}>
              <EntryRow entry={entry} editing={browser.draft?.entryId === entry.id} />
            </Row>
          ))}
        </ul>
      )}
    </div>
  );

  let detail: ReactNode = null;
  if (shown?.kind === "pinned") detail = pinned?.detail;
  else if (shown?.kind === "entry") {
    const entry = entries?.find((item) => item.id === shown.id);
    if (entry !== undefined) detail = <EntryDetail key={entry.id} engineId={engineId} scope={scope} entry={entry} onFinished={finished} />;
  } else if (shown?.kind === "new") detail = <EntryDetail key="new" engineId={engineId} scope={scope} entry={undefined} onFinished={finished} />;
  else if (status === null) detail = <EmptyDetail engineId={engineId} onNew={(kind) => navigate({ kind: "new", entryKind: kind })} />;

  const showsDetail = narrow && browser.showsDetail && shown !== null;
  return (
    <div ref={root} className="koe-knowledge-browser" data-narrow={narrow ? "true" : undefined} data-scope={scope.scope} data-offline={connected ? undefined : "true"}>
      {(!narrow || !showsDetail) && list}
      {(!narrow || showsDetail) && (
        <section className="koe-knowledge-detail" aria-label={t("knowledge_section_title")}>
          {showsDetail && (
            <Button variant="link" icon="chevron.left" className="koe-knowledge-back" onClick={() => store.set({ ...store.value, showsDetail: false })}>
              {t("knowledge_section_title")}
            </Button>
          )}
          {detail}
        </section>
      )}
      {pending !== null && (
        <ConfirmDialog
          message={t("project_context_discard_title")}
          action={t("project_context_discard")}
          cancel={t("project_context_keep_editing")}
          onCancel={() => setPending(null)}
          onConfirm={() => {
            setPending(null);
            store.set(KnowledgeNavigation.perform({ ...store.value, draft: null }, pending));
          }}
        />
      )}
    </div>
  );
}

/** The loader's `failed` before the loader exists. */
const NOT_FAILED: ReadonlyState<boolean> = new StateValue(false);

/** A selectable row of the list (the Mac's `KnowledgeListButton`). */
function Row(props: { className: string; selected: boolean; pinned?: boolean; entryId?: string; onSelect: () => void; children: ReactNode }) {
  return (
    <li className={`koe-knowledge-row ${props.className}`} data-pinned={props.pinned ? "true" : undefined} data-entry={props.entryId} aria-current={props.selected ? "true" : undefined}>
      <button type="button" className="koe-knowledge-row-button" onClick={props.onSelect}>
        {props.children}
      </button>
    </li>
  );
}

/** The icon of a kind (the Mac's `KnowledgeKindIcon`: `list.number` blue, `note.text` purple). */
export function KindIcon({ kind }: { kind: KnowledgeKind }) {
  const t = useText();
  const label = kindLabel(t, kind);
  return (
    <span className="koe-knowledge-kind" data-kind={kind} title={label} role="img" aria-label={label}>
      <Icon name={kindSymbol(kind)} size={14} />
    </span>
  );
}

function UnreviewedDot() {
  const t = useText();
  return <span className="koe-knowledge-unreviewed" title={t("knowledge_not_reviewed")} role="img" aria-label={t("knowledge_not_reviewed")} />;
}

function EditingMark() {
  const t = useText();
  return (
    <span className="koe-knowledge-editing" title={t("knowledge_editing")} aria-label={t("knowledge_editing")}>
      <Icon name="pencil" size={10} />
    </span>
  );
}

export { EditingMark as KnowledgeEditingMark };

function Tags({ tags }: { tags: readonly string[] }) {
  return (
    <span className="koe-knowledge-tags">
      <Icon name="tag" size={10} />
      <span>{tags.join(", ")}</span>
    </span>
  );
}

/** Who changed it last, short (the Mac's `KnowledgeAuthor.shortName`); null for an author this app does not know. */
function writerName(t: Translate, entry: KnowledgeEntry): string | null {
  const writer = KnowledgeWriter.of(entry);
  switch (writer.kind) {
    case "user":
      return t("knowledge_author_user");
    case "orchestrator":
      return t("orchestrator_session_name");
    case "session":
      return writer.name;
    case "unknown":
      return null;
  }
}

/** An entry in the list (the Mac's `KnowledgeEntryRow`): kind, title, description, tags, the dot, author and date. */
function EntryRow({ entry, editing }: { entry: KnowledgeEntry; editing: boolean }) {
  const t = useText();
  const texts = useTexts();
  const now = useNow(60_000);
  const when = relativeTime(texts.language, changedAt(entry, now), now);
  const who = writerName(t, entry);
  return (
    <>
      <KindIcon kind={entry.kind} />
      <span className="koe-knowledge-row-text">
        <span className="koe-knowledge-row-title">
          <span className="koe-knowledge-row-name">{entry.title}</span>
          {editing && <EditingMark />}
          {!entry.reviewed && <UnreviewedDot />}
        </span>
        <span className="koe-knowledge-row-summary">{entry.description}</span>
        {entry.tags.length > 0 && <Tags tags={entry.tags} />}
        <span className="koe-knowledge-byline">{who === null ? when : t("knowledge_byline", who, when)}</span>
      </span>
    </>
  );
}

function NewEntryRow({ draft }: { draft: KnowledgeEntryDraft }) {
  const t = useText();
  const title = draft.fields.title.trim();
  return (
    <>
      <KindIcon kind={draft.fields.kind} />
      <span className="koe-knowledge-row-text">
        <span className="koe-knowledge-row-title">
          <span className="koe-knowledge-row-name" data-placeholder={title === "" ? "true" : undefined}>
            {title === "" ? t(NEW_LABEL[draft.fields.kind] ?? "knowledge_new_note") : title}
          </span>
        </span>
        <span className="koe-knowledge-row-summary">{t("knowledge_not_saved_yet")}</span>
      </span>
    </>
  );
}

/** Whether the engine is connected and may answer `method`. */
function useCan(engineId: string): (method: string) => boolean {
  const engine = useEngine(engineId);
  const canCall = useCanCall();
  return (method) => engine?.isConnected === true && canCall(engineId, method);
}

/** «Añadir»: a new procedure or a new note (the Mac's borderless `Menu` with `plus`). */
function NewMenu({ engineId, onNew }: { engineId: string; onNew: (kind: KnowledgeKind) => void }) {
  const t = useText();
  const can = useCan(engineId);
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  const enabled = can(RpcMethods.KnowledgeSave.name);
  return (
    <>
      <Button
        ref={trigger}
        variant="plain"
        size="sm"
        icon="plus"
        className="koe-knowledge-new-button"
        aria-haspopup="menu"
        aria-expanded={open}
        disabled={!enabled}
        title={enabled ? undefined : t("organization_action_unavailable")}
        onClick={() => setOpen(!open)}
      >
        {t("knowledge_new")}
      </Button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("knowledge_new")} data-menu="knowledge-new">
        {KNOWLEDGE_KINDS.map((kind) => (
          <MenuItem key={kind} label={t(NEW_LABEL[kind] ?? "knowledge_new_note")} icon={kindSymbol(kind)} onSelect={() => onNew(kind)} />
        ))}
      </Menu>
    </>
  );
}

/** Nothing saved in the scope yet (the Mac's `KnowledgeEmptyDetail`): the shared empty state on the list's fill. */
function EmptyDetail({ engineId, onNew }: { engineId: string; onNew: (kind: KnowledgeKind) => void }) {
  const t = useText();
  const can = useCan(engineId);
  const enabled = can(RpcMethods.KnowledgeSave.name);
  return (
    <EmptyState
      className="koe-knowledge-empty"
      symbol="books.vertical"
      headline={t("knowledge_empty_title")}
      footer={t("knowledge_empty_message")}
      action={KNOWLEDGE_KINDS.map((kind) => (
        <Button key={kind} icon={kindSymbol(kind)} disabled={!enabled} title={enabled ? undefined : t("organization_action_unavailable")} onClick={() => onNew(kind)}>
          {t(NEW_LABEL[kind] ?? "knowledge_new_note")}
        </Button>
      ))}
    />
  );
}

/** What to tell of a knowledge action that was not done: an entry that is gone has its own text. */
function knowledgeProblem(texts: ReturnType<typeof useTexts>, result: ActionResult<unknown>): string | null {
  const problem = actionProblem(result);
  if (problem === null) return null;
  if (problem.kind === "failed" && problem.code === "not_found" && problem.detail === undefined) return texts.t("knowledge_error_not_found");
  return problemText(texts, problem);
}

/**
 * One entry, read or edited (the Mac's `KnowledgeEntryDetail`): `entry` from the held list (undefined while
 * creating). Its body and files come from `knowledge.get` ({@link KnowledgeEntryModel}), read again when the
 * entry changes. The editor is the browser's draft.
 */
function EntryDetail({ engineId, scope, entry, onFinished }: { engineId: string; scope: KnowledgeScopeRef; entry: KnowledgeEntry | undefined; onFinished: (selection: KnowledgeSelection | null) => void }) {
  const t = useText();
  const texts = useTexts();
  const app = useApp();
  const can = useCan(engineId);
  const store = knowledgeBrowser(app.client, engineId, scope);
  const browser = useStateValue(store);
  const [ids] = useState(() => new CreationId());
  const [working, setWorking] = useState(false);
  const [actionError, setActionError] = useState<string | null>(null);
  const [confirmingDelete, setConfirmingDelete] = useState(false);
  const [confirmingDiscard, setConfirmingDiscard] = useState(false);

  const entryId = entry?.id;
  const [model, setModel] = useState<KnowledgeEntryModel | null>(null);
  useEffect(() => {
    if (entryId === undefined) return undefined;
    const next = new KnowledgeEntryModel(app.client, app.dispatcher, engineId, scope, entryId);
    setModel(next);
    return () => next.dispose();
  }, [app, engineId, scope.scope, scope.projectId, entryId]); // eslint-disable-line react-hooks/exhaustive-deps
  const page = useStateValue<Pick<KnowledgeEntryPage, "content">>(model?.page ?? LOADING_PAGE);
  const content = page.content;
  // The body read is of the entry the list shows now (not of an older version still being read again).
  const fresh = content.kind === "loaded" && entry !== undefined && content.entry.updatedAt === entry.updatedAt ? content : null;

  const draft = browser.draft;
  const editing = draft !== null && draft.entryId === (entryId ?? null);

  // An editor without changes of its own follows the stored version.
  useEffect(() => {
    const current = store.value.draft;
    if (fresh === null || current === null || current.entryId !== fresh.entry.id) return;
    if (!KnowledgeEntryDraft.hasChanges(current) && KnowledgeEntryDraft.isStale(current, fresh.entry)) {
      store.set({ ...store.value, draft: KnowledgeEntryDraft.of(fresh.entry, fresh.body) });
    }
  }, [store, fresh]);

  const setDraft = (next: KnowledgeEntryDraft | null) => store.set({ ...store.value, draft: next });

  const run = (work: () => Promise<ActionResult<unknown>>, after?: () => void) => {
    if (working) return;
    setWorking(true);
    setActionError(null);
    void work().then((result) => {
      setWorking(false);
      const problem = knowledgeProblem(texts, result);
      if (problem !== null) setActionError(problem);
      else after?.();
    });
  };

  const where = { scope: scope.scope, ...(scope.projectId === undefined ? {} : { projectId: scope.projectId }) };
  const beginEditing = () => {
    if (entry === undefined || fresh === null) return;
    setActionError(null);
    setDraft(KnowledgeEntryDraft.of(fresh.entry, fresh.body));
  };
  const discard = () => {
    setConfirmingDiscard(false);
    setActionError(null);
    setDraft(null);
    if (entry === undefined) onFinished(null);
  };
  const cancel = () => (draft !== null && KnowledgeEntryDraft.hasChanges(draft) ? setConfirmingDiscard(true) : discard());
  const canSave = can(RpcMethods.KnowledgeSave.name);
  const commit = () => {
    const current = store.value.draft;
    if (current === null || !KnowledgeEntryDraft.canSave(current) || working || !canSave) return;
    setWorking(true);
    setActionError(null);
    void app.dispatcher.request(engineId, RpcMethods.KnowledgeSave, KnowledgeEntryDraft.saveParams(current, scope, ids)).then((result) => {
      setWorking(false);
      if (result.kind === "done") {
        store.set({ ...store.value, draft: null, selection: KnowledgeSelection.entry(result.value.entry.id), showsDetail: true });
        return;
      }
      setActionError(knowledgeProblem(texts, result));
    });
  };
  const remove = () => {
    setConfirmingDelete(false);
    if (entryId === undefined) return;
    run(
      () => app.dispatcher.request(engineId, RpcMethods.KnowledgeDelete, { ...where, entryId }),
      () => {
        if (store.value.draft?.entryId === entryId) setDraft(null);
        onFinished(null);
      },
    );
  };

  const errorLine = actionError === null ? null : <ErrorLine>{actionError}</ErrorLine>;

  return (
    <div className="koe-knowledge-entry-detail" data-editing={editing ? "true" : undefined}>
      {editing && draft !== null ? (
        <Editor
          draft={draft}
          scope={scope}
          entry={entry}
          fresh={fresh}
          working={working}
          canSave={canSave}
          errorLine={errorLine}
          onChange={(fields) => setDraft({ ...draft, fields })}
          onUseNew={() => fresh !== null && setDraft(KnowledgeEntryDraft.of(fresh.entry, fresh.body))}
          onCancel={cancel}
          onSave={commit}
        />
      ) : entry !== undefined ? (
        <Reader
          entry={entry}
          scope={scope}
          content={content}
          working={working}
          can={can}
          canEdit={fresh !== null && canSave}
          errorLine={errorLine}
          onEdit={beginEditing}
          onRetry={() => model?.retry()}
          onSetKind={(kind) => run(() => app.dispatcher.request(engineId, RpcMethods.KnowledgeSetKind, { ...where, entryId: entry.id, kind }))}
          onMarkReviewed={() => run(() => app.dispatcher.request(engineId, RpcMethods.KnowledgeMarkReviewed, { ...where, entryId: entry.id }))}
          onDelete={() => setConfirmingDelete(true)}
        />
      ) : null}
      {confirmingDelete && entry !== undefined && (
        <ConfirmDialog
          message={t("knowledge_delete_title", entry.title)}
          detail={t("knowledge_delete_message")}
          action={t("delete")}
          onCancel={() => setConfirmingDelete(false)}
          onConfirm={remove}
        />
      )}
      {confirmingDiscard && (
        <ConfirmDialog
          message={t("project_context_discard_title")}
          action={t("project_context_discard")}
          cancel={t("project_context_keep_editing")}
          onCancel={() => setConfirmingDiscard(false)}
          onConfirm={discard}
        />
      )}
    </div>
  );
}

/** What the reader shows before its model exists. */
const LOADING_PAGE: ReadonlyState<Pick<KnowledgeEntryPage, "content">> = new StateValue({ content: { kind: "loading" } as KnowledgeEntryContent });

type Content = KnowledgeEntryContent;
type Fresh = Extract<Content, { kind: "loaded" }>;

/** «Cambiada hace 2 horas por Koe» (the Mac's `KnowledgeChangeLine`), never in the future. */
function changeText(t: Translate, language: ReturnType<typeof useTexts>["language"], entry: KnowledgeEntry, now: number): string {
  const when = relativeTime(language, changedAt(entry, now), now);
  const writer = KnowledgeWriter.of(entry);
  switch (writer.kind) {
    case "user":
      return t("knowledge_changed_by_user", when);
    case "orchestrator":
      return t("knowledge_changed_by_orchestrator", when);
    case "session":
      return t("knowledge_changed_by_session", when, writer.name);
    case "unknown":
      return t("knowledge_changed", when);
  }
}

function unreviewedText(t: Translate, entry: KnowledgeEntry): string {
  const writer = KnowledgeWriter.of(entry);
  switch (writer.kind) {
    case "orchestrator":
      return t("knowledge_not_reviewed_by_orchestrator");
    case "session":
      return t("knowledge_not_reviewed_by_session", writer.name);
    default:
      return t("knowledge_not_reviewed_note");
  }
}

/** The reader: kind, skill, tags, last change, the review notice, the body in Markdown and the files. */
function Reader(props: {
  entry: KnowledgeEntry;
  scope: KnowledgeScopeRef;
  content: Content;
  working: boolean;
  can: (method: string) => boolean;
  canEdit: boolean;
  errorLine: ReactNode;
  onEdit: () => void;
  onRetry: () => void;
  onSetKind: (kind: KnowledgeKind) => void;
  onMarkReviewed: () => void;
  onDelete: () => void;
}) {
  const { entry, scope, content, working, can, canEdit, errorLine } = props;
  const t = useText();
  const texts = useTexts();
  const now = useNow(60_000);
  const [menu, setMenu] = useState(false);
  const more = useRef<HTMLButtonElement>(null);
  const other: KnowledgeKind = entry.kind === "procedure" ? "note" : "procedure";
  const canConvert = can(RpcMethods.KnowledgeSetKind.name);
  const canDelete = can(RpcMethods.KnowledgeDelete.name);
  const canMark = can(RpcMethods.KnowledgeMarkReviewed.name);
  const unavailable = t("organization_action_unavailable");
  return (
    <>
      <div className="koe-knowledge-detail-title">
        <KindIcon kind={entry.kind} />
        <h3>{entry.title}</h3>
        {working && <Spinner />}
        <Button icon="pencil" disabled={!canEdit || working} title={can(RpcMethods.KnowledgeSave.name) ? undefined : unavailable} onClick={props.onEdit}>
          {t("edit")}
        </Button>
        <IconButton
          ref={more}
          icon="ellipsis.circle"
          label={t("knowledge_more_actions")}
          className="koe-knowledge-more-button"
          aria-haspopup="menu"
          aria-expanded={menu}
          disabled={working || (!canConvert && !canDelete)}
          onClick={() => setMenu(!menu)}
        />
        <Menu open={menu} onClose={() => setMenu(false)} anchor={more} label={t("knowledge_more_actions")} data-menu="knowledge-more">
          <MenuItem label={t(CONVERT_LABEL[other] ?? "knowledge_make_note")} icon={kindSymbol(other)} disabled={!canConvert} onSelect={() => props.onSetKind(other)} />
          <MenuSeparator />
          <MenuItem label={t("delete")} icon="trash" destructive disabled={!canDelete} onSelect={props.onDelete} />
        </Menu>
      </div>
      <p className="koe-knowledge-detail-summary">{entry.description}</p>
      <div className="koe-knowledge-meta">
        <Pill className="koe-knowledge-kind-badge" tint={kindTint(entry.kind)} data-kind={entry.kind}>
          {kindLabel(t, entry.kind)}
        </Pill>
        {entry.kind === "procedure" && (
          <code className="koe-knowledge-skill" title={t("knowledge_skill_name_help")}>
            {skillName(scope, entry.slug)}
          </code>
        )}
        {entry.tags.length > 0 && <Tags tags={entry.tags} />}
      </div>
      <p className="koe-knowledge-change" title={new Date(entry.updatedAt).toLocaleString(texts.language)}>
        {changeText(t, texts.language, entry, now)}
      </p>
      {!entry.reviewed && (
        <Notice
          tone="warning"
          icon={false}
          className="koe-knowledge-review"
          actions={
            <Button size="sm" disabled={working || !canMark} title={canMark ? undefined : unavailable} onClick={props.onMarkReviewed}>
              {t("knowledge_mark_reviewed")}
            </Button>
          }
        >
          <span className="koe-knowledge-review-text">
            <UnreviewedDot />
            <span>{unreviewedText(t, entry)}</span>
          </span>
        </Notice>
      )}
      {errorLine}
      {content.kind === "loaded" ? (
        <div className="koe-knowledge-document">
          <Markdown text={content.body} />
          {content.files.length > 0 && (
            <div className="koe-knowledge-files">
              <p className="koe-knowledge-files-title">{t("knowledge_attached_files")}</p>
              <ul>
                {content.files.map((file) => (
                  <li key={file}>
                    <Icon name="doc" size={12} />
                    <code>{file}</code>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      ) : content.kind === "failed" ? (
        <div className="koe-knowledge-status">
          <ErrorLine>{t("knowledge_body_failed")}</ErrorLine>
          <Button size="sm" onClick={props.onRetry}>
            {t("retry")}
          </Button>
        </div>
      ) : content.kind === "gone" ? (
        <ErrorLine>{t("knowledge_error_not_found")}</ErrorLine>
      ) : (
        <div className="koe-knowledge-loading">
          <Spinner label={t("loading")} />
        </div>
      )}
    </>
  );
}

/** What went wrong, in red with the warning triangle (the Mac's `errorLine`). */
function ErrorLine({ children }: { children: ReactNode }) {
  return (
    <p className="koe-knowledge-error" role="alert">
      <Icon name="exclamationmark.triangle.fill" size={14} />
      <span>{children}</span>
    </p>
  );
}

/** The editor: kind, title, description, tags, slug and body; the notice of a change made meanwhile. */
function Editor(props: {
  draft: KnowledgeEntryDraft;
  scope: KnowledgeScopeRef;
  entry: KnowledgeEntry | undefined;
  fresh: Fresh | null;
  working: boolean;
  canSave: boolean;
  errorLine: ReactNode;
  onChange: (fields: KnowledgeFields) => void;
  onUseNew: () => void;
  onCancel: () => void;
  onSave: () => void;
}) {
  const { draft, scope, entry, fresh, working, canSave, errorLine, onChange } = props;
  const t = useText();
  const fields = draft.fields;
  const set = (change: Partial<KnowledgeFields>) => onChange({ ...fields, ...change });
  const field = (label: string, input: ReactNode) => (
    <label className="koe-knowledge-field">
      <span className="koe-knowledge-field-label">{label}</span>
      {input}
    </label>
  );
  return (
    <div
      className="koe-knowledge-editor"
      onKeyDown={(event) => {
        if (event.key === "s" && (event.ctrlKey || event.metaKey)) {
          event.preventDefault();
          props.onSave();
        } else if (event.key === "Escape") {
          event.preventDefault();
          props.onCancel();
        }
      }}
    >
      <div className="koe-knowledge-detail-title">
        <h3>{draft.entryId === null ? t(NEW_LABEL[fields.kind] ?? "knowledge_new_note") : t("knowledge_edit_title")}</h3>
        {working && <Spinner />}
        <Button onClick={props.onCancel}>{t("cancel")}</Button>
        <Button variant="primary" disabled={!KnowledgeEntryDraft.canSave(draft) || working || !canSave} title={canSave ? undefined : t("organization_action_unavailable")} onClick={props.onSave}>
          {t("save")}
        </Button>
      </div>
      {KnowledgeEntryDraft.isStale(draft, entry) && (
        <Notice
          tone="warning"
          icon="exclamationmark.triangle.fill"
          role="alert"
          actions={
            <Button size="sm" disabled={fresh === null} onClick={props.onUseNew}>
              {t("knowledge_use_new")}
            </Button>
          }
        >
          {t("knowledge_changed_while_editing")}
        </Notice>
      )}
      {errorLine}
      <div className="koe-knowledge-kind-field">
        <Segmented
          aria-label={t("knowledge_field_kind")}
          items={KNOWLEDGE_KINDS.map((kind) => ({ value: kind, label: kindLabel(t, kind) }))}
          value={fields.kind}
          onChange={(kind) => set({ kind })}
        />
        <p className="koe-knowledge-help">{fields.kind === "procedure" ? t("knowledge_procedure_help", skillName(scope, KnowledgeFields.effectiveSlug(fields))) : t("knowledge_note_help")}</p>
      </div>
      {field(t("knowledge_field_title"), <TextField value={fields.title} placeholder={t("knowledge_field_title_prompt")} onChange={(title) => set({ title })} />)}
      {field(t("knowledge_field_summary"), <TextField value={fields.summary} placeholder={t("knowledge_field_summary_prompt")} onChange={(summary) => set({ summary })} />)}
      <div className="koe-knowledge-field-row">
        {field(t("knowledge_field_tags"), <TextField value={fields.tags} placeholder={t("knowledge_field_tags_prompt")} onChange={(tags) => set({ tags })} />)}
        {field(t("knowledge_field_slug"), <TextField value={fields.slug} placeholder={slugFrom(fields.title)} title={t("knowledge_field_slug_help")} onChange={(slug) => set({ slug })} />)}
      </div>
      {field(t("knowledge_field_body"), <TextArea className="koe-knowledge-body-editor" value={fields.body} onChange={(body) => set({ body })} />)}
    </div>
  );
}
