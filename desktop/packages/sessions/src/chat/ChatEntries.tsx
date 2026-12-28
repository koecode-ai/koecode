/*
 * One item of the chat, by its kind, as the iPhone paints it (translation of Android's `ChatItems.kt`): the user's prompts in the blue bubble, with a mark only when there is something to say,
 * the agent's markdown without a bubble (the work thread's, ThreadViews.tsx), the tools as pills that unfold their detail (with a mark when the engine approved them on its own), an edit's diff card, subagents, messages between sessions with the other side's
 * name, a call the agent's automatic mode blocked with
 * the engine's reason, permissions with their answer, the files a turn changed, status lines by their code, errors, and an item
 * of a kind this app does not know, painted generically. A bubble (the user's, the agent's, a message between
 * sessions, a tool's) has its context menu with «Copy» (`useCopyMenu`).
 */
import { Button, Icon, type IconName, IconButton, KoeFox, Spinner, type TextKey, useApp } from "@koe/shell";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import type { ChatEntry, FilesEntry, PermissionEntry, SessionRef, StatusEntry, SubagentEntry, ToolEntry, UnknownEntry, UserEntry } from "@koe/state";
import { type Language, type Translate, useTexts } from "@koe/texts";
import type { ChatPeer, ChatPermissionOutcome, ChatStatusCode, ChatToolState, Diff, Text, ToolApproval } from "@koecode/koewire";
import { type ReactNode, useState } from "react";
import { DeliveryMark, ToolText } from "../chatModel";
import { chatDiffModel } from "./chatDiff";
import { displayName, iconForTool } from "./toolIcons";
import { useEngineText } from "../engineText";
import { deviceSystemOf } from "../device/deviceSystem";
import { openSessionLink } from "../links/sessionLinks";
import { Markdown, renderPrompt } from "./Markdown";
import { useCopyMenu } from "./copyMenu";
import { Thumbnail } from "./Images";
import { canFoldNotice, threadDeliveryMark } from "./threadRows";

/**
 * A time of day in the language's short form («9:33», «9:33 AM»), the Apple apps' `.shortened` time: the work thread's
 * turn line.
 */
export function messageTime(ts: number, language: Language): string {
  return new Intl.DateTimeFormat(language, { hour: "numeric", minute: "2-digit" }).format(new Date(ts));
}

/** Who the other side of a message between sessions is (Android's `ChatPeer.shownName`). */
export function peerName(peer: ChatPeer, t: Translate): string {
  switch (peer.peerKind) {
    case "koe":
      return t("peer_message_delegated_by_koe");
    case "app":
      return t("app_name");
    case "background_task":
      return t("chat_peer_background_task");
    case "subagent":
      return t("chat_peer_subagent");
    default: {
      // Another session, or a kind this app does not know: named like a session.
      const name = peer.sessionName?.trim();
      return name !== undefined && name !== "" ? name : t("queue_sender_session");
    }
  }
}

/** The app's text for a status code; null for one it does not know (the engine's fallback text is shown). */
export function statusTextKey(code: ChatStatusCode): TextKey | null {
  switch (code) {
    case "cancelled":
      return "chat_status_cancelled";
    case "compacted":
      return "chat_status_compacted";
    case "session_started":
      return "session_started";
    case "session_ended":
      return "session_ended";
    case "context_cleared":
      return "chat_status_context_cleared";
    case "background_turn":
      return "chat_status_background_turn";
    default:
      return null;
  }
}

/**
 * A status line in words: the engine's own message when it sends one (as with `command_unsupported`, in
 * the app's language), else the app's text for its code, else the engine's fallback, else «Nota».
 */
export function statusText(entry: StatusEntry, t: Translate, engineText?: (text: Text) => string): string {
  const message = entry.status.message === undefined || engineText === undefined ? "" : engineText(entry.status.message).trim();
  if (message !== "") return message;
  const key = statusTextKey(entry.status.code);
  if (key !== null) return t(key);
  const fallback = entry.status.text?.trim();
  return fallback !== undefined && fallback !== "" ? fallback : t("status_note");
}

