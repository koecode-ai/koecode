/*
 * The chat's work thread: the blocks of `threadBlocks` (chatThread.ts) as the chat draws them, the counterpart of the
 * Apple apps' apple/Shared/Views/Chat/ChatThreadViews.swift. The user's prompt in its bubble
 * and the agent's text without one (ChatEntries.tsx), and between them what the agent did: one line per step in a
 * card, with the icon of its kind, its tool name and object, its counts or duration, the option chosen in grey and its
 * state on the leading icon. A step opens only when its model says so: a group to its paths, an edit to
 * today's diff card, a command to its output in today's detail block. Thinking shares the working clock. Every turn ends with its line:
 * «9:33–9:37 · 4 min · 9 pasos», or «Trabajando · 1 min 4 s» while it works. The permission
 * the agent waits on is a card where its call is, with a button per option; answered, it is its call's step. The views
 * only draw: every text, whether a step opens and whether it starts open come from the row models (threadRows.ts).
 */
import { Button, Icon, type IconName, Spinner, useApp } from "@koe/shell";
import { type SessionRef, type ToolEntry, decisionOfOption } from "@koe/state";
import { useTexts } from "@koe/texts";
import { createContext, Fragment, useContext, type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import type { PermissionCard } from "../chatModel";
import { useEngineText } from "../engineText";
import { CHAT_ICON_SIZE, ChatEntryView, DetailBlock, DiffCard, ToolItem, messageTime } from "./ChatEntries";
import type { ThreadBlock, ThreadStep, ThreadTurnMeta } from "./chatThread";
import { useOpenInFiles } from "./openInFiles";
import { useAnswering } from "./PromptCards";
import {
  type ThreadCommandRow,
  type ThreadCounts,
  type ThreadEditRow,
  ThreadFormat,
  type ThreadGroupRow,
  type ThreadFile,
  type ThreadStepState,
  type ThreadToolRow,
  stepStateLabel,
  threadPermissionButtons,
  threadPermissionPrompt,
  threadStepRow,
  threadTurnLineShown,
} from "./threadRows";
import { useWholeCalls } from "./wholeCalls";

export interface ThreadBlockProps {
  /** The thread's blocks and the position to draw. */
  readonly blocks: readonly ThreadBlock[];
  readonly index: number;
  /** The user's turn works or compacts (not while it waits for the user): its line counts. */
  readonly processing: boolean;
  /** Its engine is connected: a prompt still going out is not «En cola». */
  readonly online: boolean;
  /** Sends a prompt that was not sent again, with its same id. */
  readonly onRetry: (messageId: string) => void;
  /** The session the chat is of: its links' rule and its Files tab. */
  readonly session: SessionRef;
  /** The session's pending permission, for the one block its card goes in (`permissionCardBlockId`); null for every other. */
  readonly permission: PermissionCard | null;
}

/** Attach only an adjacent working line. Keep the original block list and its indices intact. */
function workingFooter(blocks: readonly ThreadBlock[], index: number) {
  const next = blocks[index + 1];
  return blocks[index]?.block === "steps" && next?.block === "meta" && next.meta.working ? next.meta : null;
}

/** One block of the work thread. */
export function ThreadBlockView({ blocks, index, processing, online, onRetry, session, permission }: ThreadBlockProps) {
  const block = blocks[index];
  if (block === undefined) return null;
  switch (block.block) {
    case "user":
    case "text":
    case "row":
      return <ChatEntryView entry={block.entry} online={online} onRetry={onRetry} session={session} />;
    case "steps":
      return <ThreadSteps block={block} session={session} footer={workingFooter(blocks, index)} processing={processing} />;
    case "permission":
      // Only the session's pending request has a card; an entry whose answer is on its way draws nothing until it comes
      // back answered, as its call's step.
      return permission === null ? null : <PermissionCardView block={block} card={permission} session={session} />;
    case "meta":
      return workingFooter(blocks, index - 1) ? null : <TurnLineView meta={block.meta} processing={processing} />;
  }
}

export function ThreadSteps({ block, session, footer, processing }: {
  block: Extract<ThreadBlock, { block: "steps" }>;
  session: SessionRef;
  footer: ThreadTurnMeta | null;
  processing: boolean;
}) {
  const { steps } = block;
  return (
    <div className="koe-thread-steps" data-block="steps">
      {steps.map((step) => (
        <ThreadStepView key={step.id} step={step} session={session} />
      ))}
      {footer && <TurnLineView meta={footer} processing={processing} />}
    </div>
  );
}

function ThreadStepView({ step, session }: { step: ThreadStep; session: SessionRef }) {
  const { t } = useTexts();
  const engineText = useEngineText();
  const row = threadStepRow(t, step, engineText);
  const titleOnly = useContext(ACPToolTitles);
  const calls = step.step === "group" ? step.calls : step.step === "tool" ? [step.call] : [];
  const start = calls.reduce<number | null>((first, call) =>
    call.tool.state === "running" && (first === null || call.ts < first) ? call.ts : first, null);
  return <StepStart.Provider value={start}>{renderStep()}</StepStart.Provider>;

  function renderStep() {
    switch (row.row) {
      case "group":
        return <GroupStep session={session} row={row} calls={calls} />;
      case "edit":
        return <EditStep row={row} session={session} />;
      case "command":
        return <CommandStep session={session} row={row} calls={calls} />;
      case "tool":
        return <ToolStep session={session} row={row} />;
      case "call":
        // A call without `kind`: today's tool row, as it was, with the option chosen when it asked.
        return (
          <div className="koe-thread-step" data-step={row.id} data-row="call">
            <ToolItem entry={row.entry} titleOnly={titleOnly} />
            <StepAnswer answer={row.answer} />
          </div>
        );
    }
  }
}

function StepAnswer({ answer }: { answer: string | null }) {
  return answer === null ? null : <span className="koe-thread-answer">{answer}</span>;
}

const StepStart = createContext<number | null>(null);

function StepClock({ start }: { start: number }) {
  const marker = useRef<HTMLSpanElement>(null);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    let timer: number | undefined;
    let visible = false;
    function tick() {
      window.clearTimeout(timer);
      if (!visible || document.hidden) return;
      const time = Date.now();
      setNow(time);
      timer = window.setTimeout(tick, time < start + 10000 ? start + 10000 - time : 1000 - (time - start) % 1000);
    }
    if (typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver(([entry]) => {
      visible = entry?.isIntersecting === true;
      tick();
    });
    observer.observe(marker.current!.parentElement!);
    document.addEventListener("visibilitychange", tick);
    return () => {
      observer.disconnect();
      document.removeEventListener("visibilitychange", tick);
      window.clearTimeout(timer);
    };
  }, [start]);
  const elapsed = now - start;
  return <span ref={marker} className="koe-thread-secondary" data-field={elapsed >= 10000 ? "duration" : undefined}>
    {elapsed >= 10000 && ThreadFormat.duration(Math.floor(elapsed / 1000) * 1000)}
  </span>;
}

