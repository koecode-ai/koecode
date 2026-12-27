import { CORE_PROTOCOL } from "@koe/koewire-client";
import { type Feature, slot } from "./feature";
import { NOTIFICATIONS_SECTION_ID, NotificationsSection } from "./window/NotificationsSection";
import { OwnEngineSection } from "./window/OwnEngineSection";

/** The id of the shell's part of the own engine's page in Settings › Engines («Este equipo»). */
export const OWN_ENGINE_SECTION_ID = "core.engine-of-this-computer";

/**
 * The shell's own feature: the common texts, «Notificaciones» in Settings, and «Este equipo», the supervisor's state, on the page of the engine of this
 * computer.
 */
export const coreFeature: Feature = {
  id: CORE_PROTOCOL.id,
  capabilities: CORE_PROTOCOL.capabilities ?? [],
  settingsSections: [
    {
      id: NOTIFICATIONS_SECTION_ID,
      category: "notifications",
      order: 30,
      title: "settings_notifications",
      titledGroups: true,
      icon: "bell.badge",
      scope: "app",
      render: () => <NotificationsSection />,
    },
  ],
  slots: [slot("settings.ownEngine", { id: OWN_ENGINE_SECTION_ID, order: 10, render: () => <OwnEngineSection /> })],
};