function toolStateKey(state: ChatToolState): TextKey {
  switch (state) {
    case "running":
      return "tool_running";
    case "failed":
      return "tool_failed";
    case "denied":
      return "tool_denied";
    default:
      // `succeeded`, or a state this app does not know: it finished.
      return "tool_succeeded";
  }
}

/**
 * The text of the mark of a tool call the engine approved on its own (`ChatTool.approval`): by an earlier
 * «always», or automatically (also any way this app does not know); null for one that needed no approval or whose
 * card the user answered, which keeps its card.
 */
export function toolApprovalKey(approval: ToolApproval | undefined): TextKey | null {
  if (approval === undefined) return null;
  return approval === "always" ? "tool_approved_always" : "tool_approved_automatically";
}

function permissionOutcomeKey(outcome: ChatPermissionOutcome | undefined): TextKey {
  switch (outcome) {
    case undefined:
      return "permission_pending";
    case "allowed_always":
      return "permission_allowed_always";
    case "denied":
      return "permission_denied";
    default:
      return "permission_allowed";
  }
}

/** The subagent types iOS names; any other is shown as the engine sent it. */
function subagentType(type: string, t: Translate): string {
  switch (type) {
    case "":
    case "unknown":
      return t("chat_peer_subagent");
    case "general-purpose":
      return t("subagent_type_general_purpose");
    case "Explore":
      return t("subagent_type_explore");
    case "Plan":
      return t("subagent_type_plan");
    case "statusline-setup":
      return t("subagent_type_statusline_setup");
    case "claude-code-guide":
      return t("subagent_type_claude_code_guide");
    default:
      return type;
  }
}

// --- Small icons ------------------------------------------------------------------------------------

/** The px size of the chat's small symbols: a tool's, a mark's (the Mac's `.caption`). */
export const CHAT_ICON_SIZE = 12;

/** A small symbol of the chat; with `label` it is an image with that name (and its tooltip), otherwise decorative. */
function Mark({ name, label }: { name: IconName; label?: string }) {
  return (
    <span
      className="koe-chat-mark"
      data-mark={name}
      role={label === undefined ? undefined : "img"}
      aria-label={label}
      aria-hidden={label === undefined ? true : undefined}
      title={label}
    >
      <Icon name={name} size={CHAT_ICON_SIZE} />
    </span>
  );
}

// --- Messages ----------------------------------------------------------------------------------------

export interface ChatEntryProps {
  readonly entry: ChatEntry;
  /** Its engine is connected: a prompt still going out is «sending», not «queued». */
  readonly online: boolean;
  /** Sends a prompt that failed again. */
  readonly onRetry: (messageId: string) => void;
  /** The session it belongs to, whose rule its links follow (`openSessionLink`); without one, the own engine's. */
  readonly session?: SessionRef;
}

/** One entry of the chat, by its kind. */
export function ChatEntryView({ entry, online, onRetry, session }: ChatEntryProps) {
  switch (entry.kind) {
    case "user":
      return <UserMessage session={session} entry={entry} online={online} onRetry={onRetry} />;
    case "assistant":
      return <AssistantMessage text={entry.text} id={entry.id} session={session ?? null} />;
    case "peer":
      return <PeerItem id={entry.id} peer={entry.peer} />;
    case "tool":
      return <ToolItem entry={entry} />;
    case "subagent":
      return <SubagentItem entry={entry} />;
    case "permission":
      return <PermissionItem entry={entry} />;
    case "files":
      return <FilesItem entry={entry} />;
    case "status":
      return <StatusItem entry={entry} />;
    case "error":
      return <ErrorItem id={entry.id} message={entry.error.message} />;
    case "unknown":
      return <UnknownItem entry={entry} />;
    // The work thread's own: thinking changes the working clock, the plan the bar above the composer (chatThread.ts).
    case "thought":
    case "plan":
      return null;
  }
}

