/*
 * What the Files tab remembers per session while the app lives: the {@link FilesModel} of each
 * `SessionRef`, with its open files, the active one, the expanded folders, each file's place and its unsaved text.
 * The tab takes it back when it shows again (another session, another tab, and back). A session whose folder changed
 * gets a new one (another tree); a session gone for good takes its own with it ({@link onSessionsGone}). A model
 * forgotten stops its downloads and removes its copies ({@link FilesModel.dispose}).
 */
import type { ReadonlyState } from "@koe/koewire-client";
import { type ClientStore, type SessionRef, refKey } from "@koe/state";
import { onSessionsGone } from "../common/sessionsGone";
import { type UnsavedText, UnsavedTexts } from "../common/unsavedTexts";
import type { FilesModel } from "./FilesModel";

interface Kept {
  readonly ref: SessionRef;
  readonly root: string;
  readonly model: FilesModel;
  /** Stops hearing the model. */
  readonly stop: () => void;
}

export class FilesMemory {
  private readonly kept = new Map<string, Kept>();
  private readonly unsavedTexts = new UnsavedTexts();

  constructor(client: ClientStore) {
    onSessionsGone(client, (isGone) => {
      for (const [key, { ref }] of [...this.kept]) if (isGone(ref.engineId, ref.sessionId)) this.forget(key);
      this.listUnsaved();
    });
  }

  /** The files edited and not saved, of every session. */
  get unsaved(): ReadonlyState<readonly UnsavedText[]> {
    return this.unsavedTexts.all;
  }

  /** The model of `ref` for the folder `root`: the one kept, or `create()`'s, kept from now on. */
  model(ref: SessionRef, root: string, create: () => FilesModel): FilesModel {
    const key = refKey(ref);
    const kept = this.kept.get(key);
    if (kept !== undefined && kept.root === root) return kept.model;
    this.forget(key);
    const model = create();
    this.kept.set(key, { ref, root, model, stop: model.subscribe(() => this.listUnsaved()) });
    this.listUnsaved();
    return model;
  }

  /** Whether `ref` has a model kept (the tests'). */
  has(ref: SessionRef): boolean {
    return this.kept.has(refKey(ref));
  }

  private forget(key: string): void {
    const kept = this.kept.get(key);
    if (kept === undefined) return;
    this.kept.delete(key);
    kept.stop();
    kept.model.dispose();
  }

  private listUnsaved(): void {
    this.unsavedTexts.set([...this.kept.values()].flatMap(({ ref, model }) => model.snapshot.open.filter((file) => file.dirty).map(({ path }) => ({ ref, path }))));
  }
}

const byClient = new WeakMap<ClientStore, FilesMemory>();

/** The Files tab's memory of the app whose state is `client`. */
export function filesMemoryOf(client: ClientStore): FilesMemory {
  let memory = byClient.get(client);
  if (memory === undefined) {
    memory = new FilesMemory(client);
    byClient.set(client, memory);
  }
  return memory;
}