/** Whether a step is open: what its model says it starts as, until the user opens or closes it. Never when it cannot open. */
function useOpen(opens: boolean, opensByDefault: boolean): [boolean, () => void] {
  const [chosen, setChosen] = useState<boolean | null>(null);
  const open = opens && (chosen ?? opensByDefault);
  return [open, () => setChosen(!open)];
}

function FileName({ session, file, text }: { session: SessionRef; file: ThreadFile; text: string }) {
  const { t } = useTexts();
  const open = useOpenInFiles();
  return (
    <button type="button" className="koe-thread-file" data-action="open-in-files" title={file.path}
      aria-label={`${t("thread_open_in_files")} ${file.path}`} onClick={() => open(session, file.path, file.line ?? undefined)}>
      {text}
    </button>
  );
}

export const ACPToolTitles = createContext(false);

interface StepLineProps {
  readonly id: string;
  readonly kind: "group" | "edit" | "command" | "tool";
  readonly icon: IconName;
  readonly name: string;
  readonly verb: string | null;
  readonly group?: ThreadGroupRow;
  readonly object: string | null;
  /** The object is a path or a command: monospaced. */
  readonly mono?: boolean;
  readonly onClip?: (clipped: boolean) => void;
  readonly fileName?: { session: SessionRef; file: ThreadFile } | null;
  /** Counts, duration and the option chosen, before the state. */
  readonly trail?: ReactNode;
  readonly state: ThreadStepState;
  readonly failure?: string | null;
  readonly opens: boolean;
  readonly open: boolean;
  readonly onToggle: () => void;
  /** What it opens to. */
  readonly children?: ReactNode;
}