/**
 * A prompt of the user: the blue bubble on the right, with no time and no tick under it. Its mark shows only when there
 * is something to say (`threadDeliveryMark`): «En cola» while it waits for its engine to come back, «No enviado» with
 * «Reintentar», which sends the same prompt again in its place, and «Cancelado» for one the agent never saw, which
 * stays grey and readable. `data-delivery` keeps where the prompt is (`DeliveryMark`), drawn or not.
 */
function UserMessage({ session, entry, online, onRetry }: { session: SessionRef | undefined; entry: UserEntry; online: boolean; onRetry: (id: string) => void }) {
  const { t } = useTexts();
  const mark = threadDeliveryMark(t, entry.delivery, online);
  const copyMenu = useCopyMenu(entry.text);
  const render = useEngineText();
  const reason = entry.failureCode === "session_input_in_use" ? render({code: entry.failureCode, text: mark?.text ?? ""})
    : entry.failureCode === "session_image_channel_unsupported" ? t("chat_image_channel_unsupported")
    : entry.failureCode === "session_image_not_saved" ? t("chat_image_not_saved")
    : entry.failureCode === "session_image_refused" ? t("chat_image_refused") : undefined;
  return (
    <div className="koe-chat-entry koe-chat-message" data-kind="user" data-entry={entry.id} data-outgoing="true" data-delivery={DeliveryMark.of(entry.delivery, online)}>
        {session && (entry.images ?? entry.pendingImages)?.map((image,i) => <Thumbnail session={session} image={image} key={"id" in image ? image.id : i}/>)}
      {entry.text && <div className="koe-chat-bubble" {...copyMenu}>
        <span className="koe-chat-plain">{renderPrompt(entry.text)}</span>
      </div>}
      {mark !== null && (
        <div className="koe-chat-footer">
          <span className="koe-chat-delivery" data-mark={mark.mark} data-failure={mark.isFailure || undefined}>
            {entry.delivery === "discarded" && (entry.images?.length || entry.failureCode || !entry.text) ? t("chat_image_not_delivered") : reason ?? mark.text}
          </span>
          {mark.retryTitle !== null && (
            <Button variant="link" size="sm" className="koe-chat-link" data-action="retry" onClick={() => onRetry(entry.id)}>
              {mark.retryTitle}
            </Button>
          )}
        </div>
      )}
    </div>
  );
}

/** Text of the agent, without a bubble: its markdown painted in the chat's column. */
function AssistantMessage({ text, id, session }: { text: string; id: string; session: SessionRef | null }) {
  const app = useApp();
  // A link goes by the session's rule: a remote engine's loopback to its Web tab, the rest to the system's browser
  // (the core's `open_url`); one it cannot open is left as it is.
  const openLink = (url: string) =>
    void openSessionLink(app.client, { engineId: session?.engineId ?? OWN_ENGINE_ID, session, url, browser: (link) => deviceSystemOf(app.client).open(link) }).catch(() => {});
  // «Copy» copies the Markdown as the agent wrote it, not what is painted.
  const copyMenu = useCopyMenu(text);
  return (
    <div className="koe-chat-entry koe-chat-text" data-kind="assistant" data-entry={id} data-outgoing="false" {...copyMenu}>
      <Markdown text={text} openLink={openLink} />
    </div>
  );
}

/**
 * A `peer` item, by who sent it as its `peer_kind` says (never its text): a subagent's report or a message between
 * sessions.
 */
function PeerItem({ id, peer }: { id: string; peer: ChatPeer }) {
  if (peer.peerKind === "subagent" && !peer.outgoing) {
    return <SubagentReport id={id} text={peer.text} />;
  }
  return <PeerMessage id={id} peer={peer} />;
}

