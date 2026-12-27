import notices from "../../../../assets/connection-notice/cases.json";
import { describe, expect, it } from "vitest";
import {
  addressKinds, connectionSettingsTexts, connectionTexts, createTexts, listenerStates,
  noticeActions, noticeAdvice, noticeDetails, noticeTitles, relayKinds,
} from "../src/index";

describe("connection vocabulary", () => {
  it("matches the reference title and advice for every shared reason", () => {
    const { t } = createTexts("es");
    for (const row of notices.reasons) {
      const key = row.key as keyof typeof noticeTitles;
      expect(t(noticeTitles[key])).toBe(row.title);
      expect(t(noticeAdvice[key])).toBe(row.advice);
      expect(t(noticeActions[row.action as keyof typeof noticeActions])).toBeTruthy();
    }
  });

  for (const language of ["es", "en"] as const) {
    it(`names the notice actions, settings and pairing options in ${language}`, () => {
      const { t } = createTexts(language);
      const es = language === "es";
      expect(t(noticeActions.update_app)).toBe(es ? "Actualizar" : "Update");
      expect(t(noticeActions.engine_details)).toBe(es ? "Detalles del motor" : "Engine details");
      expect(connectionTexts(t).hint).toBe(es ? "Muestra los detalles de la conexión" : "Show connection details");
      expect(t("local_network_title")).toBe(es ? "Conexión directa" : "Direct connection");
      expect(t("remote_access")).toBe(es ? "Desde cualquier red" : "From any network");
      expect(t(addressKinds.additional)).toBe(es ? "Dirección adicional" : "Additional address");
      expect(t("pairing_paste_link")).toBe(es ? "Pegar enlace" : "Paste link");
      for (const message of [t("pairing_error_closed_link"), t("pairing_error_invalid_token")]) {
        expect(message).toContain("QR");
        expect(message).toContain(es ? "enlace" : "link");
      }
    });

    it(`formats details, routes and upstream causes in ${language}`, () => {
      const { t } = createTexts(language);
      const copy = connectionTexts(t);
      const title = t(noticeTitles.pair_again);
      const detail = t(noticeDetails.revoked);
      expect(copy.failure(title, detail)).toContain(title);
      expect(copy.failure(title, detail)).toContain(detail);
      expect(copy.failure(title)).not.toContain(detail);
      const route = copy.vpn("Tailscale");
      expect(copy.last(route, t("engine_duration_minutes", "3"))).toBe(language === "es"
        ? "Conexión directa · Tailscale · hace 3 min"
        : "Direct connection · Tailscale · 3 min ago");
      expect(copy.last(route)).toContain(route);
      expect(copy.networkBlock).not.toBe(t("block_reason_service"));
      expect(copy.networkHold("Koe", "12:30")).toContain("12:30");
      expect(copy.networkHold("Koe", "12:30")).toContain("Koe");
      for (const value of [copy.networkBlock, copy.networkHold("Koe", "12:30")]) {
        expect(value.startsWith(language === "es" ? "Sin conexión" : "No connection")).toBe(true);
      }
      const settings = connectionSettingsTexts(t);
      expect(settings.addressScope).not.toBe(t("engine_page_addresses_footer"));
      expect(settings.errors.url).toContain("HTTPS");
      for (const keys of [addressKinds, listenerStates, relayKinds, noticeDetails]) {
        const labels = Object.values(keys).map(key => t(key));
        expect(new Set(labels).size).toBe(labels.length);
      }
    });
  }
});
