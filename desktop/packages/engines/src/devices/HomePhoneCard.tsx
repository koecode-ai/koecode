/*
 * «Pair your phone», a way in of the empty home: «Pair device» with its QR, the sheet Settings › Devices and the
 * sidebar's indicator open. What it says comes from the own engine's paired devices, the list Settings shows
 * (`pairedDevicesFor`): with none, «Pair your phone»; with some, one by name, the connected one the sidebar names or
 * else the one paired last (`pairedSummary`; «… and 2 more», where only the name is cut short), done, and «Pair
 * another device», the same sheet.
 */
import { HomeCard, type SlotContribution, slot } from "@koe/shell";
import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { useHeldDevices } from "./DevicesSection";
import { LinkDeviceSheetHost, openLinkDevice } from "./LinkDeviceSheet";
import { pairedSummary } from "./PairedDevices";

export const homePhoneSlot: SlotContribution = slot("window.homeCards", { id: "phone", order: 30, render: () => <HomePhoneCard /> });

function HomePhoneCard(): ReactNode {
  const t = useText();
  const { view } = useHeldDevices();
  const paired = pairedSummary(view);
  const linked = paired.kind === "linked";
  const title = !linked ? t("home_phone_title") : paired.others === 0 ? paired.name : t("home_phone_linked_more", paired.name, paired.others);
  return (
    <HomeCard
      id="phone"
      art="phone"
      done={linked}
      title={title}
      {...(linked ? { titleName: paired.name } : {})}
      text={t(linked ? "home_phone_linked_text" : "home_phone_text")}
      action={{ label: t(linked ? "home_phone_link_another" : "home_phone_action"), icon: "qrcode", onClick: openLinkDevice }}
    >
      {/* The sheet, where no other entry in sight paints it (the sidebar's indicator does, while it shows). */}
      <LinkDeviceSheetHost />
    </HomeCard>
  );
}