/**
 * A subagent's message to this session, above all its final report (`peer_kind` `subagent`), as the Mac paints it
 * (SharedChatBubbleView.swift, `subagentReportCard`): a pill folded to «Informe de subagente» in the tools' fill,
 * that unfolds to the report. Never the user's bubble.
 */
function SubagentReport({ id, text }: { id: string; text: string }) {
  const { t } = useTexts();
  const [expanded, setExpanded] = useState(false);
  const copyMenu = useCopyMenu(text);
  return (
    <div className="koe-chat-entry koe-chat-subagent-report" data-kind="peer" data-peer-kind="subagent" data-entry={id} {...copyMenu}>
      <button
        type="button"
        className="koe-chat-tool-pill"
        aria-expanded={expanded}
        title={t(expanded ? "hide_details" : "show_details")}
        onClick={() => setExpanded(!expanded)}
      >
        <span className="koe-chat-tool-state">
          <Icon name={iconForTool("agent")} size={CHAT_ICON_SIZE} />
        </span>
        <span className="koe-chat-tool-name">{t("subagent_report_title")}</span>
        <Icon name={expanded ? "chevron.up" : "chevron.down"} size={CHAT_ICON_SIZE} className="koe-chat-chevron" />
      </button>
      {expanded && (
        <div className="koe-chat-subagent-report-text" data-field="subagent-report">
          <Markdown text={text} />
        </div>
      )}
    </div>
  );
}

/** A message between sessions: who sent it (or who it went to) and its text, on its side. */
function AppNotice({ text }: { text: string }) {
  const { t } = useTexts();
  const [expanded, setExpanded] = useState(false);
  const foldable = canFoldNotice(text);
  const folded = foldable && !expanded;
  return (
    <>
      <div className="koe-chat-notice" data-folded={folded}>
        <Markdown text={text} inline={folded} />
      </div>
      {foldable && (
        <Button variant="link" size="sm" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {t(expanded ? "peer_message_show_less" : "peer_message_show_more")}
        </Button>
      )}
    </>
  );
}

function PeerMessage({ id, peer }: { id: string; peer: ChatPeer }) {
  const { t } = useTexts();
  const name = peerName(peer, t);
  const copyMenu = useCopyMenu(peer.text);
  return (
    <div className="koe-chat-entry koe-chat-message" data-kind="peer" data-entry={id} data-outgoing={peer.outgoing} data-peer-kind={peer.peerKind}>
      <div className="koe-chat-peer" {...copyMenu}>
        <div className="koe-chat-peer-name">
          <Mark name={peer.outgoing ? "arrow.up.right.circle" : "arrow.down.left.circle"} label={t(peer.outgoing ? "chat_peer_to" : "chat_peer_from")} />
          {/* A message Koe sent on the user's behalf wears Koe's fox, live and in a history rebuilt after a restart alike;
              still, as on the Mac (`.still()`): a chat may show many. */}
          {peer.peerKind === "koe" && <KoeFox still className="koe-chat-peer-fox" />}
          <span data-field="peer-name">{peer.peerKind === "app" ? t(peer.outgoing ? "peer_message_to" : "peer_message_from", name) : name}</span>
        </div>
        {peer.peerKind === "app" ? <AppNotice text={peer.text} /> : <span className="koe-chat-plain">{peer.text}</span>}
      </div>
    </div>
  );
}

// --- Activity ----------------------------------------------------------------------------------------

/**
 * A tool call as the Mac paints it (apple/Shared/Views/Chat/SharedChatBubbleView.swift): a pill as wide as its
 * text, with the tool's symbol in green or red once it finished, or the spinner while it runs. When it has an input
 * or a result, the pill unfolds them; a finished edit shows its diff card below, open without a click
 * (DiffView.swift).
 */
