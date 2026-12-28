// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts swift`.

import Foundation

/// The interface texts of the Apple apps, one accessor per key of ../assets/texts/source that reaches an Apple
/// platform (assets/texts/README.md). Each reads the table the build generates into its bundle from the catalog;
/// a key of some Apple platforms only exists in their builds, and the Mac's alone are in macOS/Generated.
nonisolated public enum L10n {
    // MARK: - account

    /// Code
    public static let accountCodePlaceholder = String(localized: "account_code_placeholder")

    /// Active {date}
    public static func accountDeviceActive(date: String) -> String {
        String(format: String(localized: "account_device_active"), date)
    }

    /// This device
    public static let accountDeviceThis = String(localized: "account_device_this")

    /// Email address
    public static let accountEmailPlaceholder = String(localized: "account_email_placeholder")

    /// Enter a full email address.
    public static let accountErrorAddress = String(localized: "account_error_address")

    /// This device's date and time are wrong. Correct them and try again.
    public static let accountErrorClock = String(localized: "account_error_clock")

    /// Something went wrong. Try again.
    public static let accountErrorOther = String(localized: "account_error_other")

    /// Too many tries. Wait a few minutes and try again.
    public static let accountErrorRateLimited = String(localized: "account_error_rate_limited")

    /// Can't reach the KoeCode account service. Try again later.
    public static let accountErrorUnreachable = String(localized: "account_error_unreachable")

    /// That code is wrong or has expired.
    public static let accountErrorWrongCode = String(localized: "account_error_wrong_code")

    /// Device limit reached. Sign out on another device and request a new code.
    public static let accountFailureLimit = String(localized: "account_failure_limit")

    /// Too many tries. Wait a little and try again.
    public static let accountFailureRateLimited = String(localized: "account_failure_rate_limited")

    /// Can't reach the account service. Try again in a moment.
    public static let accountFailureUnreachable = String(localized: "account_failure_unreachable")

    /// Android
    public static let accountPlatformAndroid = String(localized: "account_platform_android")

    /// iPhone
    public static let accountPlatformIos = String(localized: "account_platform_ios")

    /// iPad
    public static let accountPlatformIpados = String(localized: "account_platform_ipados")

    /// Linux
    public static let accountPlatformLinux = String(localized: "account_platform_linux")

    /// Mac
    public static let accountPlatformMacos = String(localized: "account_platform_macos")

    /// Windows
    public static let accountPlatformWindows = String(localized: "account_platform_windows")

    /// Pro
    public static let accountPro = String(localized: "account_pro")

    /// KoeCode Pro
    public static let accountProTitle = String(localized: "account_pro_title")

    /// Send code
    public static let accountSendCode = String(localized: "account_send_code")

    /// Send another code
    public static let accountSendCodeAgain = String(localized: "account_send_code_again")

    /// Sign in
    public static let accountSignIn = String(localized: "account_sign_in")

    /// Sign Out
    public static let accountSignOut = String(localized: "account_sign_out")

    /// Signs out every app you signed in, and the web.
    public static let accountSignOutEverywhereNote = String(localized: "account_sign_out_everywhere_note")

    /// This device's date is wrong, so Pro can't be checked. Correct the date and time.
    public static let accountStateClockWrong = String(localized: "account_state_clock_wrong")

    /// Active
    public static let accountStatePro = String(localized: "account_state_pro")

    /// Active until {date}
    public static func accountStateProEnds(date: String) -> String {
        String(format: String(localized: "account_state_pro_ends"), date)
    }

    /// Can't reach the account service. Pro comes back when it answers.
    public static let accountUnreachable = String(localized: "account_unreachable")

    /// Your email
    public static let proDesktopAddress = String(localized: "pro_desktop_address")

    /// Sign in with your email to use Pro.
    public static let proDesktopAgain = String(localized: "pro_desktop_again")

    /// Sign out on all devices…
    public static let proDesktopAll = String(localized: "pro_desktop_all")

    /// Sign out on {device}?
    public static func proDesktopAsk(device: String) -> String {
        String(format: String(localized: "pro_desktop_ask"), device)
    }

    /// Sign out everywhere, including the web?
    public static let proDesktopAskAll = String(localized: "pro_desktop_ask_all")

    /// Canceled
    public static let proDesktopCancel = String(localized: "pro_desktop_cancel")

    /// Change email
    public static let proDesktopChange = String(localized: "pro_desktop_change")

    /// One day left
    public static let proDesktopDay = String(localized: "pro_desktop_day")

    /// {count} days left
    public static func proDesktopDays(count: String) -> String {
        String(format: String(localized: "pro_desktop_days"), count)
    }

    /// Email
    public static let proDesktopEmail = String(localized: "pro_desktop_email")

    /// Your Pro ended on {date}.
    public static func proDesktopEnded(date: String) -> String {
        String(format: String(localized: "pro_desktop_ended"), date)
    }

    /// You won’t see {names}. They stay linked and return when you sign in with Pro.
    public static func proDesktopHidden(names: String) -> String {
        String(format: String(localized: "pro_desktop_hidden"), names)
    }

    /// Sign out…
    public static let proDesktopLeave = String(localized: "pro_desktop_leave")

    /// You’re using this account on {count} devices
    public static func proDesktopLimit(count: String) -> String {
        String(format: String(localized: "pro_desktop_limit"), count)
    }

    /// The app will switch to Free. Nothing will be deleted.
    public static let proDesktopRemote = String(localized: "pro_desktop_remote")

    /// Sign in there again to use Pro. Nothing will be deleted.
    public static let proDesktopRemoteFree = String(localized: "pro_desktop_remote_free")

    /// Sign out there and sign in here
    public static let proDesktopReplace = String(localized: "pro_desktop_replace")

    /// Check your email. It may take a minute.
    public static let proDesktopSent = String(localized: "pro_desktop_sent")

    /// Where you’re signed in
    public static let proDesktopSessions = String(localized: "pro_desktop_sessions")

    /// Ends today
    public static let proDesktopToday = String(localized: "pro_desktop_today")

    /// On trial
    public static let proDesktopTrial = String(localized: "pro_desktop_trial")

    /// Unverified
    public static let proDesktopUnknown = String(localized: "pro_desktop_unknown")

    /// Signing out won’t change when Pro ends.
    public static let proDesktopUntil = String(localized: "pro_desktop_until")

    /// Sign out on this device?
    public static let proMobileAsk = String(localized: "pro_mobile_ask")

    /// That’s the limit. Choose where to sign out to use this device.
    public static let proMobileChoose = String(localized: "pro_mobile_choose")

    /// Free
    public static let proMobileFree = String(localized: "pro_mobile_free")

    /// KoeCode works without an account. If you have KoeCode Pro, sign in with the same email to activate it on this device.
    public static let proMobileInfo = String(localized: "pro_mobile_info")

    /// Signing out keeps your Pro active.
    public static let proMobileKeep = String(localized: "pro_mobile_keep")

    /// This email doesn’t have Pro.
    public static let proMobileNever = String(localized: "pro_mobile_never")

    /// No connection. For now you can use the first engine you linked.
    public static let proMobileOffline = String(localized: "pro_mobile_offline")

    /// This device stops sending notifications when the app is closed.
    public static let proMobilePush = String(localized: "pro_mobile_push")

    /// You stop receiving notifications when the app is closed on all your devices.
    public static let proMobilePushAll = String(localized: "pro_mobile_push_all")

    /// That device will continue on Free. Nothing will be deleted.
    public static let proMobileReplace = String(localized: "pro_mobile_replace")

    /// We’ll send you a code. No password needed.
    public static let proMobileSend = String(localized: "pro_mobile_send")

    /// My account
    public static let proMobileTitle = String(localized: "pro_mobile_title")

    /// Account
    public static let subscriptionAccount = String(localized: "subscription_account")

    /// Checked {when}
    public static func subscriptionChecked(when: String) -> String {
        String(format: String(localized: "subscription_checked"), when)
    }

    /// Checked {hours} h ago
    public static func subscriptionCheckedHours(hours: Int) -> String {
        String(format: String(localized: "subscription_checked_hours"), hours)
    }

    /// Checked {minutes} min ago
    public static func subscriptionCheckedMinutes(minutes: Int) -> String {
        String(format: String(localized: "subscription_checked_minutes"), minutes)
    }

    /// Checked just now
    public static let subscriptionCheckedNow = String(localized: "subscription_checked_now")

    /// {percent} {left}
    public static func subscriptionCompact(percent: String, left: String) -> String {
        String(format: String(localized: "subscription_compact"), percent, left)
    }

    /// Subscription usage: {compact}
    public static func subscriptionCompactAccessibility(compact: String) -> String {
        String(format: String(localized: "subscription_compact_accessibility"), compact)
    }

    /// {days}d
    public static func subscriptionLeftDays(days: Int) -> String {
        String(format: String(localized: "subscription_left_days"), days)
    }

    /// {hours}h
    public static func subscriptionLeftHours(hours: Int) -> String {
        String(format: String(localized: "subscription_left_hours"), hours)
    }

    /// {minutes}m
    public static func subscriptionLeftMinutes(minutes: Int) -> String {
        String(format: String(localized: "subscription_left_minutes"), minutes)
    }

    /// {window} limit reached
    public static func subscriptionLimitReached(window: String) -> String {
        String(format: String(localized: "subscription_limit_reached"), window)
    }

    /// {percent}%
    public static func subscriptionPercent(percent: Int) -> String {
        String(format: String(localized: "subscription_percent"), percent)
    }

    /// {percent} {resets}
    public static func subscriptionPercentResetsIn(percent: String, resets: String) -> String {
        String(format: String(localized: "subscription_percent_resets_in"), percent, resets)
    }

    /// Resets {when}
    public static func subscriptionResets(when: String) -> String {
        String(format: String(localized: "subscription_resets"), when)
    }

    /// resets {day} at {time}
    public static func subscriptionResetsOn(day: String, time: String) -> String {
        String(format: String(localized: "subscription_resets_on"), day, time)
    }

    /// resets at {time}
    public static func subscriptionResetsToday(time: String) -> String {
        String(format: String(localized: "subscription_resets_today"), time)
    }

    /// Subscription usage
    public static let subscriptionUsageTitle = String(localized: "subscription_usage_title")

    /// Close to the {window} limit: {percent} used
    public static func subscriptionWarningNear(window: String, percent: String) -> String {
        String(format: String(localized: "subscription_warning_near"), window, percent)
    }

    /// {window} limit
    public static func subscriptionWindow(window: String) -> String {
        String(format: String(localized: "subscription_window"), window)
    }

    /// {label} {percent}%
    public static func subscriptionWindowPercent(label: String, percent: Int) -> String {
        String(format: String(localized: "subscription_window_percent"), label, percent)
    }

    // MARK: - chat

    /// Clear the drawing
    public static let annotationClear = String(localized: "annotation_clear")

    /// The screenshot couldn't be prepared to send.
    public static let annotationNotPrepared = String(localized: "annotation_not_prepared")

    /// Stroke width
    public static let annotationStrokeWidth = String(localized: "annotation_stroke_width")

    /// Drawing tools
    public static let annotationTools = String(localized: "annotation_tools")

    /// Undo
    public static let annotationUndo = String(localized: "annotation_undo")

    /// Answer it in the agent's terminal
    public static let chatAnswerInTerminal = String(localized: "chat_answer_in_terminal")

    /// Approve the plan and continue
    public static let chatApprovePlan = String(localized: "chat_approve_plan")

    /// Offline: sent when it's back
    public static let chatBarOfflineHint = String(localized: "chat_bar_offline_hint")

    /// Transcribing…
    public static let chatBarTranscribing = String(localized: "chat_bar_transcribing")

    /// No connection to the engine: what you send waits in the queue and goes when it is back.
    public static let chatComposerOffline = String(localized: "chat_composer_offline")

    /// Copy selection
    public static let chatCopySelection = String(localized: "chat_copy_selection")

    /// No messages yet
    public static let chatEmpty = String(localized: "chat_empty")

    /// The engine of the session «{session}» was removed: its chat was closed
    public static func chatEngineGone(session: String) -> String {
        String(format: String(localized: "chat_engine_gone"), session)
    }

    /// Error
    public static let chatError = String(localized: "chat_error")

    /// The history could not be loaded
    public static let chatHistoryFailed = String(localized: "chat_history_failed")

    /// Attach image
    public static let chatImageAttach = String(localized: "chat_image_attach")

    /// Preparing images
    public static let chatImageBusy = String(localized: "chat_image_busy")

    /// This connection to the agent doesn't support images
    public static let chatImageChannelUnsupported = String(localized: "chat_image_channel_unsupported")

    /// Image expired
    public static let chatImageExpired = String(localized: "chat_image_expired")

    /// Files
    public static let chatImageFiles = String(localized: "chat_image_files")

    /// You can attach up to 16 images
    public static let chatImageLimit = String(localized: "chat_image_limit")

    /// Couldn't load the image
    public static let chatImageLoadFailed = String(localized: "chat_image_load_failed")

    /// Not delivered
    public static let chatImageNotDelivered = String(localized: "chat_image_not_delivered")

    /// The engine couldn't save the image
    public static let chatImageNotSaved = String(localized: "chat_image_not_saved")

    /// Enlarge image
    public static let chatImageOpen = String(localized: "chat_image_open")

    /// Enlarge image {position}
    public static func chatImageOpenAt(position: Int) -> String {
        String(format: String(localized: "chat_image_open_at"), position)
    }

    /// Photos
    public static let chatImagePhotos = String(localized: "chat_image_photos")

    /// Check the image format and size
    public static let chatImageRefused = String(localized: "chat_image_refused")

    /// Remove image {position}
    public static func chatImageRemoveAt(position: Int) -> String {
        String(format: String(localized: "chat_image_remove_at"), position)
    }

    /// Remove from message
    public static let chatImageRemoveFromMessage = String(localized: "chat_image_remove_from_message")

    /// The message is too large. Shorten the text or remove images.
    public static let chatImageTooLarge = String(localized: "chat_image_too_large")

    /// This session can’t receive images yet
    public static let chatImageUnavailable = String(localized: "chat_image_unavailable")

    /// Load earlier messages
    public static let chatLoadOlder = String(localized: "chat_load_older")

    /// Message the agent
    public static let chatMessageHint = String(localized: "chat_message_hint")

    /// This is the beginning of the conversation
    public static let chatNoOlder = String(localized: "chat_no_older")

    /// Chat only
    public static let chatOnly = String(localized: "chat_only")

    /// This session has no terminal. Use the chat.
    public static let chatOnlyHelp = String(localized: "chat_only_help")

    /// Session {position} of {total}
    public static func chatPagePosition(position: Int, total: Int) -> String {
        String(format: String(localized: "chat_page_position"), position, total)
    }

    /// A background task
    public static let chatPeerBackgroundTask = String(localized: "chat_peer_background_task")

    /// Message from
    public static let chatPeerFrom = String(localized: "chat_peer_from")

    /// A subagent
    public static let chatPeerSubagent = String(localized: "chat_peer_subagent")

    /// Message to
    public static let chatPeerTo = String(localized: "chat_peer_to")

    /// The agent made a plan and waits for you. Approving it lets the agent work on it.
    public static let chatPlanModeDetail = String(localized: "chat_plan_mode_detail")

    /// Plan ready
    public static let chatPlanReady = String(localized: "chat_plan_ready")

    /// The agent has finished its plan. Approve it and it starts working on it.
    public static let chatPlanReadyMessage = String(localized: "chat_plan_ready_message")

    /// Send
    public static let chatSend = String(localized: "chat_send")

    /// The session «{session}» was deleted: its chat was closed
    public static func chatSessionGone(session: String) -> String {
        String(format: String(localized: "chat_session_gone"), session)
    }

    /// Turn started in the background
    public static let chatStatusBackgroundTurn = String(localized: "chat_status_background_turn")

    /// Cancelled by the user
    public static let chatStatusCancelled = String(localized: "chat_status_cancelled")

    /// Context compacted
    public static let chatStatusCompacted = String(localized: "chat_status_compacted")

    /// Context cleared
    public static let chatStatusContextCleared = String(localized: "chat_status_context_cleared")

    /// The turn could not be stopped
    public static let chatStopFailed = String(localized: "chat_stop_failed")

    /// An item this version of the app cannot show ({kind})
    public static func chatUnknownItem(kind: String) -> String {
        String(format: String(localized: "chat_unknown_item"), kind)
    }

    /// The conversation shows here once its engine is connected.
    public static let chatWaitingMessage = String(localized: "chat_waiting_message")

    /// Delivered
    public static let deliveryDelivered = String(localized: "delivery_delivered")

    /// Queued until it reconnects
    public static let deliveryQueued = String(localized: "delivery_queued")

    /// Received
    public static let deliveryReceived = String(localized: "delivery_received")

    /// Sending…
    public static let deliverySending = String(localized: "delivery_sending")

    /// {count, plural, one {... {count} more line} other {... {count} more lines}}
    public static func linesMore(count: Int) -> String {
        String(format: String(localized: "lines_more"), count)
    }

    /// Cancelled
    public static let messageCancelled = String(localized: "message_cancelled")

    /// Not sent
    public static let messageNotSent = String(localized: "message_not_sent")

    /// Queued
    public static let messageQueued = String(localized: "message_queued")

    /// a background task
    public static let peerMessageBackgroundTask = String(localized: "peer_message_background_task")

    /// Koe, on your behalf
    public static let peerMessageDelegatedByKoe = String(localized: "peer_message_delegated_by_koe")

    /// Message from {name}
    public static func peerMessageFrom(name: String) -> String {
        String(format: String(localized: "peer_message_from"), name)
    }

    /// Message from another session awaiting approval
    public static let peerMessageHeld = String(localized: "peer_message_held")

    /// Let me know when you finish
    public static let peerMessageNotifyWhenIdle = String(localized: "peer_message_notify_when_idle")

    /// Show less
    public static let peerMessageShowLess = String(localized: "peer_message_show_less")

    /// Show more
    public static let peerMessageShowMore = String(localized: "peer_message_show_more")

    /// a subagent
    public static let peerMessageSubagent = String(localized: "peer_message_subagent")

    /// Message to {name}
    public static func peerMessageTo(name: String) -> String {
        String(format: String(localized: "peer_message_to"), name)
    }

    /// another session
    public static let peerMessageUnknownSession = String(localized: "peer_message_unknown_session")

    /// Question
    public static let question = String(localized: "question")

    /// The agent asked you a question that has not reached this app yet. Answer it in the agent's terminal, or wait here until it arrives.
    public static let questionNotArrived = String(localized: "question_not_arrived")

    /// {position}/{total}
    public static func questionPosition(position: Int, total: Int) -> String {
        String(format: String(localized: "question_position"), position, total)
    }

    /// The agent asked you a question that has not reached this phone yet. Answer it on {engine}, or wait here until it arrives.
    public static func questionUnknown(engine: String) -> String {
        String(format: String(localized: "question_unknown"), engine)
    }

    /// {count, plural, one {{count} message waiting} other {{count} messages waiting}}
    public static func queueCount(count: Int) -> String {
        String(format: String(localized: "queue_count"), count)
    }

    /// {count} messages waiting: from {senders}
    public static func queueLine(count: Int, senders: String) -> String {
        String(format: String(localized: "queue_line"), count, senders)
    }

    /// 1 message waiting: from {senders}
    public static func queueLineOne(senders: String) -> String {
        String(format: String(localized: "queue_line_one"), senders)
    }

    /// Hide the waiting messages
    public static let queueListHide = String(localized: "queue_list_hide")

    /// Show the waiting messages
    public static let queueListShow = String(localized: "queue_list_show")

    /// Another session
    public static let queueSenderSession = String(localized: "queue_sender_session")

    /// You
    public static let queueSenderUser = String(localized: "queue_sender_user")

    /// Waiting messages
    public static let queueSheetTitle = String(localized: "queue_sheet_title")

    /// Goes after the messages before it
    public static let queueWaitsBehind = String(localized: "queue_waits_behind")

    /// Held while Koe is paused
    public static let queueWaitsHeld = String(localized: "queue_waits_held")

    /// Goes in at the turn's next pause
    public static let queueWaitsSafePoint = String(localized: "queue_waits_safe_point")

    /// Goes when the session has started
    public static let queueWaitsStarting = String(localized: "queue_waits_starting")

    /// Goes when the session ends its turn
    public static let queueWaitsTurnEnd = String(localized: "queue_waits_turn_end")

    /// Goes when you answer
    public static let queueWaitsUser = String(localized: "queue_waits_user")

    /// Goes when you stop typing or speaking
    public static let queueWaitsUserTyping = String(localized: "queue_waits_user_typing")

    /// Show Chat
    public static let showChat = String(localized: "show_chat")

    /// Show earlier ({count} hidden)
    public static func showEarlierMessages(count: Int) -> String {
        String(format: String(localized: "show_earlier_messages"), count)
    }

    /// Cancelled
    public static let statusCancelled = String(localized: "status_cancelled")

    /// Add service
    public static let streamingAddService = String(localized: "streaming_add_service")

    /// Connecting…
    public static let streamingConnecting = String(localized: "streaming_connecting")

    /// Could not connect to the service
    public static let streamingErrorConnectFailed = String(localized: "streaming_error_connect_failed")

    /// Stream lost: could not reconnect
    public static let streamingErrorConnectionLost = String(localized: "streaming_error_connection_lost")

    /// The ingest URL is not valid
    public static let streamingErrorInvalidUrl = String(localized: "streaming_error_invalid_url")

    /// Enter the stream key for this service on this device
    public static let streamingErrorMissingKey = String(localized: "streaming_error_missing_key")

    /// No streaming service configured
    public static let streamingErrorNoService = String(localized: "streaming_error_no_service")

    /// The overlay is not active
    public static let streamingErrorNotReady = String(localized: "streaming_error_not_ready")

    /// The stream key can't be read right now. Unlock this device and try again.
    public static let streamingErrorUnreadableKey = String(localized: "streaming_error_unreadable_key")

    /// LIVE
    public static let streamingLive = String(localized: "streaming_live")

    /// Reconnecting…
    public static let streamingReconnecting = String(localized: "streaming_reconnecting")

    /// Stream key
    public static let streamingServiceKey = String(localized: "streaming_service_key")

    /// The key could not be saved on this device. Try again.
    public static let streamingServiceKeyNotSaved = String(localized: "streaming_service_key_not_saved")

    /// Stored on this device only. On Twitch, append ?bandwidthtest=true to test without going live.
    public static let streamingServiceKeyNote = String(localized: "streaming_service_key_note")

    /// The saved key was for another address. Enter the key for this one.
    public static let streamingServiceKeyOtherServer = String(localized: "streaming_service_key_other_server")

    /// Name
    public static let streamingServiceName = String(localized: "streaming_service_name")

    /// Unnamed
    public static let streamingServiceUnnamed = String(localized: "streaming_service_unnamed")

    /// Ingest URL (rtmp://…)
    public static let streamingServiceUrl = String(localized: "streaming_service_url")

    /// The name and ingest URL sync with your settings; the stream key is stored only in this device's keychain.
    public static let streamingServicesFooter = String(localized: "streaming_services_footer")

    /// Live streaming
    public static let streamingServicesHeader = String(localized: "streaming_services_header")

    /// Go live
    public static let streamingStart = String(localized: "streaming_start")

    /// Stop streaming
    public static let streamingStop = String(localized: "streaming_stop")

    /// The diff is cut: only its start is shown
    public static let threadDiffTruncated = String(localized: "thread_diff_truncated")

    /// Exited with {code}
    public static func threadExitCode(code: Int) -> String {
        String(format: String(localized: "thread_exit_code"), code)
    }

    /// Ended by {signal}
    public static func threadExitSignal(signal: String) -> String {
        String(format: String(localized: "thread_exit_signal"), signal)
    }

    /// and searched «{query}»
    public static func threadGroupAndSearchedQuery(query: String) -> String {
        String(format: String(localized: "thread_group_and_searched_query"), query)
    }

    /// {count, plural, one {and searched once} other {and searched # times}}
    public static func threadGroupAndSearchedTimes(count: Int) -> String {
        String(format: String(localized: "thread_group_and_searched_times"), count)
    }

    /// {count, plural, one {# file} other {# files}}
    public static func threadGroupFiles(count: Int) -> String {
        String(format: String(localized: "thread_group_files"), count)
    }

    /// {count, plural, one {Read # file} other {Read # files}}
    public static func threadGroupRead(count: Int) -> String {
        String(format: String(localized: "thread_group_read"), count)
    }

    /// Searched «{query}»
    public static func threadGroupSearchedQuery(query: String) -> String {
        String(format: String(localized: "thread_group_searched_query"), query)
    }

    /// {count, plural, one {Searched once} other {Searched # times}}
    public static func threadGroupSearchedTimes(count: Int) -> String {
        String(format: String(localized: "thread_group_searched_times"), count)
    }

    /// {count, plural, one {# search} other {# searches}}
    public static func threadGroupSearches(count: Int) -> String {
        String(format: String(localized: "thread_group_searches"), count)
    }

    /// line {line}
    public static func threadLine(line: Int) -> String {
        String(format: String(localized: "thread_line"), line)
    }

    /// Open in Files
    public static let threadOpenInFiles = String(localized: "thread_open_in_files")

    /// {count, plural, one {Last line} other {Last # lines}}
    public static func threadOutputLastLines(count: Int) -> String {
        String(format: String(localized: "thread_output_last_lines"), count)
    }

    /// Create this file?
    public static let threadPermissionCreateFile = String(localized: "thread_permission_create_file")

    /// Edit this file?
    public static let threadPermissionEditFile = String(localized: "thread_permission_edit_file")

    /// Run this command?
    public static let threadPermissionRunCommand = String(localized: "thread_permission_run_command")

    /// High priority
    public static let threadPlanHighPriority = String(localized: "thread_plan_high_priority")

    /// {done} of {total}
    public static func threadPlanProgress(done: Int, total: Int) -> String {
        String(format: String(localized: "thread_plan_progress"), done, total)
    }

    /// Plan
    public static let threadPlanTitle = String(localized: "thread_plan_title")

    /// Created
    public static let threadStepCreated = String(localized: "thread_step_created")

    /// Deleted
    public static let threadStepDeleted = String(localized: "thread_step_deleted")

    /// Edited
    public static let threadStepEdited = String(localized: "thread_step_edited")

    /// Editing
    public static let threadStepEditing = String(localized: "thread_step_editing")

    /// Fetched
    public static let threadStepFetched = String(localized: "thread_step_fetched")

    /// Moved
    public static let threadStepMoved = String(localized: "thread_step_moved")

    /// Ran
    public static let threadStepRan = String(localized: "thread_step_ran")

    /// Read
    public static let threadStepRead = String(localized: "thread_step_read")

    /// Running
    public static let threadStepRunning = String(localized: "thread_step_running")

    /// Searched
    public static let threadStepSearched = String(localized: "thread_step_searched")

    /// Thinking… · {duration}
    public static func threadThinking(duration: String) -> String {
        String(format: String(localized: "thread_thinking"), duration)
    }

    /// {range} · {duration} · {count, plural, one {# step} other {# steps}}
    public static func threadTurnMeta(range: String, duration: String, count: Int) -> String {
        String(format: String(localized: "thread_turn_meta"), range, duration, count)
    }

    /// Working · {duration}
    public static func threadWorking(duration: String) -> String {
        String(format: String(localized: "thread_working"), duration)
    }

    /// Approved automatically (always allowed)
    public static let toolApprovedAlways = String(localized: "tool_approved_always")

    /// Approved automatically
    public static let toolApprovedAutomatically = String(localized: "tool_approved_automatically")

    /// Blocked by the agent's automatic mode
    public static let toolBlockedByAutoMode = String(localized: "tool_blocked_by_auto_mode")

    /// Denied
    public static let toolDenied = String(localized: "tool_denied")

    /// Changes
    public static let toolDiff = String(localized: "tool_diff")

    /// Failed
    public static let toolFailed = String(localized: "tool_failed")

    /// in {path}
    public static func toolInPath(path: String) -> String {
        String(format: String(localized: "tool_in_path"), path)
    }

    /// Input
    public static let toolInput = String(localized: "tool_input")

    /// {count} lines (from line {start}) of {total}
    public static func toolLinesFromOf(count: Int, start: Int, total: Int) -> String {
        String(format: String(localized: "tool_lines_from_of"), count, start, total)
    }

    /// {count} of {total} lines
    public static func toolLinesOf(count: Int, total: Int) -> String {
        String(format: String(localized: "tool_lines_of"), count, total)
    }

    /// {count} files
    public static func toolNFiles(count: Int) -> String {
        String(format: String(localized: "tool_n_files"), count)
    }

    /// {count} files (truncated)
    public static func toolNFilesTruncated(count: Int) -> String {
        String(format: String(localized: "tool_n_files_truncated"), count)
    }

    /// {count} lines
    public static func toolNLines(count: Int) -> String {
        String(format: String(localized: "tool_n_lines"), count)
    }

    /// {count} results
    public static func toolNResults(count: Int) -> String {
        String(format: String(localized: "tool_n_results"), count)
    }

    /// 1 file
    public static let toolOneFile = String(localized: "tool_one_file")

    /// 1 line
    public static let toolOneLine = String(localized: "tool_one_line")

    /// 1 result
    public static let toolOneResult = String(localized: "tool_one_result")

    /// Result
    public static let toolResult = String(localized: "tool_result")

    /// Running
    public static let toolRunning = String(localized: "tool_running")

    /// Done
    public static let toolSucceeded = String(localized: "tool_succeeded")

    /// View chat
    public static let viewChat = String(localized: "view_chat")

    // MARK: - common

    /// Activate microphone
    public static let activateMicrophone = String(localized: "activate_microphone")

    /// Activate voice mode
    public static let activateVoiceMode = String(localized: "activate_voice_mode")

    /// Add engine
    public static let addMac = String(localized: "add_mac")

    /// Allow
    public static let allow = String(localized: "allow")

    /// Always
    public static let always = String(localized: "always")

    /// KoeCode
    public static let appName = String(localized: "app_name")

    /// Unread answer
    public static let awaitingReply = String(localized: "awaiting_reply")

    /// Back
    public static let back = String(localized: "back")

    /// Back to {place}
    public static func backTo(place: String) -> String {
        String(format: String(localized: "back_to"), place)
    }

    /// Back to {place} (Esc or {shortcut})
    public static func backToShortcut(place: String, shortcut: String) -> String {
        String(format: String(localized: "back_to_shortcut"), place, shortcut)
    }

    /// Cancel
    public static let cancel = String(localized: "cancel")

    /// Choose...
    public static let choose = String(localized: "choose")

    /// Choose folder…
    public static let chooseProjectRootFolder = String(localized: "choose_project_root_folder")

    /// Clear context
    public static let clearContext = String(localized: "clear_context")

    /// Clear
    public static let clearShort = String(localized: "clear_short")

    /// Collapsed
    public static let collapsed = String(localized: "collapsed")

    /// Copy
    public static let copyMessage = String(localized: "copy_message")

    /// Could not transcribe. Please try again.
    public static let couldNotTranscribe = String(localized: "could_not_transcribe")

    /// Create
    public static let create = String(localized: "create")

    /// Create session
    public static let createSession = String(localized: "create_session")

    /// Could not create the session
    public static let createSessionFailedTitle = String(localized: "create_session_failed_title")

    /// Delete
    public static let delete = String(localized: "delete")

    /// Delete project
    public static let deleteProject = String(localized: "delete_project")

    /// Delete all
    public static let deleteProjectAndSessions = String(localized: "delete_project_and_sessions")

    /// The main session is deleted with the project. The project's tasks and knowledge base go to the Trash and its processes are removed, even if you keep the other sessions. What do you want to do with them?
    public static let deleteProjectConfirm = String(localized: "delete_project_confirm")

    /// Keep the others
    public static let deleteProjectKeepSessions = String(localized: "delete_project_keep_sessions")

    /// Deny
    public static let deny = String(localized: "deny")

    /// Done
    public static let done = String(localized: "done")

    /// Download more voices in Settings › Accessibility.
    public static let downloadVoicesHint = String(localized: "download_voices_hint")

    /// Downloading voice models...
    public static let downloadingVoiceModels = String(localized: "downloading_voice_models")

    /// Moving {item} was cancelled.
    public static func dragAnnounceCancel(item: String) -> String {
        String(format: String(localized: "drag_announce_cancel"), item)
    }

    /// {item} was dropped in {zone}, before {before}.
    public static func dragAnnounceDropItem(item: String, zone: String, before: String) -> String {
        String(format: String(localized: "drag_announce_drop_item"), item, zone, before)
    }

    /// {item} was dropped in {zone}.
    public static func dragAnnounceDropZone(item: String, zone: String) -> String {
        String(format: String(localized: "drag_announce_drop_zone"), item, zone)
    }

    /// {item} is not over a place where it can be dropped.
    public static func dragAnnounceOutside(item: String) -> String {
        String(format: String(localized: "drag_announce_outside"), item)
    }

    /// {item} is over {zone}, before {before}.
    public static func dragAnnounceOverItem(item: String, zone: String, before: String) -> String {
        String(format: String(localized: "drag_announce_over_item"), item, zone, before)
    }

    /// {item} is over {zone}.
    public static func dragAnnounceOverZone(item: String, zone: String) -> String {
        String(format: String(localized: "drag_announce_over_zone"), item, zone)
    }

    /// Picked up {item}.
    public static func dragAnnounceStart(item: String) -> String {
        String(format: String(localized: "drag_announce_start"), item)
    }

    /// To move this item, press it, drag it with the pointer to another place and release it. Press Escape to cancel.
    public static let dragInstructions = String(localized: "drag_instructions")

    /// Edit
    public static let edit = String(localized: "edit")

    /// Copy
    public static let editCopy = String(localized: "edit_copy")

    /// Cut
    public static let editCut = String(localized: "edit_cut")

    /// Edit
    public static let editMenu = String(localized: "edit_menu")

    /// Paste
    public static let editPaste = String(localized: "edit_paste")

    /// Redo
    public static let editRedo = String(localized: "edit_redo")

    /// Select All
    public static let editSelectAll = String(localized: "edit_select_all")

    /// Undo
    public static let editUndo = String(localized: "edit_undo")

    /// Error starting audio: {error}
    public static func errorStartingAudio(error: String) -> String {
        String(format: String(localized: "error_starting_audio"), error)
    }

    /// Expanded
    public static let expanded = String(localized: "expanded")

    /// Active
    public static let filterActiveSessions = String(localized: "filter_active_sessions")

    /// Waiting for you
    public static let filterInboxSessions = String(localized: "filter_inbox_sessions")

    /// Finish
    public static let finish = String(localized: "finish")

    /// Finish voice mode
    public static let finishVoiceMode = String(localized: "finish_voice_mode")

    /// Help
    public static let help = String(localized: "help")

    /// Hide Sidebar
    public static let hideSidebar = String(localized: "hide_sidebar")

    /// Install
    public static let install = String(localized: "install")

    /// Shift
    public static let keyShift = String(localized: "key_shift")

    /// Keyboard Shortcuts
    public static let keyboardShortcuts = String(localized: "keyboard_shortcuts")

    /// Last connected: {when}
    public static func lastConnected(when: String) -> String {
        String(format: String(localized: "last_connected"), when)
    }

    /// Main Menu
    public static let mainMenu = String(localized: "main_menu")

    /// Main
    public static let mainSessionBadge = String(localized: "main_session_badge")

    /// Make main session
    public static let makeMainSession = String(localized: "make_main_session")

    /// Move to project
    public static let moveToProject = String(localized: "move_to_project")

    /// Name:
    public static let name = String(localized: "name")

    /// Home
    public static let navigationHome = String(localized: "navigation_home")

    /// No connections yet
    public static let neverConnected = String(localized: "never_connected")

    /// New name
    public static let newName = String(localized: "new_name")

    /// No engine available
    public static let noEngines = String(localized: "no_engines")

    /// None
    public static let none = String(localized: "none")

    /// Not now
    public static let notNow = String(localized: "not_now")

    /// OK
    public static let ok = String(localized: "ok")

    /// It could not be done.
    public static let organizationActionFailed = String(localized: "organization_action_failed")

    /// This engine does not allow it.
    public static let organizationActionUnavailable = String(localized: "organization_action_unavailable")

    /// It changed in the meantime. Try again.
    public static let organizationErrorConflict = String(localized: "organization_error_conflict")

    /// The engine did not accept the data.
    public static let organizationErrorInvalidParams = String(localized: "organization_error_invalid_params")

    /// It no longer exists.
    public static let organizationErrorNotFound = String(localized: "organization_error_not_found")

    /// This connection is not allowed to do it.
    public static let organizationErrorUnauthorized = String(localized: "organization_error_unauthorized")

    /// The engine cannot do it now.
    public static let organizationErrorUnavailable = String(localized: "organization_error_unavailable")

    /// Other sessions
    public static let otherSessions = String(localized: "other_sessions")

    /// Switch overlay style
    public static let overlayStyleToggle = String(localized: "overlay_style_toggle")

    /// Paused
    public static let paused = String(localized: "paused")

    /// Pending
    public static let pending = String(localized: "pending")

    /// Provider
    public static let provider = String(localized: "provider")

    /// Reading...
    public static let reading = String(localized: "reading")

    /// Remove custom image
    public static let removeCustomImage = String(localized: "remove_custom_image")

    /// Retry
    public static let retry = String(localized: "retry")

    /// Try again
    public static let retryTest = String(localized: "retry_test")

    /// Save
    public static let save = String(localized: "save")

    /// Saving the take…
    public static let savingTakeProgress = String(localized: "saving_take_progress")

    /// General
    public static let shortcutsGeneral = String(localized: "shortcuts_general")

    /// or
    public static let shortcutsOr = String(localized: "shortcuts_or")

    /// Panels
    public static let shortcutsPanels = String(localized: "shortcuts_panels")

    /// Copy in a terminal
    public static let shortcutsTerminalCopy = String(localized: "shortcuts_terminal_copy")

    /// Paste in a terminal
    public static let shortcutsTerminalPaste = String(localized: "shortcuts_terminal_paste")

    /// Show Sidebar
    public static let showSidebar = String(localized: "show_sidebar")

    /// Sidebar width
    public static let sidebarDivider = String(localized: "sidebar_divider")

    /// Skip
    public static let skip = String(localized: "skip")

    /// Start
    public static let start = String(localized: "start")

    /// Status
    public static let status = String(localized: "status")

    /// Stop
    public static let stop = String(localized: "stop")

    /// A new version of KoeCode is available.
    public static let storeUpdate = String(localized: "store_update")

    /// View update
    public static let storeUpdateOpen = String(localized: "store_update_open")

    /// System
    public static let system = String(localized: "system")

    /// View terminal
    public static let viewTerminal = String(localized: "view_terminal")

    /// Will detect when you stop speaking
    public static let willDetectAutomatically = String(localized: "will_detect_automatically")

    /// Maximize
    public static let windowMaximize = String(localized: "window_maximize")

    /// Window
    public static let windowMenu = String(localized: "window_menu")

    /// Minimize
    public static let windowMinimize = String(localized: "window_minimize")

    /// Restore
    public static let windowRestore = String(localized: "window_restore")

    // MARK: - engines

    /// Add
    public static let addEngineAdd = String(localized: "add_engine_add")

    /// This engine already knows this computer: no PIN is needed.
    public static let addEngineAlreadyPaired = String(localized: "add_engine_already_paired")

    /// Checking the PIN…
    public static let addEngineChecking = String(localized: "add_engine_checking")

    /// Continue only if you copied the link from the computer you want to link.
    public static let addEngineConfirmHint = String(localized: "add_engine_confirm_hint")

    /// Pair with {engine}?
    public static func addEngineConfirmTitle(engine: String) -> String {
        String(format: String(localized: "add_engine_confirm_title"), engine)
    }

    /// Connecting to {address}…
    public static func addEngineConnecting(address: String) -> String {
        String(format: String(localized: "add_engine_connecting"), address)
    }

    /// The engine's certificate is not the one seen when connecting. Nothing was saved. Try again.
    public static let addEngineErrorCertificateChanged = String(localized: "add_engine_error_certificate_changed")

    /// The link is no longer active. Request a new one on the other computer.
    public static let addEngineErrorClosedLink = String(localized: "add_engine_error_closed_link")

    /// The PIN is no longer active. Request a new code on the other computer.
    public static let addEngineErrorClosedPin = String(localized: "add_engine_error_closed_pin")

    /// The connection with the engine was lost while pairing. Nothing was saved. Try again.
    public static let addEngineErrorConnectionLost = String(localized: "add_engine_error_connection_lost")

    /// The secure connection with the engine could not be set up.
    public static let addEngineErrorHandshake = String(localized: "add_engine_error_handshake")

    /// This code expired or was already used. Request a new one on the other computer and try again.
    public static let addEngineErrorInvalidToken = String(localized: "add_engine_error_invalid_token")

    /// The engine did not get this computer's certificate, so it cannot pair it. This is not a wrong PIN. Try again; if it keeps happening, restart the app.
    public static let addEngineErrorNoClientCertificate = String(localized: "add_engine_error_no_client_certificate")

    /// The engine could not be paired. Try again.
    public static let addEngineErrorNotSaved = String(localized: "add_engine_error_not_saved")

    /// The server that answered is not the engine of this link: the fingerprint does not match. Nothing was sent. Check that you are on the right network and try again.
    public static let addEngineErrorNotTheEngine = String(localized: "add_engine_error_not_the_engine")

    /// The engine's identity could not be verified: the connection may not be with that engine, someone on this network may be in the middle. Nothing was saved. Pair with the engine's link instead.
    public static let addEngineErrorNotVerified = String(localized: "add_engine_error_not_verified")

    /// This engine and this app do not share a protocol version. Update KoeCode on the other computer or on this one.
    public static let addEngineErrorProtocol = String(localized: "add_engine_error_protocol")

    /// The engine refused the pairing. Start again on the other computer.
    public static let addEngineErrorRefused = String(localized: "add_engine_error_refused")

    /// Cannot connect to the engine. Check that its computer is on and online.
    public static let addEngineErrorUnreachable = String(localized: "add_engine_error_unreachable")

    /// server.local or 192.168.1.20
    public static let addEngineHostPlaceholder = String(localized: "add_engine_host_placeholder")

    /// This engine is already in your list.
    public static let addEngineKnownHint = String(localized: "add_engine_known_hint")

    /// This engine was already paired with this computer: it was not added again.
    public static let addEngineKnownMessage = String(localized: "add_engine_known_message")

    /// {engine} is already in your list
    public static func addEngineKnownTitle(engine: String) -> String {
        String(format: String(localized: "add_engine_known_title"), engine)
    }

    /// Pairing with {engine}…
    public static func addEngineLinking(engine: String) -> String {
        String(format: String(localized: "add_engine_linking"), engine)
    }

    /// Pairing with the engine…
    public static let addEngineLinkingUnnamed = String(localized: "add_engine_linking_unnamed")

    /// The engine of this code is the one running on this computer: it is already in your list.
    public static let addEngineOwnMessage = String(localized: "add_engine_own_message")

    /// This is this computer's engine
    public static let addEngineOwnTitle = String(localized: "add_engine_own_title")

    /// The engine is connecting. Its sessions show up in the sidebar, in its own group.
    public static let addEnginePairedMessage = String(localized: "add_engine_paired_message")

    /// {engine} added
    public static func addEnginePairedTitle(engine: String) -> String {
        String(format: String(localized: "add_engine_paired_title"), engine)
    }

    /// PIN shown by the engine
    public static let addEnginePinField = String(localized: "add_engine_pin_field")

    /// Show engines
    public static let addEngineShowEngines = String(localized: "add_engine_show_engines")

    /// Start over
    public static let addEngineStartOver = String(localized: "add_engine_start_over")

    /// Engines cannot be added here: this window has no connection to the app's core.
    public static let addEngineUnavailable = String(localized: "add_engine_unavailable")

    /// Use the link
    public static let addEngineUseLink = String(localized: "add_engine_use_link")

    /// Encoding error
    public static let certEncodingFailed = String(localized: "cert_encoding_failed")

    /// Error generating certificate
    public static let certGenerationFailed = String(localized: "cert_generation_failed")

    /// Identity not found
    public static let certIdentityNotFound = String(localized: "cert_identity_not_found")

    /// Invalid certificate
    public static let certInvalid = String(localized: "cert_invalid")

    /// Error generating private key
    public static let certKeyGenerationFailed = String(localized: "cert_key_generation_failed")

    /// Keychain error: {status}
    public static func certKeychainError(status: Int) -> String {
        String(format: String(localized: "cert_keychain_error"), status)
    }

    /// Connect
    public static let connect = String(localized: "connect")

    /// Connect now
    public static let connectNow = String(localized: "connect_now")

    /// Connected
    public static let connected = String(localized: "connected")

    /// Connecting…
    public static let connecting = String(localized: "connecting")

    /// IP address
    public static let connectionAddressIp = String(localized: "connection_address_ip")

    /// Local name
    public static let connectionAddressLocalName = String(localized: "connection_address_local_name")

    /// Computer name
    public static let connectionAddressShortName = String(localized: "connection_address_short_name")

    /// Addresses advertised by the engine
    public static let connectionAddresses = String(localized: "connection_addresses")

    /// Check that its computer is on and online. KoeCode will keep trying.
    public static let connectionCheckEngine = String(localized: "connection_check_engine")

    /// Check that their computers are on and online. KoeCode will keep trying.
    public static let connectionCheckEngines = String(localized: "connection_check_engines")

    /// Cannot connect to {name}
    public static func connectionFailedEngine(name: String) -> String {
        String(format: String(localized: "connection_failed_engine"), name)
    }

    /// Cannot connect to your engines
    public static let connectionFailedEngines = String(localized: "connection_failed_engines")

    /// This device is offline
    public static let connectionNoNetwork = String(localized: "connection_no_network")

    /// KoeCode will connect as soon as it is back.
    public static let connectionNoNetworkAdvice = String(localized: "connection_no_network_advice")

    /// Pair it again with a new code or link.
    public static let connectionPairAgain = String(localized: "connection_pair_again")

    /// Connected through
    public static let connectionPath = String(localized: "connection_path")

    /// Direct connection · local network
    public static let connectionPathLan = String(localized: "connection_path_lan")

    /// {route} · {duration} ago
    public static func connectionPathLast(route: String, duration: String) -> String {
        String(format: String(localized: "connection_path_last"), route, duration)
    }

    /// {route} · just now
    public static func connectionPathRecent(route: String) -> String {
        String(format: String(localized: "connection_path_recent"), route)
    }

    /// From any network · direct
    public static let connectionPathTailcatDirect = String(localized: "connection_path_tailcat_direct")

    /// From any network · via relay
    public static let connectionPathTailcatRelay = String(localized: "connection_path_tailcat_relay")

    /// Tailscale
    public static let connectionPathTailscale = String(localized: "connection_path_tailscale")

    /// Direct connection · {vpn}
    public static func connectionPathVpn(vpn: String) -> String {
        String(format: String(localized: "connection_path_vpn"), vpn)
    }

    /// Open Settings to see what each one needs.
    public static let connectionSeeSettings = String(localized: "connection_see_settings")

    /// Apply changes
    public static let connectionSettingsConfirm = String(localized: "connection_settings_confirm")

    /// This device does not have permission to change the engine’s connections.
    public static let connectionSettingsDenied = String(localized: "connection_settings_denied")

    /// This change may disconnect this device. You may need to change settings on the computer running the engine to reconnect.
    public static let connectionSettingsDisconnect = String(localized: "connection_settings_disconnect")

    /// Engine connections
    public static let connectionSettingsEngine = String(localized: "connection_settings_engine")

    /// Only this computer will be able to use the engine
    public static let connectionSettingsLocalOnly = String(localized: "connection_settings_local_only")

    /// Other devices will lose access. You can only restore it on the computer running the engine.
    public static let connectionSettingsLocalWarning = String(localized: "connection_settings_local_warning")

    /// Connection lost. Check the engine settings when you reconnect.
    public static let connectionSettingsLost = String(localized: "connection_settings_lost")

    /// This engine does not use KoeCode servers to connect
    public static let connectionSettingsPrivate = String(localized: "connection_settings_private")

    /// Could not load the engine’s connection settings.
    public static let connectionSettingsReadFailed = String(localized: "connection_settings_read_failed")

    /// These settings affect all devices linked to the engine.
    public static let connectionSettingsScope = String(localized: "connection_settings_scope")

    /// Connections
    public static let connectionSettingsTitle = String(localized: "connection_settings_title")

    /// Update KoeCode on this device.
    public static let connectionUpdateApp = String(localized: "connection_update_app")

    /// Step {step} of 5 failed: {what}. KoeCode already runs on the engine, but some projects or data from the previous version may be missing: it will try again the next time it starts.
    public static func cutOverFailedMessage(step: Int, what: String) -> String {
        String(format: String(localized: "cut_over_failed_message"), step, what)
    }

    /// Could not move to the engine
    public static let cutOverFailedTitle = String(localized: "cut_over_failed_title")

    /// KoeCode now runs on the engine, but it could not take along the key your devices were paired with. Pair each iPhone and iPad again with “Pair device”.
    public static let cutOverRepairMessage = String(localized: "cut_over_repair_message")

    /// Pair your iPhones and iPads again
    public static let cutOverRepairTitle = String(localized: "cut_over_repair_title")

    /// remove the previous version's hooks and open the engine to your devices
    public static let cutOverStepHandOver = String(localized: "cut_over_step_hand_over")

    /// hand the Mac's identity to the engine
    public static let cutOverStepIdentity = String(localized: "cut_over_step_identity")

    /// import the projects and the data
    public static let cutOverStepImport = String(localized: "cut_over_step_import")

    /// bring Koe to the engine
    public static let cutOverStepKoe = String(localized: "cut_over_step_koe")

    /// record that the move is done
    public static let cutOverStepMarker = String(localized: "cut_over_step_marker")

    /// This version of KoeCode on the Mac only connects with the same version on iPhone and iPad. Update them from the App Store to keep using them with this Mac.
    public static let cutOverUpdateDevicesMessage = String(localized: "cut_over_update_devices_message")

    /// Update KoeCode on your iPhones and iPads
    public static let cutOverUpdateDevicesTitle = String(localized: "cut_over_update_devices_title")

    /// Disconnected
    public static let disconnected = String(localized: "disconnected")

    /// Engine
    public static let engine = String(localized: "engine")

    /// The engine could not do it: {reason}
    public static func engineActionFailed(reason: String) -> String {
        String(format: String(localized: "engine_action_failed"), reason)
    }

    /// The engine is not connected: nothing was sent
    public static let engineActionNotConnected = String(localized: "engine_action_not_connected")

    /// The session is not running in the engine: open it again
    public static let engineActionSessionNotRunning = String(localized: "engine_action_session_not_running")

    /// The session could not be started: {reason}
    public static func engineActionStartFailed(reason: String) -> String {
        String(format: String(localized: "engine_action_start_failed"), reason)
    }

    /// Enabled
    public static let engineAgentEnabled = String(localized: "engine_agent_enabled")

    /// Login agent
    public static let engineAgentLabel = String(localized: "engine_agent_label")

    /// Not available in this build
    public static let engineAgentNotFound = String(localized: "engine_agent_not_found")

    /// Not registered
    public static let engineAgentNotRegistered = String(localized: "engine_agent_not_registered")

    /// Waiting for approval
    public static let engineAgentRequiresApproval = String(localized: "engine_agent_requires_approval")

    /// {title} · {engine}
    public static func engineAlertTitle(title: String, engine: String) -> String {
        String(format: String(localized: "engine_alert_title"), title, engine)
    }

    /// Accepted connections
    public static let engineCardAccept = String(localized: "engine_card_accept")

    /// For connecting directly to this engine.
    public static let engineCardAddresses = String(localized: "engine_card_addresses")

    /// Nothing on the engine will be deleted. To use it again, you will need to link it again.
    public static let engineCardAgain = String(localized: "engine_card_again")

    /// Change relay?
    public static let engineCardAsk = String(localized: "engine_card_ask")

    /// Engines connect automatically when you reopen the app.
    public static let engineCardAuto = String(localized: "engine_card_auto")

    /// This connection will close and no devices will be able to connect. Only the computer running the engine can turn connections back on.
    public static let engineCardAway = String(localized: "engine_card_away")

    /// Change
    public static let engineCardChange = String(localized: "engine_card_change")

    /// Turn off “From any network”?
    public static let engineCardCutFar = String(localized: "engine_card_cut_far")

    /// Turn off “From your network”?
    public static let engineCardCutNear = String(localized: "engine_card_cut_near")

    /// Direct
    public static let engineCardDirect = String(localized: "engine_card_direct")

    /// Turn off
    public static let engineCardDisable = String(localized: "engine_card_disable")

    /// Alternative address
    public static let engineCardExtra = String(localized: "engine_card_extra")

    /// Also included in the QR code. For example, a domain or public IP address.
    public static let engineCardExtraHint = String(localized: "engine_card_extra_hint")

    /// Even away from home, with no setup.
    public static let engineCardFarHint = String(localized: "engine_card_far_hint")

    /// Without Pro, KoeCode connects to one engine. The others stay linked and return automatically when you sign in with Pro.
    public static let engineCardFree = String(localized: "engine_card_free")

    /// Devices connected now will receive the new address. Others will need to connect once from your local network or link again.
    public static let engineCardHandover = String(localized: "engine_card_handover")

    /// Turn off all connections to this engine?
    public static let engineCardLast = String(localized: "engine_card_last")

    /// My engines
    public static let engineCardList = String(localized: "engine_card_list")

    /// Only this computer will be able to use it until you turn either connection back on.
    public static let engineCardLocal = String(localized: "engine_card_local")

    /// Engine log
    public static let engineCardLog = String(localized: "engine_card_log")

    /// This connection will close. You can only reconnect from the same network or over a VPN such as Tailscale.
    public static let engineCardLoseFar = String(localized: "engine_card_lose_far")

    /// This direct connection will close. To reconnect, use “From any network”.
    public static let engineCardLoseNear = String(localized: "engine_card_lose_near")

    /// From your network
    public static let engineCardNear = String(localized: "engine_card_near")

    /// Direct connection over your local network, Tailscale or another VPN.
    public static let engineCardNearHint = String(localized: "engine_card_near_hint")

    /// Update the engine
    public static let engineCardOld = String(localized: "engine_card_old")

    /// Link again…
    public static let engineCardPair = String(localized: "engine_card_pair")

    /// Identifies this engine when linking.
    public static let engineCardPin = String(localized: "engine_card_pin")

    /// Via relay
    public static let engineCardRelay = String(localized: "engine_card_relay")

    /// Helps connect from other networks. Everything is encrypted.
    public static let engineCardRelayHint = String(localized: "engine_card_relay_hint")

    /// Restart engine…
    public static let engineCardRestart = String(localized: "engine_card_restart")

    /// Changes affect all linked devices.
    public static let engineCardScope = String(localized: "engine_card_scope")

    /// Unlink this engine…
    public static let engineCardUnlink = String(localized: "engine_card_unlink")

    /// Unlink {name}?
    public static func engineCardUnlinkTitle(name: String) -> String {
        String(format: String(localized: "engine_card_unlink_title"), name)
    }

    /// Add…
    public static let engineCardWindowAdd = String(localized: "engine_card_window_add")

    /// Enter the address
    public static let engineCardWindowAddress = String(localized: "engine_card_window_address")

    /// Find it on the engine’s page on the other computer.
    public static let engineCardWindowAddressHelp = String(localized: "engine_card_window_address_help")

    /// A name or an IP address. Include the port only if it differs from 8765.
    public static let engineCardWindowAddressHint = String(localized: "engine_card_window_address_hint")

    /// Check the address and port.
    public static let engineCardWindowAddressInvalid = String(localized: "engine_card_window_address_invalid")

    /// Other ways
    public static let engineCardWindowAlternatives = String(localized: "engine_card_window_alternatives")

    /// Can’t scan it?
    public static let engineCardWindowAnother = String(localized: "engine_card_window_another")

    /// Change…
    public static let engineCardWindowChange = String(localized: "engine_card_window_change")

    /// Enter the PIN shown on the other computer when you click “Link device”.
    public static let engineCardWindowCode = String(localized: "engine_card_window_code")

    /// Link
    public static let engineCardWindowConfirm = String(localized: "engine_card_window_confirm")

    /// Continue
    public static let engineCardWindowContinue = String(localized: "engine_card_window_continue")

    /// Copy the link
    public static let engineCardWindowCopy = String(localized: "engine_card_window_copy")

    /// Could not copy the link.
    public static let engineCardWindowCopyFail = String(localized: "engine_card_window_copy_fail")

    /// Paste it on your other device. Don’t share it with anyone else.
    public static let engineCardWindowCopyHint = String(localized: "engine_card_window_copy_hint")

    /// No engines yet
    public static let engineCardWindowEmpty = String(localized: "engine_card_window_empty")

    /// Check that the other computer is on, on this network and has “From your network” turned on. Click “Link device” there.
    public static let engineCardWindowEmptyHelp = String(localized: "engine_card_window_empty_help")

    /// Could not link
    public static let engineCardWindowFailed = String(localized: "engine_card_window_failed")

    /// On the other computer, open KoeCode, go to Engines and click “Link device”.
    public static let engineCardWindowHelp = String(localized: "engine_card_window_help")

    /// Only works on your network
    public static let engineCardWindowLocal = String(localized: "engine_card_window_local")

    /// To use it away from home, turn on “From any network” on this engine.
    public static let engineCardWindowLocalHelp = String(localized: "engine_card_window_local_help")

    /// On your network
    public static let engineCardWindowNetwork = String(localized: "engine_card_window_network")

    /// This engine does not accept connections
    public static let engineCardWindowOff = String(localized: "engine_card_window_off")

    /// To link a device, turn on “From your network” or “From any network” first.
    public static let engineCardWindowOffHelp = String(localized: "engine_card_window_off_help")

    /// You’re already using an engine
    public static let engineCardWindowOne = String(localized: "engine_card_window_one")

    /// Could not read the link. Copy it and press Ctrl+V in this window.
    public static let engineCardWindowPasteFail = String(localized: "engine_card_window_paste_fail")

    /// Only if both are on the same network.
    public static let engineCardWindowPinHelp = String(localized: "engine_card_window_pin_help")

    /// On the other device, open KoeCode and scan this code.
    public static let engineCardWindowQr = String(localized: "engine_card_window_qr")

    /// Looking for engines…
    public static let engineCardWindowSearch = String(localized: "engine_card_window_search")

    /// Link a device
    public static let engineCardWindowTitle = String(localized: "engine_card_window_title")

    /// Link to this engine?
    public static let engineCardWindowUnnamed = String(localized: "engine_card_window_unnamed")

    /// Link to {name}
    public static func engineCardWindowWith(name: String) -> String {
        String(format: String(localized: "engine_card_window_with"), name)
    }

    /// Incorrect PIN. Check the PIN currently displayed on the other computer.
    public static let engineCardWindowWrong = String(localized: "engine_card_window_wrong")

    /// This computer's identity cannot be read from the keychain
    public static let engineClientIdentityUnreadable = String(localized: "engine_client_identity_unreadable")

    /// Color
    public static let engineColor = String(localized: "engine_color")

    /// Blue
    public static let engineColorBlue = String(localized: "engine_color_blue")

    /// Brown
    public static let engineColorBrown = String(localized: "engine_color_brown")

    /// Indigo
    public static let engineColorIndigo = String(localized: "engine_color_indigo")

    /// Mint
    public static let engineColorMint = String(localized: "engine_color_mint")

    /// Orange
    public static let engineColorOrange = String(localized: "engine_color_orange")

    /// Pink
    public static let engineColorPink = String(localized: "engine_color_pink")

    /// Purple
    public static let engineColorPurple = String(localized: "engine_color_purple")

    /// Teal
    public static let engineColorTeal = String(localized: "engine_color_teal")

    /// The engine returned an error: {reason}
    public static func engineDataFailed(reason: String) -> String {
        String(format: String(localized: "engine_data_failed"), reason)
    }

    /// Connecting to the engine…
    public static let engineDataLoading = String(localized: "engine_data_loading")

    /// No connection to the engine
    public static let engineDataOffline = String(localized: "engine_data_offline")

    /// The engine does not know this project: {reason}
    public static func engineDataProjectUnknown(reason: String) -> String {
        String(format: String(localized: "engine_data_project_unknown"), reason)
    }

    /// What you see may not be up to date.
    public static let engineDataStale = String(localized: "engine_data_stale")

    /// Could not save to the engine: {reason}
    public static func engineDataWriteFailed(reason: String) -> String {
        String(format: String(localized: "engine_data_write_failed"), reason)
    }

    /// Engine details
    public static let engineDetails = String(localized: "engine_details")

    /// Could not unpair the device
    public static let engineDeviceRevokeFailedTitle = String(localized: "engine_device_revoke_failed_title")

    /// {days} d
    public static func engineDurationDays(days: String) -> String {
        String(format: String(localized: "engine_duration_days"), days)
    }

    /// {hours} h
    public static func engineDurationHours(hours: String) -> String {
        String(format: String(localized: "engine_duration_hours"), hours)
    }

    /// {milliseconds} ms
    public static func engineDurationMilliseconds(milliseconds: String) -> String {
        String(format: String(localized: "engine_duration_milliseconds"), milliseconds)
    }

    /// {minutes} min
    public static func engineDurationMinutes(minutes: String) -> String {
        String(format: String(localized: "engine_duration_minutes"), minutes)
    }

    /// {seconds} s
    public static func engineDurationSeconds(seconds: String) -> String {
        String(format: String(localized: "engine_duration_seconds"), seconds)
    }

    /// exit code {code}
    public static func engineExitCode(code: Int) -> String {
        String(format: String(localized: "engine_exit_code"), code)
    }

    /// signal {signal}
    public static func engineExitSignal(signal: Int) -> String {
        String(format: String(localized: "engine_exit_signal"), signal)
    }

    /// The engine binary is missing: {path}
    public static func engineFailureBinaryMissing(path: String) -> String {
        String(format: String(localized: "engine_failure_binary_missing"), path)
    }

    /// The engine binary cannot be run: {path}
    public static func engineFailureBinaryNotExecutable(path: String) -> String {
        String(format: String(localized: "engine_failure_binary_not_executable"), path)
    }

    /// Could not connect to the engine
    public static let engineFailureConnection = String(localized: "engine_failure_connection")

    /// The engine quit {failures} times in a row ({lastExit})
    public static func engineFailureExitedRepeatedly(failures: Int, lastExit: String) -> String {
        String(format: String(localized: "engine_failure_exited_repeatedly"), failures, lastExit)
    }

    /// The engine could not be launched: {error}
    public static func engineFailureLaunch(error: String) -> String {
        String(format: String(localized: "engine_failure_launch"), error)
    }

    /// The engine did not accept the app
    public static let engineFailureNotAuthenticated = String(localized: "engine_failure_not_authenticated")

    /// The engine did not open its socket in time: {path}
    public static func engineFailureSocketNotReady(path: String) -> String {
        String(format: String(localized: "engine_failure_socket_not_ready"), path)
    }

    /// Engine
    public static let engineFallbackName = String(localized: "engine_fallback_name")

    /// All
    public static let engineFilterAll = String(localized: "engine_filter_all")

    /// Fold {name}
    public static func engineGroupFold(name: String) -> String {
        String(format: String(localized: "engine_group_fold"), name)
    }

    /// Unfold {name}
    public static func engineGroupUnfold(name: String) -> String {
        String(format: String(localized: "engine_group_unfold"), name)
    }

    /// The engine could not bring Koe up
    public static let engineKoeFailed = String(localized: "engine_koe_failed")

    /// No connection to the engine: Koe is not available
    public static let engineKoeNoConnection = String(localized: "engine_koe_no_connection")

    /// The engine cannot start Koe now: it has no agent available
    public static let engineKoeUnavailable = String(localized: "engine_koe_unavailable")

    /// , 
    public static let engineListSeparator = String(localized: "engine_list_separator")

    /// The engine could not apply the change. Try again.
    public static let engineMobileFailed = String(localized: "engine_mobile_failed")

    /// Sign in with Pro to use several engines at once, or unlink your current engine to add another one.
    public static let engineMobileLimit = String(localized: "engine_mobile_limit")

    /// Login agent
    public static let engineModeAgent = String(localized: "engine_mode_agent")

    /// Process of the app
    public static let engineModeChild = String(localized: "engine_mode_child")

    /// The engine's name can't be blank.
    public static let engineNameBlank = String(localized: "engine_name_blank")

    /// Engine name
    public static let engineNameField = String(localized: "engine_name_field")

    /// {name} ({host})
    public static func engineNameWithHost(name: String, host: String) -> String {
        String(format: String(localized: "engine_name_with_host"), name, host)
    }

    /// The engine is not connected.
    public static let engineNotConnectedReason = String(localized: "engine_not_connected_reason")

    /// Connecting to the engine
    public static let engineNoticeConnecting = String(localized: "engine_notice_connecting")

    /// {reason}. {detail}
    public static func engineNoticeDetail(reason: String, detail: String) -> String {
        String(format: String(localized: "engine_notice_detail"), reason, detail)
    }

    /// No connection to the engine: {reason}
    public static func engineNoticeFailed(reason: String) -> String {
        String(format: String(localized: "engine_notice_failed"), reason)
    }

    /// Show connection details
    public static let engineNoticeHint = String(localized: "engine_notice_hint")

    /// Agent not available in this build: the engine runs as a process of the app.
    public static let engineNoticeNotFound = String(localized: "engine_notice_not_found")

    /// Your conversation is still here. Your messages will go out when the engine reconnects.
    public static let engineNoticeQueue = String(localized: "engine_notice_queue")

    /// Reconnecting to the engine
    public static let engineNoticeReconnecting = String(localized: "engine_notice_reconnecting")

    /// The agent could not be registered ({error}): the engine runs as a process of the app.
    public static func engineNoticeRegistrationFailed(error: String) -> String {
        String(format: String(localized: "engine_notice_registration_failed"), error)
    }

    /// Allow KoeCode in Login Items so the engine keeps running when you quit the app. Meanwhile it runs as a process of the app.
    public static let engineNoticeRequiresApproval = String(localized: "engine_notice_requires_approval")

    /// Engine: {name}
    public static func engineOfRow(name: String) -> String {
        String(format: String(localized: "engine_of_row"), name)
    }

    /// Engine of this computer
    public static let engineOfThisComputer = String(localized: "engine_of_this_computer")

    /// Offline
    public static let engineOffline = String(localized: "engine_offline")

    /// Offline: {reason}
    public static func engineOfflineReason(reason: String) -> String {
        String(format: String(localized: "engine_offline_reason"), reason)
    }

    /// Open Login Items
    public static let engineOpenLoginItems = String(localized: "engine_open_login_items")

    /// Engine settings
    public static let engineOpenSettings = String(localized: "engine_open_settings")

    /// macOS
    public static let engineOsDarwin = String(localized: "engine_os_darwin")

    /// Only this device uses this address. Removing it keeps the addresses advertised by the engine.
    public static let enginePageAddressesFooter = String(localized: "engine_page_addresses_footer")

    /// Connection
    public static let enginePageConnection = String(localized: "engine_page_connection")

    /// Remove
    public static let enginePageForgetConfirm = String(localized: "engine_page_forget_confirm")

    /// Last connected
    public static let enginePageLastConnected = String(localized: "engine_page_last_connected")

    /// Additional address
    public static let enginePageOtherAddress = String(localized: "engine_page_other_address")

    /// Save and reconnect
    public static let enginePageSaveAddresses = String(localized: "engine_page_save_addresses")

    /// Could not open pairing
    public static let enginePairingFailedTitle = String(localized: "engine_pairing_failed_title")

    /// App protocol {app}, engine protocol {engine}
    public static func engineProtocolMismatch(app: String, engine: String) -> String {
        String(format: String(localized: "engine_protocol_mismatch"), app, engine)
    }

    /// The engine on this computer has stopped.
    public static let engineRemedyLocalStart = String(localized: "engine_remedy_local_start")

    /// Get a new code or link on the computer running the engine.
    public static let engineRemedyRepair = String(localized: "engine_remedy_repair")

    /// Check that the computer running the engine is on and online. The app will keep trying automatically.
    public static let engineRemedyUnreachable = String(localized: "engine_remedy_unreachable")

    /// Update this app to connect to this engine.
    public static let engineRemedyUpdateApp = String(localized: "engine_remedy_update_app")

    /// Update KoeCode on the engine's machine and try again.
    public static let engineRemedyUpdateEngine = String(localized: "engine_remedy_update_engine")

    /// Type a name for the engine.
    public static let engineRenameBlank = String(localized: "engine_rename_blank")

    /// Restart
    public static let engineRestartConfirmButton = String(localized: "engine_restart_confirm_button")

    /// Whatever is running in the engine's sessions is cut. The sessions come back with their conversation when the engine starts again.
    public static let engineRestartConfirmMessage = String(localized: "engine_restart_confirm_message")

    /// Restart the engine now?
    public static let engineRestartConfirmTitle = String(localized: "engine_restart_confirm_title")

    /// The engine could not be restarted: {error}
    public static func engineRestartFailed(error: String) -> String {
        String(format: String(localized: "engine_restart_failed"), error)
    }

    /// The engine is restarting.
    public static let engineRestartOutcomeNow = String(localized: "engine_restart_outcome_now")

    /// The engine will restart once it is idle.
    public static let engineRestartOutcomeScheduled = String(localized: "engine_restart_outcome_scheduled")

    /// Restart pending: it waits until no turn, permission or plan is running.
    public static let engineRestartWaitsForIdle = String(localized: "engine_restart_waits_for_idle")

    /// Tries to connect
    public static let engineRowConnectsHint = String(localized: "engine_row_connects_hint")

    /// Opens the engine's details
    public static let engineRowOpensDetailsHint = String(localized: "engine_row_opens_details_hint")

    /// The engine could not do it.
    public static let engineSettingsErrorGeneric = String(localized: "engine_settings_error_generic")

    /// This engine does not allow it from here.
    public static let engineSettingsErrorUnavailable = String(localized: "engine_settings_error_unavailable")

    /// Name
    public static let engineSettingsName = String(localized: "engine_settings_name")

    /// Its version, system and updates show once the engine is connected.
    public static let engineSettingsOffline = String(localized: "engine_settings_offline")

    /// {system} ({arch})
    public static func engineSettingsSystemValue(system: String, arch: String) -> String {
        String(format: String(localized: "engine_settings_system_value"), system, arch)
    }

    /// Show the log
    public static let engineShowLog = String(localized: "engine_show_log")

    /// Update KoeCode to use this engine
    public static let engineStateAppTooOld = String(localized: "engine_state_app_too_old")

    /// Engine connected
    public static let engineStateConnected = String(localized: "engine_state_connected")

    /// The engine could not start
    public static let engineStateFailed = String(localized: "engine_state_failed")

    /// The engine is not running
    public static let engineStateNotStarted = String(localized: "engine_state_not_started")

    /// Starting the engine…
    public static let engineStateStarting = String(localized: "engine_state_starting")

    /// Engine stopped
    public static let engineStateStopped = String(localized: "engine_state_stopped")

    /// Updating the engine…
    public static let engineStateUpdating = String(localized: "engine_state_updating")

    /// This version of the engine is not compatible with the app
    public static let engineStateVersionMismatch = String(localized: "engine_state_version_mismatch")

    /// Incompatible
    public static let engineStatusIncompatible = String(localized: "engine_status_incompatible")

    /// {engine}: {status}
    public static func engineStatusLabel(engine: String, status: String) -> String {
        String(format: String(localized: "engine_status_label"), engine, status)
    }

    /// Unreachable
    public static let engineStatusUnreachable = String(localized: "engine_status_unreachable")

    /// An update is being installed.
    public static let engineUpdateApplying = String(localized: "engine_update_applying")

    /// Available
    public static let engineUpdateAvailable = String(localized: "engine_update_available")

    /// Beta
    public static let engineUpdateChannelBeta = String(localized: "engine_update_channel_beta")

    /// Stable
    public static let engineUpdateChannelStable = String(localized: "engine_update_channel_stable")

    /// This engine is a development build: it does not update itself.
    public static let engineUpdateDisabledDevBuild = String(localized: "engine_update_disabled_dev_build")

    /// This engine is updated by the app it came with: it updates when the app does.
    public static let engineUpdateDisabledManagedByApp = String(localized: "engine_update_disabled_managed_by_app")

    /// This engine has no updates set up (its release key is missing).
    public static let engineUpdateDisabledNotConfigured = String(localized: "engine_update_disabled_not_configured")

    /// Updates are turned off on this engine.
    public static let engineUpdateDisabledUnknown = String(localized: "engine_update_disabled_unknown")

    /// an update is already being applied.
    public static let engineUpdateErrorConflict = String(localized: "engine_update_error_conflict")

    /// the new version could not be downloaded.
    public static let engineUpdateErrorDownload = String(localized: "engine_update_error_download")

    /// the new version could not be installed.
    public static let engineUpdateErrorInstall = String(localized: "engine_update_error_install")

    /// there is no version for this system.
    public static let engineUpdateErrorNoPlatform = String(localized: "engine_update_error_no_platform")

    /// the engine's install folder is not writable.
    public static let engineUpdateErrorNotWritable = String(localized: "engine_update_error_not_writable")

    /// the update failed.
    public static let engineUpdateErrorOther = String(localized: "engine_update_error_other")

    /// updates are not available on this engine.
    public static let engineUpdateErrorUpdaterOff = String(localized: "engine_update_error_updater_off")

    /// the downloaded version did not pass verification.
    public static let engineUpdateErrorVerify = String(localized: "engine_update_error_verify")

    /// The engine could not be updated: {reason}
    public static func engineUpdateFailed(reason: String) -> String {
        String(format: String(localized: "engine_update_failed"), reason)
    }

    /// Version {version} was rolled back before: it only installs if you ask for it.
    public static func engineUpdateHeld(version: String) -> String {
        String(format: String(localized: "engine_update_held"), version)
    }

    /// Last failure ({when}): {reason}
    public static func engineUpdateLastError(when: String, reason: String) -> String {
        String(format: String(localized: "engine_update_last_error"), when, reason)
    }

    /// Checking the updates…
    public static let engineUpdateLoading = String(localized: "engine_update_loading")

    /// Not yet
    public static let engineUpdateNeverChecked = String(localized: "engine_update_never_checked")

    /// Update now
    public static let engineUpdateNow = String(localized: "engine_update_now")

    /// Updating to {version}: the engine restarts.
    public static func engineUpdateOutcomeNow(version: String) -> String {
        String(format: String(localized: "engine_update_outcome_now"), version)
    }

    /// The engine got the request.
    public static let engineUpdateOutcomeOther = String(localized: "engine_update_outcome_other")

    /// It will update to {version} once the engine is idle.
    public static func engineUpdateOutcomeScheduled(version: String) -> String {
        String(format: String(localized: "engine_update_outcome_scheduled"), version)
    }

    /// The engine is already up to date ({version}).
    public static func engineUpdateOutcomeUpToDate(version: String) -> String {
        String(format: String(localized: "engine_update_outcome_up_to_date"), version)
    }

    /// A restart was asked for and has not happened yet.
    public static let engineUpdateRestartRequested = String(localized: "engine_update_restart_requested")

    /// Version {version} was rolled back to {restoredTo} ({when}): {reason}
    public static func engineUpdateRollback(version: String, restoredTo: String, when: String, reason: String) -> String {
        String(format: String(localized: "engine_update_rollback"), version, restoredTo, when, reason)
    }

    /// it kept crashing on start.
    public static let engineUpdateRollbackCrashLoop = String(localized: "engine_update_rollback_crash_loop")

    /// it did not confirm in time that it worked.
    public static let engineUpdateRollbackDeadline = String(localized: "engine_update_rollback_deadline")

    /// it did not start properly.
    public static let engineUpdateRollbackOther = String(localized: "engine_update_rollback_other")

    /// Up to date
    public static let engineUpdateUpToDate = String(localized: "engine_update_up_to_date")

    /// An update or a restart waits for the engine to be idle.
    public static let engineUpdateWaitingIdle = String(localized: "engine_update_waiting_idle")

    /// Version
    public static let engineVersionLabel = String(localized: "engine_version_label")

    /// Add engine…
    public static let enginesAdd = String(localized: "engines_add")

    /// Address
    public static let enginesAddAddress = String(localized: "engines_add_address")

    /// IP, name.local or Tailscale name
    public static let enginesAddAddressPlaceholder = String(localized: "engines_add_address_placeholder")

    /// Fingerprint
    public static let enginesAddFingerprint = String(localized: "engines_add_fingerprint")

    /// Looking for engines needs the local network permission: turn it on in System Settings › Privacy & Security › Local Network. You can still pair with a link or an address.
    public static let enginesAddLocalNetworkDenied = String(localized: "engines_add_local_network_denied")

    /// Name
    public static let enginesAddName = String(localized: "engines_add_name")

    /// PIN
    public static let enginesAddPin = String(localized: "engines_add_pin")

    /// Port
    public static let enginesAddPort = String(localized: "engines_add_port")

    /// Try again
    public static let enginesAddTryAgain = String(localized: "engines_add_try_again")

    /// Checking…
    public static let enginesAddVerifying = String(localized: "engines_add_verifying")

    /// The engine revoked this computer, or this computer's identity changed. It is not retried: pair it again with a new code from that engine, or remove it.
    public static let enginesForgottenHint = String(localized: "engines_forgotten_hint")

    /// Without Pro, KoeCode works with one engine. Your other engines stay in Settings › Connection, where you can sign in to an account with Pro or unpair them.
    public static let enginesHiddenMessage = String(localized: "engines_hidden_message")

    /// Without Pro, KoeCode works with this computer's engine. Your other engines stay in Settings › Engines, where you can sign in to an account with Pro or remove them.
    public static let enginesHiddenMessageComputer = String(localized: "engines_hidden_message_computer")

    /// Your other engines need Pro
    public static let enginesHiddenTitle = String(localized: "engines_hidden_title")

    /// This computer's identity for remote engines is not in the system keyring: it is kept in a file only you can read, because the system has no keyring.
    public static let enginesIdentityInFile = String(localized: "engines_identity_in_file")

    /// The system keyring no longer has this computer's identity, so remote engines stay disconnected. If you can get the keyring back, try again. If not, create another identity in Settings › Engines and pair those engines again.
    public static let enginesIdentityLost = String(localized: "engines_identity_lost")

    /// Create another identity
    public static let enginesIdentityReplace = String(localized: "engines_identity_replace")

    /// The system keyring did not let the app read this computer's identity, so remote engines stay disconnected. Unlock the keyring and try again.
    public static let enginesIdentityUnreadable = String(localized: "engines_identity_unreadable")

    /// Without Pro, KoeCode doesn't connect to this engine. It stays paired and comes back as soon as you sign in to an account with Pro.
    public static let enginesNeedsProHint = String(localized: "engines_needs_pro_hint")

    /// Sign in
    public static let enginesNeedsProSignIn = String(localized: "engines_needs_pro_sign_in")

    /// Never
    public static let enginesNeverConnected = String(localized: "engines_never_connected")

    /// From any network
    public static let enginesRemoteAccess = String(localized: "engines_remote_access")

    /// {engine} was removed from this computer, but it could not be told: it still has this computer as a paired device until you revoke it there (koecode devices revoke).
    public static func enginesRemovedStillPaired(engine: String) -> String {
        String(format: String(localized: "engines_removed_still_paired"), engine)
    }

    /// Removing…
    public static let enginesRemoving = String(localized: "engines_removing")

    /// No longer recognizes this computer
    public static let enginesStateForgotten = String(localized: "engines_state_forgotten")

    /// Needs Pro
    public static let enginesStateNeedsPro = String(localized: "engines_state_needs_pro")

    /// This computer
    public static let enginesThisComputer = String(localized: "engines_this_computer")

    /// This computer · v{version}
    public static func enginesThisComputerVersion(version: String) -> String {
        String(format: String(localized: "engines_this_computer_version"), version)
    }

    /// The engines cannot be shown here: this window has no connection to the app's core.
    public static let enginesUnavailable = String(localized: "engines_unavailable")

    /// The engine's certificate is not the one paired: it was reinstalled, or another server answered. Pair it again if you trust it.
    public static let errorCertificateChanged = String(localized: "error_certificate_changed")

    /// The connection with the engine was lost.
    public static let errorConnectionLost = String(localized: "error_connection_lost")

    /// This engine and this app do not share a protocol version. Update KoeCode on the engine's computer or on this device.
    public static let errorProtocolIncompatible = String(localized: "error_protocol_incompatible")

    /// The engine no longer knows this device. Pair it again.
    public static let errorUnpaired = String(localized: "error_unpaired")

    /// Check that the computer running the engine is on and online.
    public static let errorUnreachable = String(localized: "error_unreachable")

    /// A thread pool has been stuck for several seconds. A diagnostic was saved in the debug panel.
    public static let healthWarningBody = String(localized: "health_warning_body")

    /// The engine client has not read anything for a while although it is connected. A diagnostic was saved in the debug panel.
    public static let healthWarningEngineClientBody = String(localized: "health_warning_engine_client_body")

    /// KoeCode is not hearing the engine
    public static let healthWarningEngineClientTitle = String(localized: "health_warning_engine_client_title")

    /// KoeCode is slow
    public static let healthWarningTitle = String(localized: "health_warning_title")

    /// {host}:{port}
    public static func hostAddress(host: String, port: Int) -> String {
        String(format: String(localized: "host_address"), host, port)
    }

    /// None
    public static let hostNone = String(localized: "host_none")

    /// Tailscale or ZeroTier name, or your own domain
    public static let hostRemoteHint = String(localized: "host_remote_hint")

    /// Could not save the additional address
    public static let hostRemoteNotSaved = String(localized: "host_remote_not_saved")

    /// Additional address saved
    public static let hostRemoteSaved = String(localized: "host_remote_saved")

    /// {engine} was unpaired. {reason}
    public static func hostRemovedByConnection(engine: String, reason: String) -> String {
        String(format: String(localized: "host_removed_by_connection"), engine, reason)
    }

    /// Pair again
    public static let hostRepairAction = String(localized: "host_repair_action")

    /// Engine certificate not recognised
    public static let hostStatusCertificateRejected = String(localized: "host_status_certificate_rejected")

    /// This engine needs an update
    public static let hostStatusMacNeedsUpdate = String(localized: "host_status_mac_needs_update")

    /// This device is not paired with this engine
    public static let hostStatusNotPaired = String(localized: "host_status_not_paired")

    /// This engine needs to be paired again
    public static let hostStatusRepairNeeded = String(localized: "host_status_repair_needed")

    /// The engine has revoked this device’s access
    public static let hostStatusRevoked = String(localized: "host_status_revoked")

    /// Cannot connect to the engine
    public static let hostStatusUnreachable = String(localized: "host_status_unreachable")

    /// Update KoeCode
    public static let hostStatusUpdateKoecode = String(localized: "host_status_update_koecode")

    /// The engine could not be unpaired on this device. Try again.
    public static let hostUnpairFailed = String(localized: "host_unpair_failed")

    /// Enter a host name or IP address with an optional port. Use brackets around an IPv6 address when adding a port.
    public static let localNetworkAddressInvalid = String(localized: "local_network_address_invalid")

    /// The engine advertises this address to all linked devices when direct connection is on.
    public static let localNetworkAddressScope = String(localized: "local_network_address_scope")

    /// Waiting for the app’s identity
    public static let localNetworkAwaitingIdentity = String(localized: "local_network_awaiting_identity")

    /// Port already in use
    public static let localNetworkAwaitingPort = String(localized: "local_network_awaiting_port")

    /// Opens a port on every network of the computer running the engine, including VPNs. Devices can connect directly and pair with a PIN.
    public static let localNetworkFooter = String(localized: "local_network_footer")

    /// Port open
    public static let localNetworkListening = String(localized: "local_network_listening")

    /// This engine started without a network port, so the setting opens none.
    public static let localNetworkNoPort = String(localized: "local_network_no_port")

    /// Another program holds the engine’s address ({address}). Close it and turn the switch on again.
    public static func localNetworkPortTaken(address: String) -> String {
        String(format: String(localized: "local_network_port_taken"), address)
    }

    /// Could not change direct connection settings
    public static let localNetworkSetFailed = String(localized: "local_network_set_failed")

    /// Direct connection
    public static let localNetworkTitle = String(localized: "local_network_title")

    /// Turn on
    public static let localNetworkTurnOn = String(localized: "local_network_turn_on")

    /// The direct connection status is unknown.
    public static let localNetworkUnknown = String(localized: "local_network_unknown")

    /// Windows will ask whether “koecode”, KoeCode’s engine, may communicate on your network. Keep private networks (home or work) checked and select “Allow access”.
    public static let localNetworkWindowsMessage = String(localized: "local_network_windows_message")

    /// Before you open the engine to your network
    public static let localNetworkWindowsTitle = String(localized: "local_network_windows_title")

    /// Port: 8765
    public static let port = String(localized: "port")

    /// Reconnecting…
    public static let reconnecting = String(localized: "reconnecting")

    /// From any network
    public static let remoteAccess = String(localized: "remote_access")

    /// Details
    public static let remoteAccessDetails = String(localized: "remote_access_details")

    /// The relay was set at engine startup and cannot be changed here.
    public static let remoteAccessFixed = String(localized: "remote_access_fixed")

    /// KoeCode (recommended)
    public static let remoteAccessKoecode = String(localized: "remote_access_koecode")

    /// Without a relay, other devices need a direct connection even when “From any network” is on.
    public static let remoteAccessNoneHint = String(localized: "remote_access_none_hint")

    /// Custom
    public static let remoteAccessOwn = String(localized: "remote_access_own")

    /// Relay
    public static let remoteAccessRelay = String(localized: "remote_access_relay")

    /// Could not verify the relay. The previous setting is unchanged.
    public static let remoteAccessRelayFailed = String(localized: "remote_access_relay_failed")

    /// Change the remote address
    public static let remoteAccessRotate = String(localized: "remote_access_rotate")

    /// Change address
    public static let remoteAccessRotateConfirm = String(localized: "remote_access_rotate_confirm")

    /// The old address will stop working. Devices that miss the new address will need to connect directly or pair again.
    public static let remoteAccessRotateConfirmMessage = String(localized: "remote_access_rotate_confirm_message")

    /// Change the engine's remote address?
    public static let remoteAccessRotateConfirmTitle = String(localized: "remote_access_rotate_confirm_title")

    /// Could not change the remote address
    public static let remoteAccessRotateFailed = String(localized: "remote_access_rotate_failed")

    /// New address: the next pairing codes carry it
    public static let remoteAccessRotated = String(localized: "remote_access_rotated")

    /// Could not change “From any network”
    public static let remoteAccessSetFailed = String(localized: "remote_access_set_failed")

    /// Not available
    public static let remoteAccessStateFailed = String(localized: "remote_access_state_failed")

    /// Status
    public static let remoteAccessStateLabel = String(localized: "remote_access_state_label")

    /// Off
    public static let remoteAccessStateOff = String(localized: "remote_access_state_off")

    /// Running
    public static let remoteAccessStateRunning = String(localized: "remote_access_state_running")

    /// Starting
    public static let remoteAccessStateStarting = String(localized: "remote_access_state_starting")

    /// The status of “From any network” is unknown.
    public static let remoteAccessUnknown = String(localized: "remote_access_unknown")

    /// Relay URL
    public static let remoteAccessUrl = String(localized: "remote_access_url")

    /// Enter a valid HTTPS URL for the relay.
    public static let remoteAccessUrlInvalid = String(localized: "remote_access_url_invalid")

    /// This session's engine is not connected: what you dictate waits until it is back.
    public static let remoteDictationWaits = String(localized: "remote_dictation_waits")

    /// Syncing with {name}...
    public static func syncingWithMac(name: String) -> String {
        String(format: String(localized: "syncing_with_mac"), name)
    }

    // MARK: - files

    /// Discard changes
    public static let editorDiscard = String(localized: "editor_discard")

    /// Discard the changes?
    public static let editorDiscardTitle = String(localized: "editor_discard_title")

    /// +{additions} −{deletions}
    public static func fileChangeLines(additions: Int, deletions: Int) -> String {
        String(format: String(localized: "file_change_lines"), additions, deletions)
    }

    /// Back to the file tree
    public static let filesBackToTree = String(localized: "files_back_to_tree")

    /// Binary file ({size}). It is not shown in the viewer.
    public static func filesBinaryFile(size: String) -> String {
        String(format: String(localized: "files_binary_file"), size)
    }

    /// Cancel the download
    public static let filesCancelDownload = String(localized: "files_cancel_download")

    /// Files changed
    public static let filesChanged = String(localized: "files_changed")

    /// Could not copy to the clipboard
    public static let filesCopyFailed = String(localized: "files_copy_failed")

    /// Copy full path
    public static let filesCopyFullPath = String(localized: "files_copy_full_path")

    /// Copy name
    public static let filesCopyName = String(localized: "files_copy_name")

    /// Discard
    public static let filesDiscard = String(localized: "files_discard")

    /// Download cancelled. {file}, not downloaded.
    public static func filesDownloadCancelled(file: String) -> String {
        String(format: String(localized: "files_download_cancelled"), file)
    }

    /// The file changed on the engine while it was downloading.
    public static let filesDownloadChanged = String(localized: "files_download_changed")

    /// There is not enough space on this device.
    public static let filesDownloadNoSpace = String(localized: "files_download_no_space")

    /// Empty folder
    public static let filesEmptyFolder = String(localized: "files_empty_folder")

    /// The file or its folder no longer exists on the engine.
    public static let filesErrorGone = String(localized: "files_error_gone")

    /// This file is outside the project folder, so it cannot be saved. Ask the agent to open it again.
    public static let filesErrorOutside = String(localized: "files_error_outside")

    /// This is a folder. Select a file to see its contents.
    public static let filesFolderSelectedHint = String(localized: "files_folder_selected_hint")

    /// {width} × {height} px
    public static func filesImageSize(width: Int, height: Int) -> String {
        String(format: String(localized: "files_image_size"), width, height)
    }

    /// Could not display the image
    public static let filesImageUnavailable = String(localized: "files_image_unavailable")

    /// Zoom {percent}%
    public static func filesImageZoom(percent: Int) -> String {
        String(format: String(localized: "files_image_zoom"), percent)
    }

    /// Pause
    public static let filesMediaPause = String(localized: "files_media_pause")

    /// Play
    public static let filesMediaPlay = String(localized: "files_media_play")

    /// Position
    public static let filesMediaPosition = String(localized: "files_media_position")

    /// {position} of {duration}
    public static func filesMediaTime(position: String, duration: String) -> String {
        String(format: String(localized: "files_media_time"), position, duration)
    }

    /// Could not play the file. This device may not support its format.
    public static let filesMediaUnavailable = String(localized: "files_media_unavailable")

    /// Unsaved changes
    public static let filesModified = String(localized: "files_modified")

    /// Could not open it on this computer
    public static let filesOpenFailed = String(localized: "files_open_failed")

    /// Open files
    public static let filesOpenTabs = String(localized: "files_open_tabs")

    /// Open with…
    public static let filesOpenWith = String(localized: "files_open_with")

    /// Open with default app
    public static let filesOpenWithDefaultApp = String(localized: "files_open_with_default_app")

    /// No app on this device opens this type of file.
    public static let filesOpenWithNone = String(localized: "files_open_with_none")

    /// Overwrite
    public static let filesOverwrite = String(localized: "files_overwrite")

    /// It was modified since you opened it. Overwrite it with your version?
    public static let filesOverwriteMessage = String(localized: "files_overwrite_message")

    /// The file has changed
    public static let filesOverwriteTitle = String(localized: "files_overwrite_title")

    /// Fit page
    public static let filesPdfFitPage = String(localized: "files_pdf_fit_page")

    /// {index} of {count}
    public static func filesPdfMatch(index: Int, count: Int) -> String {
        String(format: String(localized: "files_pdf_match"), index, count)
    }

    /// Next result
    public static let filesPdfNextMatch = String(localized: "files_pdf_next_match")

    /// No results
    public static let filesPdfNoMatches = String(localized: "files_pdf_no_matches")

    /// Page
    public static let filesPdfPage = String(localized: "files_pdf_page")

    /// of {count}
    public static func filesPdfPageCount(count: Int) -> String {
        String(format: String(localized: "files_pdf_page_count"), count)
    }

    /// Previous result
    public static let filesPdfPreviousMatch = String(localized: "files_pdf_previous_match")

    /// Search in PDF
    public static let filesPdfSearch = String(localized: "files_pdf_search")

    /// Could not display the PDF. It may be protected, damaged or empty.
    public static let filesPdfUnavailable = String(localized: "files_pdf_unavailable")

    /// This file can't be shown here.
    public static let filesPreviewCannotShow = String(localized: "files_preview_cannot_show")

    /// Could not download the file.
    public static let filesPreviewDownloadFailed = String(localized: "files_preview_download_failed")

    /// Downloading {name}
    public static func filesPreviewDownloading(name: String) -> String {
        String(format: String(localized: "files_preview_downloading"), name)
    }

    /// Preview of {name}
    public static func filesPreviewOf(name: String) -> String {
        String(format: String(localized: "files_preview_of"), name)
    }

    /// {received} of {total}
    public static func filesPreviewProgress(received: String, total: String) -> String {
        String(format: String(localized: "files_preview_progress"), received, total)
    }

    /// Rescan
    public static let filesRescan = String(localized: "files_rescan")

    /// Select a file in the tree to view it.
    public static let filesSelectFileHint = String(localized: "files_select_file_hint")

    /// Show in the file manager
    public static let filesShowInFileManager = String(localized: "files_show_in_file_manager")

    /// Show formatted Markdown
    public static let filesShowMarkdown = String(localized: "files_show_markdown")

    /// Show the open file
    public static let filesShowOpenFile = String(localized: "files_show_open_file")

    /// Show preview
    public static let filesShowPreview = String(localized: "files_show_preview")

    /// Show source text
    public static let filesShowSource = String(localized: "files_show_source")

    /// Show or hide the file tree
    public static let filesToggleTree = String(localized: "files_toggle_tree")

    /// File too large ({size}) to display.
    public static func filesTooLarge(size: String) -> String {
        String(format: String(localized: "files_too_large"), size)
    }

    /// File tree
    public static let filesTree = String(localized: "files_tree")

    /// The explorer needs the project path.
    public static let filesUnavailable = String(localized: "files_unavailable")

    /// Could not read the file.
    public static let filesUnreadable = String(localized: "files_unreadable")

    /// If you don't save them, they will be lost.
    public static let filesUnsavedMessage = String(localized: "files_unsaved_message")

    /// Save the changes to “{file}”?
    public static func filesUnsavedTitle(file: String) -> String {
        String(format: String(localized: "files_unsaved_title"), file)
    }

    /// Video {file}
    public static func filesVideo(file: String) -> String {
        String(format: String(localized: "files_video"), file)
    }

    /// Actual size (100%)
    public static let filesZoomActualSize = String(localized: "files_zoom_actual_size")

    /// Fit
    public static let filesZoomFit = String(localized: "files_zoom_fit")

    /// Fit to window
    public static let filesZoomFitHelp = String(localized: "files_zoom_fit_help")

    /// Zoom in
    public static let filesZoomIn = String(localized: "files_zoom_in")

    /// Zoom out
    public static let filesZoomOut = String(localized: "files_zoom_out")

    /// Folder:
    public static let folder = String(localized: "folder")

    /// Open a folder and choose “Use”: it will be the project's root folder, on the engine's computer. Folders that already belong to a project can't be chosen.
    public static let folderBrowserNote = String(localized: "folder_browser_note")

    /// Parent folder
    public static let folderGoUp = String(localized: "folder_go_up")

    /// A folder can't have that name.
    public static let folderNameInvalid = String(localized: "folder_name_invalid")

    /// There are no folders inside.
    public static let folderNoSubfolders = String(localized: "folder_no_subfolders")

    /// The folder picker could not be opened
    public static let folderPickerFailed = String(localized: "folder_picker_failed")

    /// Already “{project}”
    public static func folderTakenBy(project: String) -> String {
        String(format: String(localized: "folder_taken_by"), project)
    }

    /// Don't Trust
    public static let folderTrustDecline = String(localized: "folder_trust_decline")

    /// {folder}\n\nAgents may run what this folder brings (settings, hooks, MCP servers). If you trust it, the engine passes it on to the agents that support it; others may still ask you. Trust it only if you know where it comes from.
    public static func folderTrustMessage(folder: String) -> String {
        String(format: String(localized: "folder_trust_message"), folder)
    }

    /// Waiting for you to trust the folder
    public static let folderTrustPending = String(localized: "folder_trust_pending")

    /// Do you trust this folder?
    public static let folderTrustTitle = String(localized: "folder_trust_title")

    /// Trust
    public static let folderTrustTrust = String(localized: "folder_trust_trust")

    /// Use
    public static let folderUse = String(localized: "folder_use")

    /// There are more folders here than the ones shown.
    public static let foldersTruncated = String(localized: "folders_truncated")

    /// New folder
    public static let newFolder = String(localized: "new_folder")

    /// New folder…
    public static let newFolderEllipsis = String(localized: "new_folder_ellipsis")

    /// It is created in the open folder, along with the project.
    public static let newFolderNote = String(localized: "new_folder_note")

    /// No root folder
    public static let noProjectRootFolder = String(localized: "no_project_root_folder")

    /// Select a folder...
    public static let selectFolder = String(localized: "select_folder")

    /// Choose the project folder: its main session will live there or in a folder inside it
    public static let selectNewProjectFolder = String(localized: "select_new_project_folder")

    /// Select project folder
    public static let selectProjectFolder = String(localized: "select_project_folder")

    /// Choose the project root folder: its main session lives there and new sessions start there
    public static let selectProjectRootFolder = String(localized: "select_project_root_folder")

    /// Show in Finder
    public static let showInFinder = String(localized: "show_in_finder")

    /// Open changes view
    public static let workspaceReposOpenChanges = String(localized: "workspace_repos_open_changes")

    /// Repositories
    public static let workspaceReposTitle = String(localized: "workspace_repos_title")

    // MARK: - git

    /// Git did not do it: {reason}
    public static func gitActionFailed(reason: String) -> String {
        String(format: String(localized: "git_action_failed"), reason)
    }

    /// Add to stage
    public static let gitAddToStage = String(localized: "git_add_to_stage")

    /// +{count}
    public static func gitAdditions(count: Int) -> String {
        String(format: String(localized: "git_additions"), count)
    }

    /// Back to the working tree
    public static let gitBackToWorkingTree = String(localized: "git_back_to_working_tree")

    /// No text changes to show (a binary file, or only its mode changed).
    public static let gitBinary = String(localized: "git_binary")

    /// {position}/{total}
    public static func gitChangePosition(position: Int, total: Int) -> String {
        String(format: String(localized: "git_change_position"), position, total)
    }

    /// Changes
    public static let gitChanges = String(localized: "git_changes")

    /// Commit
    public static let gitCommitAction = String(localized: "git_commit_action")

    /// The commit was not made: {reason}
    public static func gitCommitFailed(reason: String) -> String {
        String(format: String(localized: "git_commit_failed"), reason)
    }

    /// Commit files
    public static let gitCommitFiles = String(localized: "git_commit_files")

    /// Commit message
    public static let gitCommitMessageHint = String(localized: "git_commit_message_hint")

    /// Commit with no visible changes
    public static let gitCommitNoVisibleChanges = String(localized: "git_commit_no_visible_changes")

    /// The commit may not exist in this repo, or it does not touch any files.
    public static let gitCommitNoVisibleChangesHint = String(localized: "git_commit_no_visible_changes_hint")

    /// Commit {sha}
    public static func gitCommitTitle(sha: String) -> String {
        String(format: String(localized: "git_commit_title"), sha)
    }

    /// This version of the file is too large to show here.
    public static let gitContentTooLarge = String(localized: "git_content_too_large")

    /// Delete file
    public static let gitDeleteFile = String(localized: "git_delete_file")

    /// The file is not in git: it cannot be recovered.
    public static let gitDeleteMessage = String(localized: "git_delete_message")

    /// Delete {name}?
    public static func gitDeleteTitle(name: String) -> String {
        String(format: String(localized: "git_delete_title"), name)
    }

    /// −{count}
    public static func gitDeletions(count: Int) -> String {
        String(format: String(localized: "git_deletions"), count)
    }

    /// Diff layout
    public static let gitDiffView = String(localized: "git_diff_view")

    /// The directory is clean
    public static let gitDirectoryClean = String(localized: "git_directory_clean")

    /// Discard all changes
    public static let gitDiscardAllChanges = String(localized: "git_discard_all_changes")

    /// Discard all changes?
    public static let gitDiscardAllTitle = String(localized: "git_discard_all_title")

    /// Discard changes
    public static let gitDiscardChanges = String(localized: "git_discard_changes")

    /// This cannot be undone.
    public static let gitDiscardConfirmMessage = String(localized: "git_discard_confirm_message")

    /// Discard the changes to {file}?
    public static func gitDiscardConfirmTitle(file: String) -> String {
        String(format: String(localized: "git_discard_confirm_title"), file)
    }

    /// They cannot be recovered.
    public static let gitDiscardMessage = String(localized: "git_discard_message")

    /// Inline
    public static let gitInline = String(localized: "git_inline")

    /// New file
    public static let gitNewFile = String(localized: "git_new_file")

    /// Next change
    public static let gitNextChange = String(localized: "git_next_change")

    /// No changes
    public static let gitNoChanges = String(localized: "git_no_changes")

    /// The project has no Git repository or the engine did not respond. Check the connection and retry.
    public static let gitNoRepository = String(localized: "git_no_repository")

    /// Open the changes view
    public static let gitOpenChanges = String(localized: "git_open_changes")

    /// Previous change
    public static let gitPreviousChange = String(localized: "git_previous_change")

    /// Reload
    public static let gitReload = String(localized: "git_reload")

    /// Renamed from: {path}
    public static func gitRenamedFrom(path: String) -> String {
        String(format: String(localized: "git_renamed_from"), path)
    }

    /// {count} repos
    public static func gitReposCount(count: Int) -> String {
        String(format: String(localized: "git_repos_count"), count)
    }

    /// /
    public static let gitRootFolder = String(localized: "git_root_folder")

    /// The file was not saved: {reason}
    public static func gitSaveFailed(reason: String) -> String {
        String(format: String(localized: "git_save_failed"), reason)
    }

    /// Whole repo
    public static let gitScopeAllRepo = String(localized: "git_scope_all_repo")

    /// Other folders in the repo have changes
    public static let gitScopeHintCheckRepo = String(localized: "git_scope_hint_check_repo")

    /// Scope
    public static let gitScopeMenuHeader = String(localized: "git_scope_menu_header")

    /// No changes in this folder
    public static let gitScopeNoChangesInFolder = String(localized: "git_scope_no_changes_in_folder")

    /// Show whole repo
    public static let gitScopeShowAll = String(localized: "git_scope_show_all")

    /// {count, plural, one {{count} staged outside scope} other {{count} staged outside scope}}
    public static func gitScopeStagedOutside(count: Int) -> String {
        String(format: String(localized: "git_scope_staged_outside"), count)
    }

    /// Select a file
    public static let gitSelectFile = String(localized: "git_select_file")

    /// Choose a file in the list to see its changes
    public static let gitSelectFileHint = String(localized: "git_select_file_hint")

    /// Side by side
    public static let gitSideBySide = String(localized: "git_side_by_side")

    /// Stage
    public static let gitStage = String(localized: "git_stage")

    /// Stage all
    public static let gitStageAll = String(localized: "git_stage_all")

    /// Staged Changes
    public static let gitStagedChanges = String(localized: "git_staged_changes")

    /// Switch repository
    public static let gitSwitchRepository = String(localized: "git_switch_repository")

    /// Show or hide the file list
    public static let gitToggleSidebar = String(localized: "git_toggle_sidebar")

    /// The file is too large to show.
    public static let gitTooLarge = String(localized: "git_too_large")

    /// The changes are too large: some files are not shown.
    public static let gitTruncated = String(localized: "git_truncated")

    /// The Git viewer needs the project path.
    public static let gitUnavailable = String(localized: "git_unavailable")

    /// …
    public static let gitUnknownBranch = String(localized: "git_unknown_branch")

    /// The file could not be read.
    public static let gitUnreadable = String(localized: "git_unreadable")

    /// Unstage
    public static let gitUnstage = String(localized: "git_unstage")

    /// Unstage all
    public static let gitUnstageAll = String(localized: "git_unstage_all")

    /// Working tree
    public static let gitWorkingTree = String(localized: "git_working_tree")

    /// View Git changes
    public static let viewGitChanges = String(localized: "view_git_changes")

    // MARK: - knowledge

    /// Attached files
    public static let knowledgeAttachedFiles = String(localized: "knowledge_attached_files")

    /// You
    public static let knowledgeAuthorUser = String(localized: "knowledge_author_user")

    /// The entry could not be read.
    public static let knowledgeBodyFailed = String(localized: "knowledge_body_failed")

    /// {author} · {when}
    public static func knowledgeByline(author: String, when: String) -> String {
        String(format: String(localized: "knowledge_byline"), author, when)
    }

    /// Changed {when}
    public static func knowledgeChanged(when: String) -> String {
        String(format: String(localized: "knowledge_changed"), when)
    }

    /// Changed {when} by Koe
    public static func knowledgeChangedByOrchestrator(when: String) -> String {
        String(format: String(localized: "knowledge_changed_by_orchestrator"), when)
    }

    /// Changed {when} by the session “{session}”
    public static func knowledgeChangedBySession(when: String, session: String) -> String {
        String(format: String(localized: "knowledge_changed_by_session"), when, session)
    }

    /// Changed {when} by you
    public static func knowledgeChangedByUser(when: String) -> String {
        String(format: String(localized: "knowledge_changed_by_user"), when)
    }

    /// This entry changed while you were editing it. If you save, your version will replace it.
    public static let knowledgeChangedWhileEditing = String(localized: "knowledge_changed_while_editing")

    /// Not written yet
    public static let knowledgeContextRowEmpty = String(localized: "knowledge_context_row_empty")

    /// What the project is. Loaded whole into every session.
    public static let knowledgeContextRowSummary = String(localized: "knowledge_context_row_summary")

    /// Convert to note
    public static let knowledgeConvertToNote = String(localized: "knowledge_convert_to_note")

    /// Convert to procedure
    public static let knowledgeConvertToProcedure = String(localized: "knowledge_convert_to_procedure")

    /// It will be moved to the Trash and agents will stop seeing it.
    public static let knowledgeDeleteMessage = String(localized: "knowledge_delete_message")

    /// Delete “{title}”?
    public static func knowledgeDeleteTitle(title: String) -> String {
        String(format: String(localized: "knowledge_delete_title"), title)
    }

    /// Edit entry
    public static let knowledgeEditTitle = String(localized: "knowledge_edit_title")

    /// Editing
    public static let knowledgeEditing = String(localized: "knowledge_editing")

    /// Keep here how things are done (procedures) and what's worth knowing (notes): agents see the index and read each entry when they need it. You can also ask Koe to save one.
    public static let knowledgeEmptyMessage = String(localized: "knowledge_empty_message")

    /// Nothing saved yet
    public static let knowledgeEmptyTitle = String(localized: "knowledge_empty_title")

    /// This entry no longer exists.
    public static let knowledgeErrorNotFound = String(localized: "knowledge_error_not_found")

    /// Another entry here already uses that name.
    public static let knowledgeErrorSlugTaken = String(localized: "knowledge_error_slug_taken")

    /// Content (Markdown)
    public static let knowledgeFieldBody = String(localized: "knowledge_field_body")

    /// Description: when to use it
    public static let knowledgeFieldDescription = String(localized: "knowledge_field_description")

    /// Kind
    public static let knowledgeFieldKind = String(localized: "knowledge_field_kind")

    /// Identifier
    public static let knowledgeFieldSlug = String(localized: "knowledge_field_slug")

    /// Optional. Lowercase letters, digits and hyphens; left empty, it comes from the title. It is the skill's name and how agents refer to the entry.
    public static let knowledgeFieldSlugHelp = String(localized: "knowledge_field_slug_help")

    /// Description
    public static let knowledgeFieldSummary = String(localized: "knowledge_field_summary")

    /// One line: when to use it
    public static let knowledgeFieldSummaryPrompt = String(localized: "knowledge_field_summary_prompt")

    /// Tags
    public static let knowledgeFieldTags = String(localized: "knowledge_field_tags")

    /// Comma separated
    public static let knowledgeFieldTagsPrompt = String(localized: "knowledge_field_tags_prompt")

    /// Title
    public static let knowledgeFieldTitle = String(localized: "knowledge_field_title")

    /// Publish a release
    public static let knowledgeFieldTitlePrompt = String(localized: "knowledge_field_title_prompt")

    /// Procedures and notes for all your projects. Every session sees them; only you and Koe write them.
    public static let knowledgeGlobalExplanation = String(localized: "knowledge_global_explanation")

    /// What applies to all your projects lives in Koe's “Knowledge” tab.
    public static let knowledgeGlobalFootnote = String(localized: "knowledge_global_footnote")

    /// What applies to all your projects is in Koe's knowledge: in the ⋯ menu of its chat, or by long-pressing its band in the list.
    public static let knowledgeGlobalFootnoteIphone = String(localized: "knowledge_global_footnote_iphone")

    /// Global knowledge
    public static let knowledgeGlobalTitle = String(localized: "knowledge_global_title")

    /// Note
    public static let knowledgeKindNote = String(localized: "knowledge_kind_note")

    /// Procedure
    public static let knowledgeKindProcedure = String(localized: "knowledge_kind_procedure")

    /// The knowledge base could not be loaded.
    public static let knowledgeListFailed = String(localized: "knowledge_list_failed")

    /// No entries
    public static let knowledgeListNone = String(localized: "knowledge_list_none")

    /// Couldn't load the knowledge base.
    public static let knowledgeLoadFailed = String(localized: "knowledge_load_failed")

    /// Loading the knowledge base…
    public static let knowledgeLoading = String(localized: "knowledge_loading")

    /// Turn into a note
    public static let knowledgeMakeNote = String(localized: "knowledge_make_note")

    /// Turn into a procedure
    public static let knowledgeMakeProcedure = String(localized: "knowledge_make_procedure")

    /// Mark as reviewed
    public static let knowledgeMarkReviewed = String(localized: "knowledge_mark_reviewed")

    /// More actions
    public static let knowledgeMoreActions = String(localized: "knowledge_more_actions")

    /// Add
    public static let knowledgeNew = String(localized: "knowledge_new")

    /// New note
    public static let knowledgeNewNote = String(localized: "knowledge_new_note")

    /// New procedure
    public static let knowledgeNewProcedure = String(localized: "knowledge_new_procedure")

    /// Not reviewed
    public static let knowledgeNotReviewed = String(localized: "knowledge_not_reviewed")

    /// Koe wrote it and you haven't reviewed it yet.
    public static let knowledgeNotReviewedByOrchestrator = String(localized: "knowledge_not_reviewed_by_orchestrator")

    /// The session “{session}” wrote it and you haven't reviewed it yet.
    public static func knowledgeNotReviewedBySession(session: String) -> String {
        String(format: String(localized: "knowledge_not_reviewed_by_session"), session)
    }

    /// You haven't reviewed it yet.
    public static let knowledgeNotReviewedNote = String(localized: "knowledge_not_reviewed_note")

    /// Not saved
    public static let knowledgeNotSavedYet = String(localized: "knowledge_not_saved_yet")

    /// Information: a decision and its reasons, history, a detail. Agents see its description and read it when they need it.
    public static let knowledgeNoteHelp = String(localized: "knowledge_note_help")

    /// How to do something. Agents see it as a skill and load it when needed; you can call it with {skill}.
    public static func knowledgeProcedureHelp(skill: String) -> String {
        String(format: String(localized: "knowledge_procedure_help"), skill)
    }

    /// Invalid request
    public static let knowledgeRemoteInvalidRequest = String(localized: "knowledge_remote_invalid_request")

    /// Loading the engine's knowledge base…
    public static let knowledgeRemoteLoading = String(localized: "knowledge_remote_loading")

    /// Not connected to the engine
    public static let knowledgeRemoteNoConnection = String(localized: "knowledge_remote_no_connection")

    /// The engine did not answer
    public static let knowledgeRemoteNoResponse = String(localized: "knowledge_remote_no_response")

    /// Global
    public static let knowledgeScopeGlobal = String(localized: "knowledge_scope_global")

    /// Search
    public static let knowledgeSearch = String(localized: "knowledge_search")

    /// Clear the search
    public static let knowledgeSearchClear = String(localized: "knowledge_search_clear")

    /// No entry has those words.
    public static let knowledgeSearchEmpty = String(localized: "knowledge_search_empty")

    /// Couldn't search the knowledge base.
    public static let knowledgeSearchFailed = String(localized: "knowledge_search_failed")

    /// Knowledge base
    public static let knowledgeSectionTitle = String(localized: "knowledge_section_title")

    /// Skill name: type it in the agent's terminal to load it.
    public static let knowledgeSkillNameHelp = String(localized: "knowledge_skill_name_help")

    /// Knowledge
    public static let knowledgeTab = String(localized: "knowledge_tab")

    /// Use the new one
    public static let knowledgeUseNew = String(localized: "knowledge_use_new")

    // MARK: - notifications

    /// Approve the series
    public static let alertOptionApproveSeries = String(localized: "alert_option_approve_series")

    /// Not yet
    public static let alertOptionNotYet = String(localized: "alert_option_not_yet")

    /// Could not answer “{answer}”: {reason}
    public static func alertReplyFailed(answer: String, reason: String) -> String {
        String(format: String(localized: "alert_reply_failed"), answer, reason)
    }

    /// It was already answered.
    public static let alertReplySettled = String(localized: "alert_reply_settled")

    /// They cannot be changed with no engine connected: the engine keeps them.
    public static let alertsSwitchesNoEngine = String(localized: "alerts_switches_no_engine")

    #if os(macOS) || os(iOS)
    /// Even when KoeCode is closed.
    public static let noticeAnytime = String(localized: "notice_anytime")
    #endif

    /// Check delivery
    public static let noticeCheck = String(localized: "notice_check")

    #if os(macOS) || os(iOS)
    /// You won’t receive alerts when KoeCode is closed.
    public static let noticeClosed = String(localized: "notice_closed")
    #endif

    /// On this computer
    public static let noticeComputer = String(localized: "notice_computer")

    #if os(macOS) || os(iOS)
    /// On this device
    public static let noticeDevice = String(localized: "notice_device")
    #endif

    /// What you get notified about
    public static let noticeEvents = String(localized: "notice_events")

    /// Couldn’t save the change. Try again.
    public static let noticeFailed = String(localized: "notice_failed")

    /// When Koe writes to you
    public static let noticeKoe = String(localized: "notice_koe")

    /// Updates from Koe. Questions always reach you.
    public static let noticeKoeInfo = String(localized: "notice_koe_info")

    #if os(macOS) || os(iOS)
    /// KoeCode needs permission to notify you
    public static let noticeMissing = String(localized: "notice_missing")
    #endif

    #if os(macOS) || os(iOS)
    /// While the app is open
    public static let noticeOpen = String(localized: "notice_open")
    #endif

    /// Plans, messages from Koe and replies.
    public static let noticeOtherDetail = String(localized: "notice_other_detail")

    /// Sound for other alerts
    public static let noticeOtherSound = String(localized: "notice_other_sound")

    /// When a plan finishes
    public static let noticePlan = String(localized: "notice_plan")

    /// So you can review and merge it.
    public static let noticePlanInfo = String(localized: "notice_plan_info")

    /// System settings…
    public static let noticeSystem = String(localized: "notice_system")

    /// Sends you a test notification.
    public static let noticeTestDetail = String(localized: "notice_test_detail")

    /// Test
    public static let noticeTry = String(localized: "notice_try")

    /// When a session finishes replying
    public static let noticeTurn = String(localized: "notice_turn")

    /// One per reply. You may get a lot of alerts.
    public static let noticeTurnInfo = String(localized: "notice_turn_info")

    /// When something needs your reply
    public static let noticeWaiting = String(localized: "notice_waiting")

    /// Also when Koe asks you a question.
    public static let noticeWaitingDetail = String(localized: "notice_waiting_detail")

    /// Permissions, questions and stalled sessions or plans.
    public static let noticeWaitingInfo = String(localized: "notice_waiting_info")

    /// Sound when waiting for your reply
    public static let noticeWaitingSound = String(localized: "notice_waiting_sound")

    #if os(macOS) || os(iOS)
    /// When you receive alerts
    public static let noticeWhen = String(localized: "notice_when")
    #endif

    /// Allowed: {tool}
    public static func notificationAnswerAllowed(tool: String) -> String {
        String(format: String(localized: "notification_answer_allowed"), tool)
    }

    /// Denied: {tool}
    public static func notificationAnswerDenied(tool: String) -> String {
        String(format: String(localized: "notification_answer_denied"), tool)
    }

    /// The answer did not reach the engine. Open the session to answer it.
    public static let notificationAnswerFailed = String(localized: "notification_answer_failed")

    /// Not sent: {engine} is not connected. Try again or open the session.
    public static func notificationAnswerNotConnected(engine: String) -> String {
        String(format: String(localized: "notification_answer_not_connected"), engine)
    }

    /// Answer sent
    public static let notificationAnswerSent = String(localized: "notification_answer_sent")

    /// the engine
    public static let notificationAnswerTheHost = String(localized: "notification_answer_the_host")

    /// the tool
    public static let notificationAnswerTheTool = String(localized: "notification_answer_the_tool")

    /// Permission
    public static let notificationAnswerTitle = String(localized: "notification_answer_title")

    /// Sent to {engine}, not confirmed yet. Open the session to check it.
    public static func notificationAnswerUnconfirmed(engine: String) -> String {
        String(format: String(localized: "notification_answer_unconfirmed"), engine)
    }

    /// Answering…
    public static let notificationAnswering = String(localized: "notification_answering")

    /// Open
    public static let notificationOpen = String(localized: "notification_open")

    /// Chime
    public static let notificationSoundChime = String(localized: "notification_sound_chime")

    /// Ping
    public static let notificationSoundPing = String(localized: "notification_sound_ping")

    /// None
    public static let notificationSoundSilent = String(localized: "notification_sound_silent")

    /// Soft
    public static let notificationSoundSoft = String(localized: "notification_sound_soft")

    /// Default
    public static let notificationSoundStandard = String(localized: "notification_sound_standard")

    /// Notifications work. This is how an agent will reach you.
    public static let notificationTestBody = String(localized: "notification_test_body")

    /// Sent
    public static let notificationTestSent = String(localized: "notification_test_sent")

    /// Without push, notifications only reach you while KoeCode is open.
    public static let notificationsNoPush = String(localized: "notifications_no_push")

    /// KoeCode cannot notify you. Turn its notifications on in the system settings.
    public static let notificationsOffMessage = String(localized: "notifications_off_message")

    /// Notifications are off
    public static let notificationsOffTitle = String(localized: "notifications_off_title")

    /// Allowed
    public static let notificationsPermissionAllowed = String(localized: "notifications_permission_allowed")

    /// Loading the engine's settings…
    public static let notificationsSwitchesLoading = String(localized: "notifications_switches_loading")

    /// Connect an engine to choose what alerts you.
    public static let notificationsSwitchesNoEngine = String(localized: "notifications_switches_no_engine")

    /// This connection is not allowed to change them on the engine.
    public static let notificationsSwitchesNotAllowed = String(localized: "notifications_switches_not_allowed")

    /// This is how KoeCode lets you know.
    public static let notificationsTestBody = String(localized: "notifications_test_body")

    /// It couldn't be sent. Check notifications in the system settings.
    public static let notificationsTestFailed = String(localized: "notifications_test_failed")

    /// Sent. Not seeing it? Check notifications in the system settings.
    public static let notificationsTestSent = String(localized: "notifications_test_sent")

    /// This is a test notification. This is how KoeCode lets you know.
    public static let notificationsTestText = String(localized: "notifications_test_text")

    /// You have a new alert. Open KoeCode to see it.
    public static let pushAlertFallback = String(localized: "push_alert_fallback")

    /// Check on your devices
    public static let pushAlertsCheck = String(localized: "push_alerts_check")

    /// Sends them a test notification.
    public static let pushAlertsDetail = String(localized: "push_alerts_detail")

    /// Access expired. Open KoeCode and sign in again.
    public static let pushAlertsResultInvalidPermit = String(localized: "push_alerts_result_invalid_permit")

    /// Alerts aren’t active yet. Open KoeCode with your Pro account and connect to this engine.
    public static let pushAlertsResultNoPermit = String(localized: "push_alerts_result_no_permit")

    /// Alerts while the app is closed aren’t available. Check your Pro account.
    public static let pushAlertsResultNotEntitled = String(localized: "push_alerts_result_not_entitled")

    /// Couldn’t send the notification. Try again in a few minutes.
    public static let pushAlertsResultOther = String(localized: "push_alerts_result_other")

    /// The notification was rejected. Open KoeCode and check notification permissions.
    public static let pushAlertsResultRefused = String(localized: "push_alerts_result_refused")

    /// Couldn’t reach the notification service. Check your internet connection and try again.
    public static let pushAlertsResultUnreachable = String(localized: "push_alerts_result_unreachable")

    /// This device no longer receives alerts. Open KoeCode and reconnect to this engine.
    public static let pushAlertsResultUnregistered = String(localized: "push_alerts_result_unregistered")

    /// Sent
    public static let pushAlertsSent = String(localized: "push_alerts_sent")

    /// Too many notifications are pending. Try again in a few minutes.
    public static let pushAlertsTestBusy = String(localized: "push_alerts_test_busy")

    /// Alerts are off. Allow notifications and open KoeCode on your mobile device with this engine connected.
    public static let pushAlertsTestNoDevices = String(localized: "push_alerts_test_no_devices")

    /// This engine can’t send alerts. Update KoeCode on the computer.
    public static let pushAlertsTestNoRelay = String(localized: "push_alerts_test_no_relay")

    /// Still sending. Wait a few minutes before trying again.
    public static let pushAlertsTestPending = String(localized: "push_alerts_test_pending")

    /// No name
    public static let pushAlertsUnnamed = String(localized: "push_alerts_unnamed")

    /// Test alert
    public static let pushTestAlertTitle = String(localized: "push_test_alert_title")

    // MARK: - onboarding

    /// All ready
    public static let allReady = String(localized: "all_ready")

    /// All set
    public static let allSetup = String(localized: "all_setup")

    /// You’re ready to start coding with your voice.
    public static let allSetupSubtitle = String(localized: "all_setup_subtitle")

    /// Guide
    public static let guide = String(localized: "guide")

    /// User Guide
    public static let guideOpen = String(localized: "guide_open")

    /// Open the KoeCode guide
    public static let guideOpenHelp = String(localized: "guide_open_help")

    /// Open “{page}” in the guide
    public static func guideOpenPage(page: String) -> String {
        String(format: String(localized: "guide_open_page"), page)
    }

    /// KoeCode Guide
    public static let guideTitle = String(localized: "guide_title")

    /// This page isn't available right now.
    public static let guideUnavailable = String(localized: "guide_unavailable")

    /// Koe could not open
    public static let homeAskKoeFailed = String(localized: "home_ask_koe_failed")

    /// Or just ask Koe:
    public static let homeAskKoeLead = String(localized: "home_ask_koe_lead")

    /// “{prompt}”
    public static func homeAskKoeQuote(prompt: String) -> String {
        String(format: String(localized: "home_ask_koe_quote"), prompt)
    }

    /// “{request}”
    public static func homeAskKoeQuoted(request: String) -> String {
        String(format: String(localized: "home_ask_koe_quoted"), request)
    }

    /// Create a project for my website and manage it for me.
    public static let homeAskKoeRequest = String(localized: "home_ask_koe_request")

    /// What Koe can do
    public static let homeKoeLink = String(localized: "home_koe_link")

    /// Show QR code
    public static let homePhoneAction = String(localized: "home_phone_action")

    /// Pair another device
    public static let homePhoneLinkAnother = String(localized: "home_phone_link_another")

    /// {name}, paired
    public static func homePhoneLinkedAccessibility(name: String) -> String {
        String(format: String(localized: "home_phone_linked_accessibility"), name)
    }

    /// {name} and {others} more
    public static func homePhoneLinkedMore(name: String, others: Int) -> String {
        String(format: String(localized: "home_phone_linked_more"), name, others)
    }

    /// Paired. Carry on from your phone, wherever you are.
    public static let homePhoneLinkedText = String(localized: "home_phone_linked_text")

    /// Carry on from your phone, anywhere.
    public static let homePhoneText = String(localized: "home_phone_text")

    /// Pair your phone
    public static let homePhoneTitle = String(localized: "home_phone_title")

    /// Pick a folder and name it. That’s where you’ll start your agents’ sessions.
    public static let homeProjectText = String(localized: "home_project_text")

    /// Create your first project
    public static let homeProjectTitle = String(localized: "home_project_title")

    /// Your coding agents, by voice. Pick a way to begin.
    public static let homeSubtitle = String(localized: "home_subtitle")

    /// Let’s get started
    public static let homeTitle = String(localized: "home_title")

    /// In any session, use the voice button and talk.
    public static let homeVoiceAccessibilityText = String(localized: "home_voice_accessibility_text")

    /// How voice works
    public static let homeVoiceAction = String(localized: "home_voice_action")

    /// the voice button
    public static let homeVoiceButton = String(localized: "home_voice_button")

    /// In any session, click {button} and talk.
    public static func homeVoiceText(button: String) -> String {
        String(format: String(localized: "home_voice_text"), button)
    }

    /// In any session, click ![](sf:waveform) and talk.
    public static let homeVoiceTextClick = String(localized: "home_voice_text_click")

    /// In any session, tap ![](sf:waveform) and talk.
    public static let homeVoiceTextTap = String(localized: "home_voice_text_tap")

    /// Talk to your agents
    public static let homeVoiceTitle = String(localized: "home_voice_title")

    /// Loading...
    public static let loading = String(localized: "loading")

    /// Loading conversation…
    public static let loadingConversation = String(localized: "loading_conversation")

    /// Loading terminal...
    public static let loadingTerminal = String(localized: "loading_terminal")

    /// Loading voices…
    public static let loadingVoices = String(localized: "loading_voices")

    /// Speak naturally, without pressing buttons
    public static let onboardingFeature1 = String(localized: "onboarding_feature_1")

    /// Koe keeps you updated and asks about what matters
    public static let onboardingFeature2 = String(localized: "onboarding_feature_2")

    /// Follow along on your phone wherever you are
    public static let onboardingFeature3 = String(localized: "onboarding_feature_3")

    /// Tell Koe what you want and your agent will code it.
    public static let onboardingSubtitle = String(localized: "onboarding_subtitle")

    /// Put on your AirPods. Code without looking.
    public static let onboardingTitle = String(localized: "onboarding_title")

    /// Put on your headphones. Code without looking.
    public static let onboardingTitleHeadphones = String(localized: "onboarding_title_headphones")

    /// Ready
    public static let ready = String(localized: "ready")

    /// User Guide
    public static let tipsTitle = String(localized: "tips_title")

    /// Enter the address
    public static let welcomeAddress = String(localized: "welcome_address")

    /// For example, 192.168.1.20 or studio.local. If the port isn’t 8765, add a colon followed by the port.
    public static let welcomeAddressExample = String(localized: "welcome_address_example")

    /// Computer name or IP address
    public static let welcomeAddressField = String(localized: "welcome_address_field")

    /// Find it in KoeCode on your computer:
    public static let welcomeAddressHint = String(localized: "welcome_address_hint")

    /// Settings › Engines
    public static let welcomeAddressPath = String(localized: "welcome_address_path")

    /// Installed another one?
    public static let welcomeAgentsAnother = String(localized: "welcome_agents_another")

    /// Default
    public static let welcomeAgentsDefault = String(localized: "welcome_agents_default")

    /// You can change the default agent in {settings} › Agents or when you create each session.
    public static func welcomeAgentsDefaultHint(settings: String) -> String {
        String(format: String(localized: "welcome_agents_default_hint"), settings)
    }

    /// KoeCode works with the agents you already have on this computer.
    public static let welcomeAgentsFound = String(localized: "welcome_agents_found")

    /// Hide other agents
    public static let welcomeAgentsHideOthers = String(localized: "welcome_agents_hide_others")

    /// Already installed it?
    public static let welcomeAgentsInstalled = String(localized: "welcome_agents_installed")

    /// KoeCode needs an agent to work. Install one to get started.
    public static let welcomeAgentsNone = String(localized: "welcome_agents_none")

    /// Recommended
    public static let welcomeAgentsRecommended = String(localized: "welcome_agents_recommended")

    /// Search again
    public static let welcomeAgentsRescan = String(localized: "welcome_agents_rescan")

    /// Looking for your agents…
    public static let welcomeAgentsSearching = String(localized: "welcome_agents_searching")

    /// See other agents ({count})
    public static func welcomeAgentsShowOthers(count: Int) -> String {
        String(format: String(localized: "welcome_agents_show_others"), count)
    }

    /// Your agents
    public static let welcomeAgentsTitle = String(localized: "welcome_agents_title")

    /// Notifications
    public static let welcomeAlerts = String(localized: "welcome_alerts")

    /// Android will now ask for permission to send you notifications.
    public static let welcomeAlertsAndroid = String(localized: "welcome_alerts_android")

    /// A task is done
    public static let welcomeAlertsDone = String(localized: "welcome_alerts_done")

    /// When the agent finishes its turn.
    public static let welcomeAlertsDoneHint = String(localized: "welcome_alerts_done_hint")

    /// KoeCode lets you know when a session needs you.
    public static let welcomeAlertsHint = String(localized: "welcome_alerts_hint")

    /// Your iPad will now ask for permission to send you notifications.
    public static let welcomeAlertsIpad = String(localized: "welcome_alerts_ipad")

    /// Your iPhone will now ask for permission to send you notifications.
    public static let welcomeAlertsIphone = String(localized: "welcome_alerts_iphone")

    /// A permission request
    public static let welcomeAlertsPermission = String(localized: "welcome_alerts_permission")

    /// Grant it right from the notification.
    public static let welcomeAlertsPermissionHint = String(localized: "welcome_alerts_permission_hint")

    /// A question
    public static let welcomeAlertsQuestion = String(localized: "welcome_alerts_question")

    /// Choose your answer right from the notification.
    public static let welcomeAlertsQuestionHint = String(localized: "welcome_alerts_question_hint")

    /// Don’t miss a thing
    public static let welcomeAlertsTitle = String(localized: "welcome_alerts_title")

    /// Almost ready
    public static let welcomeAlmostReady = String(localized: "welcome_almost_ready")

    /// Camera access needed
    public static let welcomeCamera = String(localized: "welcome_camera")

    /// KoeCode uses your camera to scan the QR code on your computer.
    public static let welcomeCameraAllow = String(localized: "welcome_camera_allow")

    /// Allow access in Settings to scan the QR code on your computer, or paste the link.
    public static let welcomeCameraSettings = String(localized: "welcome_camera_settings")

    /// Works with
    public static let welcomeCompatible = String(localized: "welcome_compatible")

    /// Connect to your computer
    public static let welcomeConnect = String(localized: "welcome_connect")

    /// Can’t scan it?
    public static let welcomeConnectAlternatives = String(localized: "welcome_connect_alternatives")

    /// Download it at koecode.ai
    public static let welcomeConnectDownload = String(localized: "welcome_connect_download")

    /// Open KoeCode on your computer, click “Pair device” and scan the code.
    public static let welcomeConnectHint = String(localized: "welcome_connect_hint")

    /// Don’t have KoeCode on your computer yet?
    public static let welcomeConnectInstall = String(localized: "welcome_connect_install")

    /// Paste the link
    public static let welcomeConnectPaste = String(localized: "welcome_connect_paste")

    /// Scan code
    public static let welcomeConnectScan = String(localized: "welcome_connect_scan")

    /// No sessions yet
    public static let welcomeEmpty = String(localized: "welcome_empty")

    /// Sessions you open on your computer will appear here. You can also ask Koe to start one.
    public static let welcomeEmptyHint = String(localized: "welcome_empty_hint")

    /// The KoeCode engine couldn’t start
    public static let welcomeEngineFailed = String(localized: "welcome_engine_failed")

    /// It’s the part that works with your agents. Try again. If it still fails, quit KoeCode and reopen it.
    public static let welcomeEngineRetryHint = String(localized: "welcome_engine_retry_hint")

    /// Go back
    public static let welcomeErrorBack = String(localized: "welcome_error_back")

    /// Couldn’t connect
    public static let welcomeErrorConnect = String(localized: "welcome_error_connect")

    /// Make sure your computer is on and KoeCode is open, then try again.
    public static let welcomeErrorConnectHint = String(localized: "welcome_error_connect_hint")

    /// This code is no longer valid
    public static let welcomeErrorExpired = String(localized: "welcome_error_expired")

    /// It’s already been used or has expired. Scan the code now shown on your computer.
    public static let welcomeErrorExpiredHint = String(localized: "welcome_error_expired_hint")

    /// This isn’t a KoeCode link
    public static let welcomeErrorLink = String(localized: "welcome_error_link")

    /// Open “Pair device” on your computer and scan the code.
    public static let welcomeErrorLinkHint = String(localized: "welcome_error_link_hint")

    /// The engine only accepts connections on your network. Allow local network access in Settings or turn on “From any network” on your computer.
    public static let welcomeErrorLocal = String(localized: "welcome_error_local")

    /// You can now follow your sessions from here.
    public static let welcomeFollow = String(localized: "welcome_follow")

    /// Pair with this computer?
    public static let welcomeLinkConfirm = String(localized: "welcome_link_confirm")

    /// Only continue if you opened this link yourself.
    public static let welcomeLinkConfirmHint = String(localized: "welcome_link_confirm_hint")

    /// It’s optional. You can do it later in {settings} › {devices}.
    public static func welcomeLinkPhoneLater(settings: String, devices: String) -> String {
        String(format: String(localized: "welcome_link_phone_later"), settings, devices)
    }

    /// Use your sessions from your phone: install KoeCode and scan the code.
    public static let welcomeLinkPhoneMessage = String(localized: "welcome_link_phone_message")

    /// Link your phone
    public static let welcomeLinkPhoneTitle = String(localized: "welcome_link_phone_title")

    /// Paired to {name}
    public static func welcomeLinked(name: String) -> String {
        String(format: String(localized: "welcome_linked"), name)
    }

    /// Connect from anywhere
    public static let welcomeNetwork = String(localized: "welcome_network")

    /// Your iPad will now ask for local network access. If you decline, KoeCode will connect over the internet.
    public static let welcomeNetworkIpad = String(localized: "welcome_network_ipad")

    /// Your iPhone will now ask for local network access. If you decline, KoeCode will connect over the internet.
    public static let welcomeNetworkIphone = String(localized: "welcome_network_iphone")

    /// On the same network
    public static let welcomeNetworkLocal = String(localized: "welcome_network_local")

    /// A direct connection, the fastest option.
    public static let welcomeNetworkLocalHint = String(localized: "welcome_network_local_hint")

    /// On any other network
    public static let welcomeNetworkOther = String(localized: "welcome_network_other")

    /// Over the internet, with end-to-end encryption.
    public static let welcomeNetworkOtherHint = String(localized: "welcome_network_other_hint")

    /// Page {page} of {count}
    public static func welcomePageIndicator(page: Int, count: Int) -> String {
        String(format: String(localized: "welcome_page_indicator"), page, count)
    }

    /// Enter the PIN
    public static let welcomePin = String(localized: "welcome_pin")

    /// Pairing starts when you enter the last digit.
    public static let welcomePinAuto = String(localized: "welcome_pin_auto")

    /// That PIN is incorrect. Check the PIN now shown on your computer.
    public static let welcomePinError = String(localized: "welcome_pin_error")

    /// You’ll see it in the pairing window on your computer.
    public static let welcomePinHint = String(localized: "welcome_pin_hint")

    /// Default agent
    public static let welcomeSummaryAgent = String(localized: "welcome_summary_agent")

    /// Off
    public static let welcomeSummaryAlertsOff = String(localized: "welcome_summary_alerts_off")

    /// On
    public static let welcomeSummaryAlertsOn = String(localized: "welcome_summary_alerts_on")

    /// Paired from any network
    public static let welcomeSummaryAny = String(localized: "welcome_summary_any")

    /// You can turn them on anytime in Settings.
    public static let welcomeSummaryHint = String(localized: "welcome_summary_hint")

    /// Paired
    public static let welcomeSummaryLinked = String(localized: "welcome_summary_linked")

    /// Paired on your network
    public static let welcomeSummaryLocal = String(localized: "welcome_summary_local")

    /// Phone
    public static let welcomeSummaryMobile = String(localized: "welcome_summary_mobile")

    /// None installed
    public static let welcomeSummaryNoAgent = String(localized: "welcome_summary_no_agent")

    /// Not set up yet
    public static let welcomeSummaryPending = String(localized: "welcome_summary_pending")

    /// Tested and ready
    public static let welcomeSummaryReady = String(localized: "welcome_summary_ready")

    /// You’re ready to start coding.
    public static let welcomeSummaryStart = String(localized: "welcome_summary_start")

    /// Not paired
    public static let welcomeSummaryUnlinked = String(localized: "welcome_summary_unlinked")

    /// Welcome to KoeCode
    public static let welcomeTitle = String(localized: "welcome_title")

    /// The microphone is unavailable. Check your system sound settings.
    public static let welcomeVoiceLinux = String(localized: "welcome_voice_linux")

    /// You’ll be asked for microphone access. Allow it to talk to Koe.
    public static let welcomeVoicePermission = String(localized: "welcome_voice_permission")

    /// Getting voice ready
    public static let welcomeVoicePreparing = String(localized: "welcome_voice_preparing")

    /// KoeCode needs an agent to work. Once you install one, it will appear in Settings › Agents.
    public static let welcomeWithoutAgent = String(localized: "welcome_without_agent")

    /// See all versions
    public static let whatsNewAllVersions = String(localized: "whats_new_all_versions")

    /// Rather hear it? Ask Koe what's new.
    public static let whatsNewAskKoe = String(localized: "whats_new_ask_koe")

    /// Continue
    public static let whatsNewContinue = String(localized: "whats_new_continue")

    /// Show the What's New screen
    public static let whatsNewDebugShow = String(localized: "whats_new_debug_show")

    /// Draft
    public static let whatsNewDraft = String(localized: "whats_new_draft")

    /// There's nothing new to show yet.
    public static let whatsNewEmpty = String(localized: "whats_new_empty")

    /// How to use it
    public static let whatsNewHowTo = String(localized: "whats_new_how_to")

    /// What's New
    public static let whatsNewMenu = String(localized: "whats_new_menu")

    /// More changes
    public static let whatsNewMore = String(localized: "whats_new_more")

    /// This version has no notes of its own: these are the latest.
    public static let whatsNewNoneYet = String(localized: "whats_new_none_yet")

    /// In the guide: {page}
    public static func whatsNewOpenGuide(page: String) -> String {
        String(format: String(localized: "whats_new_open_guide"), page)
    }

    /// iPad
    public static let whatsNewPlatformIpad = String(localized: "whats_new_platform_ipad")

    /// iPhone
    public static let whatsNewPlatformIphone = String(localized: "whats_new_platform_iphone")

    /// Mac
    public static let whatsNewPlatformMac = String(localized: "whats_new_platform_mac")

    /// What you can do now and how to use it.
    public static let whatsNewSubtitle = String(localized: "whats_new_subtitle")

    /// What's new
    public static let whatsNewTitle = String(localized: "whats_new_title")

    /// KoeCode {version}
    public static func whatsNewVersionHeading(version: String) -> String {
        String(format: String(localized: "whats_new_version_heading"), version)
    }

    /// What's new in KoeCode {version}
    public static func whatsNewVersionTitle(version: String) -> String {
        String(format: String(localized: "whats_new_version_title"), version)
    }

    // MARK: - pairing

    /// The agent opened a page for you. Tap to see it.
    public static let devicePageOpenedText = String(localized: "device_page_opened_text")

    /// Page opened: {title}
    public static func devicePageOpenedTitle(title: String) -> String {
        String(format: String(localized: "device_page_opened_title"), title)
    }

    /// Open {session}
    public static func deviceSessionAskedTitle(session: String) -> String {
        String(format: String(localized: "device_session_asked_title"), session)
    }

    /// the session
    public static let deviceSessionAskedUnnamed = String(localized: "device_session_asked_unnamed")

    /// Open link
    public static let deviceUrlAskedTitle = String(localized: "device_url_asked_title")

    /// Android tablet
    public static let devicesClientAndroidTablet = String(localized: "devices_client_android_tablet")

    /// Command line
    public static let devicesClientCli = String(localized: "devices_client_cli")

    /// Desktop app
    public static let devicesClientDesktop = String(localized: "devices_client_desktop")

    /// Mac app
    public static let devicesClientMac = String(localized: "devices_client_mac")

    /// Web
    public static let devicesClientWeb = String(localized: "devices_client_web")

    /// {count} devices
    public static func devicesConnected(count: Int) -> String {
        String(format: String(localized: "devices_connected"), count)
    }

    /// Devices: {devices}
    public static func devicesIndicatorLabel(devices: String) -> String {
        String(format: String(localized: "devices_indicator_label"), devices)
    }

    /// The engine could not give the list of devices. It is asked for again by itself.
    public static let devicesListFailed = String(localized: "devices_list_failed")

    /// Asking the engine for the list…
    public static let devicesLoading = String(localized: "devices_loading")

    /// This computer's engine is not available. The paired devices show as soon as it connects.
    public static let devicesNoEngine = String(localized: "devices_no_engine")

    /// No paired devices
    public static let devicesNonePaired = String(localized: "devices_none_paired")

    /// The engine could not unpair it.
    public static let devicesRevokeErrorGeneric = String(localized: "devices_revoke_error_generic")

    /// The engine did not recognize that device.
    public static let devicesRevokeErrorInvalid = String(localized: "devices_revoke_error_invalid")

    /// This computer's engine is not connected. Try again when it connects.
    public static let devicesRevokeErrorNotConnected = String(localized: "devices_revoke_error_not_connected")

    /// Paired devices
    public static let devicesSection = String(localized: "devices_section")

    /// The {count} paired devices will no longer be able to use this computer's engine, and their connections will close. To use them again you will have to link them again.
    public static func devicesUnpairAllMessage(count: Int) -> String {
        String(format: String(localized: "devices_unpair_all_message"), count)
    }

    /// {device} will no longer be able to use this computer's engine, and its connection will close. To use it again you will have to link it again.
    public static func devicesUnpairMessage(device: String) -> String {
        String(format: String(localized: "devices_unpair_message"), device)
    }

    /// Incorrect PIN
    public static let incorrectPin = String(localized: "incorrect_pin")

    /// The engine could not open a pairing window.
    public static let linkDeviceErrorGeneric = String(localized: "link_device_error_generic")

    /// The engine did not answer in time.
    public static let linkDeviceErrorTimeout = String(localized: "link_device_error_timeout")

    /// No device was linked with it. Ask for a new code to link one.
    public static let linkDeviceExpiredHint = String(localized: "link_device_expired_hint")

    /// This computer's engine is not connected yet. The code is asked for by itself as soon as it connects.
    public static let linkDeviceNoEngine = String(localized: "link_device_no_engine")

    /// Asking the engine for a code…
    public static let linkDeviceOpening = String(localized: "link_device_opening")

    /// {device} linked
    public static func linkDevicePaired(device: String) -> String {
        String(format: String(localized: "link_device_paired"), device)
    }

    /// You can now use KoeCode from this device.
    public static let linkDevicePairedMessage = String(localized: "link_device_paired_message")

    /// PIN {pin}
    public static func linkDevicePinLabel(pin: String) -> String {
        String(format: String(localized: "link_device_pin_label"), pin)
    }

    /// The relay could not start. You can link the device on your network.
    public static let linkDeviceRelayFailed = String(localized: "link_device_relay_failed")

    /// Starting the relay…
    public static let linkDeviceRelayStarting = String(localized: "link_device_relay_starting")

    /// Linking...
    public static let linking = String(localized: "linking")

    /// Not connected
    public static let noDeviceConnected = String(localized: "no_device_connected")

    /// No devices paired
    public static let noDevicesPaired = String(localized: "no_devices_paired")

    /// Pair
    public static let pair = String(localized: "pair")

    /// Pair device
    public static let pairDevice = String(localized: "pair_device")

    /// Paired on {date}
    public static func pairedOn(date: String) -> String {
        String(format: String(localized: "paired_on"), date)
    }

    /// Pair
    public static let pairing = String(localized: "pairing")

    /// Allow the camera
    public static let pairingCameraAllow = String(localized: "pairing_camera_allow")

    /// Pairing certificate error
    public static let pairingCertificateError = String(localized: "pairing_certificate_error")

    /// The code has expired
    public static let pairingCodeExpired = String(localized: "pairing_code_expired")

    /// Expires in {time}
    public static func pairingCodeExpiresIn(time: String) -> String {
        String(format: String(localized: "pairing_code_expires_in"), time)
    }

    /// Addresses
    public static let pairingDetailsAddresses = String(localized: "pairing_details_addresses")

    /// Cannot search this network. Paste the link or enter the address.
    public static let pairingDiscoveryOff = String(localized: "pairing_discovery_off")

    /// The engine didn't present the certificate it claims to have. It wasn't paired.
    public static let pairingErrorCertificateMismatch = String(localized: "pairing_error_certificate_mismatch")

    /// Pairing isn't open on the engine. Open it there and try again.
    public static let pairingErrorClosed = String(localized: "pairing_error_closed")

    /// Pairing has closed. Start pairing again on the engine and scan the new QR code or paste the new link.
    public static let pairingErrorClosedLink = String(localized: "pairing_error_closed_link")

    /// Couldn't pair with the engine.
    public static let pairingErrorFailed = String(localized: "pairing_error_failed")

    /// This device can't find the identity its linked engines know. Restart it and try again. If this goes on, create a new identity.
    public static let pairingErrorIdentityLost = String(localized: "pairing_error_identity_lost")

    /// This isn't a KoeCode pairing link.
    public static let pairingErrorInvalidLink = String(localized: "pairing_error_invalid_link")

    /// This code has already been used or has expired. Scan a new QR code from the engine or paste a new link.
    public static let pairingErrorInvalidToken = String(localized: "pairing_error_invalid_token")

    /// The engine that answered isn't the one in the link. Nothing was paired.
    public static let pairingErrorLinkMismatch = String(localized: "pairing_error_link_mismatch")

    /// This link is no longer valid: it was already used or has expired. Start pairing again on the engine.
    public static let pairingErrorLinkUsed = String(localized: "pairing_error_link_used")

    /// The engine could not be saved on this device. Try again.
    public static let pairingErrorNotSaved = String(localized: "pairing_error_not_saved")

    /// The server that answered is not the engine of this code. Check that you are on the right network and try again.
    public static let pairingErrorNotTheEngine = String(localized: "pairing_error_not_the_engine")

    /// The engine's identity could not be verified: someone on this network may be in the middle. Pair with the engine's QR code instead.
    public static let pairingErrorNotVerified = String(localized: "pairing_error_not_verified")

    /// This is this computer's own engine: it is always in the list and is not added again.
    public static let pairingErrorOwnEngine = String(localized: "pairing_error_own_engine")

    /// Too many attempts. Wait a moment and try again.
    public static let pairingErrorRateLimited = String(localized: "pairing_error_rate_limited")

    /// Paired, but couldn't connect to the engine. It will try again.
    public static let pairingErrorReconnectFailed = String(localized: "pairing_error_reconnect_failed")

    /// The engine refused the pairing. Start again on the engine.
    public static let pairingErrorRefused = String(localized: "pairing_error_refused")

    /// You need KoeCode Pro to use other engines alongside this computer’s engine.
    public static let pairingErrorSeveralEnginesProMac = String(localized: "pairing_error_several_engines_pro_mac")

    /// Too many attempts. Wait a few minutes and start again.
    public static let pairingErrorTooManyAttempts = String(localized: "pairing_error_too_many_attempts")

    /// Can't connect to the engine. Check that it's running and reachable from this device.
    public static let pairingErrorUnreachable = String(localized: "pairing_error_unreachable")

    /// Couldn't verify that this is your engine: someone on the network may be impersonating it. Nothing was paired. Try the engine's QR code instead.
    public static let pairingErrorVerificationFailed = String(localized: "pairing_error_verification_failed")

    /// Connecting to the engine…
    public static let pairingFinishing = String(localized: "pairing_finishing")

    /// Link copied
    public static let pairingLinkCopied = String(localized: "pairing_link_copied")

    /// New code
    public static let pairingNewCode = String(localized: "pairing_new_code")

    /// Create a new identity
    public static let pairingNewIdentity = String(localized: "pairing_new_identity")

    /// The engines you had linked won't recognize this device: you'll have to link each one again.
    public static let pairingNewIdentityMessage = String(localized: "pairing_new_identity_message")

    /// Paste link
    public static let pairingPasteLink = String(localized: "pairing_paste_link")

    /// For a KoeCode engine: scan the code it shows when you pair it, or paste its link.
    public static let pairingQrMessage = String(localized: "pairing_qr_message")

    /// Scan again
    public static let pairingScanAgain = String(localized: "pairing_scan_again")

    /// Point the camera at the pairing QR code the engine shows.
    public static let pairingScanHint = String(localized: "pairing_scan_hint")

    /// Scan QR code
    public static let pairingScanQr = String(localized: "pairing_scan_qr")

    /// This device can't scan QR codes. Paste the engine's link instead.
    public static let pairingScanUnavailable = String(localized: "pairing_scan_unavailable")

    /// Already have Pro? Sign In
    public static let pairingSeveralEnginesSignIn = String(localized: "pairing_several_engines_sign_in")

    /// Use a PIN
    public static let pairingUsePin = String(localized: "pairing_use_pin")

    /// Unpair
    public static let unpair = String(localized: "unpair")

    /// Unpair all
    public static let unpairAll = String(localized: "unpair_all")

    /// Unpair device
    public static let unpairDevice = String(localized: "unpair_device")

    // MARK: - plans

    /// All projects
    public static let autonomyLogAllProjects = String(localized: "autonomy_log_all_projects")

    /// Answer: {answer}
    public static func autonomyLogAnswer(answer: String) -> String {
        String(format: String(localized: "autonomy_log_answer"), answer)
    }

    /// On {device} · {time}
    public static func autonomyLogAnsweredOn(device: String, time: String) -> String {
        String(format: String(localized: "autonomy_log_answered_on"), device, time)
    }

    /// It closed itself when what it waited for happened
    public static let autonomyLogClosedByEvent = String(localized: "autonomy_log_closed_by_event")

    /// Koe resolved it
    public static let autonomyLogClosedByKoe = String(localized: "autonomy_log_closed_by_koe")

    /// Session {session} resolved it
    public static func autonomyLogClosedBySession(session: String) -> String {
        String(format: String(localized: "autonomy_log_closed_by_session"), session)
    }

    /// You closed it on {device}
    public static func autonomyLogClosedByUser(device: String) -> String {
        String(format: String(localized: "autonomy_log_closed_by_user"), device)
    }

    /// You closed it
    public static let autonomyLogClosedByYou = String(localized: "autonomy_log_closed_by_you")

    /// Added
    public static let autonomyLogContextAdded = String(localized: "autonomy_log_context_added")

    /// After
    public static let autonomyLogContextAfter = String(localized: "autonomy_log_context_after")

    /// Before
    public static let autonomyLogContextBefore = String(localized: "autonomy_log_context_before")

    /// Changes to the context
    public static let autonomyLogContextChanges = String(localized: "autonomy_log_context_changes")

    /// The context was cleared.
    public static let autonomyLogContextCleared = String(localized: "autonomy_log_context_cleared")

    /// (empty)
    public static let autonomyLogContextEmpty = String(localized: "autonomy_log_context_empty")

    /// {count, plural, one {… {count} line unchanged} other {… {count} lines unchanged}}
    public static func autonomyLogContextFolded(count: Int) -> String {
        String(format: String(localized: "autonomy_log_context_folded"), count)
    }

    /// Hide the change
    public static let autonomyLogContextHide = String(localized: "autonomy_log_context_hide")

    /// {mark} {line}
    public static func autonomyLogContextLine(mark: String, line: String) -> String {
        String(format: String(localized: "autonomy_log_context_line"), mark, line)
    }

    /// Removed
    public static let autonomyLogContextRemoved = String(localized: "autonomy_log_context_removed")

    /// Show the change
    public static let autonomyLogContextShow = String(localized: "autonomy_log_context_show")

    /// Show it all
    public static let autonomyLogContextShowAll = String(localized: "autonomy_log_context_show_all")

    /// The project still has no context.
    public static let autonomyLogContextUnchanged = String(localized: "autonomy_log_context_unchanged")

    /// The project had no context before.
    public static let autonomyLogContextWasEmpty = String(localized: "autonomy_log_context_was_empty")

    /// You answered: {title}
    public static func autonomyLogDecisionAnswered(title: String) -> String {
        String(format: String(localized: "autonomy_log_decision_answered"), title)
    }

    /// Asked you: {title}
    public static func autonomyLogDecisionPosted(title: String) -> String {
        String(format: String(localized: "autonomy_log_decision_posted"), title)
    }

    /// Resolved without you: {title}
    public static func autonomyLogDecisionResolved(title: String) -> String {
        String(format: String(localized: "autonomy_log_decision_resolved"), title)
    }

    /// Withdrew the question: {title}
    public static func autonomyLogDecisionWithdrawn(title: String) -> String {
        String(format: String(localized: "autonomy_log_decision_withdrawn"), title)
    }

    /// Koe wrote to {session}
    public static func autonomyLogDelegation(session: String) -> String {
        String(format: String(localized: "autonomy_log_delegation"), session)
    }

    /// Koe tried to write to {session}
    public static func autonomyLogDelegationRefused(session: String) -> String {
        String(format: String(localized: "autonomy_log_delegation_refused"), session)
    }

    /// I didn't agree
    public static let autonomyLogDisagree = String(localized: "autonomy_log_disagree")

    /// Tell Koe what you would have done. It will keep it as a preference for next time.
    public static let autonomyLogDisagreeMessage = String(localized: "autonomy_log_disagree_message")

    /// What you would have done
    public static let autonomyLogDisagreePlaceholder = String(localized: "autonomy_log_disagree_placeholder")

    /// Send to Koe
    public static let autonomyLogDisagreeSend = String(localized: "autonomy_log_disagree_send")

    /// You didn't agree
    public static let autonomyLogDisagreeTitle = String(localized: "autonomy_log_disagree_title")

    /// Koe hasn't done anything on its own yet.
    public static let autonomyLogEmpty = String(localized: "autonomy_log_empty")

    /// Go to session
    public static let autonomyLogGoToSession = String(localized: "autonomy_log_go_to_session")

    /// Koe imitation in {session}
    public static func autonomyLogImitation(session: String) -> String {
        String(format: String(localized: "autonomy_log_imitation"), session)
    }

    /// Show more
    public static let autonomyLogLoadMore = String(localized: "autonomy_log_load_more")

    /// Review
    public static let autonomyLogLook = String(localized: "autonomy_log_look")

    /// Dropped before it was delivered
    public static let autonomyLogOutcomeDiscarded = String(localized: "autonomy_log_outcome_discarded")

    /// Expired without being delivered
    public static let autonomyLogOutcomeExpired = String(localized: "autonomy_log_outcome_expired")

    /// Imitation: someone typed Koe's header without going through KoeCode
    public static let autonomyLogOutcomeImitation = String(localized: "autonomy_log_outcome_imitation")

    /// Queued: the session was busy
    public static let autonomyLogOutcomeQueued = String(localized: "autonomy_log_outcome_queued")

    /// Refused: the engine didn't let it through
    public static let autonomyLogOutcomeRefused = String(localized: "autonomy_log_outcome_refused")

    /// Typed into the session, not confirmed yet
    public static let autonomyLogOutcomeSent = String(localized: "autonomy_log_outcome_sent")

    /// Delivered and verified by the session
    public static let autonomyLogOutcomeVerified = String(localized: "autonomy_log_outcome_verified")

    /// You paused Koe
    public static let autonomyLogPaused = String(localized: "autonomy_log_paused")

    /// Tried to integrate plan {plan}
    public static func autonomyLogPlanIntegrateRefused(plan: String) -> String {
        String(format: String(localized: "autonomy_log_plan_integrate_refused"), plan)
    }

    /// Integrated plan {plan}
    public static func autonomyLogPlanIntegrated(plan: String) -> String {
        String(format: String(localized: "autonomy_log_plan_integrated"), plan)
    }

    /// Tried to start plan {plan}
    public static func autonomyLogPlanStartRefused(plan: String) -> String {
        String(format: String(localized: "autonomy_log_plan_start_refused"), plan)
    }

    /// Started plan {plan}
    public static func autonomyLogPlanStarted(plan: String) -> String {
        String(format: String(localized: "autonomy_log_plan_started"), plan)
    }

    /// Project
    public static let autonomyLogProject = String(localized: "autonomy_log_project")

    /// {session} changed the context of {project}
    public static func autonomyLogProjectContext(session: String, project: String) -> String {
        String(format: String(localized: "autonomy_log_project_context"), session, project)
    }

    /// Why: {reason}
    public static func autonomyLogReason(reason: String) -> String {
        String(format: String(localized: "autonomy_log_reason"), reason)
    }

    /// Koe decides again
    public static let autonomyLogResumed = String(localized: "autonomy_log_resumed")

    /// What Koe did
    public static let autonomyLogTitle = String(localized: "autonomy_log_title")

    /// a project
    public static let autonomyLogUnknownProject = String(localized: "autonomy_log_unknown_project")

    /// Koe woke up (events: {count})
    public static func autonomyLogWake(count: Int) -> String {
        String(format: String(localized: "autonomy_log_wake"), count)
    }

    /// Blocking
    public static let decisionBlocking = String(localized: "decision_blocking")

    /// Something is stopped until you answer
    public static let decisionBlockingDetail = String(localized: "decision_blocking_detail")

    /// View plan
    public static let decisionOpenPlan = String(localized: "decision_open_plan")

    /// Why Koe recommends it: {reason}
    public static func decisionRecommendationReason(reason: String) -> String {
        String(format: String(localized: "decision_recommendation_reason"), reason)
    }

    /// Koe runs on {agent}: {state}. Koe does not start until you choose another agent or fix this one.
    public static func koeAgentBlocked(agent: String, state: String) -> String {
        String(format: String(localized: "koe_agent_blocked"), agent, state)
    }

    /// Koe's agent did not change
    public static let koeAgentChangeFailed = String(localized: "koe_agent_change_failed")

    /// Change agent
    public static let koeAgentConfirmChange = String(localized: "koe_agent_confirm_change")

    /// Koe will start a new conversation in {agent} with a handoff of where it was. Its memory, mode and plans stay, and the previous conversation is kept.
    public static func koeAgentConfirmMessage(agent: String) -> String {
        String(format: String(localized: "koe_agent_confirm_message"), agent)
    }

    /// Move Koe to {agent}?
    public static func koeAgentConfirmTitle(agent: String) -> String {
        String(format: String(localized: "koe_agent_confirm_title"), agent)
    }

    /// Koe's agent
    public static let koeAgentField = String(localized: "koe_agent_field")

    /// None yet
    public static let koeAgentNone = String(localized: "koe_agent_none")

    /// Cannot run Koe
    public static let koeAgentStateNotEligible = String(localized: "koe_agent_state_not_eligible")

    /// Koe does not start until you choose another agent or fix {agent}.
    public static func koeAgentUnavailableNote(agent: String) -> String {
        String(format: String(localized: "koe_agent_unavailable_note"), agent)
    }

    /// Could not change who looks after the session
    public static let koeFootprintFailed = String(localized: "koe_footprint_failed")

    /// Koe, Look After It
    public static let koeFootprintGive = String(localized: "koe_footprint_give")

    /// Koe looks after it
    public static let koeFootprintMark = String(localized: "koe_footprint_mark")

    /// I'll Look After It
    public static let koeFootprintTake = String(localized: "koe_footprint_take")

    /// Koe is looking at it
    public static let koeLookingAtIt = String(localized: "koe_looking_at_it")

    /// Koe options
    public static let koeMenu = String(localized: "koe_menu")

    /// Pause Koe
    public static let koeMenuPause = String(localized: "koe_menu_pause")

    /// Resume Koe
    public static let koeMenuResume = String(localized: "koe_menu_resume")

    /// From Koe
    public static let koeMessageFrom = String(localized: "koe_message_from")

    /// To Koe
    public static let koeMessageTo = String(localized: "koe_message_to")

    /// Koe's note
    public static let koeNoteLead = String(localized: "koe_note_lead")

    /// Paused
    public static let koePausedNote = String(localized: "koe_paused_note")

    /// Loading Koe's settings…
    public static let koeSettingsLoading = String(localized: "koe_settings_loading")

    /// This engine can't check that this app is yours, so it won't let you change this from here. Change it in KoeCode's Mac app or on a linked phone.
    public static let koeSettingsReadOnlyReason = String(localized: "koe_settings_read_only_reason")

    /// The engine did not allow this change from this connection. Nothing changed.
    public static let koeSettingsUnauthorized = String(localized: "koe_settings_unauthorized")

    /// Koe's voice
    public static let koeVoice = String(localized: "koe_voice")

    /// Koe
    public static let orchestratorSessionName = String(localized: "orchestrator_session_name")

    /// Abort
    public static let planAbort = String(localized: "plan_abort")

    /// Abort the plan “{title}”? The agents stop; the branch and the work done are kept.
    public static func planAbortConfirm(title: String) -> String {
        String(format: String(localized: "plan_abort_confirm"), title)
    }

    /// The action could not be completed
    public static let planActionFailed = String(localized: "plan_action_failed")

    /// {agents}, with {time} of agent time
    public static func planAgentsWorked(agents: Int, time: String) -> String {
        String(format: String(localized: "plan_agents_worked"), agents, time)
    }

    /// {agents}, with {time} of agent time and {turns} turns
    public static func planAgentsWorkedTurns(agents: Int, time: String, turns: String) -> String {
        String(format: String(localized: "plan_agents_worked_turns"), agents, time, turns)
    }

    /// All reviewed
    public static let planAllReviewed = String(localized: "plan_all_reviewed")

    /// Answer and continue
    public static let planAnswerSend = String(localized: "plan_answer_send")

    /// Archive plan
    public static let planArchive = String(localized: "plan_archive")

    /// Fold the block
    public static let planBlockFold = String(localized: "plan_block_fold")

    /// Unfold the block
    public static let planBlockUnfold = String(localized: "plan_block_unfold")

    /// {done}/{total}
    public static func planCardProgress(done: Int, total: Int) -> String {
        String(format: String(localized: "plan_card_progress"), done, total)
    }

    /// {title} · {status}
    public static func planChip(title: String, status: String) -> String {
        String(format: String(localized: "plan_chip"), title, status)
    }

    /// +{count}
    public static func planChipsMore(count: Int) -> String {
        String(format: String(localized: "plan_chips_more"), count)
    }

    /// More open plans: {plans}
    public static func planChipsMoreHelp(plans: String) -> String {
        String(format: String(localized: "plan_chips_more_help"), plans)
    }

    /// Shows the other plans to pick another
    public static let planChooseHint = String(localized: "plan_choose_hint")

    /// {title} · {when}
    public static func planClosedItem(title: String, when: String) -> String {
        String(format: String(localized: "plan_closed_item"), title, when)
    }

    /// Closed plans
    public static let planClosedPlans = String(localized: "plan_closed_plans")

    /// Closed ({count})
    public static func planClosedPlansCount(count: Int) -> String {
        String(format: String(localized: "plan_closed_plans_count"), count)
    }

    /// Step
    public static let planColumnStep = String(localized: "plan_column_step")

    /// Time
    public static let planColumnTime = String(localized: "plan_column_time")

    /// Type
    public static let planColumnType = String(localized: "plan_column_type")

    /// Approving it starts “{step}”.
    public static func planContractApproveStarts(step: String) -> String {
        String(format: String(localized: "plan_contract_approve_starts"), step)
    }

    /// {count, plural, one {It has {count} criterion.} other {It has {count} criteria.}}
    public static func planContractCriteria(count: Int) -> String {
        String(format: String(localized: "plan_contract_criteria"), count)
    }

    /// Waiting for the engine…
    public static let planControlBusy = String(localized: "plan_control_busy")

    /// {count, plural, one {{count} round of corrections} other {{count} rounds of corrections}}
    public static func planCorrectionRounds(count: Int) -> String {
        String(format: String(localized: "plan_correction_rounds"), count)
    }

    /// Criteria
    public static let planCriteriaTitle = String(localized: "plan_criteria_title")

    /// Agents
    public static let planDataAgents = String(localized: "plan_data_agents")

    /// Branch
    public static let planDataBranch = String(localized: "plan_data_branch")

    /// Cost (as the agents tell it)
    public static let planDataCost = String(localized: "plan_data_cost")

    /// {count, plural, one {Worktree} other {Worktrees}}
    public static func planDataWorktrees(count: Int) -> String {
        String(format: String(localized: "plan_data_worktrees"), count)
    }

    /// Delete plan
    public static let planDelete = String(localized: "plan_delete")

    /// Delete the plan “{title}”? Its state and steps are removed for good.
    public static func planDeleteConfirm(title: String) -> String {
        String(format: String(localized: "plan_delete_confirm"), title)
    }

    /// Depends on {list}
    public static func planDependsOn(list: String) -> String {
        String(format: String(localized: "plan_depends_on"), list)
    }

    /// Paused for lack of disk: {free} free, and a build needs about {need} on top of the {minimum} kept free. Free some space and resume it.
    public static func planDiskPaused(free: String, need: String, minimum: String) -> String {
        String(format: String(localized: "plan_disk_paused"), free, need, minimum)
    }

    /// Waiting for disk: the next step needs about {need} and {free} are free ({minimum} kept free). It starts when another build ends.
    public static func planDiskWaiting(need: String, free: String, minimum: String) -> String {
        String(format: String(localized: "plan_disk_waiting"), need, free, minimum)
    }

    /// Running for {duration}
    public static func planElapsedGoing(duration: String) -> String {
        String(format: String(localized: "plan_elapsed_going"), duration)
    }

    /// Took {duration}
    public static func planElapsedTook(duration: String) -> String {
        String(format: String(localized: "plan_elapsed_took"), duration)
    }

    /// {count, plural, one {{count} blocking} other {{count} blocking}}
    public static func planFindingsBlocking(count: Int) -> String {
        String(format: String(localized: "plan_findings_blocking"), count)
    }

    /// Blocking
    public static let planFindingsBlockingTitle = String(localized: "plan_findings_blocking_title")

    /// {count, plural, one {{count} note} other {{count} notes}}
    public static func planFindingsNotes(count: Int) -> String {
        String(format: String(localized: "plan_findings_notes"), count)
    }

    /// Notes
    public static let planFindingsNotesTitle = String(localized: "plan_findings_notes_title")

    /// {count, plural, one {{count} preexisting} other {{count} preexisting}}
    public static func planFindingsPreexisting(count: Int) -> String {
        String(format: String(localized: "plan_findings_preexisting"), count)
    }

    /// Preexisting
    public static let planFindingsPreexistingTitle = String(localized: "plan_findings_preexisting_title")

    /// This plan was deleted or archived.
    public static let planGone = String(localized: "plan_gone")

    /// No connection to the service for {agent}. The plan will try again at {retryAt}.
    public static func planHoldNetwork(agent: String, retryAt: String) -> String {
        String(format: String(localized: "plan_hold_network"), agent, retryAt)
    }

    /// Integrate
    public static let planIntegrate = String(localized: "plan_integrate")

    /// Brings the plan branch into your branch. It stops without touching anything of yours on conflicts or uncommitted changes in the way; when done it removes the worktree, the builds and the branch.
    public static let planIntegrateHelp = String(localized: "plan_integrate_help")

    /// Integrate unreviewed
    public static let planIntegrateUnreviewedAccept = String(localized: "plan_integrate_unreviewed_accept")

    /// This plan is unreviewed
    public static let planIntegrateUnreviewedTitle = String(localized: "plan_integrate_unreviewed_title")

    /// Couldn't load the plan.
    public static let planLoadFailed = String(localized: "plan_load_failed")

    /// The engine's computer slept {duration} while the plan ran: its agents were frozen and carried on after waking.
    public static func planMacSlept(duration: String) -> String {
        String(format: String(localized: "plan_mac_slept"), duration)
    }

    /// Approve the plan and go on
    public static let planModeApprove = String(localized: "plan_mode_approve")

    /// The agent only plans while in plan mode. Approve the plan so it carries it out in the same conversation.
    public static let planModeCardDetail = String(localized: "plan_mode_card_detail")

    /// Plan mode
    public static let planModeCardTitle = String(localized: "plan_mode_card_title")

    /// More plan data
    public static let planMoreData = String(localized: "plan_more_data")

    /// No open plans
    public static let planNoOpenPlans = String(localized: "plan_no_open_plans")

    /// This plan has no steps yet. Ask Koe, or the agent that drafted it, to add them; once it has some you can launch it.
    public static let planNoSteps = String(localized: "plan_no_steps")

    /// A plan without steps cannot be launched.
    public static let planNoStepsToLaunch = String(localized: "plan_no_steps_to_launch")

    /// This engine's machine is on battery: if it sleeps, the plan stops until it wakes up.
    public static let planOnBatteryEngine = String(localized: "plan_on_battery_engine")

    /// {count, plural, one {{count} open plan} other {{count} open plans}}
    public static func planOpenPlans(count: Int) -> String {
        String(format: String(localized: "plan_open_plans"), count)
    }

    /// Can't start while the plan “{title}” ({status}) works in {folders}
    public static func planOverlapBlocksStart(title: String, status: String, folders: String) -> String {
        String(format: String(localized: "plan_overlap_blocks_start"), title, status, folders)
    }

    /// The plan “{title}” is completed but not integrated and also works in {folders}: integrating both may conflict
    public static func planOverlapUnintegrated(title: String, folders: String) -> String {
        String(format: String(localized: "plan_overlap_unintegrated"), title, folders)
    }

    /// each block in its worktree
    public static let planParallelWorktrees = String(localized: "plan_parallel_worktrees")

    /// Pause
    public static let planPause = String(localized: "plan_pause")

    /// {total, plural, one {{done} of {total} piece} other {{done} of {total} pieces}}
    public static func planPiecesProgress(done: Int, total: Int) -> String {
        String(format: String(localized: "plan_pieces_progress"), done, total)
    }

    /// Resume
    public static let planResume = String(localized: "plan_resume")

    /// #{fix} corrected it, and review #{review} judges it.
    public static func planReviewFixDone(fix: Int, review: Int) -> String {
        String(format: String(localized: "plan_review_fix_done"), fix, review)
    }

    /// #{fix} corrects it, and review #{review} judges it afterwards.
    public static func planReviewFixGoing(fix: Int, review: Int) -> String {
        String(format: String(localized: "plan_review_fix_going"), fix, review)
    }

    /// #{fix} corrected it in round {round}, and review #{review} does not pass: {met} of {total}.
    public static func planReviewFixNotPassed(fix: Int, review: Int, round: Int, met: Int, total: Int) -> String {
        String(format: String(localized: "plan_review_fix_not_passed"), fix, review, round, met, total)
    }

    /// #{fix} corrected it in round {round}, and review #{review} passes {met} of {total}.
    public static func planReviewFixPassed(fix: Int, review: Int, round: Int, met: Int, total: Int) -> String {
        String(format: String(localized: "plan_review_fix_passed"), fix, review, round, met, total)
    }

    /// Not passed
    public static let planReviewNotPassed = String(localized: "plan_review_not_passed")

    /// Outdated
    public static let planReviewOutdated = String(localized: "plan_review_outdated")

    /// Passed
    public static let planReviewPassed = String(localized: "plan_review_passed")

    /// Show less
    public static let planShowLess = String(localized: "plan_show_less")

    /// Show all
    public static let planShowMore = String(localized: "plan_show_more")

    /// Show plan
    public static let planShowPlan = String(localized: "plan_show_plan")

    /// {count, plural, one {{count} agent} other {{count} agents}}
    public static func planSpendAgents(count: Int) -> String {
        String(format: String(localized: "plan_spend_agents"), count)
    }

    /// Agents launched for its steps and the time they worked, as the engine measures it
    public static let planSpendAgentsHelp = String(localized: "plan_spend_agents_help")

    /// Start plan
    public static let planStart = String(localized: "plan_start")

    /// Aborted
    public static let planStatusAborted = String(localized: "plan_status_aborted")

    /// Archived
    public static let planStatusArchived = String(localized: "plan_status_archived")

    /// Completed
    public static let planStatusCompleted = String(localized: "plan_status_completed")

    /// Drafting
    public static let planStatusDrafting = String(localized: "plan_status_drafting")

    /// Integrated
    public static let planStatusMerged = String(localized: "plan_status_merged")

    /// Needs attention
    public static let planStatusNeedsAttention = String(localized: "plan_status_needs_attention")

    /// Paused
    public static let planStatusPaused = String(localized: "plan_status_paused")

    /// Running
    public static let planStatusRunning = String(localized: "plan_status_running")

    /// Accept
    public static let planStepAccept = String(localized: "plan_step_accept")

    /// Added by #{number}
    public static func planStepAddedBy(number: Int) -> String {
        String(format: String(localized: "plan_step_added_by"), number)
    }

    /// Added by an agent
    public static let planStepAddedByAgent = String(localized: "plan_step_added_by_agent")

    /// Added by the engine
    public static let planStepAddedByEngine = String(localized: "plan_step_added_by_engine")

    /// Agent time
    public static let planStepAgentTime = String(localized: "plan_step_agent_time")

    /// With a text, a fresh agent does the step again with your answer.
    public static let planStepAnswerHint = String(localized: "plan_step_answer_hint")

    /// Your answer for its next agent
    public static let planStepAnswerPlaceholder = String(localized: "plan_step_answer_placeholder")

    /// Approve
    public static let planStepApproveContract = String(localized: "plan_step_approve_contract")

    /// Approve this contract?
    public static let planStepApproveQuestion = String(localized: "plan_step_approve_question")

    /// Brief
    public static let planStepBrief = String(localized: "plan_step_brief")

    /// Answer
    public static let planStepCardAnswer = String(localized: "plan_step_card_answer")

    /// Review contract
    public static let planStepCardContract = String(localized: "plan_step_card_contract")

    /// Review
    public static let planStepCardReview = String(localized: "plan_step_card_review")

    /// Approving it freezes it, and what is left of the step is done and judged against it.
    public static let planStepChangedContractHint = String(localized: "plan_step_changed_contract_hint")

    /// A fresh agent writes the contract again with what you write.
    public static let planStepChangesHint = String(localized: "plan_step_changes_hint")

    /// Contract
    public static let planStepContract = String(localized: "plan_step_contract")

    /// The contract comes when its agent closes the step.
    public static let planStepContractLater = String(localized: "plan_step_contract_later")

    /// What must change in the contract
    public static let planStepContractPlaceholder = String(localized: "plan_step_contract_placeholder")

    /// Cost (as the agent tells it)
    public static let planStepCost = String(localized: "plan_step_cost")

    /// {total, plural, one {{met} of {total} criterion} other {{met} of {total} criteria}}
    public static func planStepCriteriaMet(met: Int, total: Int) -> String {
        String(format: String(localized: "plan_step_criteria_met"), met, total)
    }

    /// Checked by: {check}
    public static func planStepCriterionCheck(check: String) -> String {
        String(format: String(localized: "plan_step_criterion_check"), check)
    }

    /// Met
    public static let planStepCriterionMet = String(localized: "plan_step_criterion_met")

    /// Not met
    public static let planStepCriterionNotMet = String(localized: "plan_step_criterion_not_met")

    /// Criterion {number}
    public static func planStepCriterionNumber(number: Int) -> String {
        String(format: String(localized: "plan_step_criterion_number"), number)
    }

    /// Deliver as it is
    public static let planStepDeliverAsIs = String(localized: "plan_step_deliver_as_is")

    /// What it leaves done
    public static let planStepDeliverable = String(localized: "plan_step_deliverable")

    /// Finished {date}
    public static func planStepFinished(date: String) -> String {
        String(format: String(localized: "plan_step_finished"), date)
    }

    /// Go on as it is
    public static let planStepGoOn = String(localized: "plan_step_go_on")

    /// The plan no longer has this step.
    public static let planStepGone = String(localized: "plan_step_gone")

    /// Handoff
    public static let planStepHandoff = String(localized: "plan_step_handoff")

    /// What it decided on its own
    public static let planStepHandoffDeviations = String(localized: "plan_step_handoff_deviations")

    /// What it did
    public static let planStepHandoffDone = String(localized: "plan_step_handoff_done")

    /// Doubts
    public static let planStepHandoffDoubts = String(localized: "plan_step_handoff_doubts")

    /// The handoff comes when its agent closes the step.
    public static let planStepHandoffLater = String(localized: "plan_step_handoff_later")

    /// For the next one
    public static let planStepHandoffNext = String(localized: "plan_step_handoff_next")

    /// The step could not be read
    public static let planStepLoadFailed = String(localized: "plan_step_load_failed")

    /// It only holds other steps: it has no brief of its own.
    public static let planStepNoBrief = String(localized: "plan_step_no_brief")

    /// No findings
    public static let planStepNoFindings = String(localized: "plan_step_no_findings")

    /// This step has not started yet.
    public static let planStepNotStarted = String(localized: "plan_step_not_started")

    /// This step ended without leaving it.
    public static let planStepNothingLeft = String(localized: "plan_step_nothing_left")

    /// The whole plan is paused, not only this step: it goes on where it left off when you resume the plan with “{resume}”.
    public static func planStepOnHold(resume: String) -> String {
        String(format: String(localized: "plan_step_on_hold"), resume)
    }

    /// Show the step
    public static let planStepOpen = String(localized: "plan_step_open")

    /// Planned: {what}
    public static func planStepPlanned(what: String) -> String {
        String(format: String(localized: "plan_step_planned"), what)
    }

    /// Copy in use. Starts automatically
    public static let planStepReadyBusy = String(localized: "plan_step_ready_busy")

    /// Agent needs sign-in
    public static let planStepReadyCredentials = String(localized: "plan_step_ready_credentials")

    /// Waiting for disk space. Starts automatically
    public static let planStepReadyDisk = String(localized: "plan_step_ready_disk")

    /// The computer is under heavy load. Starts automatically
    public static let planStepReadyLoad = String(localized: "plan_step_ready_load")

    /// Agent offline. Starts automatically
    public static let planStepReadyNetwork = String(localized: "plan_step_ready_network")

    /// Preparing copy. Starts automatically
    public static let planStepReadyPreparing = String(localized: "plan_step_ready_preparing")

    /// Project agent limit. Starts automatically
    public static let planStepReadyProject = String(localized: "plan_step_ready_project")

    /// Agent out of quota. Starts automatically
    public static let planStepReadyQuota = String(localized: "plan_step_ready_quota")

    /// Service unavailable. Starts automatically
    public static let planStepReadyService = String(localized: "plan_step_ready_service")

    /// Overall agent limit. Starts automatically
    public static let planStepReadyTotal = String(localized: "plan_step_ready_total")

    /// Agent unavailable
    public static let planStepReadyUnavailable = String(localized: "plan_step_ready_unavailable")

    /// Its agent was cut off and launched again once
    public static let planStepRelaunched = String(localized: "plan_step_relaunched")

    /// Request changes
    public static let planStepRequestChanges = String(localized: "plan_step_request_changes")

    /// Try again
    public static let planStepRetry = String(localized: "plan_step_retry")

    /// Try again without answering
    public static let planStepRetryUnanswered = String(localized: "plan_step_retry_unanswered")

    /// Round {round}
    public static func planStepRound(round: Int) -> String {
        String(format: String(localized: "plan_step_round"), round)
    }

    /// Send changes
    public static let planStepSendChanges = String(localized: "plan_step_send_changes")

    /// Skip the step
    public static let planStepSkip = String(localized: "plan_step_skip")

    /// The plan goes on without it. The steps it holds are skipped with it: their agents are stopped, what they committed stays on its branch and what they left uncommitted is set aside.
    public static let planStepSkipMessage = String(localized: "plan_step_skip_message")

    /// Skip step #{number}?
    public static func planStepSkipTitle(number: Int) -> String {
        String(format: String(localized: "plan_step_skip_title"), number)
    }

    /// Skipped {date}
    public static func planStepSkippedAt(date: String) -> String {
        String(format: String(localized: "plan_step_skipped_at"), date)
    }

    /// Known once its agent closes the step.
    public static let planStepSpendLater = String(localized: "plan_step_spend_later")

    /// Started {date}
    public static func planStepStarted(date: String) -> String {
        String(format: String(localized: "plan_step_started"), date)
    }

    /// Done
    public static let planStepStatusDone = String(localized: "plan_step_status_done")

    /// Pending
    public static let planStepStatusPending = String(localized: "plan_step_status_pending")

    /// Ready; waits for a free agent
    public static let planStepStatusReady = String(localized: "plan_step_status_ready")

    /// Working
    public static let planStepStatusRunning = String(localized: "plan_step_status_running")

    /// Skipped
    public static let planStepStatusSkipped = String(localized: "plan_step_status_skipped")

    /// Stopped
    public static let planStepStatusStopped = String(localized: "plan_step_status_stopped")

    /// Its agent cannot be run
    public static let planStepStopAgent = String(localized: "plan_step_stop_agent")

    /// Waiting for approval
    public static let planStepStopApproval = String(localized: "plan_step_stop_approval")

    /// Its agent says it cannot be done
    public static let planStepStopCannot = String(localized: "plan_step_stop_cannot")

    /// A checkpoint to accept
    public static let planStepStopCheckpoint = String(localized: "plan_step_stop_checkpoint")

    /// A contract to approve
    public static let planStepStopContract = String(localized: "plan_step_stop_contract")

    /// Its agent was cut off twice
    public static let planStepStopCutOff = String(localized: "plan_step_stop_cut_off")

    /// Git failed in its working copy
    public static let planStepStopGit = String(localized: "plan_step_stop_git")

    /// Its agent asked for more steps than the plan allows
    public static let planStepStopGrowth = String(localized: "plan_step_stop_growth")

    /// It changed another step's files
    public static let planStepStopOwnership = String(localized: "plan_step_stop_ownership")

    /// Its agent asks
    public static let planStepStopQuestion = String(localized: "plan_step_stop_question")

    /// A review with blocking findings left
    public static let planStepStopRounds = String(localized: "plan_step_stop_rounds")

    /// Accept as it is
    public static let planStepTakeAsIs = String(localized: "plan_step_take_as_is")

    /// What it spent
    public static let planStepTook = String(localized: "plan_step_took")

    /// Turns
    public static let planStepTurns = String(localized: "plan_step_turns")

    /// Block
    public static let planStepTypeBlock = String(localized: "plan_step_type_block")

    /// Build
    public static let planStepTypeBuild = String(localized: "plan_step_type_build")

    /// Contract
    public static let planStepTypeContract = String(localized: "plan_step_type_contract")

    /// Correction
    public static let planStepTypeFix = String(localized: "plan_step_type_fix")

    /// In parallel
    public static let planStepTypeParallel = String(localized: "plan_step_type_parallel")

    /// Planner
    public static let planStepTypePlanner = String(localized: "plan_step_type_planner")

    /// Review
    public static let planStepTypeReview = String(localized: "plan_step_type_review")

    /// Work
    public static let planStepTypeWork = String(localized: "plan_step_type_work")

    /// Verdict
    public static let planStepVerdict = String(localized: "plan_step_verdict")

    /// The verdict comes when the reviewer closes the step.
    public static let planStepVerdictLater = String(localized: "plan_step_verdict_later")

    /// It judged a contract that was changed since: it covers nothing.
    public static let planStepVerdictOutdated = String(localized: "plan_step_verdict_outdated")

    /// What it judged, against the contract before
    public static let planStepVerdictOutdatedJudged = String(localized: "plan_step_verdict_outdated_judged")

    /// Outdated review
    public static let planStepVerdictOutdatedTitle = String(localized: "plan_step_verdict_outdated_title")

    /// To approve
    public static let planStepWaitsApproval = String(localized: "plan_step_waits_approval")

    /// Waits for Koe
    public static let planStepWaitsKoe = String(localized: "plan_step_waits_koe")

    /// Waits for you
    public static let planStepWaitsPerson = String(localized: "plan_step_waits_person")

    /// Fold all
    public static let planStepsFoldAll = String(localized: "plan_steps_fold_all")

    /// {blocks, plural, one {{steps} in {blocks} block} other {{steps} in {blocks} blocks}}
    public static func planStepsInBlocks(steps: Int, blocks: Int) -> String {
        String(format: String(localized: "plan_steps_in_blocks"), steps, blocks)
    }

    /// {done} of {total} steps finished
    public static func planStepsProgress(done: Int, total: Int) -> String {
        String(format: String(localized: "plan_steps_progress"), done, total)
    }

    /// {total, plural, one {{done} of {total} step} other {{done} of {total} steps}}
    public static func planStepsSettled(done: Int, total: Int) -> String {
        String(format: String(localized: "plan_steps_settled"), done, total)
    }

    /// Steps
    public static let planStepsTitle = String(localized: "plan_steps_title")

    /// Unfold all
    public static let planStepsUnfoldAll = String(localized: "plan_steps_unfold_all")

    /// for {duration}
    public static func planTimeGoing(duration: String) -> String {
        String(format: String(localized: "plan_time_going"), duration)
    }

    /// {duration} ago
    public static func planTimeWaiting(duration: String) -> String {
        String(format: String(localized: "plan_time_waiting"), duration)
    }

    /// Integrating it brings the branch {branch} into yours.
    public static func planToIntegrateDetail(branch: String) -> String {
        String(format: String(localized: "plan_to_integrate_detail"), branch)
    }

    /// Done and reviewed: it's yours to integrate
    public static let planToIntegrateTitle = String(localized: "plan_to_integrate_title")

    /// Done: it's yours to integrate
    public static let planToIntegrateUnreviewedTitle = String(localized: "plan_to_integrate_unreviewed_title")

    /// Tokens
    public static let planTokens = String(localized: "plan_tokens")

    /// {count} cache read
    public static func planTokensCacheRead(count: String) -> String {
        String(format: String(localized: "plan_tokens_cache_read"), count)
    }

    /// {count} cache write
    public static func planTokensCacheWrite(count: String) -> String {
        String(format: String(localized: "plan_tokens_cache_write"), count)
    }

    /// Tokens as each agent splits them. A count no agent gave is not shown
    public static let planTokensHelp = String(localized: "plan_tokens_help")

    /// {count} in
    public static func planTokensInput(count: String) -> String {
        String(format: String(localized: "plan_tokens_input"), count)
    }

    /// {count} out
    public static func planTokensOutput(count: String) -> String {
        String(format: String(localized: "plan_tokens_output"), count)
    }

    /// as {told} of {agents} agents told
    public static func planTokensToldBy(told: Int, agents: Int) -> String {
        String(format: String(localized: "plan_tokens_told_by"), told, agents)
    }

    /// Tokens not told
    public static let planTokensUntold = String(localized: "plan_tokens_untold")

    /// Equivalent API cost as reported by Claude Code; not charged separately on a subscription
    public static let planTotalCostHelp = String(localized: "plan_total_cost_help")

    /// Time since the plan was launched
    public static let planTotalElapsedHelp = String(localized: "plan_total_elapsed_help")

    /// Unreviewed
    public static let planUnreviewed = String(localized: "plan_unreviewed")

    /// A step changed files that no review covers
    public static let planUnreviewedHelp = String(localized: "plan_unreviewed_help")

    /// No review covers what these steps changed:
    public static let planUnreviewedSteps = String(localized: "plan_unreviewed_steps")

    /// waiting for {duration}
    public static func planWaitingSince(duration: String) -> String {
        String(format: String(localized: "plan_waiting_since"), duration)
    }

    /// {count, plural, one {{count} waits for you} other {{count} wait for you}}
    public static func planWaitsPersonCount(count: Int) -> String {
        String(format: String(localized: "plan_waits_person_count"), count)
    }

    /// {count} working
    public static func planWorkingCount(count: Int) -> String {
        String(format: String(localized: "plan_working_count"), count)
    }

    /// The plan's own
    public static let planWorktreeOwn = String(localized: "plan_worktree_own")

    /// {count}: the plan's own and one for each parallel block
    public static func planWorktreesLanes(count: Int) -> String {
        String(format: String(localized: "plan_worktrees_lanes"), count)
    }

    /// {count}: one per repository
    public static func planWorktreesRepositories(count: Int) -> String {
        String(format: String(localized: "plan_worktrees_repositories"), count)
    }

    /// {count}: one per repository and one for each parallel block
    public static func planWorktreesRepositoriesLanes(count: Int) -> String {
        String(format: String(localized: "plan_worktrees_repositories_lanes"), count)
    }

    // MARK: - processes

    /// Process actions
    public static let processActions = String(localized: "process_actions")

    /// Add process
    public static let processAdd = String(localized: "process_add")

    /// npm run dev
    public static let processCommandPlaceholder = String(localized: "process_command_placeholder")

    /// Delete the process “{name}”? It will be stopped if it is running.
    public static func processDeleteConfirm(name: String) -> String {
        String(format: String(localized: "process_delete_confirm"), name)
    }

    /// Edit process
    public static let processEdit = String(localized: "process_edit")

    /// Type the command to run.
    public static let processErrorCommandRequired = String(localized: "process_error_command_required")

    /// The folder {path} does not exist.
    public static func processErrorFolderMissing(path: String) -> String {
        String(format: String(localized: "process_error_folder_missing"), path)
    }

    /// Could not launch “{command}”.
    public static func processErrorLaunch(command: String) -> String {
        String(format: String(localized: "process_error_launch"), command)
    }

    /// Give the process a name.
    public static let processErrorNameRequired = String(localized: "process_error_name_required")

    /// There is already a process called “{name}” in this project.
    public static func processErrorNameTaken(name: String) -> String {
        String(format: String(localized: "process_error_name_taken"), name)
    }

    /// The project has no root folder: use an absolute folder.
    public static let processErrorNoRoot = String(localized: "process_error_no_root")

    /// Command
    public static let processFieldCommand = String(localized: "process_field_command")

    /// Folder
    public static let processFieldFolder = String(localized: "process_field_folder")

    /// Name
    public static let processFieldName = String(localized: "process_field_name")

    /// URL
    public static let processFieldUrl = String(localized: "process_field_url")

    /// Relative to the project root (optional)
    public static let processFolderPlaceholder = String(localized: "process_folder_placeholder")

    /// Web
    public static let processNamePlaceholder = String(localized: "process_name_placeholder")

    /// Open in browser
    public static let processOpenUrl = String(localized: "process_open_url")

    /// Open in the web view
    public static let processOpenWebview = String(localized: "process_open_webview")

    /// Restart
    public static let processRestart = String(localized: "process_restart")

    /// Start
    public static let processStart = String(localized: "process_start")

    /// Failed (exit {code})
    public static func processStateFailed(code: Int) -> String {
        String(format: String(localized: "process_state_failed"), code)
    }

    /// Finished
    public static let processStateFinished = String(localized: "process_state_finished")

    /// Not started
    public static let processStateIdle = String(localized: "process_state_idle")

    /// Running
    public static let processStateRunning = String(localized: "process_state_running")

    /// Stopped
    public static let processStateStopped = String(localized: "process_state_stopped")

    /// Stopping…
    public static let processStateStopping = String(localized: "process_state_stopping")

    /// Stop
    public static let processStop = String(localized: "process_stop")

    /// http://localhost:4200 (optional)
    public static let processUrlPlaceholder = String(localized: "process_url_placeholder")

    /// Close the processes panel
    public static let processesClose = String(localized: "processes_close")

    /// This project has no processes yet: its long-running commands, like a dev server or a watcher. Ask the agent, e.g. “define a process to run the website”, or add one here.
    public static let processesEmpty = String(localized: "processes_empty")

    /// Couldn't load the processes.
    public static let processesLoadFailed = String(localized: "processes_load_failed")

    /// Loading the processes…
    public static let processesLoading = String(localized: "processes_loading")

    /// Resize the processes panel
    public static let processesResize = String(localized: "processes_resize")

    /// {count, plural, one {{count} process running} other {{count} processes running}}
    public static func processesRunning(count: Int) -> String {
        String(format: String(localized: "processes_running"), count)
    }

    /// Pick a process to see its output.
    public static let processesSelectHint = String(localized: "processes_select_hint")

    /// Some failed
    public static let processesSomeFailed = String(localized: "processes_some_failed")

    /// The shell closed
    public static let shellClosed = String(localized: "shell_closed")

    /// Open a new shell
    public static let shellOpenNew = String(localized: "shell_open_new")

    /// Page address
    public static let webAddress = String(localized: "web_address")

    /// Annotate the page
    public static let webAnnotate = String(localized: "web_annotate")

    /// Back
    public static let webBack = String(localized: "web_back")

    /// Close the page
    public static let webClose = String(localized: "web_close")

    /// Forward
    public static let webForward = String(localized: "web_forward")

    /// Previous page
    public static let webGoBack = String(localized: "web_go_back")

    /// Next page
    public static let webGoForward = String(localized: "web_go_forward")

    /// Enter an address that starts with http:// or https://
    public static let webInvalidAddress = String(localized: "web_invalid_address")

    /// This session has no page open. When its agent opens one, it shows here.
    public static let webNoPage = String(localized: "web_no_page")

    /// Open in the browser
    public static let webOpenInBrowser = String(localized: "web_open_in_browser")

    /// This device isn't connected to the engine now, so pages from its computer can't load. Reload the page when it's connected again.
    public static let webPreviewEngineOfflineMessage = String(localized: "web_preview_engine_offline_message")

    /// Engine not connected
    public static let webPreviewEngineOfflineTitle = String(localized: "web_preview_engine_offline_title")

    /// Pages served over https on the engine's computer can't be shown on this device. Open the server's http address instead.
    public static let webPreviewHttpsLoopbackMessage = String(localized: "web_preview_https_loopback_message")

    /// HTTPS pages can't be shown
    public static let webPreviewHttpsLoopbackTitle = String(localized: "web_preview_https_loopback_title")

    /// The page comes from the engine's computer.
    public static let webPreviewOpeningMessage = String(localized: "web_preview_opening_message")

    /// Opening {page}
    public static func webPreviewOpeningTitle(page: String) -> String {
        String(format: String(localized: "web_preview_opening_title"), page)
    }

    /// Port {port} is in use on this device by another app.
    public static func webPreviewPortBusyMessage(port: String) -> String {
        String(format: String(localized: "web_preview_port_busy_message"), port)
    }

    /// Port in use
    public static let webPreviewPortBusyTitle = String(localized: "web_preview_port_busy_title")

    /// The engine doesn't serve port {port} to this device: no server of yours is listening on it, or it's a port the engine never serves (below 1024, its own or another user's). Start the server and reload the page.
    public static func webPreviewPortNotServedMessage(port: String) -> String {
        String(format: String(localized: "web_preview_port_not_served_message"), port)
    }

    /// Port not served
    public static let webPreviewPortNotServedTitle = String(localized: "web_preview_port_not_served_title")

    /// The page opened more connections to the engine's computer than it allows at once. Reload it in a moment.
    public static let webPreviewTooManyConnectionsMessage = String(localized: "web_preview_too_many_connections_message")

    /// Too many connections
    public static let webPreviewTooManyConnectionsTitle = String(localized: "web_preview_too_many_connections_title")

    /// This device can't show pages from the engine's computer.
    public static let webPreviewUnavailableMessage = String(localized: "web_preview_unavailable_message")

    /// Not available on this device
    public static let webPreviewUnavailableTitle = String(localized: "web_preview_unavailable_title")

    /// This engine can't show pages from its localhost on this device. Update it to the latest version of KoeCode.
    public static let webPreviewUpdateEngineMessage = String(localized: "web_preview_update_engine_message")

    /// Update the engine
    public static let webPreviewUpdateEngineTitle = String(localized: "web_preview_update_engine_title")

    /// This device's WebView can't show pages from the engine's computer. Update Android System WebView.
    public static let webPreviewUpdateWebviewMessage = String(localized: "web_preview_update_webview_message")

    /// Waiting for the connection to the engine. The page opens as soon as it connects.
    public static let webPreviewWaitingForEngineMessage = String(localized: "web_preview_waiting_for_engine_message")

    /// Reload
    public static let webReload = String(localized: "web_reload")

    /// Stop loading
    public static let webStop = String(localized: "web_stop")

    /// Page navigation
    public static let webToolbar = String(localized: "web_toolbar")

    /// The page failed to load
    public static let webviewLoadFailed = String(localized: "webview_load_failed")

    // MARK: - sessions

    /// Agent
    public static let agent = String(localized: "agent")

    /// This agent can’t run unattended in plans.
    public static let agentCannotRunPlans = String(localized: "agent_cannot_run_plans")

    /// {agent} ({state})
    public static func agentChoiceWithState(agent: String, state: String) -> String {
        String(format: String(localized: "agent_choice_with_state"), agent, state)
    }

    /// That agent is no longer on this engine.
    public static let agentGone = String(localized: "agent_gone")

    /// It is the default agent; choose another one first.
    public static let agentIsDefaultReason = String(localized: "agent_is_default_reason")

    /// Last error
    public static let agentLastError = String(localized: "agent_last_error")

    /// Known limitations
    public static let agentLimitations = String(localized: "agent_limitations")

    /// This agent cannot run plans.
    public static let agentLockNoPlans = String(localized: "agent_lock_no_plans")

    /// Added by you
    public static let agentMarkAddedByYou = String(localized: "agent_mark_added_by_you")

    /// Preview
    public static let agentMarkPreview = String(localized: "agent_mark_preview")

    /// Edits run without asking; commands ask.
    public static let agentModeAcceptEditsDetail = String(localized: "agent_mode_accept_edits_detail")

    /// Auto
    public static let agentModeAuto = String(localized: "agent_mode_auto")

    /// The agent decides what runs without asking, with its own safety checks.
    public static let agentModeAutoDetail = String(localized: "agent_mode_auto_detail")

    /// Full access
    public static let agentModeBypass = String(localized: "agent_mode_bypass")

    /// Nothing asks. Use with care.
    public static let agentModeBypassDetail = String(localized: "agent_mode_bypass_detail")

    /// Ask
    public static let agentModeDefault = String(localized: "agent_mode_default")

    /// Asks before edits and commands.
    public static let agentModeDefaultDetail = String(localized: "agent_mode_default_detail")

    /// Read only
    public static let agentModePlan = String(localized: "agent_mode_plan")

    /// Reads and plans, but changes nothing.
    public static let agentModePlanDetail = String(localized: "agent_mode_plan_detail")

    /// Default
    public static let agentModelAgentsDefault = String(localized: "agent_model_agents_default")

    /// No agent can run on this engine.
    public static let agentNoneAvailable = String(localized: "agent_none_available")

    /// Install {agent} on the engine's computer to use it.
    public static func agentNotInstalledHint(agent: String) -> String {
        String(format: String(localized: "agent_not_installed_hint"), agent)
    }

    /// {agent} is not installed on the engine's computer. Install it there to create sessions with it.
    public static func agentNotInstalledNote(agent: String) -> String {
        String(format: String(localized: "agent_not_installed_note"), agent)
    }

    /// Remove {agent}?
    public static func agentRemoveConfirm(agent: String) -> String {
        String(format: String(localized: "agent_remove_confirm"), agent)
    }

    /// The change was not saved: {reason}
    public static func agentSettingsWriteFailed(reason: String) -> String {
        String(format: String(localized: "agent_settings_write_failed"), reason)
    }

    /// Show in New session
    public static let agentShowInNewSession = String(localized: "agent_show_in_new_session")

    /// Sign in to {agent} with its own command on the engine's computer.
    public static func agentSignInHint(agent: String) -> String {
        String(format: String(localized: "agent_sign_in_hint"), agent)
    }

    /// {agent} is not signed in. Sign in with its own command on the engine's computer, then choose it again.
    public static func agentSignedOutNote(agent: String) -> String {
        String(format: String(localized: "agent_signed_out_note"), agent)
    }

    /// Not installed
    public static let agentStateNotInstalled = String(localized: "agent_state_not_installed")

    /// Not signed in
    public static let agentStateSignedOut = String(localized: "agent_state_signed_out")

    /// Unavailable
    public static let agentStateUnavailable = String(localized: "agent_state_unavailable")

    /// Agent Terminal
    public static let agentTerminal = String(localized: "agent_terminal")

    /// The agent's terminal closed
    public static let agentTerminalClosed = String(localized: "agent_terminal_closed")

    /// This agent has no terminal
    public static let agentTerminalUnavailable = String(localized: "agent_terminal_unavailable")

    /// {agent} cannot run on the engine now.
    public static func agentUnavailableNote(agent: String) -> String {
        String(format: String(localized: "agent_unavailable_note"), agent)
    }

    /// Use in plans
    public static let agentUseInPlans = String(localized: "agent_use_in_plans")

    /// Command
    public static let agentUserCommand = String(localized: "agent_user_command")

    /// {agent} — {status}
    public static func agentWithStatus(agent: String, status: String) -> String {
        String(format: String(localized: "agent_with_status"), agent, status)
    }

    /// Add agent
    public static let agentsAddAgent = String(localized: "agents_add_agent")

    /// Command
    public static let agentsAddAgentCommand = String(localized: "agents_add_agent_command")

    /// Add
    public static let agentsAddAgentConfirm = String(localized: "agents_add_agent_confirm")

    /// Name
    public static let agentsAddAgentName = String(localized: "agents_add_agent_name")

    /// The command that starts it in ACP mode, such as “qwen --acp”.
    public static let agentsAddCommandHint = String(localized: "agents_add_command_hint")

    /// qwen --acp
    public static let agentsAddCommandPlaceholder = String(localized: "agents_add_command_placeholder")

    /// Add agent on {engine}
    public static func agentsAddInEngine(engine: String) -> String {
        String(format: String(localized: "agents_add_in_engine"), engine)
    }

    /// For an agent missing from the list. It must be installed and support ACP.
    public static let agentsAddIntro = String(localized: "agents_add_intro")

    /// Qwen Code
    public static let agentsAddNamePlaceholder = String(localized: "agents_add_name_placeholder")

    /// This connection cannot add agents to this engine.
    public static let agentsAddUnavailable = String(localized: "agents_add_unavailable")

    /// It’s on the list and ready for new sessions.
    public static let agentsAddedHint = String(localized: "agents_added_hint")

    /// Find agents
    public static let agentsCheckAgain = String(localized: "agents_check_again")

    /// Couldn’t add agent
    public static let agentsCheckFailed = String(localized: "agents_check_failed")

    /// Added {agent}
    public static func agentsCheckSuccess(agent: String) -> String {
        String(format: String(localized: "agents_check_success"), agent)
    }

    /// Checking that it works…
    public static let agentsCheckingCommand = String(localized: "agents_checking_command")

    /// Co-authorship
    public static let agentsCoAuthorship = String(localized: "agents_co_authorship")

    /// On commits and pull requests. Applies to all agents.
    public static let agentsCoAuthorshipFooter = String(localized: "agents_co_authorship_footer")

    /// Credit the agent as co-author
    public static let agentsCoAuthorshipToggle = String(localized: "agents_co_authorship_toggle")

    /// Agent for plans
    public static let agentsDefaultPlanAgent = String(localized: "agents_default_plan_agent")

    /// Agent for new sessions
    public static let agentsDefaultSessionAgent = String(localized: "agents_default_session_agent")

    /// Default model
    public static let agentsDefaultSummary = String(localized: "agents_default_summary")

    /// Defaults
    public static let agentsDefaultsSection = String(localized: "agents_defaults_section")

    /// No other agent is installed on this engine.
    public static let agentsDetectedNone = String(localized: "agents_detected_none")

    /// Effort
    public static let agentsEffort = String(localized: "agents_effort")

    /// {level} effort
    public static func agentsEffortSummary(level: String) -> String {
        String(format: String(localized: "agents_effort_summary"), level)
    }

    /// Engine
    public static let agentsEngine = String(localized: "agents_engine")

    /// Hidden in New Session
    public static let agentsHiddenSummary = String(localized: "agents_hidden_summary")

    /// Agents on {engine}
    public static func agentsInEngine(engine: String) -> String {
        String(format: String(localized: "agents_in_engine"), engine)
    }

    /// The agent Koe uses. Only compatible agents appear.
    public static let agentsKoeHint = String(localized: "agents_koe_hint")

    /// The engine's agents could not be read.
    public static let agentsLoadFailed = String(localized: "agents_load_failed")

    /// Loading the agents…
    public static let agentsLoading = String(localized: "agents_loading")

    /// this computer
    public static let agentsLocalContext = String(localized: "agents_local_context")

    /// Model
    public static let agentsModelLabel = String(localized: "agents_model_label")

    /// Pair an engine to see its agents.
    public static let agentsNoEngine = String(localized: "agents_no_engine")

    /// No agent is available on this engine. Install one on the engine's computer, then press «Verify again».
    public static let agentsNoneAvailable = String(localized: "agents_none_available")

    /// No new agents
    public static let agentsNoneNew = String(localized: "agents_none_new")

    /// {agent} (not available)
    public static func agentsNotOffered(agent: String) -> String {
        String(format: String(localized: "agents_not_offered"), agent)
    }

    /// The engine is not connected: this is what it said last, and nothing can be changed until it comes back.
    public static let agentsOffline = String(localized: "agents_offline")

    /// Other agents
    public static let agentsOtherAgents = String(localized: "agents_other_agents")

    /// Permissions
    public static let agentsPermissionsLabel = String(localized: "agents_permissions_label")

    /// Agent of plans
    public static let agentsPlanAgent = String(localized: "agents_plan_agent")

    /// For steps without an agent of their own.
    public static let agentsPlanHint = String(localized: "agents_plan_hint")

    /// Excluded from plans
    public static let agentsPlansSummary = String(localized: "agents_plans_summary")

    /// This connection cannot change the agents' settings of this engine.
    public static let agentsReadOnly = String(localized: "agents_read_only")

    /// Remove agent…
    public static let agentsRemoveAction = String(localized: "agents_remove_action")

    /// Remove
    public static let agentsRemoveButton = String(localized: "agents_remove_button")

    /// Saved sessions using this agent will no longer start. The program stays installed.
    public static let agentsRemoveDetail = String(localized: "agents_remove_detail")

    /// This connection cannot remove agents from this engine right now.
    public static let agentsRemoveUnavailable = String(localized: "agents_remove_unavailable")

    /// Searching…
    public static let agentsSearchingNow = String(localized: "agents_searching_now")

    /// Agent of new sessions
    public static let agentsSessionAgent = String(localized: "agents_session_agent")

    /// Selected when you create a session.
    public static let agentsSessionHint = String(localized: "agents_session_hint")

    /// Agents
    public static let agentsSettingsTitle = String(localized: "agents_settings_title")

    /// Asks for permission
    public static let attentionPermission = String(localized: "attention_permission")

    /// Has a question
    public static let attentionQuestion = String(localized: "attention_question")

    /// Replied
    public static let attentionReplied = String(localized: "attention_replied")

    /// Waiting for you
    public static let attentionWaiting = String(localized: "attention_waiting")

    /// agent dialog
    public static let blockReasonAgentDialog = String(localized: "block_reason_agent_dialog")

    /// the agent exited
    public static let blockReasonAgentExited = String(localized: "block_reason_agent_exited")

    /// auto mode denied an action
    public static let blockReasonAutoModeDenied = String(localized: "block_reason_auto_mode_denied")

    /// sign-in required
    public static let blockReasonCredentials = String(localized: "block_reason_credentials")

    /// message not delivered
    public static let blockReasonMessageNotDelivered = String(localized: "block_reason_message_not_delivered")

    /// No connection to the agent’s service
    public static let blockReasonNetwork = String(localized: "block_reason_network")

    /// its plan needs something
    public static let blockReasonPlanNeedsAttention = String(localized: "block_reason_plan_needs_attention")

    /// service down
    public static let blockReasonService = String(localized: "block_reason_service")

    /// startup dialog
    public static let blockReasonStartupDialog = String(localized: "block_reason_startup_dialog")

    /// out of credits or usage limit
    public static let blockReasonUsageLimit = String(localized: "block_reason_usage_limit")

    /// Claude Code
    public static let claudeCode = String(localized: "claude_code")

    /// Close
    public static let close = String(localized: "close")

    /// Close session
    public static let closeSession = String(localized: "close_session")

    /// The agent is currently working. Are you sure you want to close this session?
    public static let closeSessionProcessingConfirm = String(localized: "close_session_processing_confirm")

    /// Close terminal
    public static let closeTerminal = String(localized: "close_terminal")

    /// This will close the terminal and terminate any running processes.
    public static let closeTerminalConfirm = String(localized: "close_terminal_confirm")

    /// Compacting context...
    public static let compactingContext = String(localized: "compacting_context")

    /// Compacting session.
    public static let compactingSession = String(localized: "compacting_session")

    /// This engine has no agent ready to run.
    public static let createSessionAgentNone = String(localized: "create_session_agent_none")

    /// Loading the engine's agents…
    public static let createSessionAgentsLoading = String(localized: "create_session_agents_loading")

    /// The folder's absolute path on the engine's machine.
    public static let createSessionFolderNote = String(localized: "create_session_folder_note")

    /// Optional: the folder's name by default
    public static let createSessionNameHint = String(localized: "create_session_name_hint")

    /// Delete session
    public static let deleteSession = String(localized: "delete_session")

    /// Remove ''{name}' from KoeCode? Its folder and its conversations are kept: you can pick them up with /resume from another session of the same folder.
    public static func deleteSessionConfirmNamed(name: String) -> String {
        String(format: String(localized: "delete_session_confirm_named"), name)
    }

    /// {first} · {second}
    public static func dotJoined(first: String, second: String) -> String {
        String(format: String(localized: "dot_joined"), first, second)
    }

    /// Duplicate session
    public static let duplicateSession = String(localized: "duplicate_session")

    /// High
    public static let effortHigh = String(localized: "effort_high")

    /// Low
    public static let effortLow = String(localized: "effort_low")

    /// Max
    public static let effortMax = String(localized: "effort_max")

    /// Medium
    public static let effortMedium = String(localized: "effort_medium")

    /// Extra high
    public static let effortXhigh = String(localized: "effort_xhigh")

    /// Hide details
    public static let hideDetails = String(localized: "hide_details")

    /// Inactive
    public static let inactive = String(localized: "inactive")

    /// Question {number} of {count}
    public static func inboxAnswerQuestionProgress(number: Int, count: Int) -> String {
        String(format: String(localized: "inbox_answer_question_progress"), number, count)
    }

    /// Recommended
    public static let inboxAnswerRecommended = String(localized: "inbox_answer_recommended")

    /// Initializing voice recognition...
    public static let initializingVoiceRecognition = String(localized: "initializing_voice_recognition")

    /// Default
    public static let modelDefault = String(localized: "model_default")

    /// Default ({model})
    public static func modelDefaultNamed(model: String) -> String {
        String(format: String(localized: "model_default_named"), model)
    }

    /// Error loading voice models
    public static let modelLoadError = String(localized: "model_load_error")

    /// Other versions…
    public static let modelOtherVersions = String(localized: "model_other_versions")

    /// New project
    public static let newProject = String(localized: "new_project")

    /// Continue
    public static let newProjectContinue = String(localized: "new_project_continue")

    /// New project…
    public static let newProjectEllipsis = String(localized: "new_project_ellipsis")

    /// Root folder
    public static let newProjectFolder = String(localized: "new_project_folder")

    /// This folder is already the root of “{project}”.
    public static func newProjectFolderTaken(project: String) -> String {
        String(format: String(localized: "new_project_folder_taken"), project)
    }

    /// You'll come back here to set up its session: the project is created with it.
    public static let newProjectForSessionNote = String(localized: "new_project_for_session_note")

    /// Picture
    public static let newProjectPicture = String(localized: "new_project_picture")

    /// Use {file}
    public static func newProjectUseImage(file: String) -> String {
        String(format: String(localized: "new_project_use_image"), file)
    }

    /// New session
    public static let newSession = String(localized: "new_session")

    /// Creating…
    public static let newSessionCreating = String(localized: "new_session_creating")

    /// Without a connection to the engine there is no project or agent to choose.
    public static let newSessionEngineOffline = String(localized: "new_session_engine_offline")

    /// Without a connection to the engine there is no project or agent to choose. Try again or choose another engine.
    public static let newSessionEngineOfflineOther = String(localized: "new_session_engine_offline_other")

    /// Agent:
    public static let newSessionFieldAgent = String(localized: "new_session_field_agent")

    /// Engine:
    public static let newSessionFieldEngine = String(localized: "new_session_field_engine")

    /// Model:
    public static let newSessionFieldModel = String(localized: "new_session_field_model")

    /// Project:
    public static let newSessionFieldProject = String(localized: "new_session_field_project")

    /// Folder
    public static let newSessionFolder = String(localized: "new_session_folder")

    /// /home/you/project
    public static let newSessionFolderHint = String(localized: "new_session_folder_hint")

    /// This folder isn't in any project. Create one with it, and this session will be its main session.
    public static let newSessionFolderNoProject = String(localized: "new_session_folder_no_project")

    /// Choose a folder inside “{folder}”.
    public static func newSessionFolderOutside(folder: String) -> String {
        String(format: String(localized: "new_session_folder_outside"), folder)
    }

    /// In the new project “{project}”, created with this session
    public static func newSessionInNewProject(project: String) -> String {
        String(format: String(localized: "new_session_in_new_project"), project)
    }

    /// In the project “{project}”
    public static func newSessionInProject(project: String) -> String {
        String(format: String(localized: "new_session_in_project"), project)
    }

    /// The engine does not accept that folder. Write the absolute path of a folder on its machine.
    public static let newSessionInvalidFolder = String(localized: "new_session_invalid_folder")

    /// More agents…
    public static let newSessionMoreAgents = String(localized: "new_session_more_agents")

    /// Name
    public static let newSessionName = String(localized: "new_session_name")

    /// Optional
    public static let newSessionNameOptional = String(localized: "new_session_name_optional")

    /// No connected engine can create sessions.
    public static let newSessionNoEngine = String(localized: "new_session_no_engine")

    /// No folder chosen
    public static let newSessionNoFolder = String(localized: "new_session_no_folder")

    /// This folder isn't in any project of this engine.
    public static let newSessionNoProject = String(localized: "new_session_no_project")

    /// This engine has no projects yet. Create one to start.
    public static let newSessionNoProjects = String(localized: "new_session_no_projects")

    /// The name is optional. The session will work in the project's root folder.
    public static let newSessionNote = String(localized: "new_session_note")

    /// Other folder…
    public static let newSessionOtherFolder = String(localized: "new_session_other_folder")

    /// The session works in the project's folder on that engine's machine.
    public static let newSessionRemoteFolderNote = String(localized: "new_session_remote_folder_note")

    /// Next
    public static let next = String(localized: "next")

    /// Next Session
    public static let nextSession = String(localized: "next_session")

    /// Next Thing Waiting for You
    public static let nextSessionNeedingYou = String(localized: "next_session_needing_you")

    /// No active sessions
    public static let noActiveSessions = String(localized: "no_active_sessions")

    /// No projects
    public static let noProjects = String(localized: "no_projects")

    /// No session
    public static let noSession = String(localized: "no_session")

    /// No session selected
    public static let noSessionSelected = String(localized: "no_session_selected")

    /// Choose a session in the sidebar, or create a new one.
    public static let noSessionSelectedFooter = String(localized: "no_session_selected_footer")

    /// No sessions
    public static let noSessions = String(localized: "no_sessions")

    /// Open inactive session
    public static let openInactiveSession = String(localized: "open_inactive_session")

    /// Open sessions in
    public static let openSessionsIn = String(localized: "open_sessions_in")

    /// Chat
    public static let openSessionsInChat = String(localized: "open_sessions_in_chat")

    /// Only on this computer. You can switch views at any time in each session.
    public static let openSessionsInComputerDescription = String(localized: "open_sessions_in_computer_description")

    /// Only on this device. You can switch views at any time in each session.
    public static let openSessionsInDeviceDescription = String(localized: "open_sessions_in_device_description")

    /// Terminal
    public static let openSessionsInTerminal = String(localized: "open_sessions_in_terminal")

    /// Choose a session
    public static let paneNoSession = String(localized: "pane_no_session")

    /// It opens here, next to the list.
    public static let paneNoSessionDetail = String(localized: "pane_no_session_detail")

    /// Panel closed: {tab}
    public static func panelAnnounceClosed(tab: String) -> String {
        String(format: String(localized: "panel_announce_closed"), tab)
    }

    /// Moved to another panel: {tab}
    public static func panelAnnounceMoved(tab: String) -> String {
        String(format: String(localized: "panel_announce_moved"), tab)
    }

    /// New panel: {tab}
    public static func panelAnnounceSplit(tab: String) -> String {
        String(format: String(localized: "panel_announce_split"), tab)
    }

    /// Divider between {before} and {after}
    public static func panelDividerLabel(before: String, after: String) -> String {
        String(format: String(localized: "panel_divider_label"), before, after)
    }

    /// {percent}%
    public static func panelDividerValue(percent: Int) -> String {
        String(format: String(localized: "panel_divider_value"), percent)
    }

    /// the session's panels
    public static let panelDropTarget = String(localized: "panel_drop_target")

    /// Panel below
    public static let panelFocusDown = String(localized: "panel_focus_down")

    /// Panel on the left
    public static let panelFocusLeft = String(localized: "panel_focus_left")

    /// Panel on the right
    public static let panelFocusRight = String(localized: "panel_focus_right")

    /// Panel above
    public static let panelFocusUp = String(localized: "panel_focus_up")

    /// Split down
    public static let panelSplitDown = String(localized: "panel_split_down")

    /// Split left
    public static let panelSplitLeft = String(localized: "panel_split_left")

    /// Split right
    public static let panelSplitRight = String(localized: "panel_split_right")

    /// Split up
    public static let panelSplitUp = String(localized: "panel_split_up")

    /// Whole window
    public static let panelWholeWindow = String(localized: "panel_whole_window")

    /// Allowed
    public static let permissionAllowed = String(localized: "permission_allowed")

    /// Always allowed
    public static let permissionAllowedAlways = String(localized: "permission_allowed_always")

    /// Closed
    public static let permissionClosed = String(localized: "permission_closed")

    /// Denied
    public static let permissionDenied = String(localized: "permission_denied")

    /// Accept Edits
    public static let permissionModeAcceptEdits = String(localized: "permission_mode_accept_edits")

    /// Auto-accept file edits, still prompt for shell commands
    public static let permissionModeAcceptEditsDesc = String(localized: "permission_mode_accept_edits_desc")

    /// Auto Mode
    public static let permissionModeAuto = String(localized: "permission_mode_auto")

    /// Claude decides permissions automatically with safety checks
    public static let permissionModeAutoDesc = String(localized: "permission_mode_auto_desc")

    /// Bypass Permissions
    public static let permissionModeBypass = String(localized: "permission_mode_bypass")

    /// Skip all permission prompts (use with caution)
    public static let permissionModeBypassDesc = String(localized: "permission_mode_bypass_desc")

    /// Default
    public static let permissionModeDefault = String(localized: "permission_mode_default")

    /// Standard permission prompts for all operations
    public static let permissionModeDefaultDesc = String(localized: "permission_mode_default_desc")

    /// Waiting for an answer
    public static let permissionPending = String(localized: "permission_pending")

    /// Permission required
    public static let permissionRequired = String(localized: "permission_required")

    /// Permission: {tool}
    public static func permissionTool(tool: String) -> String {
        String(format: String(localized: "permission_tool"), tool)
    }

    /// Files
    public static let pictureFromFiles = String(localized: "picture_from_files")

    /// Photos
    public static let pictureFromPhotos = String(localized: "picture_from_photos")

    /// Previous
    public static let previous = String(localized: "previous")

    /// Previous Session
    public static let previousSession = String(localized: "previous_session")

    /// Processing...
    public static let processing = String(localized: "processing")

    /// Project
    public static let project = String(localized: "project")

    /// Project actions
    public static let projectActions = String(localized: "project_actions")

    /// Project agent
    public static let projectAgent = String(localized: "project_agent")

    /// The one its new sessions will use. You can choose another in each of them.
    public static let projectAgentNote = String(localized: "project_agent_note")

    /// Color
    public static let projectColor = String(localized: "project_color")

    /// Gray
    public static let projectColorGray = String(localized: "project_color_gray")

    /// Green
    public static let projectColorGreen = String(localized: "project_color_green")

    /// Red
    public static let projectColorRed = String(localized: "project_color_red")

    /// Yellow
    public static let projectColorYellow = String(localized: "project_color_yellow")

    /// Project context
    public static let projectContext = String(localized: "project_context")

    /// Changed {when}
    public static func projectContextChanged(when: String) -> String {
        String(format: String(localized: "project_context_changed"), when)
    }

    /// Changed {when} by Koe
    public static func projectContextChangedByKoe(when: String) -> String {
        String(format: String(localized: "project_context_changed_by_koe"), when)
    }

    /// Changed {when} by the orchestrator
    public static func projectContextChangedByOrchestrator(when: String) -> String {
        String(format: String(localized: "project_context_changed_by_orchestrator"), when)
    }

    /// Changed {when} by the session “{session}”
    public static func projectContextChangedBySession(when: String, session: String) -> String {
        String(format: String(localized: "project_context_changed_by_session"), when, session)
    }

    /// Changed {when} by you
    public static func projectContextChangedByUser(when: String) -> String {
        String(format: String(localized: "project_context_changed_by_user"), when)
    }

    /// The context changed while you were editing it. Saving replaces it with your version.
    public static let projectContextChangedWhileEditing = String(localized: "project_context_changed_while_editing")

    /// Discard
    public static let projectContextDiscard = String(localized: "project_context_discard")

    /// Discard your changes?
    public static let projectContextDiscardTitle = String(localized: "project_context_discard_title")

    /// Say what the project is about, who it's for and how its parts fit together: every session reads it when it starts. Markdown works.
    public static let projectContextEmptyMessage = String(localized: "project_context_empty_message")

    /// This project has no context yet
    public static let projectContextEmptyTitle = String(localized: "project_context_empty_title")

    /// It's added to the instructions of every session of this project and of its plan agents when they start. Sessions already running get it once they're closed and opened again.
    public static let projectContextExplanation = String(localized: "project_context_explanation")

    /// Keep editing
    public static let projectContextKeepEditing = String(localized: "project_context_keep_editing")

    /// {count} / {limit} characters
    public static func projectContextLength(count: Int, limit: Int) -> String {
        String(format: String(localized: "project_context_length"), count, limit)
    }

    /// Saved.
    public static let projectContextSaved = String(localized: "project_context_saved")

    /// Saved. One running session keeps the previous context until it's closed and opened again.
    public static let projectContextSavedOneRunning = String(localized: "project_context_saved_one_running")

    /// Saved. {count} running sessions keep the previous context until they're closed and opened again.
    public static func projectContextSavedRunning(count: Int) -> String {
        String(format: String(localized: "project_context_saved_running"), count)
    }

    /// Only the first {limit} characters will be saved
    public static func projectContextTooLong(limit: Int) -> String {
        String(format: String(localized: "project_context_too_long"), limit)
    }

    /// Use the new one
    public static let projectContextUseNew = String(localized: "project_context_use_new")

    /// Write the context
    public static let projectContextWrite = String(localized: "project_context_write")

    /// Could not create the project “{name}”
    public static func projectCreateFailedTitle(name: String) -> String {
        String(format: String(localized: "project_create_failed_title"), name)
    }

    /// Customize
    public static let projectCustomize = String(localized: "project_customize")

    /// {error}. {problem}
    public static func projectDeleteFailed(error: String, problem: String) -> String {
        String(format: String(localized: "project_delete_failed"), error, problem)
    }

    /// Could not delete the project “{name}”
    public static func projectDeleteFailedTitle(name: String) -> String {
        String(format: String(localized: "project_delete_failed_title"), name)
    }

    /// Icon
    public static let projectIcon = String(localized: "project_icon")

    /// Icon…
    public static let projectIconChoose = String(localized: "project_icon_choose")

    /// The engine did not accept the picture: it must be a PNG, JPEG or GIF of at most 8192 pixels.
    public static let projectImageRejected = String(localized: "project_image_rejected")

    /// Could not set the main session of “{name}”
    public static func projectMainSessionFailedTitle(name: String) -> String {
        String(format: String(localized: "project_main_session_failed_title"), name)
    }

    /// More
    public static let projectMore = String(localized: "project_more")

    /// Project name
    public static let projectName = String(localized: "project_name")

    /// The folder could not be opened.
    public static let projectOpenFolderFailed = String(localized: "project_open_folder_failed")

    /// Open in File Explorer
    public static let projectOpenInExplorer = String(localized: "project_open_in_explorer")

    /// Open in File Manager
    public static let projectOpenInFileManager = String(localized: "project_open_in_file_manager")

    /// Open in Finder
    public static let projectOpenInFinder = String(localized: "project_open_in_finder")

    /// View project
    public static let projectOverview = String(localized: "project_overview")

    /// Change…
    public static let projectPictureChange = String(localized: "project_picture_change")

    /// Shown instead of the icon. PNG, JPEG or GIF.
    public static let projectPictureNote = String(localized: "project_picture_note")

    /// Remove
    public static let projectPictureRemove = String(localized: "project_picture_remove")

    /// Choose picture…
    public static let projectPictureSelect = String(localized: "project_picture_select")

    /// This project has no plan yet. Ask Koe for one, e.g. “let's plan the migration”, and its steps and how they go will show up here.
    public static let projectPlansPlaceholder = String(localized: "project_plans_placeholder")

    /// Project processes
    public static let projectProcesses = String(localized: "project_processes")

    /// Could not change the order of the projects
    public static let projectReorderFailedTitle = String(localized: "project_reorder_failed_title")

    /// Couldn't change the root folder
    public static let projectRootChangeFailed = String(localized: "project_root_change_failed")

    /// Root folder...
    public static let projectRootFolder = String(localized: "project_root_folder")

    /// The root folder of “{project}” cannot be changed: the engine keeps it as the project was created.
    public static func projectRootKeptByEngine(project: String) -> String {
        String(format: String(localized: "project_root_kept_by_engine"), project)
    }

    /// The project's main session moves with its folder. Close it before changing it.
    public static let projectRootMainSessionRunning = String(localized: "project_root_main_session_running")

    /// {count} running
    public static func projectSessionsRunning(count: Int) -> String {
        String(format: String(localized: "project_sessions_running"), count)
    }

    /// Context
    public static let projectTabContext = String(localized: "project_tab_context")

    /// MCP
    public static let projectTabMcp = String(localized: "project_tab_mcp")

    /// Plan
    public static let projectTabPlan = String(localized: "project_tab_plan")

    /// Processes
    public static let projectTabProcesses = String(localized: "project_tab_processes")

    /// Could not save the changes to “{name}”
    public static func projectUpdateFailedTitle(name: String) -> String {
        String(format: String(localized: "project_update_failed_title"), name)
    }

    /// Projects
    public static let projects = String(localized: "projects")

    /// Codex
    public static let providerCodex = String(localized: "provider_codex")

    /// OpenCode
    public static let providerOpencode = String(localized: "provider_opencode")

    /// Rename
    public static let rename = String(localized: "rename")

    /// Rename project
    public static let renameProject = String(localized: "rename_project")

    /// Rename session
    public static let renameSession = String(localized: "rename_session")

    /// Restore sessions on launch
    public static let restoreSessions = String(localized: "restore_sessions")

    /// Reopen the sessions that were active when you closed the app.
    public static let restoreSessionsDescription = String(localized: "restore_sessions_description")

    /// Select a session
    public static let selectSession = String(localized: "select_session")

    /// Session
    public static let session = String(localized: "session")

    /// The engine did not do it. Try again.
    public static let sessionActionFailed = String(localized: "session_action_failed")

    /// Session actions
    public static let sessionActions = String(localized: "session_actions")

    /// Agent: {agent}
    public static func sessionAgent(agent: String) -> String {
        String(format: String(localized: "session_agent"), agent)
    }

    /// Attached to the background session
    public static let sessionAttached = String(localized: "session_attached")

    /// Blocked
    public static let sessionBlocked = String(localized: "session_blocked")

    /// {blocked} · available again: {time}
    public static func sessionBlockedRetry(blocked: String, time: String) -> String {
        String(format: String(localized: "session_blocked_retry"), blocked, time)
    }

    /// Blocked: {reason}
    public static func sessionBlockedWithReason(reason: String) -> String {
        String(format: String(localized: "session_blocked_with_reason"), reason)
    }

    /// Could not clear the session “{name}”
    public static func sessionClearFailedTitle(name: String) -> String {
        String(format: String(localized: "session_clear_failed_title"), name)
    }

    /// Could not close the session “{name}”
    public static func sessionCloseFailedTitle(name: String) -> String {
        String(format: String(localized: "session_close_failed_title"), name)
    }

    /// {session} (copy)
    public static func sessionCopyName(session: String) -> String {
        String(format: String(localized: "session_copy_name"), session)
    }

    /// {count, plural, one {{count} session} other {{count} sessions}}
    public static func sessionCount(count: Int) -> String {
        String(format: String(localized: "session_count"), count)
    }

    /// Could not create the session “{name}”
    public static func sessionCreateFailedTitle(name: String) -> String {
        String(format: String(localized: "session_create_failed_title"), name)
    }

    /// Could not delete the session “{name}”
    public static func sessionDeleteFailedTitle(name: String) -> String {
        String(format: String(localized: "session_delete_failed_title"), name)
    }

    /// Mark as seen
    public static let sessionDismiss = String(localized: "session_dismiss")

    /// Session ended
    public static let sessionEnded = String(localized: "session_ended")

    /// Agent finished while you were away
    public static let sessionFinishedWhileAway = String(localized: "session_finished_while_away")

    /// List view
    public static let sessionListViewPicker = String(localized: "session_list_view_picker")

    /// Mark as read
    public static let sessionMarkRead = String(localized: "session_mark_read")

    /// Session name
    public static let sessionName = String(localized: "session_name")

    /// The session has no project, and the engine keeps sessions per project.
    public static let sessionNoProjectReason = String(localized: "session_no_project_reason")

    /// Closing…
    public static let sessionPhaseClosing = String(localized: "session_phase_closing")

    /// Stopped
    public static let sessionPhaseStopped = String(localized: "session_phase_stopped")

    /// Session resumed
    public static let sessionResumed = String(localized: "session_resumed")

    /// {agent} needs you to sign in
    public static func sessionSignIn(agent: String) -> String {
        String(format: String(localized: "session_sign_in"), agent)
    }

    /// Open a terminal on {computer}, run this command, then select Retry.
    public static func sessionSignInCommand(computer: String) -> String {
        String(format: String(localized: "session_sign_in_command"), computer)
    }

    /// Open a terminal on this computer, run this command, then select Retry.
    public static let sessionSignInCommandLocal = String(localized: "session_sign_in_command_local")

    /// Sign in to {agent} on {computer}, then select Retry.
    public static func sessionSignInHost(agent: String, computer: String) -> String {
        String(format: String(localized: "session_sign_in_host"), agent, computer)
    }

    /// Sign in to {agent} on this computer, then select Retry.
    public static func sessionSignInLocal(agent: String) -> String {
        String(format: String(localized: "session_sign_in_local"), agent)
    }

    /// Start
    public static let sessionStart = String(localized: "session_start")

    /// Session started
    public static let sessionStarted = String(localized: "session_started")

    /// Files
    public static let sessionTabFiles = String(localized: "session_tab_files")

    /// Git
    public static let sessionTabGit = String(localized: "session_tab_git")

    /// Shell
    public static let sessionTabShell = String(localized: "session_tab_shell")

    /// Web
    public static let sessionTabWeb = String(localized: "session_tab_web")

    /// Session tabs
    public static let sessionTabs = String(localized: "session_tabs")

    /// Unavailable
    public static let sessionUnavailable = String(localized: "session_unavailable")

    /// Terminal
    public static let sessionViewTerminal = String(localized: "session_view_terminal")

    /// Sessions
    public static let sessions = String(localized: "sessions")

    /// Pair an engine to get started
    public static let sessionsEmptyMessage = String(localized: "sessions_empty_message")

    /// Sessions
    public static let sessionsSection = String(localized: "sessions_section")

    /// Show details
    public static let showDetails = String(localized: "show_details")

    /// Start each session when you use it
    public static let startOnUse = String(localized: "start_on_use")

    /// Sessions stay open, and their agents start when you enter a session or send it a message. This helps KoeCode open faster and use less memory.
    public static let startOnUseDescription = String(localized: "start_on_use_description")

    /// Starting...
    public static let starting = String(localized: "starting")

    /// Starting session...
    public static let startingSession = String(localized: "starting_session")

    /// Note
    public static let statusNote = String(localized: "status_note")

    /// Running {tool}
    public static func subagentCurrentTool(tool: String) -> String {
        String(format: String(localized: "subagent_current_tool"), tool)
    }

    /// Done
    public static let subagentFinished = String(localized: "subagent_finished")

    /// Subagent report
    public static let subagentReportTitle = String(localized: "subagent_report_title")

    /// {count, plural, one {{count} tool} other {{count} tools}}
    public static func subagentToolCount(count: Int) -> String {
        String(format: String(localized: "subagent_tool_count"), count)
    }

    /// Claude Code guide
    public static let subagentTypeClaudeCodeGuide = String(localized: "subagent_type_claude_code_guide")

    /// Exploration
    public static let subagentTypeExplore = String(localized: "subagent_type_explore")

    /// General subagent
    public static let subagentTypeGeneralPurpose = String(localized: "subagent_type_general_purpose")

    /// Planning
    public static let subagentTypePlan = String(localized: "subagent_type_plan")

    /// Status line setup
    public static let subagentTypeStatuslineSetup = String(localized: "subagent_type_statusline_setup")

    /// Working
    public static let subagentWorking = String(localized: "subagent_working")

    /// Subagents working...
    public static let subagentsWorking = String(localized: "subagents_working")

    /// Close panel
    public static let tabContextClosePanel = String(localized: "tab_context_close_panel")

    /// {label} — drag, ⌘+click or right-click to split
    public static func tabTooltipSplit(label: String) -> String {
        String(format: String(localized: "tab_tooltip_split"), label)
    }

    /// Cache read
    public static let usageCacheRead = String(localized: "usage_cache_read")

    /// Cache write
    public static let usageCacheWrite = String(localized: "usage_cache_write")

    /// Auto-compact window
    public static let usageCompactionWindow = String(localized: "usage_compaction_window")

    /// {percent} of the auto-compact window
    public static func usageCompactionWindowHelp(percent: String) -> String {
        String(format: String(localized: "usage_compaction_window_help"), percent)
    }

    /// The agent compacts before 100%, and also when the session has been idle for a while.
    public static let usageCompactionWindowNote = String(localized: "usage_compaction_window_note")

    /// {percent} used
    public static func usageCompactionWindowUsed(percent: String) -> String {
        String(format: String(localized: "usage_compaction_window_used"), percent)
    }

    /// Context
    public static let usageContext = String(localized: "usage_context")

    /// Cost
    public static let usageCost = String(localized: "usage_cost")

    /// {millions}M
    public static func usageCountMillions(millions: String) -> String {
        String(format: String(localized: "usage_count_millions"), millions)
    }

    /// {thousands}K
    public static func usageCountThousands(thousands: String) -> String {
        String(format: String(localized: "usage_count_thousands"), thousands)
    }

    /// {amount} credits
    public static func usageCredits(amount: String) -> String {
        String(format: String(localized: "usage_credits"), amount)
    }

    /// Input
    public static let usageInput = String(localized: "usage_input")

    /// Model
    public static let usageModel = String(localized: "usage_model")

    /// Output
    public static let usageOutput = String(localized: "usage_output")

    /// Resets in {left} · {when}
    public static func usageResetsIn(left: String, when: String) -> String {
        String(format: String(localized: "usage_resets_in"), left, when)
    }

    /// Usage
    public static let usageSheetTitle = String(localized: "usage_sheet_title")

    /// Show usage
    public static let usageShowDetail = String(localized: "usage_show_detail")

    /// Token usage
    public static let usageTitle = String(localized: "usage_title")

    /// The agent has not reported its usage yet
    public static let usageUnavailable = String(localized: "usage_unavailable")

    /// View full usage
    public static let usageViewFull = String(localized: "usage_view_full")

    /// Waiting...
    public static let waiting = String(localized: "waiting")

    /// {title}, {count}
    public static func waitingAccessibilityCount(title: String, count: Int) -> String {
        String(format: String(localized: "waiting_accessibility_count"), title, count)
    }

    /// Waiting for your answer
    public static let waitingAnswer = String(localized: "waiting_answer")

    /// Waiting for connection
    public static let waitingConnection = String(localized: "waiting_connection")

    /// Seems to be waiting in its terminal
    public static let waitingDialogOnScreen = String(localized: "waiting_dialog_on_screen")

    /// Nothing is waiting for you
    public static let waitingEmptyTitle = String(localized: "waiting_empty_title")

    /// Your answer
    public static let waitingEscalationAnswer = String(localized: "waiting_escalation_answer")

    /// The answer did not reach the engine
    public static let waitingEscalationAnswerFailed = String(localized: "waiting_escalation_answer_failed")

    /// Answer in your own words
    public static let waitingEscalationAnswerPlaceholder = String(localized: "waiting_escalation_answer_placeholder")

    /// Done
    public static let waitingEscalationDone = String(localized: "waiting_escalation_done")

    /// Go to the Session
    public static let waitingEscalationGoToSession = String(localized: "waiting_escalation_go_to_session")

    /// Options
    public static let waitingEscalationOptions = String(localized: "waiting_escalation_options")

    /// Send
    public static let waitingEscalationSend = String(localized: "waiting_escalation_send")

    /// Waiting for its background work
    public static let waitingForBackgroundWork = String(localized: "waiting_for_background_work")

    /// Waiting for you
    public static let waitingForUser = String(localized: "waiting_for_user")

    /// Koe asks you
    public static let waitingKindEscalation = String(localized: "waiting_kind_escalation")

    /// Plan
    public static let waitingKindPlan = String(localized: "waiting_kind_plan")

    /// Session
    public static let waitingKindSession = String(localized: "waiting_kind_session")

    /// What's waiting for you
    public static let waitingList = String(localized: "waiting_list")

    /// Waiting for permission
    public static let waitingPermission = String(localized: "waiting_permission")

    /// The plan needs you
    public static let waitingReasonPlan = String(localized: "waiting_reason_plan")

    /// Working in the background
    public static let workingInBackground = String(localized: "working_in_background")

    // MARK: - settings

    /// About
    public static let about = String(localized: "about")

    /// © 2026 Think Big Labs
    public static let aboutCopyright = String(localized: "about_copyright")

    /// About Koe…
    public static let aboutKoe = String(localized: "about_koe")

    /// Its memory lives in {folder}
    public static func aboutKoeMemory(folder: String) -> String {
        String(format: String(localized: "about_koe_memory"), folder)
    }

    /// In Japanese, a fox is called a kitsune 狐. In folklore, it is a clever spirit and a messenger between worlds.\n\nWe call ours Koe 声 / ko·e /, which means “voice” in Japanese. It plays the same role between you and your coding agents: carrying your words to them, and bringing their work back to you, out loud.\n\nBorn in a terminal, hence the pixels.
    public static let aboutKoeStory = String(localized: "about_koe_story")

    /// The voice that governs KoeCode
    public static let aboutKoeTagline = String(localized: "about_koe_tagline")

    /// Version
    public static let aboutVersion = String(localized: "about_version")

    /// KoeCode version
    public static let appVersionLabel = String(localized: "app_version_label")

    /// Appearance
    public static let appearance = String(localized: "appearance")

    /// Activate voice mode automatically
    public static let autoActivateVoice = String(localized: "auto_activate_voice")

    /// Check for updates automatically
    public static let autoUpdateCheck = String(localized: "auto_update_check")

    /// en
    public static let contentLanguage = String(localized: "content_language")

    /// Overlay performance HUD
    public static let contentOverlayDebugHud = String(localized: "content_overlay_debug_hud")

    /// Frame rate
    public static let contentOverlayFrameRate = String(localized: "content_overlay_frame_rate")

    /// 24 fps
    public static let contentOverlayFrameRate24 = String(localized: "content_overlay_frame_rate_24")

    /// 30 fps
    public static let contentOverlayFrameRate30 = String(localized: "content_overlay_frame_rate_30")

    /// Video
    public static let contentOverlayHeader = String(localized: "content_overlay_header")

    /// No camera selected
    public static let contentOverlayNoCameraPlaceholder = String(localized: "content_overlay_no_camera_placeholder")

    /// Overlay
    public static let contentOverlayPreviewButton = String(localized: "content_overlay_preview_button")

    /// Resolution
    public static let contentOverlayResolution = String(localized: "content_overlay_resolution")

    /// 1080p
    public static let contentOverlayResolution1080p = String(localized: "content_overlay_resolution_1080p")

    /// 720p
    public static let contentOverlayResolution720p = String(localized: "content_overlay_resolution_720p")

    /// Listening…
    public static let contentOverlayStatusListening = String(localized: "content_overlay_status_listening")

    /// Speaking…
    public static let contentOverlayStatusSpeaking = String(localized: "content_overlay_status_speaking")

    /// Thinking…
    public static let contentOverlayStatusThinking = String(localized: "content_overlay_status_thinking")

    /// Custom image…
    public static let customImage = String(localized: "custom_image")

    /// Audio route FSM: {count} transitions
    public static func debugAudioRouteFsmTransitions(count: Int) -> String {
        String(format: String(localized: "debug_audio_route_fsm_transitions"), count)
    }

    /// Bug Report
    public static let debugBugReport = String(localized: "debug_bug_report")

    /// Clear events
    public static let debugClearEvents = String(localized: "debug_clear_events")

    /// Copied
    public static let debugCopied = String(localized: "debug_copied")

    /// Copy all events
    public static let debugCopyAllEvents = String(localized: "debug_copy_all_events")

    /// Copy the {name} dump to the clipboard
    public static func debugCopyFsmDump(name: String) -> String {
        String(format: String(localized: "debug_copy_fsm_dump"), name)
    }

    /// Copy
    public static let debugCopyReport = String(localized: "debug_copy_report")

    /// Duration
    public static let debugDuration = String(localized: "debug_duration")

    /// Events: {count}
    public static func debugEventCount(count: Int) -> String {
        String(format: String(localized: "debug_event_count"), count)
    }

    /// FSM capture
    public static let debugFsmCapture = String(localized: "debug_fsm_capture")

    /// FSM transitions from every connected device
    public static let debugFsmCaptureDescription = String(localized: "debug_fsm_capture_description")

    /// FSM events ({count})
    public static func debugFsmEvents(count: Int) -> String {
        String(format: String(localized: "debug_fsm_events"), count)
    }

    /// BlockingWork in flight
    public static let debugHealthBlockingWork = String(localized: "debug_health_blocking_work")

    /// Captures
    public static let debugHealthCaptures = String(localized: "debug_health_captures")

    /// Child processes
    public static let debugHealthChildren = String(localized: "debug_health_children")

    /// Cooperative pool
    public static let debugHealthCooperativePool = String(localized: "debug_health_cooperative_pool")

    /// Descriptors
    public static let debugHealthDescriptors = String(localized: "debug_health_descriptors")

    /// GCD pool
    public static let debugHealthDispatchPool = String(localized: "debug_health_dispatch_pool")

    /// Engine client (last message)
    public static let debugHealthEngineClient = String(localized: "debug_health_engine_client")

    /// Main thread (worst in the last minute)
    public static let debugHealthMainThread = String(localized: "debug_health_main_thread")

    /// {megabytes} MB
    public static func debugHealthMegabytes(megabytes: Int) -> String {
        String(format: String(localized: "debug_health_megabytes"), megabytes)
    }

    /// Memory
    public static let debugHealthMemory = String(localized: "debug_health_memory")

    /// {milliseconds} ms
    public static func debugHealthMilliseconds(milliseconds: Int) -> String {
        String(format: String(localized: "debug_health_milliseconds"), milliseconds)
    }

    /// None
    public static let debugHealthNoCaptures = String(localized: "debug_health_no_captures")

    /// not connected
    public static let debugHealthNotConnected = String(localized: "debug_health_not_connected")

    /// {value} of {limit}
    public static func debugHealthOfLimit(value: Int, limit: Int) -> String {
        String(format: String(localized: "debug_health_of_limit"), value, limit)
    }

    /// Stuck now
    public static let debugHealthStuck = String(localized: "debug_health_stuck")

    /// Threads
    public static let debugHealthThreads = String(localized: "debug_health_threads")

    /// Health
    public static let debugHealthTitle = String(localized: "debug_health_title")

    /// Ignored
    public static let debugIgnored = String(localized: "debug_ignored")

    /// Ignored events (no transition defined)
    public static let debugIgnoredEventsHelp = String(localized: "debug_ignored_events_help")

    /// Last transition
    public static let debugLastTransition = String(localized: "debug_last_transition")

    /// No events: use voice on any device while the panel is open
    public static let debugNoFsmEvents = String(localized: "debug_no_fsm_events")

    /// No ignored events
    public static let debugNoIgnoredEvents = String(localized: "debug_no_ignored_events")

    /// Debug panel
    public static let debugPanel = String(localized: "debug_panel")

    /// Debug
    public static let debugPanelTitle = String(localized: "debug_panel_title")

    /// REC
    public static let debugRecording = String(localized: "debug_recording")

    /// Share
    public static let debugShareReport = String(localized: "debug_share_report")

    /// Start capture
    public static let debugStartCapture = String(localized: "debug_start_capture")

    /// Stop & share
    public static let debugStopAndShare = String(localized: "debug_stop_and_share")

    /// Transitions: {count}
    public static func debugTransitionCount(count: Int) -> String {
        String(format: String(localized: "debug_transition_count"), count)
    }

    /// Transitions
    public static let debugTransitions = String(localized: "debug_transitions")

    /// Voice FSM: {count} transitions
    public static func debugVoiceFsmTransitions(count: Int) -> String {
        String(format: String(localized: "debug_voice_fsm_transitions"), count)
    }

    /// Use my glasses
    public static let glassesEnabled = String(localized: "glasses_enabled")

    /// Shows your Ray-Ban Meta glasses' camera in a take. Turning this on asks for Bluetooth, to find and connect to the glasses; the first take opens the Meta AI app to link KoeCode.
    public static let glassesEnabledDescription = String(localized: "glasses_enabled_description")

    /// Glasses camera resolution
    public static let glassesStreamResolution = String(localized: "glasses_stream_resolution")

    /// High (720×1280)
    public static let glassesStreamResolutionHigh = String(localized: "glasses_stream_resolution_high")

    /// Low (360×640)
    public static let glassesStreamResolutionLow = String(localized: "glasses_stream_resolution_low")

    /// Medium (504×896)
    public static let glassesStreamResolutionMedium = String(localized: "glasses_stream_resolution_medium")

    /// About KoeCode
    public static let helpAbout = String(localized: "help_about")

    /// Check for Updates…
    public static let helpCheckUpdates = String(localized: "help_check_updates")

    /// Only while KoeCode is on screen. “Always” uses more battery.
    public static let keepScreenHelp = String(localized: "keep_screen_help")

    /// {count} minutes
    public static func keepScreenMinutes(count: Int) -> String {
        String(format: String(localized: "keep_screen_minutes"), count)
    }

    /// Keep screen on
    public static let keepScreenOn = String(localized: "keep_screen_on")

    /// System default
    public static let keepScreenSystem = String(localized: "keep_screen_system")

    /// Language
    public static let languageHeader = String(localized: "language_header")

    /// License: {license}
    public static func licenseLabel(license: String) -> String {
        String(format: String(localized: "license_label"), license)
    }

    /// Source
    public static let licenseSource = String(localized: "license_source")

    /// License text
    public static let licenseText = String(localized: "license_text")

    /// Used for
    public static let licenseUse = String(localized: "license_use")

    /// Version
    public static let licenseVersion = String(localized: "license_version")

    /// Website
    public static let licenseWebsite = String(localized: "license_website")

    /// All licenses
    public static let licensesBack = String(localized: "licenses_back")

    /// The app downloads it when it is needed: it is not inside the package.
    public static let licensesDownloaded = String(localized: "licenses_downloaded")

    /// The list of licenses could not be read.
    public static let licensesFailed = String(localized: "licenses_failed")

    /// KoeCode is free software under the GNU GPL version 3 or later. Open an entry to read its full license.
    public static let licensesFooter = String(localized: "licenses_footer")

    /// This app is built with the following software and resources
    public static let licensesHeader = String(localized: "licenses_header")

    /// KoeCode is free software: you can redistribute it and modify it under the terms of the GNU General Public License, version 3.
    public static let licensesKoecodeFreeSoftware = String(localized: "licenses_koecode_free_software")

    /// GNU General Public License v3
    public static let licensesKoecodeLicense = String(localized: "licenses_koecode_license")

    /// Reading the licenses…
    public static let licensesLoading = String(localized: "licenses_loading")

    /// Source code
    public static let licensesSourceCode = String(localized: "licenses_source_code")

    /// The license list is not available in this build.
    public static let licensesUnavailable = String(localized: "licenses_unavailable")

    /// Front camera
    public static let liveVideoSourceFrontCamera = String(localized: "live_video_source_front_camera")

    /// Ray-Ban Meta glasses
    public static let liveVideoSourceGlasses = String(localized: "live_video_source_glasses")

    /// No live video
    public static let liveVideoSourceOff = String(localized: "live_video_source_off")

    /// Rear camera
    public static let liveVideoSourceRearCamera = String(localized: "live_video_source_rear_camera")

    /// Server actions
    public static let mcpActions = String(localized: "mcp_actions")

    /// Add argument
    public static let mcpAddArgument = String(localized: "mcp_add_argument")

    /// Only in this project, for all its agents
    public static let mcpAddEngine = String(localized: "mcp_add_engine")

    /// Add header
    public static let mcpAddHeader = String(localized: "mcp_add_header")

    /// Shared in the repository (.mcp.json)
    public static let mcpAddProject = String(localized: "mcp_add_project")

    /// Add server
    public static let mcpAddServer = String(localized: "mcp_add_server")

    /// Add variable
    public static let mcpAddVariable = String(localized: "mcp_add_variable")

    /// Address
    public static let mcpAddress = String(localized: "mcp_address")

    /// ACP agents
    public static let mcpAgentAcp = String(localized: "mcp_agent_acp")

    /// Sessions of {agents} don't get it.
    public static func mcpAgentsSkipping(agents: String) -> String {
        String(format: String(localized: "mcp_agents_skipping"), agents)
    }

    /// Sessions of {agents} don't get it: they don't support SSE servers.
    public static func mcpAgentsSkippingSse(agents: String) -> String {
        String(format: String(localized: "mcp_agents_skipping_sse"), agents)
    }

    /// Built in: KoeCode's tools (tasks, sessions, plans, processes…). Always on; it cannot be edited.
    public static let mcpBuiltInDescription = String(localized: "mcp_built_in_description")

    /// Always on
    public static let mcpBuiltinActive = String(localized: "mcp_builtin_active")

    /// Tasks, sessions, plans and processes
    public static let mcpBuiltinServices = String(localized: "mcp_builtin_services")

    /// The destination has changed. Re-enter these values before saving.
    public static let mcpChangeKeys = String(localized: "mcp_change_keys")

    /// npx, node, uvx…
    public static let mcpCommandPlaceholder = String(localized: "mcp_command_placeholder")

    /// Customize in this project
    public static let mcpCustomize = String(localized: "mcp_customize")

    /// Customized in this project
    public static let mcpCustomizedHere = String(localized: "mcp_customized_here")

    /// Only in this project: KoeCode keeps it, outside the repository and Claude Code's configuration, and every session of the project gets it.
    public static let mcpDestinationEngine = String(localized: "mcp_destination_engine")

    /// Just for you and just in this project: saved in your private Claude Code configuration (~/.claude.json) for each folder of the project.
    public static let mcpDestinationLocal = String(localized: "mcp_destination_local")

    /// Shared: saved in .mcp.json of the root folder, which goes into the repository. Whoever opens the project will have to approve it.
    public static let mcpDestinationProject = String(localized: "mcp_destination_project")

    /// In all your projects: saved in your Claude Code user configuration (~/.claude.json).
    public static let mcpDestinationUser = String(localized: "mcp_destination_user")

    /// Different in {folders} (changed outside KoeCode). Saving a change applies it to every folder.
    public static func mcpDiffersIn(folders: String) -> String {
        String(format: String(localized: "mcp_differs_in"), folders)
    }

    /// To add or edit a server for this project, use KoeCode on your computer or ask Koe.
    public static let mcpEditElsewhere = String(localized: "mcp_edit_elsewhere")

    /// Edit in Settings
    public static let mcpEditUserServers = String(localized: "mcp_edit_user_servers")

    /// Edit MCP server
    public static let mcpEditorEditTitle = String(localized: "mcp_editor_edit_title")

    /// New MCP server
    public static let mcpEditorNewTitle = String(localized: "mcp_editor_new_title")

    /// Turn this server on or off in the project's sessions
    public static let mcpEnabledHelp = String(localized: "mcp_enabled_help")

    /// Claude Code did not accept the change: {message}
    public static func mcpErrorCliFailed(message: String) -> String {
        String(format: String(localized: "mcp_error_cli_failed"), message)
    }

    /// Type the command that starts the server.
    public static let mcpErrorCommandRequired = String(localized: "mcp_error_command_required")

    /// The engine cannot find Claude Code (the claude command) on its computer.
    public static let mcpErrorEngineCliNotFound = String(localized: "mcp_error_engine_cli_not_found")

    /// The engine cannot read Claude Code's configuration (~/.claude.json); it has not touched it.
    public static let mcpErrorEngineConfigUnreadable = String(localized: "mcp_error_engine_config_unreadable")

    /// Another Claude Code process rewrote the configuration at the same time and the change was not saved. Try again.
    public static let mcpErrorEngineNotPersisted = String(localized: "mcp_error_engine_not_persisted")

    /// The name can only have letters, numbers, hyphens, dots and underscores.
    public static let mcpErrorNameInvalid = String(localized: "mcp_error_name_invalid")

    /// Give it a name.
    public static let mcpErrorNameRequired = String(localized: "mcp_error_name_required")

    /// There is already a server called “{name}”.
    public static func mcpErrorNameTaken(name: String) -> String {
        String(format: String(localized: "mcp_error_name_taken"), name)
    }

    /// Type the server's URL.
    public static let mcpErrorUrlRequired = String(localized: "mcp_error_url_required")

    /// Arguments
    public static let mcpFieldArgs = String(localized: "mcp_field_args")

    /// Command
    public static let mcpFieldCommand = String(localized: "mcp_field_command")

    /// Environment variables
    public static let mcpFieldEnv = String(localized: "mcp_field_env")

    /// Headers
    public static let mcpFieldHeaders = String(localized: "mcp_field_headers")

    /// Name
    public static let mcpFieldKey = String(localized: "mcp_field_key")

    /// Name
    public static let mcpFieldName = String(localized: "mcp_field_name")

    /// Type
    public static let mcpFieldType = String(localized: "mcp_field_type")

    /// URL
    public static let mcpFieldUrl = String(localized: "mcp_field_url")

    /// Value
    public static let mcpFieldValue = String(localized: "mcp_field_value")

    /// Add MCP…
    public static let mcpGlobalAdd = String(localized: "mcp_global_add")

    /// Edit…
    public static let mcpGlobalEdit = String(localized: "mcp_global_edit")

    /// Agents use these across projects. Add servers for just one project in its MCP tab.
    public static let mcpGlobalFooter = String(localized: "mcp_global_footer")

    /// Off in Settings
    public static let mcpGlobalOff = String(localized: "mcp_global_off")

    /// Remove “{name}”?
    public static func mcpGlobalRemove(name: String) -> String {
        String(format: String(localized: "mcp_global_remove"), name)
    }

    /// This deletes its configuration for every agent. To stop using it temporarily, turn it off instead.
    public static let mcpGlobalRemoveDetail = String(localized: "mcp_global_remove_detail")

    /// Hide tools
    public static let mcpHideTools = String(localized: "mcp_hide_tools")

    /// Hide the value
    public static let mcpHideValue = String(localized: "mcp_hide_value")

    /// Add
    public static let mcpImportAdd = String(localized: "mcp_import_add")

    /// Added
    public static let mcpImportAdded = String(localized: "mcp_import_added")

    /// Choose the MCP server to add.
    public static let mcpImportChoose = String(localized: "mcp_import_choose")

    /// npx -y docs-mcp --local\nhttps://docs.example.com/mcp
    public static let mcpImportExample = String(localized: "mcp_import_example")

    /// Add “{name}”
    public static func mcpImportNamed(name: String) -> String {
        String(format: String(localized: "mcp_import_named"), name)
    }

    /// Continue
    public static let mcpImportNext = String(localized: "mcp_import_next")

    /// Review the details before adding it.
    public static let mcpImportReview = String(localized: "mcp_import_review")

    /// Paste the command, address or configuration JSON.
    public static let mcpImportText = String(localized: "mcp_import_text")

    /// Add an MCP server
    public static let mcpImportTitle = String(localized: "mcp_import_title")

    /// .mcp.json goes into the repository: do not write secret values there. Use $'{'VARIABLE'}' in {keys} and set the variable in your environment.
    public static func mcpLiteralSecretsWarning(keys: String) -> String {
        String(format: String(localized: "mcp_literal_secrets_warning"), keys)
    }

    /// Reading the servers…
    public static let mcpLoading = String(localized: "mcp_loading")

    /// In this folder's Claude Code configuration
    public static let mcpLocalInClaudeConfig = String(localized: "mcp_local_in_claude_config")

    /// A value is missing
    public static let mcpMissingValue = String(localized: "mcp_missing_value")

    /// More information
    public static let mcpMoreInfo = String(localized: "mcp_more_info")

    /// Enter a single command or address. Enter credentials in their own fields.
    public static let mcpOneCommand = String(localized: "mcp_one_command")

    /// Replaces the global one with the same name.
    public static let mcpOverrideNote = String(localized: "mcp_override_note")

    /// Replaces the repository's one with the same name.
    public static let mcpOverrideProjectNote = String(localized: "mcp_override_project_note")

    /// Pending changes
    public static let mcpPending = String(localized: "mcp_pending")

    /// Restart sessions…
    public static let mcpPendingAction = String(localized: "mcp_pending_action")

    /// Waiting for approval: turn it on to approve it in this project.
    public static let mcpPendingApproval = String(localized: "mcp_pending_approval")

    /// Busy sessions won’t restart. You can restart them when they finish.
    public static let mcpPendingBusy = String(localized: "mcp_pending_busy")

    /// New sessions already use the changes.
    public static let mcpPendingDetail = String(localized: "mcp_pending_detail")

    /// Restart sessions?
    public static let mcpPendingQuestion = String(localized: "mcp_pending_question")

    /// Restart
    public static let mcpPendingRestart = String(localized: "mcp_pending_restart")

    /// Open sessions still use the previous settings
    public static let mcpPendingTitle = String(localized: "mcp_pending_title")

    /// Every session of the project, with any agent, gets them when it starts.
    public static let mcpProjectFooter = String(localized: "mcp_project_footer")

    /// They apply to the whole project: {project} and its subfolders.
    public static func mcpProjectScope(project: String) -> String {
        String(format: String(localized: "mcp_project_scope"), project)
    }

    /// They apply to the whole project: {project} and its subfolders, and also to {folders}, outside that folder.
    public static func mcpProjectScopeOutside(project: String, folders: String) -> String {
        String(format: String(localized: "mcp_project_scope_outside"), project, folders)
    }

    /// The servers this project's sessions get.
    public static let mcpProjectSubtitle = String(localized: "mcp_project_subtitle")

    /// This connection can only see this engine's MCP configuration: changes are made from the engine's computer.
    public static let mcpReadOnly = String(localized: "mcp_read_only")

    /// Rejected in this project.
    public static let mcpRejected = String(localized: "mcp_rejected")

    /// Remove
    public static let mcpRemove = String(localized: "mcp_remove")

    /// Remove the server “{name}”?
    public static func mcpRemoveConfirm(name: String) -> String {
        String(format: String(localized: "mcp_remove_confirm"), name)
    }

    /// Remove
    public static let mcpRemoveRow = String(localized: "mcp_remove_row")

    /// Later
    public static let mcpRestartLater = String(localized: "mcp_restart_later")

    /// Changes apply when the sessions restart.
    public static let mcpRestartNeeded = String(localized: "mcp_restart_needed")

    /// Open sessions: {sessions}
    public static func mcpRestartRunning(sessions: String) -> String {
        String(format: String(localized: "mcp_restart_running"), sessions)
    }

    /// Restart sessions
    public static let mcpRestartSessions = String(localized: "mcp_restart_sessions")

    /// Not restarted because they are busy: {sessions}. Try again when they finish.
    public static func mcpRestartSkipped(sessions: String) -> String {
        String(format: String(localized: "mcp_restart_skipped"), sessions)
    }

    /// Restarting…
    public static let mcpRestarting = String(localized: "mcp_restarting")

    /// Show the value
    public static let mcpRevealValue = String(localized: "mcp_reveal_value")

    /// Remove the customization of “{name}” and go back to the global server?
    public static func mcpRevertConfirm(name: String) -> String {
        String(format: String(localized: "mcp_revert_confirm"), name)
    }

    /// Back to global
    public static let mcpRevertToGlobal = String(localized: "mcp_revert_to_global")

    /// Save in the project
    public static let mcpSaveToProject = String(localized: "mcp_save_to_project")

    /// KoeCode
    public static let mcpScopeBuiltIn = String(localized: "mcp_scope_built_in")

    /// Local
    public static let mcpScopeLocal = String(localized: "mcp_scope_local")

    /// Project
    public static let mcpScopeProject = String(localized: "mcp_scope_project")

    /// User
    public static let mcpScopeUser = String(localized: "mcp_scope_user")

    /// Built in
    public static let mcpSectionBuiltIn = String(localized: "mcp_section_built_in")

    /// None
    public static let mcpSectionEmpty = String(localized: "mcp_section_empty")

    /// This project's own
    public static let mcpSectionEngine = String(localized: "mcp_section_engine")

    /// From the repository
    public static let mcpSectionRepository = String(localized: "mcp_section_repository")

    /// They come from the .mcp.json file at the root of the repository. It goes with the code, so everyone who works on it shares them.
    public static let mcpSectionRepositoryInfo = String(localized: "mcp_section_repository_info")

    /// Global, in all your projects
    public static let mcpSectionUserAllProjects = String(localized: "mcp_section_user_all_projects")

    /// The whole server is denied in this project's permissions.
    public static let mcpServerDenied = String(localized: "mcp_server_denied")

    /// MCP servers
    public static let mcpServersTitle = String(localized: "mcp_servers_title")

    /// Show tools
    public static let mcpShowTools = String(localized: "mcp_show_tools")

    /// Project MCP servers
    public static let mcpTipEditTitle = String(localized: "mcp_tip_edit_title")

    /// Denied in another configuration file (settings.json); change it there.
    public static let mcpToolDeniedElsewhere = String(localized: "mcp_tool_denied_elsewhere")

    /// Allowed: the agent can use it. Turned off, it is added to the denied permissions of the project's folders.
    public static let mcpToolsAllowedHelp = String(localized: "mcp_tools_allowed_help")

    /// The server offers no tools.
    public static let mcpToolsEmpty = String(localized: "mcp_tools_empty")

    /// They could not be listed: {reason}
    public static func mcpToolsFailed(reason: String) -> String {
        String(format: String(localized: "mcp_tools_failed"), reason)
    }

    /// Asking for the tools…
    public static let mcpToolsLoading = String(localized: "mcp_tools_loading")

    /// They cannot be listed without signing in: this server asks for a login, and only Claude Code holds it.
    public static let mcpToolsNeedAuth = String(localized: "mcp_tools_need_auth")

    /// Ask again
    public static let mcpToolsRefresh = String(localized: "mcp_tools_refresh")

    /// The tools of an SSE server cannot be listed.
    public static let mcpToolsUnsupported = String(localized: "mcp_tools_unsupported")

    /// HTTP
    public static let mcpTypeHttp = String(localized: "mcp_type_http")

    /// SSE
    public static let mcpTypeSse = String(localized: "mcp_type_sse")

    /// Local command (stdio)
    public static let mcpTypeStdio = String(localized: "mcp_type_stdio")

    /// https://example.com/mcp
    public static let mcpUrlPlaceholder = String(localized: "mcp_url_placeholder")

    /// Turn it on or off in this project only
    public static let mcpUserEnabledHelp = String(localized: "mcp_user_enabled_help")

    /// Variables
    public static let mcpVariables = String(localized: "mcp_variables")

    /// Open Settings
    public static let openSettings = String(localized: "open_settings")

    /// Preferred language
    public static let preferredLanguage = String(localized: "preferred_language")

    /// Quit and Stop the Sessions
    public static let quitAndStopSessions = String(localized: "quit_and_stop_sessions")

    /// There are {count} active sessions that will be closed.
    public static func quitConfirmMessage(count: Int) -> String {
        String(format: String(localized: "quit_confirm_message"), count)
    }

    /// {count} sessions are working. They keep going in the engine.
    public static func quitConfirmMessageSessionsGoOn(count: Int) -> String {
        String(format: String(localized: "quit_confirm_message_sessions_go_on"), count)
    }

    /// Quit
    public static let quitConfirmQuit = String(localized: "quit_confirm_quit")

    /// Quit KoeCode?
    public static let quitConfirmTitle = String(localized: "quit_confirm_title")

    /// Couldn't stop the engine
    public static let quitStopFailed = String(localized: "quit_stop_failed")

    /// {files}\n\nThe changes will be lost if you quit.
    public static func quitUnsavedFiles(files: String) -> String {
        String(format: String(localized: "quit_unsaved_files"), files)
    }

    /// And {count} more
    public static func quitUnsavedMore(count: Int) -> String {
        String(format: String(localized: "quit_unsaved_more"), count)
    }

    /// Quit Without Saving
    public static let quitUnsavedQuit = String(localized: "quit_unsaved_quit")

    /// There are unsaved files
    public static let quitUnsavedTitle = String(localized: "quit_unsaved_title")

    /// Change…
    public static let recordingExportChangeFolder = String(localized: "recording_export_change_folder")

    /// Choose folder…
    public static let recordingExportChooseFolder = String(localized: "recording_export_choose_folder")

    /// Choose where to save the audio tracks of takes you record by holding the voice button.
    public static let recordingExportDescription = String(localized: "recording_export_description")

    /// The folder is no longer accessible. Choose it again.
    public static let recordingExportFolderUnavailable = String(localized: "recording_export_folder_unavailable")

    /// Take export
    public static let recordingExportHeader = String(localized: "recording_export_header")

    /// Remove
    public static let recordingExportRemoveFolder = String(localized: "recording_export_remove_folder")

    /// Settings
    public static let settings = String(localized: "settings")

    /// No engines paired yet
    public static let settingsConnectionEmpty = String(localized: "settings_connection_empty")

    /// Conversation
    public static let settingsConversation = String(localized: "settings_conversation")

    /// Diagnostics
    public static let settingsDiagnostics = String(localized: "settings_diagnostics")

    /// Engine for these settings
    public static let settingsEnginePicker = String(localized: "settings_engine_picker")

    /// {section} on {engine}
    public static func settingsEngineTitle(section: String, engine: String) -> String {
        String(format: String(localized: "settings_engine_title"), section, engine)
    }

    /// Engines
    public static let settingsEngines = String(localized: "settings_engines")

    /// General
    public static let settingsGeneral = String(localized: "settings_general")

    /// Help and About
    public static let settingsHelpAbout = String(localized: "settings_help_about")

    /// Koe
    public static let settingsKoe = String(localized: "settings_koe")

    /// Licenses
    public static let settingsLicenses = String(localized: "settings_licenses")

    /// Notifications
    public static let settingsNotifications = String(localized: "settings_notifications")

    /// Privacy policy
    public static let settingsPrivacyPolicy = String(localized: "settings_privacy_policy")

    /// Recording
    public static let settingsRecording = String(localized: "settings_recording")

    /// Show settings for
    public static let settingsViewEngine = String(localized: "settings_view_engine")

    /// Start at login
    public static let startAtLogin = String(localized: "start_at_login")

    /// Open KoeCode automatically when you sign in.
    public static let startAtLoginDescription = String(localized: "start_at_login_description")

    /// Starting with the system could not be changed.
    public static let startAtLoginFailed = String(localized: "start_at_login_failed")

    /// Copied from the terminal
    public static let terminalCopied = String(localized: "terminal_copied")

    /// The terminal could not be opened
    public static let terminalFailed = String(localized: "terminal_failed")

    /// Pasting image…
    public static let terminalImagesPasting = String(localized: "terminal_images_pasting")

    /// Ctrl
    public static let terminalKeyCtrl = String(localized: "terminal_key_ctrl")

    /// Down
    public static let terminalKeyDown = String(localized: "terminal_key_down")

    /// Esc
    public static let terminalKeyEsc = String(localized: "terminal_key_esc")

    /// Left
    public static let terminalKeyLeft = String(localized: "terminal_key_left")

    /// Right
    public static let terminalKeyRight = String(localized: "terminal_key_right")

    /// Tab
    public static let terminalKeyTab = String(localized: "terminal_key_tab")

    /// Up
    public static let terminalKeyUp = String(localized: "terminal_key_up")

    /// A terminal shows on one device at a time.
    public static let terminalOneDeviceAtATime = String(localized: "terminal_one_device_at_a_time")

    /// Open here
    public static let terminalOpenHere = String(localized: "terminal_open_here")

    /// Open on {device}
    public static func terminalOpenOn(device: String) -> String {
        String(format: String(localized: "terminal_open_on"), device)
    }

    /// Open on another device
    public static let terminalOpenOnAnotherDevice = String(localized: "terminal_open_on_another_device")

    /// Dark
    public static let themeDark = String(localized: "theme_dark")

    /// Light
    public static let themeLight = String(localized: "theme_light")

    /// System
    public static let themeSystem = String(localized: "theme_system")

    /// Update
    public static let update = String(localized: "update")

    /// Check now
    public static let updateCheckButton = String(localized: "update_check_button")

    /// Download the latest version from the same source and reinstall KoeCode.
    public static let updateManual = String(localized: "update_manual")

    /// This installation cannot update itself.
    public static let updateOffNotPackaged = String(localized: "update_off_not_packaged")

    /// Unknown
    public static let versionUnknown = String(localized: "version_unknown")

    /// This version has no notes.
    public static let whatsNewNone = String(localized: "whats_new_none")

    // MARK: - tasks

    /// Area
    public static let taskBoardArea = String(localized: "task_board_area")

    /// Done
    public static let taskBoardColumnDone = String(localized: "task_board_column_done")

    /// In progress
    public static let taskBoardColumnInProgress = String(localized: "task_board_column_in_progress")

    /// To do
    public static let taskBoardColumnPending = String(localized: "task_board_column_pending")

    /// Columns
    public static let taskBoardColumns = String(localized: "task_board_columns")

    /// All
    public static let taskBoardFilterAll = String(localized: "task_board_filter_all")

    /// General
    public static let taskBoardFilterGeneral = String(localized: "task_board_filter_general")

    /// Has notes
    public static let taskBoardHasNotes = String(localized: "task_board_has_notes")

    /// Move to…
    public static let taskBoardMoveTo = String(localized: "task_board_move_to")

    /// New…
    public static let taskBoardNewArea = String(localized: "task_board_new_area")

    /// A part of the project, such as web, app or docs.
    public static let taskBoardNewAreaMessage = String(localized: "task_board_new_area_message")

    /// Area name
    public static let taskBoardNewAreaPlaceholder = String(localized: "task_board_new_area_placeholder")

    /// New area
    public static let taskBoardNewAreaTitle = String(localized: "task_board_new_area_title")

    /// No area
    public static let taskBoardNoArea = String(localized: "task_board_no_area")

    /// Notes
    public static let taskBoardNotes = String(localized: "task_board_notes")

    /// P1
    public static let taskBoardPriorityHigh = String(localized: "task_board_priority_high")

    /// P2
    public static let taskBoardPriorityMedium = String(localized: "task_board_priority_medium")

    /// Session area
    public static let taskBoardSessionArea = String(localized: "task_board_session_area")

    /// The tasks open filtered by it, new tasks get it under "All" and the session's agent works with its tasks plus the general ones
    public static let taskBoardSessionAreaHelp = String(localized: "task_board_session_area_help")

    /// Show more
    public static let taskBoardShowMore = String(localized: "task_board_show_more")

    /// Task actions
    public static let taskBoardTaskMenu = String(localized: "task_board_task_menu")

    /// The task's texts could not be loaded.
    public static let taskBoardTextsFailed = String(localized: "task_board_texts_failed")

    /// Title
    public static let taskBoardTitlePlaceholder = String(localized: "task_board_title_placeholder")

    /// Tasks
    public static let tasks = String(localized: "tasks")

    /// Add task
    public static let tasksAdd = String(localized: "tasks_add")

    /// Delete task
    public static let tasksDeleteTask = String(localized: "tasks_delete_task")

    /// The tasks could not be loaded.
    public static let tasksLoadFailed = String(localized: "tasks_load_failed")

    /// Loading the tasks…
    public static let tasksLoading = String(localized: "tasks_loading")

    /// New task...
    public static let tasksNewPlaceholder = String(localized: "tasks_new_placeholder")

    /// No priority
    public static let tasksNoPriority = String(localized: "tasks_no_priority")

    /// This session is not in a project. Tasks belong to a project.
    public static let tasksNoProject = String(localized: "tasks_no_project")

    /// Priority
    public static let tasksPriority = String(localized: "tasks_priority")

    /// Resolution
    public static let tasksResolution = String(localized: "tasks_resolution")

    /// What's left to do in the project
    public static let tasksSubtitle = String(localized: "tasks_subtitle")

    // MARK: - voice

    /// Check that KoeCode understands you
    public static let conversationCheck = String(localized: "conversation_check")

    /// Say a sentence and KoeCode repeats it back.
    public static let conversationCheckHint = String(localized: "conversation_check_hint")

    /// Turn off when headphones disconnect
    public static let conversationHeadphones = String(localized: "conversation_headphones")

    /// Keeps the conversation from playing through the speakers.
    public static let conversationHeadphonesHint = String(localized: "conversation_headphones_hint")

    /// When you speak
    public static let conversationInput = String(localized: "conversation_input")

    /// Tell Koe apart from other sessions.
    public static let conversationKoeHint = String(localized: "conversation_koe_hint")

    /// For understanding you and speaking to you.
    public static let conversationLanguageHint = String(localized: "conversation_language_hint")

    /// Start in voice mode when opening KoeCode
    public static let conversationLaunch = String(localized: "conversation_launch")

    /// Speak right away without pressing the button.
    public static let conversationLaunchHint = String(localized: "conversation_launch_hint")

    /// Play a sound when another session finishes
    public static let conversationNotify = String(localized: "conversation_notify")

    /// Plays in voice mode, even when you’re in another session.
    public static let conversationNotifyHint = String(localized: "conversation_notify_hint")

    /// Read the last message when returning
    public static let conversationRead = String(localized: "conversation_read")

    /// When you open a session with a new message.
    public static let conversationReadHint = String(localized: "conversation_read_hint")

    /// When KoeCode replies
    public static let conversationReply = String(localized: "conversation_reply")

    /// Same voice
    public static let conversationSame = String(localized: "conversation_same")

    /// Send after a pause of
    public static let conversationSilence = String(localized: "conversation_silence")

    /// Shorter pauses get a quicker reply. Longer ones give you time to think.
    public static let conversationSilenceHint = String(localized: "conversation_silence_hint")

    /// Sounds
    public static let conversationSounds = String(localized: "conversation_sounds")

    /// When you start and stop speaking
    public static let conversationSpeechVolume = String(localized: "conversation_speech_volume")

    /// Voice mode sounds
    public static let conversationTones = String(localized: "conversation_tones")

    /// Short tones let you know what’s happening without looking.
    public static let conversationTonesHint = String(localized: "conversation_tones_hint")

    /// When using tools
    public static let conversationToolVolume = String(localized: "conversation_tool_volume")

    /// Show what I say as I speak
    public static let conversationTranscript = String(localized: "conversation_transcript")

    /// See the text before it’s sent.
    public static let conversationTranscriptHint = String(localized: "conversation_transcript_hint")

    /// Switch voice between devices
    public static let conversationTransfer = String(localized: "conversation_transfer")

    /// Turning it on here turns it off on the other device.
    public static let conversationTransferHint = String(localized: "conversation_transfer_hint")

    /// Test…
    public static let conversationTry = String(localized: "conversation_try")

    /// While working
    public static let conversationWorkVolume = String(localized: "conversation_work_volume")

    /// Listening...
    public static let listening = String(localized: "listening")

    /// Another app is using the microphone
    public static let micInUseByOtherApp = String(localized: "mic_in_use_by_other_app")

    /// Microphone not available
    public static let micNotAvailable = String(localized: "mic_not_available")

    /// Microphone permission
    public static let microphonePermission = String(localized: "microphone_permission")

    /// Microphone access is disabled. Enable it in Settings to use voice mode.
    public static let microphonePermissionDenied = String(localized: "microphone_permission_denied")

    /// Mute
    public static let mute = String(localized: "mute")

    /// Mute microphone
    public static let muteMicrophone = String(localized: "mute_microphone")

    /// No microphone permission
    public static let noMicPermission = String(localized: "no_mic_permission")

    /// Playing response...
    public static let playingResponse = String(localized: "playing_response")

    /// Silence before sending
    public static let silenceDurationRecording = String(localized: "silence_duration_recording")

    /// During recording, this replaces the usual silence duration.
    public static let silenceDurationRecordingDescription = String(localized: "silence_duration_recording_description")

    /// Conversation while recording
    public static let silenceDurationRecordingHeader = String(localized: "silence_duration_recording_header")

    /// Prevent sleep
    public static let sleepPrevention = String(localized: "sleep_prevention")

    /// Always
    public static let sleepPreventionAlways = String(localized: "sleep_prevention_always")

    /// The computer never sleeps, even with the lid closed. Requires external power.
    public static let sleepPreventionAlwaysDescription = String(localized: "sleep_prevention_always_description")

    /// The computer never sleeps.
    public static let sleepPreventionDesktopDescription = String(localized: "sleep_prevention_desktop_description")

    /// The system did not let the app keep it awake.
    public static let sleepPreventionFailed = String(localized: "sleep_prevention_failed")

    /// Idle only
    public static let sleepPreventionIdleOnly = String(localized: "sleep_prevention_idle_only")

    /// The computer stays awake when idle.
    public static let sleepPreventionIdleOnlyDescription = String(localized: "sleep_prevention_idle_only_description")

    /// Keeps the computer awake when idle or when you close the lid, even on battery power.
    public static let sleepPreventionLinuxAlways = String(localized: "sleep_prevention_linux_always")

    /// Never
    public static let sleepPreventionNever = String(localized: "sleep_prevention_never")

    /// The computer sleeps as usual.
    public static let sleepPreventionNeverDescription = String(localized: "sleep_prevention_never_description")

    /// Speaker
    public static let speaker = String(localized: "speaker")

    /// Speaker Off
    public static let speakerOff = String(localized: "speaker_off")

    /// Speed
    public static let speed = String(localized: "speed")

    /// Record
    public static let startRecordingTake = String(localized: "start_recording_take")

    /// Start test
    public static let startTest = String(localized: "start_test")

    /// Stop recording
    public static let stopRecordingTake = String(localized: "stop_recording_take")

    /// Test Koe's voice
    public static let testKoeVoice = String(localized: "test_koe_voice")

    /// Test notification
    public static let testNotification = String(localized: "test_notification")

    /// Test voice
    public static let testVoice = String(localized: "test_voice")

    /// Transcribing...
    public static let transcribing = String(localized: "transcribing")

    /// Transcription error: {detail}
    public static func transcriptionError(detail: String) -> String {
        String(format: String(localized: "transcription_error"), detail)
    }

    /// Apple
    public static let ttsProviderApple = String(localized: "tts_provider_apple")

    /// Unmute
    public static let unmute = String(localized: "unmute")

    /// VAD not initialized
    public static let vadNotInitialized = String(localized: "vad_not_initialized")

    /// Voice
    public static let voice = String(localized: "voice")

    /// The microphone could not be recovered
    public static let voiceAudioRecoveryFailed = String(localized: "voice_audio_recovery_failed")

    /// Interrupt Koe by talking
    public static let voiceBargeIn = String(localized: "voice_barge_in")

    /// Talk while Koe speaks and it stops to listen to you. If it only hears an «okay» or its own voice, it carries on. It turns on after Koe has spoken for a few seconds, once it has learned to tell its own voice apart
    public static let voiceBargeInDescription = String(localized: "voice_barge_in_description")

    /// The microphone is busy: another app is using it.
    public static let voiceCaptureBusy = String(localized: "voice_capture_busy")

    /// The microphone was disconnected.
    public static let voiceCaptureDeviceLost = String(localized: "voice_capture_device_lost")

    /// The microphone could not be opened.
    public static let voiceCaptureFailed = String(localized: "voice_capture_failed")

    /// No microphone found. Connect one to use voice mode.
    public static let voiceCaptureNoDevice = String(localized: "voice_capture_no_device")

    /// The system does not let the app use the microphone.
    public static let voiceCapturePermissionDenied = String(localized: "voice_capture_permission_denied")

    /// The system's audio service stopped.
    public static let voiceCaptureServerLost = String(localized: "voice_capture_server_lost")

    /// Default
    public static let voiceDefault = String(localized: "voice_default")

    /// Voice error
    public static let voiceError = String(localized: "voice_error")

    /// Voice mode ran into a problem.
    public static let voiceFailureUnknown = String(localized: "voice_failure_unknown")

    /// The headphones disconnected: voice mode stopped.
    public static let voiceHeadphonesLost = String(localized: "voice_headphones_lost")

    /// I can't hear you. Is the microphone muted or the lid closed?
    public static let voiceHearingSilence = String(localized: "voice_hearing_silence")

    /// Voice services failed to load
    public static let voiceInitFailed = String(localized: "voice_init_failed")

    /// Keep the audio of what you say
    public static let voiceKeepAudio = String(localized: "voice_keep_audio")

    /// Saves each phrase and its transcript to review speech recognition. Both stay on this computer.
    public static let voiceKeepAudioDescription = String(localized: "voice_keep_audio_description")

    #if os(macOS) || os(iOS)
    /// Speech recognition for this language ({language}) isn’t downloaded on this device yet. Connect to the internet and try again.
    public static func voiceLanguageNotDownloaded(language: String) -> String {
        String(format: String(localized: "voice_language_not_downloaded"), language)
    }
    #endif

    #if os(macOS) || os(iOS)
    /// This device can’t recognize speech in this language ({language}). Choose another one in Settings › Conversation.
    public static func voiceLanguageUnsupported(language: String) -> String {
        String(format: String(localized: "voice_language_unsupported"), language)
    }
    #endif

    /// Microphone muted
    public static let voiceMicMuted = String(localized: "voice_mic_muted")

    /// Microphone muted · {state}
    public static func voiceMicMutedState(state: String) -> String {
        String(format: String(localized: "voice_mic_muted_state"), state)
    }

    /// Continue
    public static let voiceMicPromptContinue = String(localized: "voice_mic_prompt_continue")

    /// Voice mode
    public static let voiceMode = String(localized: "voice_mode")

    /// {language} · Voice {letter}
    public static func voiceName(language: String, letter: String) -> String {
        String(format: String(localized: "voice_name"), language, letter)
    }

    /// Needs internet: the text is sent away to be turned into speech
    public static let voiceNeedsInternet = String(localized: "voice_needs_internet")

    /// Speech recognition isn't available on this device right now. You can go on without voice and use KoeCode with the keyboard, and turn voice on later in Settings.
    public static let voiceNotAvailable = String(localized: "voice_not_available")

    /// Works offline
    public static let voiceOffline = String(localized: "voice_offline")

    /// Voice off
    public static let voicePhaseInactive = String(localized: "voice_phase_inactive")

    /// Listening
    public static let voicePhaseListening = String(localized: "voice_phase_listening")

    /// Permission pending
    public static let voicePhasePermission = String(localized: "voice_phase_permission")

    /// Processing
    public static let voicePhaseProcessing = String(localized: "voice_phase_processing")

    /// Speaking
    public static let voicePhaseSpeaking = String(localized: "voice_phase_speaking")

    /// Starting…
    public static let voicePhaseStarting = String(localized: "voice_phase_starting")

    /// Thinking
    public static let voicePhaseThinking = String(localized: "voice_phase_thinking")

    /// high quality
    public static let voiceQualityHigh = String(localized: "voice_quality_high")

    /// low quality
    public static let voiceQualityLow = String(localized: "voice_quality_low")

    /// normal quality
    public static let voiceQualityNormal = String(localized: "voice_quality_normal")

    /// very high quality
    public static let voiceQualityVeryHigh = String(localized: "voice_quality_very_high")

    /// Checking…
    public static let voiceRecognizerChecking = String(localized: "voice_recognizer_checking")

    /// There are no voices for this language.
    public static let voiceSettingsNoVoices = String(localized: "voice_settings_no_voices")

    /// Speech recognition
    public static let voiceSettingsRecognizer = String(localized: "voice_settings_recognizer")

    /// {speed}×
    public static func voiceSettingsSpeedValue(speed: String) -> String {
        String(format: String(localized: "voice_settings_speed_value"), speed)
    }

    /// End voice mode to try the voices.
    public static let voiceSettingsTestBusy = String(localized: "voice_settings_test_busy")

    /// {seconds} s
    public static func voiceSilenceValue(seconds: String) -> String {
        String(format: String(localized: "voice_silence_value"), seconds)
    }

    /// “{text}”
    public static func voiceTestHeard(text: String) -> String {
        String(format: String(localized: "voice_test_heard"), text)
    }

    /// Say something to Koe and check that Koe hears you and responds
    public static let voiceTestReady = String(localized: "voice_test_ready")

    /// Perfect, voice is working correctly
    public static let voiceTestSuccess = String(localized: "voice_test_success")

    /// the voice
    public static let voiceTestTheVoice = String(localized: "voice_test_the_voice")

    /// Voice Test
    public static let voiceTestTitle = String(localized: "voice_test_title")

    /// Transcription timed out
    public static let voiceTranscriptionTimeout = String(localized: "voice_transcription_timeout")

    /// Unmute microphone
    public static let voiceUnmuteMicrophone = String(localized: "voice_unmute_microphone")

    /// The voice detector could not load
    public static let voiceVadFailed = String(localized: "voice_vad_failed")

    /// {percent}%
    public static func voiceVolumeValue(percent: Int) -> String {
        String(format: String(localized: "voice_volume_value"), percent)
    }

    // MARK: - watch

    /// Clear the context of “{name}”?
    public static func watchClearConfirm(name: String) -> String {
        String(format: String(localized: "watch_clear_confirm"), name)
    }

    /// Opens the KoeCode voice remote
    public static let watchComplicationDescription = String(localized: "watch_complication_description")

    /// Not connected to the engine
    public static let watchMacDisconnected = String(localized: "watch_mac_disconnected")

    /// Open the iPhone app
    public static let watchOpenIphone = String(localized: "watch_open_iphone")
}
