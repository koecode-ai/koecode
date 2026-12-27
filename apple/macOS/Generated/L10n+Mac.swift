// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts swift`.

import Foundation

#if os(macOS)
/// The interface texts of the Mac app alone (assets/texts/README.md): only the Mac app is built from macOS/.
extension L10n {
    // MARK: - account

    /// This account already has Pro.
    nonisolated public static let buyingErrorAlreadyEntitled = String(localized: "buying_error_already_entitled")

    /// No payment arrived before the payment page expired. If you paid, Pro arrives in this account within a few minutes.
    nonisolated public static let buyingErrorNoPayment = String(localized: "buying_error_no_payment")

    /// Pro cannot be bought from this device. Buy it from the Mac, the desktop app or the web.
    nonisolated public static let buyingErrorNotOffered = String(localized: "buying_error_not_offered")

    /// The payment service is not available right now. Try again in a few minutes.
    nonisolated public static let buyingErrorStripeUnavailable = String(localized: "buying_error_stripe_unavailable")

    /// That plan is not offered. Choose the other one, or update KoeCode.
    nonisolated public static let buyingErrorUnknownPlan = String(localized: "buying_error_unknown_plan")

    /// The payment page's address was not Stripe's, so it was not opened.
    nonisolated public static let buyingErrorUntrustedPage = String(localized: "buying_error_untrusted_page")

    /// Get Pro
    nonisolated public static let buyingGetPro = String(localized: "buying_get_pro")

    /// Activate Pro on this computer
    nonisolated public static let proDesktopActivate = String(localized: "pro_desktop_activate")

    /// Notifications when the app is closed
    nonisolated public static let proDesktopAlerts = String(localized: "pro_desktop_alerts")

    /// Your phone lets you know when an agent needs you or finishes.
    nonisolated public static let proDesktopAlertsInfo = String(localized: "pro_desktop_alerts_info")

    /// Sign out on this computer?
    nonisolated public static let proDesktopAskHere = String(localized: "pro_desktop_ask_here")

    /// Finish in your browser
    nonisolated public static let proDesktopBrowser = String(localized: "pro_desktop_browser")

    /// Subscribe
    nonisolated public static let proDesktopBuy = String(localized: "pro_desktop_buy")

    /// You’ve canceled. You won’t be charged again.
    nonisolated public static let proDesktopCancelled = String(localized: "pro_desktop_cancelled")

    /// You’ll be charged {amount} on {date} unless you cancel first.
    nonisolated public static func proDesktopCharge(date: String, amount: String) -> String {
        String(format: String(localized: "pro_desktop_charge"), date, amount)
    }

    /// That’s the limit. To sign in here, choose where to sign out.
    nonisolated public static let proDesktopChoose = String(localized: "pro_desktop_choose")

    /// Keep Pro…
    nonisolated public static let proDesktopContinue = String(localized: "pro_desktop_continue")

    /// Enter the email you used for Pro. We’ll send you a code.
    nonisolated public static let proDesktopExisting = String(localized: "pro_desktop_existing")

    /// KoeCode Free
    nonisolated public static let proDesktopFree = String(localized: "pro_desktop_free")

    /// These apps are on Free. They’ll get Pro back automatically when you return.
    nonisolated public static let proDesktopFreeApps = String(localized: "pro_desktop_free_apps")

    /// Use KoeCode on this computer with no time limit or account.
    nonisolated public static let proDesktopIntro = String(localized: "pro_desktop_intro")

    /// Your Pro continues. To cancel, use Manage subscription.
    nonisolated public static let proDesktopKeep = String(localized: "pro_desktop_keep")

    /// If you can’t sign in, sign out on another computer and request a new code.
    nonisolated public static let proDesktopLegacy = String(localized: "pro_desktop_legacy")

    /// Manage your subscription…
    nonisolated public static let proDesktopManage = String(localized: "pro_desktop_manage")

    /// Multiple engines at once
    nonisolated public static let proDesktopMany = String(localized: "pro_desktop_many")

    /// Use this computer, a server and others from the same app.
    nonisolated public static let proDesktopManyInfo = String(localized: "pro_desktop_many_info")

    /// Couldn’t load prices.
    nonisolated public static let proDesktopMissing = String(localized: "pro_desktop_missing")

    /// {amount} a month
    nonisolated public static func proDesktopMonth(amount: String) -> String {
        String(format: String(localized: "pro_desktop_month"), amount)
    }

    /// Use this email for Pro on all your devices. We’ll send you a code. No password needed.
    nonisolated public static let proDesktopNew = String(localized: "pro_desktop_new")

    /// Can’t reach the accounts service. You can use this computer’s engine for now. The others will return automatically.
    nonisolated public static let proDesktopOffline = String(localized: "pro_desktop_offline")

    /// I already have Pro
    nonisolated public static let proDesktopOwn = String(localized: "pro_desktop_own")

    /// Free trial
    nonisolated public static let proDesktopPeriod = String(localized: "pro_desktop_period")

    /// My plan
    nonisolated public static let proDesktopPlan = String(localized: "pro_desktop_plan")

    /// Price
    nonisolated public static let proDesktopPrice = String(localized: "pro_desktop_price")

    /// Your phone stops sending notifications when the app is closed.
    nonisolated public static let proDesktopPush = String(localized: "pro_desktop_push")

    /// Next renewal
    nonisolated public static let proDesktopRenew = String(localized: "pro_desktop_renew")

    /// Reopen page
    nonisolated public static let proDesktopReopen = String(localized: "pro_desktop_reopen")

    /// Get Pro again
    nonisolated public static let proDesktopReturn = String(localized: "pro_desktop_return")

    /// Taxes excluded.
    nonisolated public static let proDesktopTax = String(localized: "pro_desktop_tax")

    /// 14 days free with a card. Cancel anytime.
    nonisolated public static let proDesktopTerms = String(localized: "pro_desktop_terms")

    /// Try free for 14 days
    nonisolated public static let proDesktopTry = String(localized: "pro_desktop_try")

    /// Upgrade to Pro
    nonisolated public static let proDesktopUpgrade = String(localized: "pro_desktop_upgrade")

    /// KoeCode apps using Pro with this email.
    nonisolated public static let proDesktopUsed = String(localized: "pro_desktop_used")

    /// We opened the checkout page. Pro activates here automatically when you finish.
    nonisolated public static let proDesktopWait = String(localized: "pro_desktop_wait")

    /// {amount} a year
    nonisolated public static func proDesktopYear(amount: String) -> String {
        String(format: String(localized: "pro_desktop_year"), amount)
    }

    // MARK: - onboarding

    /// Your Mac will now ask for permission to send you notifications.
    nonisolated public static let welcomeAlertsMac = String(localized: "welcome_alerts_mac")

    // MARK: - voice

    /// Download more voices in System Settings › Accessibility.
    nonisolated public static let conversationMacVoices = String(localized: "conversation_mac_voices")
}
#endif