export function ToolItem({ entry, titleOnly = false }: { entry: ToolEntry; titleOnly?: boolean }) {
  const { t } = useTexts();
  const [expanded, setExpanded] = useState(false);
  const tool = entry.tool;
  const summary = titleOnly ? null : ToolText.summary(tool.detail?.primaryInfo, tool.input);
  const input = ToolText.input(tool.input);
  const result = [tool.detail?.secondaryInfo, tool.detail?.resultInfo].filter((line): line is string => line !== undefined && line.trim() !== "");
  const hasDetail = input !== null || result.length > 0;
  const running = tool.state === "running";
  const blockedReason = toolBlockedReason(tool.state, tool.denialReason);
  const stateText = t(blockedReason === null ? toolStateKey(tool.state) : "tool_blocked_by_auto_mode");
  const approvalKey = toolApprovalKey(tool.approval);
  const approvalText = approvalKey === null ? null : t(approvalKey);
  // «Copy» copies the summary the pill shows (the tool's name when it has none); a selection in its detail too.
  const copyMenu = useCopyMenu(summary ?? tool.name);
  const head = (
    <>
      <span className="koe-chat-tool-state" data-state={tool.state} role="img" aria-label={stateText} title={stateText}>
        {running ? <Spinner /> : <Icon name={iconForTool(tool.name)} size={CHAT_ICON_SIZE} />}
      </span>
      <span className="koe-chat-tool-text">
        <span className="koe-chat-tool-name">{displayName(tool.name)}</span>
        {summary !== null && <span className="koe-chat-tool-summary">{summary}</span>}
      </span>
      {approvalText !== null && (
        <span className="koe-chat-tool-approval" data-field="tool-approval" data-approval={tool.approval} role="img" aria-label={approvalText} title={approvalText}>
          <Icon name="checkmark.shield" size={CHAT_ICON_SIZE} />
        </span>
      )}
      {hasDetail && <Icon name={expanded ? "chevron.up" : "chevron.down"} size={CHAT_ICON_SIZE} className="koe-chat-chevron" />}
    </>
  );
  return (
    <div className="koe-chat-entry koe-chat-tool" data-kind="tool" data-entry={entry.id} data-state={tool.state} {...copyMenu}>
      {hasDetail ? (
        <button
          type="button"
          className="koe-chat-tool-pill"
          data-tool-icon={running ? undefined : iconForTool(tool.name)}
          aria-expanded={expanded}
          title={t(expanded ? "hide_details" : "show_details")}
          onClick={() => setExpanded(!expanded)}
        >
          {head}
        </button>
      ) : (
        <div className="koe-chat-tool-pill" data-tool-icon={running ? undefined : iconForTool(tool.name)}>
          {head}
        </div>
      )}
      {expanded && (
        <div className="koe-chat-tool-detail" data-field="tool-detail">
          {input !== null && <DetailBlock title={t("tool_input")} text={input} />}
          {result.length > 0 && <DetailBlock title={t("tool_result")} text={result.join("\n")} />}
        </div>
      )}
      {blockedReason !== null && (
        <div className="koe-chat-tool-blocked" data-field="tool-blocked">
          <Icon name="hand.raised" size={CHAT_ICON_SIZE} className="koe-chat-tool-blocked-icon" />
          <span className="koe-chat-tool-blocked-text">
            <span className="koe-chat-tool-blocked-title">{t("tool_blocked_by_auto_mode")}</span>
            <span className="koe-chat-tool-blocked-reason" data-field="tool-blocked-reason">
              {blockedReason}
            </span>
          </span>
        </div>
      )}
      {tool.diff !== undefined && !running && <DiffCard diff={tool.diff} />}
    </div>
  );
}

/**
 * Why the agent's automatic mode blocked a call, as the engine gave it (`ChatTool.denial_reason`): only for a denied
 * call with a reason. Null otherwise, and the row stays today's denied row, with no empty reason line.
 */
export function toolBlockedReason(state: ChatToolState, reason: string | undefined): string | null {
  if (state !== "denied" || reason === undefined || reason.trim() === "") return null;
  return reason;
}

