import type { TextKey } from "./generated/keys";
import type { Translate } from "./texts";

// Keys indexed by the shared notice vocabulary. The caller supplies the
// resolved reason, action and detail, independently of the current language.
export const noticeTitles = {
  connecting: "engine_notice_connecting",
  reconnecting: "engine_notice_reconnecting",
  unreachable: "host_status_unreachable",
  pair_again: "host_status_repair_needed",
  update_engine: "host_status_mac_needs_update",
  update_app: "host_status_update_koecode",
  local_start_failed: "engine_state_failed",
} as const satisfies Record<string, TextKey>;

export const noticeAdvice = {
  connecting: "engine_notice_queue",
  reconnecting: "engine_notice_queue",
  unreachable: "engine_remedy_unreachable",
  pair_again: "engine_remedy_repair",
  update_engine: "engine_remedy_update_engine",
  update_app: "engine_remedy_update_app",
  local_start_failed: "engine_remedy_local_start",
} as const satisfies Record<keyof typeof noticeTitles, TextKey>;

export const noticeActions = {
  retry: "retry",
  pair_again: "host_repair_action",
  update_app: "update",
  engine_details: "engine_details",
} as const satisfies Record<string, TextKey>;

export const noticeDetails = {
  revoked: "host_status_revoked",
  notPaired: "host_status_not_paired",
  certificateRejected: "host_status_certificate_rejected",
} as const satisfies Record<string, TextKey>;

export function noticeDetail(t: Translate, detail?: keyof typeof noticeDetails): string | undefined {
  return detail && detail !== "notPaired" ? t(noticeDetails[detail]) : undefined;
}

export function connectionTexts(t: Translate) {
  return {
    hint: t("engine_notice_hint"),
    failure(reason: string, detail?: string) {
      return t("engine_notice_failed", detail ? t("engine_notice_detail", reason, detail) : reason);
    },
    vpn: (name: string) => t("connection_path_vpn", name),
    last: (route: string, duration?: string) =>
      duration ? t("connection_path_last", route, duration) : t("connection_path_recent", route),
    networkBlock: t("block_reason_network"),
    networkHold: (agent: string, retryAt: string) => t("plan_hold_network", agent, retryAt),
  };
}

// Labels for the engine page, keyed by DirectAddress.kind, TcpState and Relay.kind.
export const addressKinds = {
  additional: "engine_page_other_address",
  local_name: "connection_address_local_name",
  short_name: "connection_address_short_name",
  ip: "connection_address_ip",
} as const satisfies Record<string, TextKey>;

export const listenerStates = {
  off: "remote_access_state_off",
  none: "local_network_no_port",
  listening: "local_network_listening",
  awaiting_identity: "local_network_awaiting_identity",
  awaiting_port: "local_network_awaiting_port",
} as const satisfies Record<string, TextKey>;

export const relayKinds = {
  own: "remote_access_own",
  koecode: "remote_access_koecode",
  none: "host_none",
} as const satisfies Record<string, TextKey>;

export function connectionSettingsTexts(t: Translate) {
  return {
    title: t("connection_settings_title"),
    engine: t("connection_settings_engine"),
    scope: t("connection_settings_scope"),
    addresses: t("connection_addresses"),
    addressScope: t("local_network_address_scope"),
    relay: t("remote_access_relay"),
    relayURL: t("remote_access_url"),
    fixedRelay: t("remote_access_fixed"),
    noRelay: t("remote_access_none_hint"),
    privateConnection: t("connection_settings_private"),
    confirm: t("connection_settings_confirm"),
    disconnect: t("connection_settings_disconnect"),
    localOnly: t("connection_settings_local_only"),
    localWarning: t("connection_settings_local_warning"),
    errors: {
      lost: t("connection_settings_lost"),
      read: t("connection_settings_read_failed"),
      address: t("local_network_address_invalid"),
      url: t("remote_access_url_invalid"),
      relay: t("remote_access_relay_failed"),
    },
  };
}
