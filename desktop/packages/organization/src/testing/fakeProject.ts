/*
 * The project's changes of the fake engine: `project.set_context`, `project.update`,
 * `project.set_image`, `project.image` and `project.delete`, each change publishing `project.upsert` with a higher `rev`, as the engine
 * does them (engine/internal/server/project_*.go, internal/session/project_context.go):
 * - the context is cleaned (control characters but new line and tab dropped, trimmed, its first 8000
 *   characters), saved only when it changes, by `user`; empty is none;
 * - `update` trims each field and refuses an empty one; a new icon drops the custom icon and the picture;
 * - `set_image` takes a PNG, JPEG or GIF (anything else is `invalid_params`) and keeps it as it came (the
 *   engine scales it to a PNG); without bytes it removes the picture;
 * - `delete` removes the project (`project.removed`) and keeps its sessions, outside any project.
 * The tests give it to `new FakeEngine({ domains: [fakeProject()], projects: [...] })`; nothing here ships.
 */
import { type FakeDomain, type FakeEngineContext, type FakeMethodHandler, FakeRpcError, fakeMethod } from "@koe/testing";
import { type Project, RpcMethods } from "@koecode/koewire";

/** The most characters a project's context keeps. */
export const MAX_PROJECT_CONTEXT = 8000;

/** A context as the engine stores it; undefined when nothing is left. */
export function cleanContext(text: string): string | undefined {
  const cleaned = [...text.replace(/[\p{Cc}\p{Cf}]/gu, (c) => (c === "\n" || c === "\t" ? c : "")).trim()].slice(0, MAX_PROJECT_CONTEXT).join("");
  return cleaned === "" ? undefined : cleaned;
}

/** Whether `bytes` start as a PNG, a JPEG or a GIF. */
export function isPicture(bytes: Uint8Array): boolean {
  const starts = (...magic: number[]) => magic.every((byte, index) => bytes[index] === byte);
  return starts(0x89, 0x50, 0x4e, 0x47) || starts(0xff, 0xd8, 0xff) || starts(0x47, 0x49, 0x46, 0x38);
}

async function sha256(bytes: Uint8Array): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes as Uint8Array<ArrayBuffer>));
  return [...digest].map((byte) => byte.toString(16).padStart(2, "0")).join("");
}

/** The fake engine's project changes; {@link FakeProject.pictures} for the tests. */
export class FakeProject implements FakeDomain {
  readonly id = "project";
  readonly methods: Readonly<Record<string, FakeMethodHandler>>;
  /** The picture of each project, by id, as it was set. */
  readonly pictures = new Map<string, Uint8Array>();

  constructor() {
    const M = RpcMethods;
    this.methods = {
      [M.ProjectSetContext.name]: fakeMethod(M.ProjectSetContext, ({ projectId, context }, ctx) => {
        const project = ctx.state.project(projectId);
        if (project === undefined) return notFound(projectId);
        const next = cleanContext(context);
        if ((project.context ?? "") === (next ?? "")) return { project };
        const { context: _, contextUpdatedBySession: __, ...rest } = project;
        return {
          project: this.save(ctx, { ...rest, ...(next === undefined ? {} : { context: next }), contextUpdatedAt: ctx.engine.clock(), contextUpdatedBy: "user" }),
        };
      }),
      [M.ProjectUpdate.name]: fakeMethod(M.ProjectUpdate, ({ projectId, name, color, icon }, ctx) => {
        const fields = { name: name?.trim(), color: color?.trim(), icon: icon?.trim() };
        for (const [field, value] of Object.entries(fields)) if (value === "") return new FakeRpcError("invalid_params", `${field}: empty`);
        const project = ctx.state.project(projectId);
        if (project === undefined) return notFound(projectId);
        let next: Project = { ...project, ...(fields.name === undefined ? {} : { name: fields.name }), ...(fields.color === undefined ? {} : { color: fields.color }) };
        if (fields.icon !== undefined) {
          const { customIcon: _, image: __, ...rest } = next;
          next = { ...rest, icon: fields.icon };
          this.pictures.delete(projectId);
        }
        return { project: this.save(ctx, next) };
      }),
      [M.ProjectSetImage.name]: fakeMethod(M.ProjectSetImage, async ({ projectId, data }, ctx) => {
        const project = ctx.state.project(projectId);
        if (project === undefined) return notFound(projectId);
        if (data === undefined || data.length === 0) {
          this.pictures.delete(projectId);
          const { image: _, ...rest } = project;
          return { project: this.save(ctx, rest) };
        }
        if (!isPicture(data)) return new FakeRpcError("invalid_params", "not an image");
        this.pictures.set(projectId, data);
        return { project: this.save(ctx, { ...project, image: { hash: await sha256(data), bytes: data.length } }) };
      }),
      [M.ProjectDelete.name]: fakeMethod(M.ProjectDelete, ({ projectId }, ctx) => {
        if (ctx.state.project(projectId) === undefined) return notFound(projectId);
        this.pictures.delete(projectId);
        for (const session of ctx.state.sessions.filter((s) => s.projectId === projectId)) {
          const { projectId: _, ...loose } = session;
          ctx.engine.upsertSession({ ...loose, rev: session.rev + 1 });
        }
        ctx.engine.removeProject(projectId);
        return {};
      }),
      [M.ProjectImage.name]: fakeMethod(M.ProjectImage, ({ projectId }, ctx) => {
        const project = ctx.state.project(projectId);
        const data = this.pictures.get(projectId);
        if (project?.image === undefined || data === undefined) return new FakeRpcError("not_found", `no picture of ${projectId}`);
        return { image: project.image, data };
      }),
    };
  }

  /** Stores `project` with the next `rev` and tells it. */
  private save(ctx: FakeEngineContext, project: Project): Project {
    const stored = { ...project, rev: project.rev + 1 };
    ctx.engine.upsertProject(stored);
    return stored;
  }
}

/** The project's changes of the fake engine. */
export function fakeProject(): FakeProject {
  return new FakeProject();
}

function notFound(projectId: string): FakeRpcError {
  return new FakeRpcError("not_found", `no project ${projectId}`);
}