export interface DiffCardProps {
  readonly diff: Diff;
  /** Shown in the header in place of the file's name: the path, as the work thread heads an edit's diff. */
  readonly path?: string;
  /** A notice under the header: the work thread's «the diff was cut» (`Diff.truncated`). */
  readonly notice?: string | null;
  /** The linked path when the session can open it. */
  readonly fileName?: ReactNode;
  /**
   * Whether the header shows the +N/−N (by default it does). The work thread's edit rows show them on
   * their own line, so the card they open leaves them out.
   */
  readonly counts?: boolean;
}

/**
 * A file edit's diff (the Mac's `DiffView`): the file's name, its +N/−N, and its lines numbered on green and red
 * rows. More than 10 lines open folded on the first 5, with a chevron that unfolds and folds them
 * (apple/Shared/Views/Chat/ChatDiffModel.swift). The work thread heads it with the path, its notice and its file link.
 */
export function DiffCard({ diff, path: shownPath, notice = null, fileName, counts = true }: DiffCardProps) {
  const { t } = useTexts();
  const [expanded, setExpanded] = useState(false);
  const model = chatDiffModel(diff);
  const folded = model.isLong && !expanded;
  const shown = folded ? model.preview : model.lines;
  const path = model.isNewFile ? t("dot_joined", model.filePath, t("git_new_file")) : model.filePath;
  return (
    <div className="koe-chat-diff" data-field="diff" data-new-file={model.isNewFile} data-folded={folded} aria-label={t("tool_diff")} role="group">
      <div className="koe-chat-diff-header">
        <span className="koe-chat-diff-icon">
          <Icon name={model.isNewFile ? "doc.badge.plus" : "doc.badge.ellipsis"} size={CHAT_ICON_SIZE} />
        </span>
        <span className="koe-chat-diff-name" data-path={shownPath === undefined ? undefined : true} title={path}>
          {fileName ?? shownPath ?? model.fileName}
        </span>
        {counts && (
          <span className="koe-chat-diff-counts">
            {model.additions > 0 && <span data-count="added">{`+${model.additions}`}</span>}
            {model.deletions > 0 && <span data-count="removed">{`-${model.deletions}`}</span>}
          </span>
        )}
        {model.isLong && (
          <IconButton
            size="sm"
            icon={expanded ? "chevron.up" : "chevron.down"}
            label={t(expanded ? "hide_details" : "show_details")}
            data-action="toggle-diff"
            aria-expanded={expanded}
            onClick={() => setExpanded(!expanded)}
          />
        )}
      </div>
      {notice !== null && (
        <div className="koe-chat-diff-notice" data-field="diff-truncated">
          {notice}
        </div>
      )}
      <div className="koe-chat-diff-lines">
        {shown.map((line, index) => (
          <div key={index} className="koe-diff-line" data-line={line.kind}>
            <span className="koe-diff-number">{line.number}</span>
            <span className="koe-diff-prefix">{line.kind === "added" ? "+" : line.kind === "removed" ? "-" : " "}</span>
            <span className="koe-diff-text">{line.content === "" ? " " : line.content}</span>
          </div>
        ))}
      </div>
      {folded && <div className="koe-chat-diff-more">{t("lines_more", model.hiddenLineCount)}</div>}
    </div>
  );
}

/** A titled block of monospaced text that scrolls sideways; the work thread's command output heads it with its own line. */
export function DetailBlock({ title, text }: { title: ReactNode; text: string }) {
  return (
    <div className="koe-chat-detail" data-detail="text">
      {title !== null && <div className="koe-chat-detail-title">{title}</div>}
      <pre className="koe-chat-detail-text">{text}</pre>
    </div>
  );
}