/** A step's line in the card, a disclosure when it opens, and what it opens to below it. */
function StepLine({ id, kind, icon, name, verb, group, object, fileName, mono = false, onClip, trail, state, failure, opens, open, onToggle, children }: StepLineProps) {
  const { t } = useTexts();
  const status = stepStateLabel(t, state);
  const titleOnly = useContext(ACPToolTitles);
  const linkTitle = fileName && (titleOnly || name === object);
  const start = useContext(StepStart);
  const label = useRef<HTMLSpanElement>(null);
  useLayoutEffect(() => {
    if (!onClip || !object) return;
    const target = label.current?.querySelector<HTMLElement>(object === name ? ".koe-thread-verb" : ".koe-thread-object");
    if (!target || /[\r\n]/.test(object)) {
      onClip(true);
      return;
    }
    const measure = () => onClip(target.scrollWidth > target.clientWidth);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(measure);
    observer.observe(target);
    document.fonts?.addEventListener("loadingdone", measure);
    return () => {
      observer.disconnect();
      document.fonts?.removeEventListener("loadingdone", measure);
    };
  }, [onClip, object, name, titleOnly, opens]);
  const linkedDisclosure = opens && !!fileName;
  const head = (
    <>
      <span className="koe-thread-lead" role="img" aria-hidden={linkedDisclosure || undefined} aria-label={linkedDisclosure ? undefined : status}>
        <Icon name={icon} size={CHAT_ICON_SIZE} />
      </span>
      <span ref={label} className="koe-thread-label">
        {verb && !linkedDisclosure && <span className="koe-thread-spoken">{verb}</span>}
        {group && titleOnly ? <span className="koe-thread-verb" aria-hidden="true">{group.acpTitle}</span> : (group?.parts ?? [{ name, object }]).map((part, index) => (
          <Fragment key={part.name}>
            {index > 0 && <span aria-hidden="true">·</span>}
            <span className="koe-thread-verb" aria-hidden={verb && !linkTitle ? true : undefined}>
              {linkTitle ? <FileName {...fileName} text={part.name} /> : part.name}
            </span>
            {!titleOnly && part.object !== null && part.object !== part.name && (
              <span className="koe-thread-object" aria-hidden={group ? true : undefined} data-mono={mono || undefined} title={part.object}>
                {fileName ? <FileName {...fileName} text={part.object} /> : part.object}
              </span>
            )}
          </Fragment>
        ))}
      </span>
      {start !== null && <StepClock start={start} />}
      {trail}
      {failure && <span className="koe-thread-exit" aria-hidden={failure === status || undefined}>{failure}</span>}
      {opens && !fileName && <Icon name="chevron.right" size={CHAT_ICON_SIZE} className="koe-thread-chevron" />}
    </>
  );
  return (
    <div className="koe-thread-step" data-step={id} data-row={kind} data-state={state} data-open={open}>
      {linkedDisclosure ? (
        <div className="koe-thread-line koe-thread-linked">
          {head}
          <button type="button" className="koe-thread-disclosure" aria-expanded={open}
            aria-label={[ThreadFormat.disclosureLabel(t, open), verb, object, status].filter(Boolean).join(" ")}
            onClick={onToggle}>
            <Icon name="chevron.right" size={CHAT_ICON_SIZE} className="koe-thread-chevron" />
          </button>
        </div>
      ) : opens ? (
        <button type="button" className="koe-thread-line" aria-expanded={open} title={ThreadFormat.disclosureLabel(t, open)} onClick={onToggle}>
          {head}
        </button>
      ) : (
        <div className="koe-thread-line">{head}</div>
      )}
      {open && <div className="koe-thread-detail">{children}</div>}
    </div>
  );
}

