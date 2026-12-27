/**
 * The ids a form gives to what it creates (`id` of `session.create`, `project.create`, `task.create` and `knowledge.save`). The
 * form keeps one of these while it is open: asked again with the same content, after an answer that did not arrive,
 * it gives the same id and the engine returns what it made the first time. Changed content is another creation.
 */
export class CreationId {
  private last: { readonly content: string; readonly id: string } | null = null;

  private readonly newId: () => string;

  constructor(newId: () => string = () => crypto.randomUUID()) {
    this.newId = newId;
  }

  /** The id for `content`, all that the call sends. */
  for(content: unknown): string {
    const text = JSON.stringify(content);
    if (this.last?.content !== text) this.last = { content: text, id: this.newId() };
    return this.last.id;
  }

  /** What was asked is made: asking for the same again is another one. */
  done(): void {
    this.last = null;
  }
}
