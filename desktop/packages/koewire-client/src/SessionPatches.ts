import { KoeValue, Session, SessionChanges, type SessionPatch } from "@koecode/koewire";

type Fields = ReadonlyMap<string, KoeValue>;

function fieldsOf(session: Session): Map<string, KoeValue> {
  return new Map(KoeValue.asMap(Session.toValue(session)) ?? []);
}

/**
 * What changed between two versions of one session, as a `session.patch` tells it: the fields whose
 * value changed or that appeared (`changes`), and those that went (`unset`). `id` and `rev` are not
 * fields of the patch. Whoever tells a session's changes as patches writes them with this (the fake
 * engine's scenarios). {@link patched} applies them.
 */
export class SessionDiff {
  readonly changes: Fields;
  readonly unset: readonly string[];

  constructor(before: Session, after: Session) {
    const old = fieldsOf(before);
    const next = fieldsOf(after);
    for (const fields of [old, next]) {
      fields.delete("id");
      fields.delete("rev");
    }
    const changes = new Map<string, KoeValue>();
    for (const [key, value] of next) {
      const was = old.get(key);
      if (was === undefined || !KoeValue.equals(was, value)) changes.set(key, value);
    }
    this.changes = changes;
    this.unset = [...old.keys()].filter((key) => !next.has(key));
  }

  /** Whether no field changed: there is nothing to tell. */
  get isEmpty(): boolean {
    return this.changes.size === 0 && this.unset.length === 0;
  }

  /** The `session.patch` of session `sessionId` that takes it to `rev`. */
  patch(sessionId: string, rev: number): SessionPatch {
    return {
      type: "session.patch",
      sessionId,
      rev,
      changes: SessionChanges.fromValue(KoeValue.obj(this.changes)),
      ...(this.unset.length === 0 ? {} : { unset: this.unset }),
    };
  }
}

function decodedOrNull(fields: Fields): Session | null {
  try {
    return Session.fromValue(KoeValue.obj(fields));
  } catch {
    return null;
  }
}

function without(fields: Fields, gone: Iterable<string>): Map<string, KoeValue> {
  const left = new Map(fields);
  for (const name of gone) left.delete(name);
  return left;
}

/**
 * `session` with a `session.patch` applied: the fields present in `changes` take their new value, those
 * named in `unset` become absent, and the revision becomes `rev`. Done over the wire form, as
 * {@link SessionDiff} writes it, so a field added to the schema needs nothing here. A name in `unset`
 * that is not an optional field of this version's `Session` (one it does not know yet, or a required
 * one) is ignored.
 */
export function patched(session: Session, rev: number, changes: SessionChanges, unset?: readonly string[]): Session {
  const fields = fieldsOf(session);
  for (const [key, value] of KoeValue.asMap(SessionChanges.toValue(changes)) ?? []) fields.set(key, value);
  fields.set("rev", KoeValue.int(rev));
  const gone = (unset ?? []).filter((name) => fields.has(name));
  if (gone.length === 0) return Session.fromValue(KoeValue.obj(fields));
  return (
    decodedOrNull(without(fields, gone)) ??
    // Some name is required here: only the optional ones go.
    Session.fromValue(KoeValue.obj(without(fields, gone.filter((name) => decodedOrNull(without(fields, [name])) !== null))))
  );
}