function StepOutput({ row, clipped = false }: { clipped?: boolean; row: ThreadCommandRow | ThreadToolRow | ThreadEditRow }) {
  const prompt = clipped && "prompt" in row ? row.prompt : null;
  if (row.output === null) return prompt && <DetailBlock title={null} text={prompt} />;
  const title = prompt !== null || row.lastLines !== null ? (
    <span className="koe-thread-output-head">
      {prompt && <span className="koe-thread-prompt">{prompt}</span>}
      {row.lastLines !== null && <span className="koe-thread-last-lines">{row.lastLines}</span>}
    </span>
  ) : null;
  return <DetailBlock title={title} text={row.output} />;
}

/** Reads and searches in a row: «Leyó 3 archivos y buscó «X»», open to the paths with their lines. */
function GroupStep({ row, session, calls }: { row: ThreadGroupRow; session: SessionRef; calls: readonly ToolEntry[] }) {
  const [open, toggle] = useOpen(row.opens, row.opensByDefault);
  const whole = useWholeCalls(session, calls, open);
  return (
    <StepLine id={row.id} kind="group" icon={row.icon} group={row}
      name="" verb={[row.title, row.detail].filter(Boolean).join(" ")} object={null} state={row.state} opens={row.opens} open={open} onToggle={toggle}>
      <ul className="koe-thread-files" data-field="group-entries">
        {row.entries.map((entry) => (
          <li key={entry.id} data-search={entry.isSearch || undefined}>
            <span className="koe-thread-file-path">{entry.file ? <FileName session={session} file={entry.file} text={entry.text} /> : entry.text}</span>
            {entry.detail !== null && <span className="koe-thread-file-detail">{entry.detail}</span>}
          </li>
        ))}
      </ul>
      {whole}
    </StepLine>
  );
}

/** An edit: «Editó nombre +N −M», open to today's diff card headed by its path, its notice and output. */
function EditStep({ row, session }: { row: ThreadEditRow; session: SessionRef }) {
  const [open, toggle] = useOpen(row.opens, row.opensByDefault);
  const path = row.path;
  const trail = (
    <>
      {row.counts !== null && <Counts counts={row.counts} />}
      <StepAnswer answer={row.answer} />
    </>
  );
  return (
    <StepLine id={row.id} kind="edit" icon={row.look.icon} name={row.look.name} verb={row.look.verb} object={row.name} fileName={row.file && { session, file: row.file }} mono failure={row.failure} trail={trail} state={row.state} opens={row.opens} open={open} onToggle={toggle}>
      {row.diff !== null && (
        <DiffCard
          diff={row.diff}
          counts={false}
          {...(path === null ? {} : { path })}
          notice={row.truncatedNotice}
          fileName={row.file && <FileName session={session} file={row.file} text={row.file.path} />}
        />
      )}
      <StepOutput row={row} />
    </StepLine>
  );
}

/** A command opens to the output and any command the header could not show in full. */
function CommandStep({ row, session, calls }: { row: ThreadCommandRow; session: SessionRef; calls: readonly ToolEntry[] }) {
  const [clipped, setClipped] = useState(false);
  const opens = row.opens || clipped;
  const [open, toggle] = useOpen(opens, row.opensByDefault);
  const whole = useWholeCalls(session, calls, open);
  return (
    <StepLine
      id={row.id}
      kind="command"
      icon={row.look.icon}
      name={row.look.name} verb={row.look.verb}
      object={row.command}
      mono
      trail={<StepAnswer answer={row.answer} />}
      failure={row.failure}
      state={row.state}
      opens={opens} onClip={setClipped}
      open={open}
      onToggle={toggle}
    >
      <StepOutput row={row} clipped={clipped} />
      {whole}
    </StepLine>
  );
}

/** Any other step: its verb (none for a kind the thread has no verb for) and object and optional output. */
function ToolStep({ row, session }: { row: ThreadToolRow; session: SessionRef }) {
  const [open, toggle] = useOpen(row.opens, row.opensByDefault);
  return (
    <StepLine
      id={row.id}
      kind="tool"
      icon={row.look.icon}
      name={row.look.name} verb={row.look.verb}
      object={row.object}
      fileName={row.file && { session, file: row.file }}
      trail={<StepAnswer answer={row.answer} />}
      failure={row.failure}
      state={row.state}
      opens={row.opens}
      open={open}
      onToggle={toggle}
    >
      <StepOutput row={row} />
    </StepLine>
  );
}

