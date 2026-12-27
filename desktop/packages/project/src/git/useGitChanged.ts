/*
 * A view that refreshes with the session's repositories: while it is on screen it follows every repository
 * `git.repos` gives for the session's folder through the app's {@link gitWatchesOf}, and `onChanged` runs on each
 * `git.changed` of one of them (and after a reconnection). Nothing before the engine's first connection. The repositories
 * are asked once the engine has been connected; a later drop does not stop following them (the watches are asked
 * again on the next connection).
 */
import { useApp, useEngine } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { RpcMethods } from "@koecode/koewire";
import { useEffect, useRef, useState } from "react";
import { gitWatchesOf } from "./GitWatches";

export function useGitChanged(ref: SessionRef, onChanged: () => void): void {
  const app = useApp();
  const connected = useEngine(ref.engineId)?.isConnected === true;
  const [reached, setReached] = useState(connected);
  if (connected && !reached) setReached(true);
  const listener = useRef(onChanged);
  listener.current = onChanged;
  const key = refKey(ref);
  const { engineId, sessionId } = ref;

  useEffect(() => {
    if (!reached || !app.context.canCall(engineId, RpcMethods.GitRepos.name)) return;
    let gone = false;
    const leaves: (() => void)[] = [];
    void app.dispatcher.request(engineId, RpcMethods.GitRepos, { sessionId }).then((result) => {
      if (gone || result.kind !== "done") return;
      for (const repo of result.value.repos) leaves.push(gitWatchesOf(app.client).follow(engineId, { sessionId, repoRoot: repo.root }, () => listener.current()).leave);
    });
    return () => {
      gone = true;
      for (const leave of leaves) leave();
    };
    // `key` names the session (engine and id).
  }, [app, key, engineId, sessionId, reached]);
}
