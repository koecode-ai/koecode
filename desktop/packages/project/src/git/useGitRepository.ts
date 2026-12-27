/*
 * The hooks over the app's shared git states: a repository's state while a view shows it (the Git tab), and a
 * session's summaries (the status bar's slot). Both start only once the engine has been
 * connected, so a session with its engine away asks nothing.
 */
import { useApp, useEngine } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";
import { type GitRepoState, gitRepositoriesOf } from "./GitRepositories";
import { type SessionGitSummaries, gitSummariesOf } from "./GitSummaries";

/** Whether `engineId` has been connected while the view lived (what this app may call on it is known from then on). */
function useReached(engineId: string): boolean {
  const connected = useEngine(engineId)?.isConnected === true;
  const [reached, setReached] = useState(connected);
  if (connected && !reached) setReached(true);
  return reached;
}

/**
 * The state of `repoRoot` of `ref`'s session while the view lives (undefined without a repository, or before the
 * engine is reached), watched and kept up to date through {@link gitRepositoriesOf}.
 */
export function useGitRepository(ref: SessionRef, repoRoot: string | undefined): GitRepoState | undefined {
  const app = useApp();
  const reached = useReached(ref.engineId);
  const [state, setState] = useState<{ key: string; state: GitRepoState } | undefined>(undefined);
  const { engineId, sessionId } = ref;
  const key = `${refKey(ref)}\n${repoRoot ?? ""}`;

  useEffect(() => {
    if (!reached || repoRoot === undefined || !app.context.canCall(engineId, RpcMethods.GitChanges.name)) return;
    const repositories = gitRepositoriesOf(app);
    const scope = { sessionId };
    const leave = repositories.observe(engineId, scope, repoRoot, (next) => setState({ key, state: next }));
    const now = repositories.state(engineId, scope, repoRoot);
    if (now !== undefined) setState({ key, state: now });
    return leave;
  }, [app, key, engineId, sessionId, repoRoot, reached]);

  return state?.key === key ? state.state : undefined;
}

/**
 * `ref`'s repositories and their summaries (undefined until known; empty without a repository), remembering the
 * session from now on (its summaries follow its `git.changed` while the app runs). With `remember: false` it only
 * reads what the app already knows, with no `git.*`.
 */
export function useGitSummaries(ref: SessionRef, o: { readonly remember?: boolean } = {}): SessionGitSummaries {
  const app = useApp();
  const reached = useReached(ref.engineId);
  const summaries = gitSummariesOf(app);
  const key = refKey(ref);
  const remember = o.remember !== false;

  useEffect(() => {
    if (reached && remember) summaries.remember(ref);
    // `key` names the ref.
  }, [summaries, key, reached, remember]);

  const subscribe = useCallback((listener: () => void) => summaries.subscribe(ref, listener), [summaries, key]);
  const read = useCallback(() => summaries.summaries(ref), [summaries, key]);
  return useSyncExternalStore(subscribe, read, read);
}
