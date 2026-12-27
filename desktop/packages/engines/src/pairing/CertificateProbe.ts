/*
 * The certificate an engine presents, read on first use before pairing by PIN (the crate's `probe_certificate`). The
 * probe is a TLS handshake that carries nothing: the pairing then runs on an ordinary connection pinned to that
 * certificate's SPKI, so every connection that carries KoeWire is pinned from its first byte.
 */
import { ConnectionError } from "@koe/koewire-client";
import { base64Decode } from "@koecode/koewire";
import { type EnginesIpc, tauriEnginesIpc } from "../identity";

/** Reads the certificate (DER) an engine presents at `host`:`port`. Rejects with a {@link ConnectionError}. */
export interface CertificateProbe {
  probe(host: string, port: number): Promise<Uint8Array>;
}

/** The error of a failed probe, as the crate answers it: `{ kind, message }`. */
export function probeErrorOf(e: unknown): ConnectionError {
  if (e instanceof ConnectionError) return e;
  const { kind, message } = (typeof e === "object" && e !== null ? e : {}) as { kind?: unknown; message?: unknown };
  const detail = typeof message === "string" ? message : String(e);
  // A TLS failure is something that answered but is no engine of this protocol; anything else did not answer.
  return kind === "tls" ? ConnectionError.handshakeFailed(detail) : ConnectionError.unreachable(detail);
}

/** The probe of the crate koe-engines. */
export function tauriCertificateProbe(ipc: EnginesIpc = tauriEnginesIpc): CertificateProbe {
  return {
    async probe(host, port) {
      let answer: { certificate?: unknown };
      try {
        answer = await ipc<{ certificate?: unknown }>("probe_certificate", { host, port });
      } catch (e) {
        throw probeErrorOf(e);
      }
      const der = typeof answer.certificate === "string" ? base64Decode(answer.certificate) : undefined;
      if (der === undefined || der.length === 0) throw ConnectionError.handshakeFailed("probe_certificate: no certificate");
      return der;
    },
  };
}
