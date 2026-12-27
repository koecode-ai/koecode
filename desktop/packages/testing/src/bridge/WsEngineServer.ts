import { randomUUID } from "node:crypto";
import { type IncomingMessage, type Server, createServer } from "node:http";
import type { Server as HttpsServer } from "node:https";
import { type WebSocket, WebSocketServer } from "ws";
import type { EngineListener, EngineSocket } from "../FramePipe";

/**
 * A fake engine behind a real WebSocket on a Unix socket or Windows named pipe, as the local engine listens: what a test opens
 * through the Rust core (`BridgeTransport`) to check the client end to end without a real engine.
 * (A real engine, and TCP with mutual TLS, are the harness of real engines'.)
 */
export class WsEngineServer {
  /** The caller dials server.path. Keep Unix paths short (104 bytes on macOS, 108 on Linux). */
  static listenLocal(unixPath: string, listener: EngineListener): Promise<WsEngineServer> {
    const path = process.platform === "win32" ? "\\\\.\\pipe\\koe-test-" + randomUUID() : unixPath;
    const http = createServer();
    const server = new WsEngineServer(http, path, listener);
    return new Promise((resolve, reject) => {
      http.once("error", reject);
      http.listen(path, () => resolve(server));
    });
  }

  /** A test-owned TLS listener on an ephemeral loopback port. */
  static listenTls(http: HttpsServer, listener: EngineListener): Promise<WsEngineServer> {
    const server = new WsEngineServer(http, "", listener);
    return new Promise((resolve, reject) => {
      http.once("error", reject);
      http.listen(0, "127.0.0.1", () => resolve(server));
    });
  }

  readonly path: string;
  private readonly http: Server;
  private readonly sockets = new WebSocketServer({ noServer: true });
  private readonly open = new Set<WebSocket>();

  private constructor(http: Server, path: string, listener: EngineListener) {
    this.http = http;
    this.path = path;
    http.on("upgrade", (request, socket, head) => {
      this.sockets.handleUpgrade(request, socket, head, (ws) => this.accept(ws, request, listener));
    });
  }

  /** Stops listening and drops the open connections (the socket file goes with it). */
  close(): Promise<void> {
    for (const ws of this.open) ws.terminate();
    return new Promise((resolve) => this.http.close(() => resolve()));
  }

  private accept(ws: WebSocket, request: IncomingMessage, listener: EngineListener): void {
    let ended = false;
    const socket: EngineSocket = {
      transport: this.path ? "unix" : "tcp",
      headers: Object.fromEntries(Object.entries(request.headers).map(([name, value]) => [name, Array.isArray(value) ? value.join(", ") : (value ?? "")])),
      send: (frame) => {
        if (!ended) ws.send(frame, { binary: true });
      },
      close: (code, reason) => {
        ended = true;
        ws.close(code, reason);
      },
      drop: () => {
        ended = true;
        ws.terminate();
      },
      onFrame: () => {},
      onClosed: () => {},
    };
    this.open.add(ws);
    ws.on("message", (data: Buffer | ArrayBuffer | Buffer[]) => {
      const bytes = Array.isArray(data) ? Buffer.concat(data) : Buffer.from(data as ArrayBuffer);
      socket.onFrame(new Uint8Array(bytes));
    });
    ws.on("close", () => {
      this.open.delete(ws);
      if (!ended) {
        ended = true;
        socket.onClosed();
      }
    });
    ws.on("error", () => {});
    // Refused: the upgrade is done by now, so the client sees the connection break.
    if (listener.accept(socket) !== undefined) socket.drop();
  }
}