/** A subagent (Task): its kind, its task, what it runs now and how many tools it ran. */
function SubagentItem({ entry }: { entry: SubagentEntry }) {
  const { t } = useTexts();
  const subagent = entry.subagent;
  const parts = [
    ...(subagent.running && subagent.currentTool !== undefined ? [t("subagent_current_tool", subagent.currentTool)] : []),
    ...(subagent.toolCount > 0 ? [t("subagent_tool_count", subagent.toolCount)] : []),
    t(subagent.running ? "subagent_working" : "subagent_finished"),
  ];
  return (
    <div className="koe-chat-entry koe-chat-subagent" data-kind="subagent" data-entry={entry.id} data-running={subagent.running}>
      <span className="koe-chat-subagent-state">{subagent.running ? <Spinner /> : <Icon name={iconForTool("agent")} size={CHAT_ICON_SIZE} />}</span>
      <span className="koe-chat-subagent-text">
        <span className="koe-chat-subagent-type">{subagentType(subagent.subagentType, t)}</span>
        {subagent.description !== undefined && <span className="koe-chat-subagent-description">{subagent.description}</span>}
        <span className="koe-chat-subagent-progress">{parts.join(" · ")}</span>
      </span>
    </div>
  );
}

/** A permission prompt as it stays in the chat: the tool, what it asked (the engine's text) and its answer. */
function PermissionItem({ entry }: { entry: PermissionEntry }) {
  const { t } = useTexts();
  const text = useEngineText();
  const permission = entry.permission;
  const message = text(permission.message).trim();
  return (
    <div className="koe-chat-entry koe-chat-permission" data-kind="permission" data-entry={entry.id} data-outcome={permission.outcome ?? "pending"}>
      <Mark name="exclamationmark.shield" />
      <span className="koe-chat-permission-tool">{t("permission_tool", permission.tool)}</span>
      <span className="koe-chat-permission-outcome">{t(permissionOutcomeKey(permission.outcome))}</span>
      {message !== "" && <span className="koe-chat-permission-message">{message}</span>}
    </div>
  );
}

/** The files a turn changed, with their added and removed lines. */
function FilesItem({ entry }: { entry: FilesEntry }) {
  const { t } = useTexts();
  return (
    <div className="koe-chat-entry koe-chat-files" data-kind="files" data-entry={entry.id}>
      <div className="koe-chat-files-title">{t("files_changed")}</div>
      <ul>
        {entry.files.files.map((file) => (
          <li key={file.path} data-status={file.status}>
            <Mark name="doc" />
            <span className="koe-chat-file-path">{file.path}</span>
            <span className="koe-chat-file-lines">{t("file_change_lines", file.additions, file.deletions)}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** A status line (cancelled, compacted, session started…), centred. */
function StatusItem({ entry }: { entry: StatusEntry }) {
  const { t } = useTexts();
  const text = useEngineText();
  return (
    <div className="koe-chat-entry koe-chat-status" data-kind="status" data-entry={entry.id} data-code={entry.status.code}>
      <Mark name="info.circle" />
      <span>{statusText(entry, t, text)}</span>
    </div>
  );
}

/** An error of the agent: its message in the app's language; «Error» when it comes out blank. */
function ErrorItem({ id, message }: { id: string; message: Text }) {
  const { t } = useTexts();
  const text = useEngineText();
  const shown = text(message).trim();
  if (message.code === "agent_terminal_unavailable") {
    return <PeerMessage id={id} peer={{ messageId: id, peerKind: "app", outgoing: false, text: shown }} />;
  }
  return (
    <div className="koe-chat-entry koe-chat-error" data-kind="error" data-entry={id} role="note">
      <Mark name="exclamationmark.triangle" label={t("chat_error")} />
      <span className="koe-chat-plain">{shown === "" ? t("chat_error") : shown}</span>
    </div>
  );
}

/** An item of a kind this app does not know: kept in its place and named, never dropped. */
function UnknownItem({ entry }: { entry: UnknownEntry }) {
  const { t } = useTexts();
  return (
    <div className="koe-chat-entry koe-chat-status" data-kind="unknown" data-entry={entry.id} data-item-kind={entry.itemKind}>
      <Mark name="info.circle" />
      <span>{t("chat_unknown_item", entry.itemKind)}</span>
    </div>
  );
}