/** «+N» in green and «−M» in red. */
function Counts({ counts }: { counts: ThreadCounts }) {
  return (
    <span className="koe-thread-counts">
      {counts.added !== null && <span data-count="added">{counts.added}</span>}
      {counts.removed !== null && <span data-count="removed">{counts.removed}</span>}
    </span>
  );
}

/**
 * The permission the agent waits on, in the thread where its call is (the Mac's SharedPermissionPromptView): the orange
 * border and tint of the prompt cards and the shield, its title with the command, the diff or the tool and what the
 * agent asks, and a button per option with the agent's names (else Permitir, Siempre, Rechazar): the first filled with
 * the accent, a rejection in red. A button sends its option (`answerPermissionOption`); while the answer is on its way
 * the buttons are disabled, and a refusal says why and gives them back.
 */
function PermissionCardView({ block, card, session }: { block: Extract<ThreadBlock, { block: "permission" }>; card: PermissionCard; session: SessionRef }) {
  const { t } = useTexts();
  const app = useApp();
  const engineText = useEngineText();
  const { answered, answer } = useAnswering();
  const prompt = threadPermissionPrompt(t, block, engineText);
  const whole = useWholeCalls(session, block.call === null ? [] : [block.call], prompt.prompt !== null);
  const buttons = threadPermissionButtons(t, card.options ?? block.entry.permission.options, card.allowAlways);
  const busy = answered(card.requestId);
  const disabled = busy || !card.canAnswer;
  return (
    <section
      className="koe-thread-permission"
      data-block="permission"
      data-permission-card={block.id}
      data-prompt="permission"
      data-prompt-id={card.requestId}
      aria-busy={busy}
      aria-label={prompt.title}
    >
      <header className="koe-thread-permission-head">
        <Icon name="exclamationmark.shield" className="koe-prompt-icon" />
        <span className="koe-thread-permission-title">{prompt.title}</span>
      </header>
      {prompt.prompt !== null && <pre className="koe-thread-permission-command">{prompt.prompt}</pre>}
      {whole}
      {prompt.diff !== null && <DiffCard diff={prompt.diff} path={prompt.diff.filePath} notice={prompt.diff.truncated === true ? t("thread_diff_truncated") : null} />}
      {prompt.tool !== null && (
        <div className="koe-thread-permission-subject">
          <span className="koe-thread-permission-tool">{prompt.tool}</span>
          {prompt.message !== null && <span className="koe-prompt-message">{prompt.message}</span>}
        </div>
      )}
      <div className="koe-thread-permission-buttons">
        {buttons.map((button) => (
          <Button
            key={button.option.optionId}
            variant={button.style === "primary" ? "primary" : "default"}
            className="koe-thread-permission-option"
            data-option={button.option.optionId}
            data-kind={button.option.kind}
            data-style={button.style}
            disabled={disabled}
            onClick={() =>
              answer(
                card.requestId,
                { ref: session, requestId: card.requestId, answer: { kind: "permission", granted: decisionOfOption(button.option.kind) !== "deny" } },
                () => app.dispatcher.answerPermissionOption(session, card.requestId, button.option),
              )
            }
          >
            {button.title}
          </Button>
        ))}
      </div>
    </section>
  );
}

/** The clock, ticked each second while `ticking`. */
function useNow(ticking: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!ticking) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [ticking]);
  return now;
}

/** The turn's line at its end, in the caption style: «9:33–9:37 · 4 min · 9 pasos»; «Trabajando · 1 min 4 s» with the spinner while it works. */
function TurnLineView({ meta, processing }: { meta: ThreadTurnMeta; processing: boolean }) {
  const { t, language } = useTexts();
  const now = useNow(meta.working && processing);
  const line = threadTurnLineShown(t, meta, processing, now, (ms) => messageTime(ms, language));
  if (line === null) return null;
  return line.isWorking ? (
    <div className="koe-thread-meta" data-block="meta" data-working="true" data-processing="user" role="status">
      <Spinner />
      <span>{line.text}</span>
    </div>
  ) : (
    <div className="koe-thread-meta" data-block="meta" data-working="false">
      {line.text}
    </div>
  );
}
