// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/texts: do not edit. Regenerate with `go -C assets/texts run ./cmd/texts typescript`.

/** An argument of a text: a string, or a number, which @koe/texts writes in the language's format. */
export type TextArgument = string | number;

/**
 * The keys of ../assets/texts/source that reach the desktop app (assets/texts/README.md), each with its arguments
 * in the order of their declaration: `t(key, ...args)` takes exactly these. A plural's argument is a number.
 */
export interface TextArguments {
  /** About */
  readonly "about": readonly [];
  /** © 2026 Think Big Labs */
  readonly "about_copyright": readonly [];
  /** About Koe… */
  readonly "about_koe": readonly [];
  /** Its memory lives in {folder} */
  readonly "about_koe_memory": readonly [folder: TextArgument];
  /** In Japanese, a fox is called a kitsune 狐. In folklore, it is a clever spirit and a messenger between worlds.\n\nWe call ours Koe 声 / ko·e /, which means “voice” in Japanese. It plays the same role between you and your coding agents: carrying your words to them, and bringing their work back to you, out loud.\n\nBorn in a terminal, hence the pixels. */
  readonly "about_koe_story": readonly [];
  /** The voice that governs KoeCode */
  readonly "about_koe_tagline": readonly [];
  /** Version */
  readonly "about_version": readonly [];
  /** Code */
  readonly "account_code_placeholder": readonly [];
  /** Active {date} */
  readonly "account_device_active": readonly [date: TextArgument];
  /** This device */
  readonly "account_device_this": readonly [];
  /** Email address */
  readonly "account_email_placeholder": readonly [];
  /** Enter a full email address. */
  readonly "account_error_address": readonly [];
  /** This device's date and time are wrong. Correct them and try again. */
  readonly "account_error_clock": readonly [];
  /** This system has no keyring to keep the account in, so you cannot sign in. Pro needs one: on Linux, a secret service such as GNOME Keyring or KWallet. */
  readonly "account_error_no_store": readonly [];
  /** Something went wrong. Try again. */
  readonly "account_error_other": readonly [];
  /** Too many tries. Wait a few minutes and try again. */
  readonly "account_error_rate_limited": readonly [];
  /** Can't reach the KoeCode account service. Try again later. */
  readonly "account_error_unreachable": readonly [];
  /** That code is wrong or has expired. */
  readonly "account_error_wrong_code": readonly [];
  /** Device limit reached. Sign out on another device and request a new code. */
  readonly "account_failure_limit": readonly [];
  /** Too many tries. Wait a little and try again. */
  readonly "account_failure_rate_limited": readonly [];
  /** Can't reach the account service. Try again in a moment. */
  readonly "account_failure_unreachable": readonly [];
  /** Android */
  readonly "account_platform_android": readonly [];
  /** iPhone */
  readonly "account_platform_ios": readonly [];
  /** iPad */
  readonly "account_platform_ipados": readonly [];
  /** Linux */
  readonly "account_platform_linux": readonly [];
  /** Mac */
  readonly "account_platform_macos": readonly [];
  /** Windows */
  readonly "account_platform_windows": readonly [];
  /** Pro */
  readonly "account_pro": readonly [];
  /** KoeCode Pro */
  readonly "account_pro_title": readonly [];
  /** Send code */
  readonly "account_send_code": readonly [];
  /** Send another code */
  readonly "account_send_code_again": readonly [];
  /** Sign in */
  readonly "account_sign_in": readonly [];
  /** Sign Out */
  readonly "account_sign_out": readonly [];
  /** Signs out every app you signed in, and the web. */
  readonly "account_sign_out_everywhere_note": readonly [];
  /** This device's date is wrong, so Pro can't be checked. Correct the date and time. */
  readonly "account_state_clock_wrong": readonly [];
  /** Active */
  readonly "account_state_pro": readonly [];
  /** Active until {date} */
  readonly "account_state_pro_ends": readonly [date: TextArgument];
  /** Can't reach the account service. Pro comes back when it answers. */
  readonly "account_unreachable": readonly [];
  /** Activate microphone */
  readonly "activate_microphone": readonly [];
  /** Activate voice mode */
  readonly "activate_voice_mode": readonly [];
  /** Add */
  readonly "add_engine_add": readonly [];
  /** This engine already knows this computer: no PIN is needed. */
  readonly "add_engine_already_paired": readonly [];
  /** Checking the PIN… */
  readonly "add_engine_checking": readonly [];
  /** Continue only if you copied the link from the computer you want to link. */
  readonly "add_engine_confirm_hint": readonly [];
  /** Pair with {engine}? */
  readonly "add_engine_confirm_title": readonly [engine: TextArgument];
  /** Connecting to {address}… */
  readonly "add_engine_connecting": readonly [address: TextArgument];
  /** The engine's certificate is not the one seen when connecting. Nothing was saved. Try again. */
  readonly "add_engine_error_certificate_changed": readonly [];
  /** The link is no longer active. Request a new one on the other computer. */
  readonly "add_engine_error_closed_link": readonly [];
  /** The PIN is no longer active. Request a new code on the other computer. */
  readonly "add_engine_error_closed_pin": readonly [];
  /** The connection with the engine was lost while pairing. Nothing was saved. Try again. */
  readonly "add_engine_error_connection_lost": readonly [];
  /** The secure connection with the engine could not be set up. */
  readonly "add_engine_error_handshake": readonly [];
  /** This code expired or was already used. Request a new one on the other computer and try again. */
  readonly "add_engine_error_invalid_token": readonly [];
  /** The engine did not get this computer's certificate, so it cannot pair it. This is not a wrong PIN. Try again; if it keeps happening, restart the app. */
  readonly "add_engine_error_no_client_certificate": readonly [];
  /** The engine could not be paired. Try again. */
  readonly "add_engine_error_not_saved": readonly [];
  /** The server that answered is not the engine of this link: the fingerprint does not match. Nothing was sent. Check that you are on the right network and try again. */
  readonly "add_engine_error_not_the_engine": readonly [];
  /** The engine's identity could not be verified: the connection may not be with that engine, someone on this network may be in the middle. Nothing was saved. Pair with the engine's link instead. */
  readonly "add_engine_error_not_verified": readonly [];
  /** This engine and this app do not share a protocol version. Update KoeCode on the other computer or on this one. */
  readonly "add_engine_error_protocol": readonly [];
  /** The engine refused the pairing. Start again on the other computer. */
  readonly "add_engine_error_refused": readonly [];
  /** Cannot connect to the engine. Check that its computer is on and online. */
  readonly "add_engine_error_unreachable": readonly [];
  /** server.local or 192.168.1.20 */
  readonly "add_engine_host_placeholder": readonly [];
  /** This engine is already in your list. */
  readonly "add_engine_known_hint": readonly [];
  /** This engine was already paired with this computer: it was not added again. */
  readonly "add_engine_known_message": readonly [];
  /** {engine} is already in your list */
  readonly "add_engine_known_title": readonly [engine: TextArgument];
  /** Pairing with {engine}… */
  readonly "add_engine_linking": readonly [engine: TextArgument];
  /** Pairing with the engine… */
  readonly "add_engine_linking_unnamed": readonly [];
  /** The engine of this code is the one running on this computer: it is already in your list. */
  readonly "add_engine_own_message": readonly [];
  /** This is this computer's engine */
  readonly "add_engine_own_title": readonly [];
  /** The engine is connecting. Its sessions show up in the sidebar, in its own group. */
  readonly "add_engine_paired_message": readonly [];
  /** {engine} added */
  readonly "add_engine_paired_title": readonly [engine: TextArgument];
  /** PIN shown by the engine */
  readonly "add_engine_pin_field": readonly [];
  /** Show engines */
  readonly "add_engine_show_engines": readonly [];
  /** Start over */
  readonly "add_engine_start_over": readonly [];
  /** Engines cannot be added here: this window has no connection to the app's core. */
  readonly "add_engine_unavailable": readonly [];
  /** Use the link */
  readonly "add_engine_use_link": readonly [];
  /** Add engine */
  readonly "add_mac": readonly [];
  /** Agent */
  readonly "agent": readonly [];
  /** This agent can’t run unattended in plans. */
  readonly "agent_cannot_run_plans": readonly [];
  /** {agent} ({state}) */
  readonly "agent_choice_with_state": readonly [agent: TextArgument, state: TextArgument];
  /** That agent is no longer on this engine. */
  readonly "agent_gone": readonly [];
  /** It is the default agent; choose another one first. */
  readonly "agent_is_default_reason": readonly [];
  /** Last error */
  readonly "agent_last_error": readonly [];
  /** Known limitations */
  readonly "agent_limitations": readonly [];
  /** This agent cannot run plans. */
  readonly "agent_lock_no_plans": readonly [];
  /** Added by you */
  readonly "agent_mark_added_by_you": readonly [];
  /** Preview */
  readonly "agent_mark_preview": readonly [];
  /** Edits run without asking; commands ask. */
  readonly "agent_mode_accept_edits_detail": readonly [];
  /** Auto */
  readonly "agent_mode_auto": readonly [];
  /** The agent decides what runs without asking, with its own safety checks. */
  readonly "agent_mode_auto_detail": readonly [];
  /** Full access */
  readonly "agent_mode_bypass": readonly [];
  /** Nothing asks. Use with care. */
  readonly "agent_mode_bypass_detail": readonly [];
  /** Ask */
  readonly "agent_mode_default": readonly [];
  /** Asks before edits and commands. */
  readonly "agent_mode_default_detail": readonly [];
  /** Read only */
  readonly "agent_mode_plan": readonly [];
  /** Reads and plans, but changes nothing. */
  readonly "agent_mode_plan_detail": readonly [];
  /** Default */
  readonly "agent_model_agents_default": readonly [];
  /** No agent can run on this engine. */
  readonly "agent_none_available": readonly [];
  /** Install {agent} on the engine's computer to use it. */
  readonly "agent_not_installed_hint": readonly [agent: TextArgument];
  /** {agent} is not installed on the engine's computer. Install it there to create sessions with it. */
  readonly "agent_not_installed_note": readonly [agent: TextArgument];
  /** Remove {agent}? */
  readonly "agent_remove_confirm": readonly [agent: TextArgument];
  /** The change was not saved: {reason} */
  readonly "agent_settings_write_failed": readonly [reason: TextArgument];
  /** Show in New session */
  readonly "agent_show_in_new_session": readonly [];
  /** Sign in to {agent} with its own command on the engine's computer. */
  readonly "agent_sign_in_hint": readonly [agent: TextArgument];
  /** {agent} is not signed in. Sign in with its own command on the engine's computer, then choose it again. */
  readonly "agent_signed_out_note": readonly [agent: TextArgument];
  /** Not installed */
  readonly "agent_state_not_installed": readonly [];
  /** Not signed in */
  readonly "agent_state_signed_out": readonly [];
  /** Unavailable */
  readonly "agent_state_unavailable": readonly [];
  /** Agent Terminal */
  readonly "agent_terminal": readonly [];
  /** The agent's terminal closed */
  readonly "agent_terminal_closed": readonly [];
  /** This agent has no terminal */
  readonly "agent_terminal_unavailable": readonly [];
  /** {agent} cannot run on the engine now. */
  readonly "agent_unavailable_note": readonly [agent: TextArgument];
  /** Use in plans */
  readonly "agent_use_in_plans": readonly [];
  /** Command */
  readonly "agent_user_command": readonly [];
  /** {agent} — {status} */
  readonly "agent_with_status": readonly [agent: TextArgument, status: TextArgument];
  /** Add agent */
  readonly "agents_add_agent": readonly [];
  /** Command */
  readonly "agents_add_agent_command": readonly [];
  /** Add */
  readonly "agents_add_agent_confirm": readonly [];
  /** Name */
  readonly "agents_add_agent_name": readonly [];
  /** The command that starts it in ACP mode, such as “qwen --acp”. */
  readonly "agents_add_command_hint": readonly [];
  /** qwen --acp */
  readonly "agents_add_command_placeholder": readonly [];
  /** Add agent on {engine} */
  readonly "agents_add_in_engine": readonly [engine: TextArgument];
  /** For an agent missing from the list. It must be installed and support ACP. */
  readonly "agents_add_intro": readonly [];
  /** Qwen Code */
  readonly "agents_add_name_placeholder": readonly [];
  /** This connection cannot add agents to this engine. */
  readonly "agents_add_unavailable": readonly [];
  /** It’s on the list and ready for new sessions. */
  readonly "agents_added_hint": readonly [];
  /** Find agents */
  readonly "agents_check_again": readonly [];
  /** Couldn’t add agent */
  readonly "agents_check_failed": readonly [];
  /** Added {agent} */
  readonly "agents_check_success": readonly [agent: TextArgument];
  /** Checking that it works… */
  readonly "agents_checking_command": readonly [];
  /** Co-authorship */
  readonly "agents_co_authorship": readonly [];
  /** On commits and pull requests. Applies to all agents. */
  readonly "agents_co_authorship_footer": readonly [];
  /** Credit the agent as co-author */
  readonly "agents_co_authorship_toggle": readonly [];
  /** Agent for plans */
  readonly "agents_default_plan_agent": readonly [];
  /** Agent for new sessions */
  readonly "agents_default_session_agent": readonly [];
  /** Default model */
  readonly "agents_default_summary": readonly [];
  /** Defaults */
  readonly "agents_defaults_section": readonly [];
  /** No other agent is installed on this engine. */
  readonly "agents_detected_none": readonly [];
  /** Effort */
  readonly "agents_effort": readonly [];
  /** {level} effort */
  readonly "agents_effort_summary": readonly [level: TextArgument];
  /** Engine */
  readonly "agents_engine": readonly [];
  /** Hidden in New Session */
  readonly "agents_hidden_summary": readonly [];
  /** Agents on {engine} */
  readonly "agents_in_engine": readonly [engine: TextArgument];
  /** The agent Koe uses. Only compatible agents appear. */
  readonly "agents_koe_hint": readonly [];
  /** The engine's agents could not be read. */
  readonly "agents_load_failed": readonly [];
  /** Loading the agents… */
  readonly "agents_loading": readonly [];
  /** this computer */
  readonly "agents_local_context": readonly [];
  /** Model */
  readonly "agents_model_label": readonly [];
  /** Pair an engine to see its agents. */
  readonly "agents_no_engine": readonly [];
  /** No agent is available on this engine. Install one on the engine's computer, then press «Verify again». */
  readonly "agents_none_available": readonly [];
  /** No new agents */
  readonly "agents_none_new": readonly [];
  /** {agent} (not available) */
  readonly "agents_not_offered": readonly [agent: TextArgument];
  /** The engine is not connected: this is what it said last, and nothing can be changed until it comes back. */
  readonly "agents_offline": readonly [];
  /** Other agents */
  readonly "agents_other_agents": readonly [];
  /** Permissions */
  readonly "agents_permissions_label": readonly [];
  /** Agent of plans */
  readonly "agents_plan_agent": readonly [];
  /** For steps without an agent of their own. */
  readonly "agents_plan_hint": readonly [];
  /** Excluded from plans */
  readonly "agents_plans_summary": readonly [];
  /** This connection cannot change the agents' settings of this engine. */
  readonly "agents_read_only": readonly [];
  /** Remove agent… */
  readonly "agents_remove_action": readonly [];
  /** Remove */
  readonly "agents_remove_button": readonly [];
  /** Saved sessions using this agent will no longer start. The program stays installed. */
  readonly "agents_remove_detail": readonly [];
  /** This connection cannot remove agents from this engine right now. */
  readonly "agents_remove_unavailable": readonly [];
  /** Searching… */
  readonly "agents_searching_now": readonly [];
  /** Agent of new sessions */
  readonly "agents_session_agent": readonly [];
  /** Selected when you create a session. */
  readonly "agents_session_hint": readonly [];
  /** Agents */
  readonly "agents_settings_title": readonly [];
  /** Approve the series */
  readonly "alert_option_approve_series": readonly [];
  /** Not yet */
  readonly "alert_option_not_yet": readonly [];
  /** Could not answer “{answer}”: {reason} */
  readonly "alert_reply_failed": readonly [answer: TextArgument, reason: TextArgument];
  /** It was already answered. */
  readonly "alert_reply_settled": readonly [];
  /** They cannot be changed with no engine connected: the engine keeps them. */
  readonly "alerts_switches_no_engine": readonly [];
  /** All ready */
  readonly "all_ready": readonly [];
  /** All set */
  readonly "all_setup": readonly [];
  /** You’re ready to start coding with your voice. */
  readonly "all_setup_subtitle": readonly [];
  /** Allow */
  readonly "allow": readonly [];
  /** Always */
  readonly "always": readonly [];
  /** Clear the drawing */
  readonly "annotation_clear": readonly [];
  /** The screenshot couldn't be prepared to send. */
  readonly "annotation_not_prepared": readonly [];
  /** Stroke width */
  readonly "annotation_stroke_width": readonly [];
  /** Drawing tools */
  readonly "annotation_tools": readonly [];
  /** Undo */
  readonly "annotation_undo": readonly [];
  /** KoeCode */
  readonly "app_name": readonly [];
  /** KoeCode version */
  readonly "app_version_label": readonly [];
  /** Appearance */
  readonly "appearance": readonly [];
  /** Asks for permission */
  readonly "attention_permission": readonly [];
  /** Has a question */
  readonly "attention_question": readonly [];
  /** Replied */
  readonly "attention_replied": readonly [];
  /** Waiting for you */
  readonly "attention_waiting": readonly [];
  /** Activate voice mode automatically */
  readonly "auto_activate_voice": readonly [];
  /** Check for updates automatically */
  readonly "auto_update_check": readonly [];
  /** All projects */
  readonly "autonomy_log_all_projects": readonly [];
  /** Answer: {answer} */
  readonly "autonomy_log_answer": readonly [answer: TextArgument];
  /** On {device} · {time} */
  readonly "autonomy_log_answered_on": readonly [device: TextArgument, time: TextArgument];
  /** It closed itself when what it waited for happened */
  readonly "autonomy_log_closed_by_event": readonly [];
  /** Koe resolved it */
  readonly "autonomy_log_closed_by_koe": readonly [];
  /** Session {session} resolved it */
  readonly "autonomy_log_closed_by_session": readonly [session: TextArgument];
  /** You closed it on {device} */
  readonly "autonomy_log_closed_by_user": readonly [device: TextArgument];
  /** You closed it */
  readonly "autonomy_log_closed_by_you": readonly [];
  /** Added */
  readonly "autonomy_log_context_added": readonly [];
  /** After */
  readonly "autonomy_log_context_after": readonly [];
  /** Before */
  readonly "autonomy_log_context_before": readonly [];
  /** Changes to the context */
  readonly "autonomy_log_context_changes": readonly [];
  /** The context was cleared. */
  readonly "autonomy_log_context_cleared": readonly [];
  /** (empty) */
  readonly "autonomy_log_context_empty": readonly [];
  /** {count, plural, one {… {count} line unchanged} other {… {count} lines unchanged}} */
  readonly "autonomy_log_context_folded": readonly [count: number];
  /** Hide the change */
  readonly "autonomy_log_context_hide": readonly [];
  /** {mark} {line} */
  readonly "autonomy_log_context_line": readonly [mark: TextArgument, line: TextArgument];
  /** Removed */
  readonly "autonomy_log_context_removed": readonly [];
  /** Show the change */
  readonly "autonomy_log_context_show": readonly [];
  /** Show it all */
  readonly "autonomy_log_context_show_all": readonly [];
  /** The project still has no context. */
  readonly "autonomy_log_context_unchanged": readonly [];
  /** The project had no context before. */
  readonly "autonomy_log_context_was_empty": readonly [];
  /** You answered: {title} */
  readonly "autonomy_log_decision_answered": readonly [title: TextArgument];
  /** Asked you: {title} */
  readonly "autonomy_log_decision_posted": readonly [title: TextArgument];
  /** Resolved without you: {title} */
  readonly "autonomy_log_decision_resolved": readonly [title: TextArgument];
  /** Withdrew the question: {title} */
  readonly "autonomy_log_decision_withdrawn": readonly [title: TextArgument];
  /** Koe wrote to {session} */
  readonly "autonomy_log_delegation": readonly [session: TextArgument];
  /** Koe tried to write to {session} */
  readonly "autonomy_log_delegation_refused": readonly [session: TextArgument];
  /** I didn't agree */
  readonly "autonomy_log_disagree": readonly [];
  /** Tell Koe what you would have done. It will keep it as a preference for next time. */
  readonly "autonomy_log_disagree_message": readonly [];
  /** What you would have done */
  readonly "autonomy_log_disagree_placeholder": readonly [];
  /** Send to Koe */
  readonly "autonomy_log_disagree_send": readonly [];
  /** You didn't agree */
  readonly "autonomy_log_disagree_title": readonly [];
  /** Koe hasn't done anything on its own yet. */
  readonly "autonomy_log_empty": readonly [];
  /** Go to session */
  readonly "autonomy_log_go_to_session": readonly [];
  /** Koe imitation in {session} */
  readonly "autonomy_log_imitation": readonly [session: TextArgument];
  /** Show more */
  readonly "autonomy_log_load_more": readonly [];
  /** Review */
  readonly "autonomy_log_look": readonly [];
  /** Dropped before it was delivered */
  readonly "autonomy_log_outcome_discarded": readonly [];
  /** Expired without being delivered */
  readonly "autonomy_log_outcome_expired": readonly [];
  /** Imitation: someone typed Koe's header without going through KoeCode */
  readonly "autonomy_log_outcome_imitation": readonly [];
  /** Queued: the session was busy */
  readonly "autonomy_log_outcome_queued": readonly [];
  /** Refused: the engine didn't let it through */
  readonly "autonomy_log_outcome_refused": readonly [];
  /** Typed into the session, not confirmed yet */
  readonly "autonomy_log_outcome_sent": readonly [];
  /** Delivered and verified by the session */
  readonly "autonomy_log_outcome_verified": readonly [];
  /** You paused Koe */
  readonly "autonomy_log_paused": readonly [];
  /** Tried to integrate plan {plan} */
  readonly "autonomy_log_plan_integrate_refused": readonly [plan: TextArgument];
  /** Integrated plan {plan} */
  readonly "autonomy_log_plan_integrated": readonly [plan: TextArgument];
  /** Tried to start plan {plan} */
  readonly "autonomy_log_plan_start_refused": readonly [plan: TextArgument];
  /** Started plan {plan} */
  readonly "autonomy_log_plan_started": readonly [plan: TextArgument];
  /** Project */
  readonly "autonomy_log_project": readonly [];
  /** {session} changed the context of {project} */
  readonly "autonomy_log_project_context": readonly [session: TextArgument, project: TextArgument];
  /** Why: {reason} */
  readonly "autonomy_log_reason": readonly [reason: TextArgument];
  /** Koe decides again */
  readonly "autonomy_log_resumed": readonly [];
  /** What Koe did */
  readonly "autonomy_log_title": readonly [];
  /** a project */
  readonly "autonomy_log_unknown_project": readonly [];
  /** Koe woke up (events: {count}) */
  readonly "autonomy_log_wake": readonly [count: TextArgument];
  /** Unread answer */
  readonly "awaiting_reply": readonly [];
  /** Back */
  readonly "back": readonly [];
  /** Back to {place} */
  readonly "back_to": readonly [place: TextArgument];
  /** Back to {place} (Esc or {shortcut}) */
  readonly "back_to_shortcut": readonly [place: TextArgument, shortcut: TextArgument];
  /** agent dialog */
  readonly "block_reason_agent_dialog": readonly [];
  /** the agent exited */
  readonly "block_reason_agent_exited": readonly [];
  /** auto mode denied an action */
  readonly "block_reason_auto_mode_denied": readonly [];
  /** sign-in required */
  readonly "block_reason_credentials": readonly [];
  /** message not delivered */
  readonly "block_reason_message_not_delivered": readonly [];
  /** No connection to the agent’s service */
  readonly "block_reason_network": readonly [];
  /** its plan needs something */
  readonly "block_reason_plan_needs_attention": readonly [];
  /** service down */
  readonly "block_reason_service": readonly [];
  /** startup dialog */
  readonly "block_reason_startup_dialog": readonly [];
  /** out of credits or usage limit */
  readonly "block_reason_usage_limit": readonly [];
  /** This account already has Pro. */
  readonly "buying_error_already_entitled": readonly [];
  /** No payment arrived before the payment page expired. If you paid, Pro arrives in this account within a few minutes. */
  readonly "buying_error_no_payment": readonly [];
  /** The payment service is not available right now. Try again in a few minutes. */
  readonly "buying_error_stripe_unavailable": readonly [];
  /** That plan is not offered. Choose the other one, or update KoeCode. */
  readonly "buying_error_unknown_plan": readonly [];
  /** The payment page's address was not Stripe's, so it was not opened. */
  readonly "buying_error_untrusted_page": readonly [];
  /** Get Pro */
  readonly "buying_get_pro": readonly [];
  /** Cancel */
  readonly "cancel": readonly [];
  /** Encoding error */
  readonly "cert_encoding_failed": readonly [];
  /** Error generating certificate */
  readonly "cert_generation_failed": readonly [];
  /** Identity not found */
  readonly "cert_identity_not_found": readonly [];
  /** Invalid certificate */
  readonly "cert_invalid": readonly [];
  /** Error generating private key */
  readonly "cert_key_generation_failed": readonly [];
  /** Keychain error: {status} */
  readonly "cert_keychain_error": readonly [status: TextArgument];
  /** Answer it in the agent's terminal */
  readonly "chat_answer_in_terminal": readonly [];
  /** Approve the plan and continue */
  readonly "chat_approve_plan": readonly [];
  /** Offline: sent when it's back */
  readonly "chat_bar_offline_hint": readonly [];
  /** Transcribing… */
  readonly "chat_bar_transcribing": readonly [];
  /** No connection to the engine: what you send waits in the queue and goes when it is back. */
  readonly "chat_composer_offline": readonly [];
  /** Copy selection */
  readonly "chat_copy_selection": readonly [];
  /** No messages yet */
  readonly "chat_empty": readonly [];
  /** The engine of the session «{session}» was removed: its chat was closed */
  readonly "chat_engine_gone": readonly [session: TextArgument];
  /** Error */
  readonly "chat_error": readonly [];
  /** The history could not be loaded */
  readonly "chat_history_failed": readonly [];
  /** Attach image */
  readonly "chat_image_attach": readonly [];
  /** Preparing images */
  readonly "chat_image_busy": readonly [];
  /** This connection to the agent doesn't support images */
  readonly "chat_image_channel_unsupported": readonly [];
  /** Image expired */
  readonly "chat_image_expired": readonly [];
  /** Files */
  readonly "chat_image_files": readonly [];
  /** You can attach up to 16 images */
  readonly "chat_image_limit": readonly [];
  /** Couldn't load the image */
  readonly "chat_image_load_failed": readonly [];
  /** Not delivered */
  readonly "chat_image_not_delivered": readonly [];
  /** The engine couldn't save the image */
  readonly "chat_image_not_saved": readonly [];
  /** Enlarge image */
  readonly "chat_image_open": readonly [];
  /** Enlarge image {position} */
  readonly "chat_image_open_at": readonly [position: TextArgument];
  /** Photos */
  readonly "chat_image_photos": readonly [];
  /** Check the image format and size */
  readonly "chat_image_refused": readonly [];
  /** Remove image {position} */
  readonly "chat_image_remove_at": readonly [position: TextArgument];
  /** Remove from message */
  readonly "chat_image_remove_from_message": readonly [];
  /** The message is too large. Shorten the text or remove images. */
  readonly "chat_image_too_large": readonly [];
  /** This session can’t receive images yet */
  readonly "chat_image_unavailable": readonly [];
  /** Load earlier messages */
  readonly "chat_load_older": readonly [];
  /** Message the agent */
  readonly "chat_message_hint": readonly [];
  /** This is the beginning of the conversation */
  readonly "chat_no_older": readonly [];
  /** Chat only */
  readonly "chat_only": readonly [];
  /** This session has no terminal. Use the chat. */
  readonly "chat_only_help": readonly [];
  /** Session {position} of {total} */
  readonly "chat_page_position": readonly [position: TextArgument, total: TextArgument];
  /** A background task */
  readonly "chat_peer_background_task": readonly [];
  /** Message from */
  readonly "chat_peer_from": readonly [];
  /** A subagent */
  readonly "chat_peer_subagent": readonly [];
  /** Message to */
  readonly "chat_peer_to": readonly [];
  /** The agent made a plan and waits for you. Approving it lets the agent work on it. */
  readonly "chat_plan_mode_detail": readonly [];
  /** Plan ready */
  readonly "chat_plan_ready": readonly [];
  /** The agent has finished its plan. Approve it and it starts working on it. */
  readonly "chat_plan_ready_message": readonly [];
  /** Send */
  readonly "chat_send": readonly [];
  /** The session «{session}» was deleted: its chat was closed */
  readonly "chat_session_gone": readonly [session: TextArgument];
  /** Turn started in the background */
  readonly "chat_status_background_turn": readonly [];
  /** Cancelled by the user */
  readonly "chat_status_cancelled": readonly [];
  /** Context compacted */
  readonly "chat_status_compacted": readonly [];
  /** Context cleared */
  readonly "chat_status_context_cleared": readonly [];
  /** The turn could not be stopped */
  readonly "chat_stop_failed": readonly [];
  /** An item this version of the app cannot show ({kind}) */
  readonly "chat_unknown_item": readonly [kind: TextArgument];
  /** The conversation shows here once its engine is connected. */
  readonly "chat_waiting_message": readonly [];
  /** Choose... */
  readonly "choose": readonly [];
  /** Choose folder… */
  readonly "choose_project_root_folder": readonly [];
  /** Claude Code */
  readonly "claude_code": readonly [];
  /** Clear context */
  readonly "clear_context": readonly [];
  /** Clear */
  readonly "clear_short": readonly [];
  /** Close */
  readonly "close": readonly [];
  /** Close session */
  readonly "close_session": readonly [];
  /** The agent is currently working. Are you sure you want to close this session? */
  readonly "close_session_processing_confirm": readonly [];
  /** Close terminal */
  readonly "close_terminal": readonly [];
  /** This will close the terminal and terminate any running processes. */
  readonly "close_terminal_confirm": readonly [];
  /** Collapsed */
  readonly "collapsed": readonly [];
  /** Compacting context... */
  readonly "compacting_context": readonly [];
  /** Compacting session. */
  readonly "compacting_session": readonly [];
  /** Connect */
  readonly "connect": readonly [];
  /** Connect now */
  readonly "connect_now": readonly [];
  /** Connected */
  readonly "connected": readonly [];
  /** Connecting… */
  readonly "connecting": readonly [];
  /** IP address */
  readonly "connection_address_ip": readonly [];
  /** Local name */
  readonly "connection_address_local_name": readonly [];
  /** Computer name */
  readonly "connection_address_short_name": readonly [];
  /** Addresses advertised by the engine */
  readonly "connection_addresses": readonly [];
  /** Check that its computer is on and online. KoeCode will keep trying. */
  readonly "connection_check_engine": readonly [];
  /** Check that their computers are on and online. KoeCode will keep trying. */
  readonly "connection_check_engines": readonly [];
  /** Cannot connect to {name} */
  readonly "connection_failed_engine": readonly [name: TextArgument];
  /** Cannot connect to your engines */
  readonly "connection_failed_engines": readonly [];
  /** This device is offline */
  readonly "connection_no_network": readonly [];
  /** KoeCode will connect as soon as it is back. */
  readonly "connection_no_network_advice": readonly [];
  /** Pair it again with a new code or link. */
  readonly "connection_pair_again": readonly [];
  /** Connected through */
  readonly "connection_path": readonly [];
  /** Direct connection · local network */
  readonly "connection_path_lan": readonly [];
  /** {route} · {duration} ago */
  readonly "connection_path_last": readonly [route: TextArgument, duration: TextArgument];
  /** {route} · just now */
  readonly "connection_path_recent": readonly [route: TextArgument];
  /** From any network · direct */
  readonly "connection_path_tailcat_direct": readonly [];
  /** From any network · via relay */
  readonly "connection_path_tailcat_relay": readonly [];
  /** Tailscale */
  readonly "connection_path_tailscale": readonly [];
  /** Direct connection · {vpn} */
  readonly "connection_path_vpn": readonly [vpn: TextArgument];
  /** Open Settings to see what each one needs. */
  readonly "connection_see_settings": readonly [];
  /** Apply changes */
  readonly "connection_settings_confirm": readonly [];
  /** This device does not have permission to change the engine’s connections. */
  readonly "connection_settings_denied": readonly [];
  /** This change may disconnect this device. You may need to change settings on the computer running the engine to reconnect. */
  readonly "connection_settings_disconnect": readonly [];
  /** Engine connections */
  readonly "connection_settings_engine": readonly [];
  /** Only this computer will be able to use the engine */
  readonly "connection_settings_local_only": readonly [];
  /** Other devices will lose access. You can only restore it on the computer running the engine. */
  readonly "connection_settings_local_warning": readonly [];
  /** Connection lost. Check the engine settings when you reconnect. */
  readonly "connection_settings_lost": readonly [];
  /** This engine does not use KoeCode servers to connect */
  readonly "connection_settings_private": readonly [];
  /** Could not load the engine’s connection settings. */
  readonly "connection_settings_read_failed": readonly [];
  /** These settings affect all devices linked to the engine. */
  readonly "connection_settings_scope": readonly [];
  /** Connections */
  readonly "connection_settings_title": readonly [];
  /** Update KoeCode on this device. */
  readonly "connection_update_app": readonly [];
  /** en */
  readonly "content_language": readonly [];
  /** Overlay performance HUD */
  readonly "content_overlay_debug_hud": readonly [];
  /** Frame rate */
  readonly "content_overlay_frame_rate": readonly [];
  /** 24 fps */
  readonly "content_overlay_frame_rate_24": readonly [];
  /** 30 fps */
  readonly "content_overlay_frame_rate_30": readonly [];
  /** Video */
  readonly "content_overlay_header": readonly [];
  /** No camera selected */
  readonly "content_overlay_no_camera_placeholder": readonly [];
  /** Overlay */
  readonly "content_overlay_preview_button": readonly [];
  /** Resolution */
  readonly "content_overlay_resolution": readonly [];
  /** 1080p */
  readonly "content_overlay_resolution_1080p": readonly [];
  /** 720p */
  readonly "content_overlay_resolution_720p": readonly [];
  /** Listening… */
  readonly "content_overlay_status_listening": readonly [];
  /** Speaking… */
  readonly "content_overlay_status_speaking": readonly [];
  /** Thinking… */
  readonly "content_overlay_status_thinking": readonly [];
  /** Check that KoeCode understands you */
  readonly "conversation_check": readonly [];
  /** Say a sentence and KoeCode repeats it back. */
  readonly "conversation_check_hint": readonly [];
  /** Download… */
  readonly "conversation_download": readonly [];
  /** Turn off when headphones disconnect */
  readonly "conversation_headphones": readonly [];
  /** Keeps the conversation from playing through the speakers. */
  readonly "conversation_headphones_hint": readonly [];
  /** When you speak */
  readonly "conversation_input": readonly [];
  /** Tell Koe apart from other sessions. */
  readonly "conversation_koe_hint": readonly [];
  /** For understanding you and speaking to you. */
  readonly "conversation_language_hint": readonly [];
  /** Start in voice mode when opening KoeCode */
  readonly "conversation_launch": readonly [];
  /** Speak right away without pressing the button. */
  readonly "conversation_launch_hint": readonly [];
  /** Manage… */
  readonly "conversation_manage": readonly [];
  /** Download or delete voices. */
  readonly "conversation_manage_hint": readonly [];
  /** Download it to speak */
  readonly "conversation_need_recognizer": readonly [];
  /** Download a voice to hear replies */
  readonly "conversation_need_voice": readonly [];
  /** Play a sound when another session finishes */
  readonly "conversation_notify": readonly [];
  /** Plays in voice mode, even when you’re in another session. */
  readonly "conversation_notify_hint": readonly [];
  /** Download voices once and use them offline. */
  readonly "conversation_offline": readonly [];
  /** Read the last message when returning */
  readonly "conversation_read": readonly [];
  /** When you open a session with a new message. */
  readonly "conversation_read_hint": readonly [];
  /** the speech recognizer */
  readonly "conversation_recognizer_name": readonly [];
  /** When KoeCode replies */
  readonly "conversation_reply": readonly [];
  /** Same voice */
  readonly "conversation_same": readonly [];
  /** These voices share the download and will also be deleted: {voices}. */
  readonly "conversation_shared_many": readonly [voices: TextArgument];
  /** This also deletes {voices} because they share a download. */
  readonly "conversation_shared_one": readonly [voices: TextArgument];
  /** Send after a pause of */
  readonly "conversation_silence": readonly [];
  /** Shorter pauses get a quicker reply. Longer ones give you time to think. */
  readonly "conversation_silence_hint": readonly [];
  /** Sounds */
  readonly "conversation_sounds": readonly [];
  /** When you start and stop speaking */
  readonly "conversation_speech_volume": readonly [];
  /** Voice mode sounds */
  readonly "conversation_tones": readonly [];
  /** Short tones let you know what’s happening without looking. */
  readonly "conversation_tones_hint": readonly [];
  /** When using tools */
  readonly "conversation_tool_volume": readonly [];
  /** Show what I say as I speak */
  readonly "conversation_transcript": readonly [];
  /** See the text before it’s sent. */
  readonly "conversation_transcript_hint": readonly [];
  /** Switch voice between devices */
  readonly "conversation_transfer": readonly [];
  /** Turning it on here turns it off on the other device. */
  readonly "conversation_transfer_hint": readonly [];
  /** Test… */
  readonly "conversation_try": readonly [];
  /** Voices on this computer */
  readonly "conversation_voices": readonly [];
  /** While working */
  readonly "conversation_work_volume": readonly [];
  /** Copy */
  readonly "copy_message": readonly [];
  /** Could not transcribe. Please try again. */
  readonly "could_not_transcribe": readonly [];
  /** Create */
  readonly "create": readonly [];
  /** Create session */
  readonly "create_session": readonly [];
  /** This engine has no agent ready to run. */
  readonly "create_session_agent_none": readonly [];
  /** Loading the engine's agents… */
  readonly "create_session_agents_loading": readonly [];
  /** Could not create the session */
  readonly "create_session_failed_title": readonly [];
  /** The folder's absolute path on the engine's machine. */
  readonly "create_session_folder_note": readonly [];
  /** Optional: the folder's name by default */
  readonly "create_session_name_hint": readonly [];
  /** Custom image… */
  readonly "custom_image": readonly [];
  /** Step {step} of 5 failed: {what}. KoeCode already runs on the engine, but some projects or data from the previous version may be missing: it will try again the next time it starts. */
  readonly "cut_over_failed_message": readonly [step: TextArgument, what: TextArgument];
  /** Could not move to the engine */
  readonly "cut_over_failed_title": readonly [];
  /** KoeCode now runs on the engine, but it could not take along the key your devices were paired with. Pair each iPhone and iPad again with “Pair device”. */
  readonly "cut_over_repair_message": readonly [];
  /** Pair your iPhones and iPads again */
  readonly "cut_over_repair_title": readonly [];
  /** remove the previous version's hooks and open the engine to your devices */
  readonly "cut_over_step_hand_over": readonly [];
  /** hand the Mac's identity to the engine */
  readonly "cut_over_step_identity": readonly [];
  /** import the projects and the data */
  readonly "cut_over_step_import": readonly [];
  /** bring Koe to the engine */
  readonly "cut_over_step_koe": readonly [];
  /** record that the move is done */
  readonly "cut_over_step_marker": readonly [];
  /** This version of KoeCode on the Mac only connects with the same version on iPhone and iPad. Update them from the App Store to keep using them with this Mac. */
  readonly "cut_over_update_devices_message": readonly [];
  /** Update KoeCode on your iPhones and iPads */
  readonly "cut_over_update_devices_title": readonly [];
  /** Audio route FSM: {count} transitions */
  readonly "debug_audio_route_fsm_transitions": readonly [count: TextArgument];
  /** Bug Report */
  readonly "debug_bug_report": readonly [];
  /** Clear events */
  readonly "debug_clear_events": readonly [];
  /** Copied */
  readonly "debug_copied": readonly [];
  /** Copy all events */
  readonly "debug_copy_all_events": readonly [];
  /** Copy the {name} dump to the clipboard */
  readonly "debug_copy_fsm_dump": readonly [name: TextArgument];
  /** Copy */
  readonly "debug_copy_report": readonly [];
  /** Duration */
  readonly "debug_duration": readonly [];
  /** Events: {count} */
  readonly "debug_event_count": readonly [count: TextArgument];
  /** FSM capture */
  readonly "debug_fsm_capture": readonly [];
  /** FSM transitions from every connected device */
  readonly "debug_fsm_capture_description": readonly [];
  /** FSM events ({count}) */
  readonly "debug_fsm_events": readonly [count: TextArgument];
  /** BlockingWork in flight */
  readonly "debug_health_blocking_work": readonly [];
  /** Captures */
  readonly "debug_health_captures": readonly [];
  /** Child processes */
  readonly "debug_health_children": readonly [];
  /** Cooperative pool */
  readonly "debug_health_cooperative_pool": readonly [];
  /** Descriptors */
  readonly "debug_health_descriptors": readonly [];
  /** GCD pool */
  readonly "debug_health_dispatch_pool": readonly [];
  /** Engine client (last message) */
  readonly "debug_health_engine_client": readonly [];
  /** Main thread (worst in the last minute) */
  readonly "debug_health_main_thread": readonly [];
  /** {megabytes} MB */
  readonly "debug_health_megabytes": readonly [megabytes: TextArgument];
  /** Memory */
  readonly "debug_health_memory": readonly [];
  /** {milliseconds} ms */
  readonly "debug_health_milliseconds": readonly [milliseconds: TextArgument];
  /** None */
  readonly "debug_health_no_captures": readonly [];
  /** not connected */
  readonly "debug_health_not_connected": readonly [];
  /** {value} of {limit} */
  readonly "debug_health_of_limit": readonly [value: TextArgument, limit: TextArgument];
  /** Stuck now */
  readonly "debug_health_stuck": readonly [];
  /** Threads */
  readonly "debug_health_threads": readonly [];
  /** Health */
  readonly "debug_health_title": readonly [];
  /** Ignored */
  readonly "debug_ignored": readonly [];
  /** Ignored events (no transition defined) */
  readonly "debug_ignored_events_help": readonly [];
  /** Last transition */
  readonly "debug_last_transition": readonly [];
  /** No events: use voice on any device while the panel is open */
  readonly "debug_no_fsm_events": readonly [];
  /** No ignored events */
  readonly "debug_no_ignored_events": readonly [];
  /** Debug panel */
  readonly "debug_panel": readonly [];
  /** Debug */
  readonly "debug_panel_title": readonly [];
  /** REC */
  readonly "debug_recording": readonly [];
  /** Share */
  readonly "debug_share_report": readonly [];
  /** Start capture */
  readonly "debug_start_capture": readonly [];
  /** Stop & share */
  readonly "debug_stop_and_share": readonly [];
  /** Transitions: {count} */
  readonly "debug_transition_count": readonly [count: TextArgument];
  /** Transitions */
  readonly "debug_transitions": readonly [];
  /** Voice FSM: {count} transitions */
  readonly "debug_voice_fsm_transitions": readonly [count: TextArgument];
  /** Blocking */
  readonly "decision_blocking": readonly [];
  /** Something is stopped until you answer */
  readonly "decision_blocking_detail": readonly [];
  /** View plan */
  readonly "decision_open_plan": readonly [];
  /** Why Koe recommends it: {reason} */
  readonly "decision_recommendation_reason": readonly [reason: TextArgument];
  /** Delete */
  readonly "delete": readonly [];
  /** Delete project */
  readonly "delete_project": readonly [];
  /** Delete all */
  readonly "delete_project_and_sessions": readonly [];
  /** The main session is deleted with the project. The project's tasks and knowledge base go to the Trash and its processes are removed, even if you keep the other sessions. What do you want to do with them? */
  readonly "delete_project_confirm": readonly [];
  /** Keep the others */
  readonly "delete_project_keep_sessions": readonly [];
  /** Delete session */
  readonly "delete_session": readonly [];
  /** Remove ''{name}' from KoeCode? Its folder and its conversations are kept: you can pick them up with /resume from another session of the same folder. */
  readonly "delete_session_confirm_named": readonly [name: TextArgument];
  /** Delivered */
  readonly "delivery_delivered": readonly [];
  /** Queued until it reconnects */
  readonly "delivery_queued": readonly [];
  /** Received */
  readonly "delivery_received": readonly [];
  /** Sending… */
  readonly "delivery_sending": readonly [];
  /** Deny */
  readonly "deny": readonly [];
  /** The agent opened a page for you. Tap to see it. */
  readonly "device_page_opened_text": readonly [];
  /** Page opened: {title} */
  readonly "device_page_opened_title": readonly [title: TextArgument];
  /** The agent asks to show this session. Click to open it. */
  readonly "device_session_asked_text": readonly [];
  /** Open {session} */
  readonly "device_session_asked_title": readonly [session: TextArgument];
  /** the session */
  readonly "device_session_asked_unnamed": readonly [];
  /** Open link */
  readonly "device_url_asked_title": readonly [];
  /** Android tablet */
  readonly "devices_client_android_tablet": readonly [];
  /** Command line */
  readonly "devices_client_cli": readonly [];
  /** Desktop app */
  readonly "devices_client_desktop": readonly [];
  /** Mac app */
  readonly "devices_client_mac": readonly [];
  /** Web */
  readonly "devices_client_web": readonly [];
  /** {count} devices */
  readonly "devices_connected": readonly [count: TextArgument];
  /** Devices: {devices} */
  readonly "devices_indicator_label": readonly [devices: TextArgument];
  /** The engine could not give the list of devices. It is asked for again by itself. */
  readonly "devices_list_failed": readonly [];
  /** Asking the engine for the list… */
  readonly "devices_loading": readonly [];
  /** This computer's engine is not available. The paired devices show as soon as it connects. */
  readonly "devices_no_engine": readonly [];
  /** No paired devices */
  readonly "devices_none_paired": readonly [];
  /** The engine could not unpair it. */
  readonly "devices_revoke_error_generic": readonly [];
  /** The engine did not recognize that device. */
  readonly "devices_revoke_error_invalid": readonly [];
  /** This computer's engine is not connected. Try again when it connects. */
  readonly "devices_revoke_error_not_connected": readonly [];
  /** Paired devices */
  readonly "devices_section": readonly [];
  /** The {count} paired devices will no longer be able to use this computer's engine, and their connections will close. To use them again you will have to link them again. */
  readonly "devices_unpair_all_message": readonly [count: TextArgument];
  /** {device} will no longer be able to use this computer's engine, and its connection will close. To use it again you will have to link it again. */
  readonly "devices_unpair_message": readonly [device: TextArgument];
  /** Disconnected */
  readonly "disconnected": readonly [];
  /** Done */
  readonly "done": readonly [];
  /** {first} · {second} */
  readonly "dot_joined": readonly [first: TextArgument, second: TextArgument];
  /** Download more voices in Settings › Accessibility. */
  readonly "download_voices_hint": readonly [];
  /** Downloading voice models... */
  readonly "downloading_voice_models": readonly [];
  /** Moving {item} was cancelled. */
  readonly "drag_announce_cancel": readonly [item: TextArgument];
  /** {item} was dropped in {zone}, before {before}. */
  readonly "drag_announce_drop_item": readonly [item: TextArgument, zone: TextArgument, before: TextArgument];
  /** {item} was dropped in {zone}. */
  readonly "drag_announce_drop_zone": readonly [item: TextArgument, zone: TextArgument];
  /** {item} is not over a place where it can be dropped. */
  readonly "drag_announce_outside": readonly [item: TextArgument];
  /** {item} is over {zone}, before {before}. */
  readonly "drag_announce_over_item": readonly [item: TextArgument, zone: TextArgument, before: TextArgument];
  /** {item} is over {zone}. */
  readonly "drag_announce_over_zone": readonly [item: TextArgument, zone: TextArgument];
  /** Picked up {item}. */
  readonly "drag_announce_start": readonly [item: TextArgument];
  /** To move this item, press it, drag it with the pointer to another place and release it. Press Escape to cancel. */
  readonly "drag_instructions": readonly [];
  /** Duplicate session */
  readonly "duplicate_session": readonly [];
  /** Edit */
  readonly "edit": readonly [];
  /** Copy */
  readonly "edit_copy": readonly [];
  /** Cut */
  readonly "edit_cut": readonly [];
  /** Edit */
  readonly "edit_menu": readonly [];
  /** Paste */
  readonly "edit_paste": readonly [];
  /** Redo */
  readonly "edit_redo": readonly [];
  /** Select All */
  readonly "edit_select_all": readonly [];
  /** Undo */
  readonly "edit_undo": readonly [];
  /** Discard changes */
  readonly "editor_discard": readonly [];
  /** Discard the changes? */
  readonly "editor_discard_title": readonly [];
  /** High */
  readonly "effort_high": readonly [];
  /** Low */
  readonly "effort_low": readonly [];
  /** Max */
  readonly "effort_max": readonly [];
  /** Medium */
  readonly "effort_medium": readonly [];
  /** Extra high */
  readonly "effort_xhigh": readonly [];
  /** Engine */
  readonly "engine": readonly [];
  /** The engine could not do it: {reason} */
  readonly "engine_action_failed": readonly [reason: TextArgument];
  /** The engine is not connected: nothing was sent */
  readonly "engine_action_not_connected": readonly [];
  /** The session is not running in the engine: open it again */
  readonly "engine_action_session_not_running": readonly [];
  /** The session could not be started: {reason} */
  readonly "engine_action_start_failed": readonly [reason: TextArgument];
  /** Enabled */
  readonly "engine_agent_enabled": readonly [];
  /** Login agent */
  readonly "engine_agent_label": readonly [];
  /** Not available in this build */
  readonly "engine_agent_not_found": readonly [];
  /** Not registered */
  readonly "engine_agent_not_registered": readonly [];
  /** Waiting for approval */
  readonly "engine_agent_requires_approval": readonly [];
  /** {title} · {engine} */
  readonly "engine_alert_title": readonly [title: TextArgument, engine: TextArgument];
  /** Accepted connections */
  readonly "engine_card_accept": readonly [];
  /** For connecting directly to this engine. */
  readonly "engine_card_addresses": readonly [];
  /** Nothing on the engine will be deleted. To use it again, you will need to link it again. */
  readonly "engine_card_again": readonly [];
  /** Change relay? */
  readonly "engine_card_ask": readonly [];
  /** Engines connect automatically when you reopen the app. */
  readonly "engine_card_auto": readonly [];
  /** This connection will close and no devices will be able to connect. Only the computer running the engine can turn connections back on. */
  readonly "engine_card_away": readonly [];
  /** Change */
  readonly "engine_card_change": readonly [];
  /** Turn off “From any network”? */
  readonly "engine_card_cut_far": readonly [];
  /** Turn off “From your network”? */
  readonly "engine_card_cut_near": readonly [];
  /** Direct */
  readonly "engine_card_direct": readonly [];
  /** Turn off */
  readonly "engine_card_disable": readonly [];
  /** Alternative address */
  readonly "engine_card_extra": readonly [];
  /** Also included in the QR code. For example, a domain or public IP address. */
  readonly "engine_card_extra_hint": readonly [];
  /** Even away from home, with no setup. */
  readonly "engine_card_far_hint": readonly [];
  /** Without Pro, KoeCode connects to one engine. The others stay linked and return automatically when you sign in with Pro. */
  readonly "engine_card_free": readonly [];
  /** Devices connected now will receive the new address. Others will need to connect once from your local network or link again. */
  readonly "engine_card_handover": readonly [];
  /** Turn off all connections to this engine? */
  readonly "engine_card_last": readonly [];
  /** My engines */
  readonly "engine_card_list": readonly [];
  /** Only this computer will be able to use it until you turn either connection back on. */
  readonly "engine_card_local": readonly [];
  /** Engine log */
  readonly "engine_card_log": readonly [];
  /** This connection will close. You can only reconnect from the same network or over a VPN such as Tailscale. */
  readonly "engine_card_lose_far": readonly [];
  /** This direct connection will close. To reconnect, use “From any network”. */
  readonly "engine_card_lose_near": readonly [];
  /** From your network */
  readonly "engine_card_near": readonly [];
  /** Direct connection over your local network, Tailscale or another VPN. */
  readonly "engine_card_near_hint": readonly [];
  /** Update the engine */
  readonly "engine_card_old": readonly [];
  /** Link again… */
  readonly "engine_card_pair": readonly [];
  /** Identifies this engine when linking. */
  readonly "engine_card_pin": readonly [];
  /** Via relay */
  readonly "engine_card_relay": readonly [];
  /** Helps connect from other networks. Everything is encrypted. */
  readonly "engine_card_relay_hint": readonly [];
  /** Restart engine… */
  readonly "engine_card_restart": readonly [];
  /** Changes affect all linked devices. */
  readonly "engine_card_scope": readonly [];
  /** Unlink this engine… */
  readonly "engine_card_unlink": readonly [];
  /** Unlink {name}? */
  readonly "engine_card_unlink_title": readonly [name: TextArgument];
  /** Add… */
  readonly "engine_card_window_add": readonly [];
  /** Enter the address */
  readonly "engine_card_window_address": readonly [];
  /** Find it on the engine’s page on the other computer. */
  readonly "engine_card_window_address_help": readonly [];
  /** A name or an IP address. Include the port only if it differs from 8765. */
  readonly "engine_card_window_address_hint": readonly [];
  /** Check the address and port. */
  readonly "engine_card_window_address_invalid": readonly [];
  /** Other ways */
  readonly "engine_card_window_alternatives": readonly [];
  /** Can’t scan it? */
  readonly "engine_card_window_another": readonly [];
  /** Change… */
  readonly "engine_card_window_change": readonly [];
  /** Enter the PIN shown on the other computer when you click “Link device”. */
  readonly "engine_card_window_code": readonly [];
  /** Link */
  readonly "engine_card_window_confirm": readonly [];
  /** Continue */
  readonly "engine_card_window_continue": readonly [];
  /** Copy the link */
  readonly "engine_card_window_copy": readonly [];
  /** Could not copy the link. */
  readonly "engine_card_window_copy_fail": readonly [];
  /** Paste it on your other device. Don’t share it with anyone else. */
  readonly "engine_card_window_copy_hint": readonly [];
  /** No engines yet */
  readonly "engine_card_window_empty": readonly [];
  /** Check that the other computer is on, on this network and has “From your network” turned on. Click “Link device” there. */
  readonly "engine_card_window_empty_help": readonly [];
  /** Could not link */
  readonly "engine_card_window_failed": readonly [];
  /** On the other computer, open KoeCode, go to Engines and click “Link device”. */
  readonly "engine_card_window_help": readonly [];
  /** Only works on your network */
  readonly "engine_card_window_local": readonly [];
  /** To use it away from home, turn on “From any network” on this engine. */
  readonly "engine_card_window_local_help": readonly [];
  /** On your network */
  readonly "engine_card_window_network": readonly [];
  /** This engine does not accept connections */
  readonly "engine_card_window_off": readonly [];
  /** To link a device, turn on “From your network” or “From any network” first. */
  readonly "engine_card_window_off_help": readonly [];
  /** You’re already using an engine */
  readonly "engine_card_window_one": readonly [];
  /** Could not read the link. Copy it and press Ctrl+V in this window. */
  readonly "engine_card_window_paste_fail": readonly [];
  /** Only if both are on the same network. */
  readonly "engine_card_window_pin_help": readonly [];
  /** On the other device, open KoeCode and scan this code. */
  readonly "engine_card_window_qr": readonly [];
  /** Looking for engines… */
  readonly "engine_card_window_search": readonly [];
  /** Link a device */
  readonly "engine_card_window_title": readonly [];
  /** Link to this engine? */
  readonly "engine_card_window_unnamed": readonly [];
  /** Link to {name} */
  readonly "engine_card_window_with": readonly [name: TextArgument];
  /** Incorrect PIN. Check the PIN currently displayed on the other computer. */
  readonly "engine_card_window_wrong": readonly [];
  /** This computer's identity cannot be read from the keychain */
  readonly "engine_client_identity_unreadable": readonly [];
  /** Color */
  readonly "engine_color": readonly [];
  /** Blue */
  readonly "engine_color_blue": readonly [];
  /** Brown */
  readonly "engine_color_brown": readonly [];
  /** Indigo */
  readonly "engine_color_indigo": readonly [];
  /** Mint */
  readonly "engine_color_mint": readonly [];
  /** Orange */
  readonly "engine_color_orange": readonly [];
  /** Pink */
  readonly "engine_color_pink": readonly [];
  /** Purple */
  readonly "engine_color_purple": readonly [];
  /** Teal */
  readonly "engine_color_teal": readonly [];
  /** The engine returned an error: {reason} */
  readonly "engine_data_failed": readonly [reason: TextArgument];
  /** Connecting to the engine… */
  readonly "engine_data_loading": readonly [];
  /** No connection to the engine */
  readonly "engine_data_offline": readonly [];
  /** The engine does not know this project: {reason} */
  readonly "engine_data_project_unknown": readonly [reason: TextArgument];
  /** What you see may not be up to date. */
  readonly "engine_data_stale": readonly [];
  /** Could not save to the engine: {reason} */
  readonly "engine_data_write_failed": readonly [reason: TextArgument];
  /** Engine details */
  readonly "engine_details": readonly [];
  /** Could not unpair the device */
  readonly "engine_device_revoke_failed_title": readonly [];
  /** {days} d */
  readonly "engine_duration_days": readonly [days: TextArgument];
  /** {hours} h */
  readonly "engine_duration_hours": readonly [hours: TextArgument];
  /** {milliseconds} ms */
  readonly "engine_duration_milliseconds": readonly [milliseconds: TextArgument];
  /** {minutes} min */
  readonly "engine_duration_minutes": readonly [minutes: TextArgument];
  /** {seconds} s */
  readonly "engine_duration_seconds": readonly [seconds: TextArgument];
  /** exit code {code} */
  readonly "engine_exit_code": readonly [code: TextArgument];
  /** signal {signal} */
  readonly "engine_exit_signal": readonly [signal: TextArgument];
  /** The engine binary is missing: {path} */
  readonly "engine_failure_binary_missing": readonly [path: TextArgument];
  /** The engine binary cannot be run: {path} */
  readonly "engine_failure_binary_not_executable": readonly [path: TextArgument];
  /** Could not connect to the engine */
  readonly "engine_failure_connection": readonly [];
  /** The engine quit {failures} times in a row ({lastExit}) */
  readonly "engine_failure_exited_repeatedly": readonly [failures: TextArgument, lastExit: TextArgument];
  /** The engine could not be launched: {error} */
  readonly "engine_failure_launch": readonly [error: TextArgument];
  /** The engine did not accept the app */
  readonly "engine_failure_not_authenticated": readonly [];
  /** The engine did not open its socket in time: {path} */
  readonly "engine_failure_socket_not_ready": readonly [path: TextArgument];
  /** Engine */
  readonly "engine_fallback_name": readonly [];
  /** All */
  readonly "engine_filter_all": readonly [];
  /** Fold {name} */
  readonly "engine_group_fold": readonly [name: TextArgument];
  /** Unfold {name} */
  readonly "engine_group_unfold": readonly [name: TextArgument];
  /** The engine could not bring Koe up */
  readonly "engine_koe_failed": readonly [];
  /** No connection to the engine: Koe is not available */
  readonly "engine_koe_no_connection": readonly [];
  /** The engine cannot start Koe now: it has no agent available */
  readonly "engine_koe_unavailable": readonly [];
  /** ,  */
  readonly "engine_list_separator": readonly [];
  /** The engine could not apply the change. Try again. */
  readonly "engine_mobile_failed": readonly [];
  /** Sign in with Pro to use several engines at once, or unlink your current engine to add another one. */
  readonly "engine_mobile_limit": readonly [];
  /** Login agent */
  readonly "engine_mode_agent": readonly [];
  /** Process of the app */
  readonly "engine_mode_child": readonly [];
  /** The engine's name can't be blank. */
  readonly "engine_name_blank": readonly [];
  /** Engine name */
  readonly "engine_name_field": readonly [];
  /** {name} ({host}) */
  readonly "engine_name_with_host": readonly [name: TextArgument, host: TextArgument];
  /** The engine is not connected. */
  readonly "engine_not_connected_reason": readonly [];
  /** Connecting to the engine */
  readonly "engine_notice_connecting": readonly [];
  /** {reason}. {detail} */
  readonly "engine_notice_detail": readonly [reason: TextArgument, detail: TextArgument];
  /** No connection to the engine: {reason} */
  readonly "engine_notice_failed": readonly [reason: TextArgument];
  /** Show connection details */
  readonly "engine_notice_hint": readonly [];
  /** Agent not available in this build: the engine runs as a process of the app. */
  readonly "engine_notice_not_found": readonly [];
  /** Your conversation is still here. Your messages will go out when the engine reconnects. */
  readonly "engine_notice_queue": readonly [];
  /** Reconnecting to the engine */
  readonly "engine_notice_reconnecting": readonly [];
  /** The agent could not be registered ({error}): the engine runs as a process of the app. */
  readonly "engine_notice_registration_failed": readonly [error: TextArgument];
  /** Allow KoeCode in Login Items so the engine keeps running when you quit the app. Meanwhile it runs as a process of the app. */
  readonly "engine_notice_requires_approval": readonly [];
  /** Engine: {name} */
  readonly "engine_of_row": readonly [name: TextArgument];
  /** Engine of this computer */
  readonly "engine_of_this_computer": readonly [];
  /** Offline */
  readonly "engine_offline": readonly [];
  /** Offline: {reason} */
  readonly "engine_offline_reason": readonly [reason: TextArgument];
  /** Open Login Items */
  readonly "engine_open_login_items": readonly [];
  /** Engine settings */
  readonly "engine_open_settings": readonly [];
  /** macOS */
  readonly "engine_os_darwin": readonly [];
  /** Only this device uses this address. Removing it keeps the addresses advertised by the engine. */
  readonly "engine_page_addresses_footer": readonly [];
  /** Connection */
  readonly "engine_page_connection": readonly [];
  /** Remove */
  readonly "engine_page_forget_confirm": readonly [];
  /** Last connected */
  readonly "engine_page_last_connected": readonly [];
  /** Additional address */
  readonly "engine_page_other_address": readonly [];
  /** Save and reconnect */
  readonly "engine_page_save_addresses": readonly [];
  /** Could not open pairing */
  readonly "engine_pairing_failed_title": readonly [];
  /** App protocol {app}, engine protocol {engine} */
  readonly "engine_protocol_mismatch": readonly [app: TextArgument, engine: TextArgument];
  /** The engine on this computer has stopped. */
  readonly "engine_remedy_local_start": readonly [];
  /** Get a new code or link on the computer running the engine. */
  readonly "engine_remedy_repair": readonly [];
  /** Check that the computer running the engine is on and online. The app will keep trying automatically. */
  readonly "engine_remedy_unreachable": readonly [];
  /** Update this app to connect to this engine. */
  readonly "engine_remedy_update_app": readonly [];
  /** Update KoeCode on the engine's machine and try again. */
  readonly "engine_remedy_update_engine": readonly [];
  /** Type a name for the engine. */
  readonly "engine_rename_blank": readonly [];
  /** Restart */
  readonly "engine_restart_confirm_button": readonly [];
  /** Whatever is running in the engine's sessions is cut. The sessions come back with their conversation when the engine starts again. */
  readonly "engine_restart_confirm_message": readonly [];
  /** Restart the engine now? */
  readonly "engine_restart_confirm_title": readonly [];
  /** The engine could not be restarted: {error} */
  readonly "engine_restart_failed": readonly [error: TextArgument];
  /** The engine is restarting. */
  readonly "engine_restart_outcome_now": readonly [];
  /** The engine will restart once it is idle. */
  readonly "engine_restart_outcome_scheduled": readonly [];
  /** Restart pending: it waits until no turn, permission or plan is running. */
  readonly "engine_restart_waits_for_idle": readonly [];
  /** Tries to connect */
  readonly "engine_row_connects_hint": readonly [];
  /** Opens the engine's details */
  readonly "engine_row_opens_details_hint": readonly [];
  /** The engine could not do it. */
  readonly "engine_settings_error_generic": readonly [];
  /** This engine does not allow it from here. */
  readonly "engine_settings_error_unavailable": readonly [];
  /** Name */
  readonly "engine_settings_name": readonly [];
  /** Its version, system and updates show once the engine is connected. */
  readonly "engine_settings_offline": readonly [];
  /** {system} ({arch}) */
  readonly "engine_settings_system_value": readonly [system: TextArgument, arch: TextArgument];
  /** Show the log */
  readonly "engine_show_log": readonly [];
  /** Update KoeCode to use this engine */
  readonly "engine_state_app_too_old": readonly [];
  /** Engine connected */
  readonly "engine_state_connected": readonly [];
  /** The engine could not start */
  readonly "engine_state_failed": readonly [];
  /** The engine is not running */
  readonly "engine_state_not_started": readonly [];
  /** Starting the engine… */
  readonly "engine_state_starting": readonly [];
  /** Engine stopped */
  readonly "engine_state_stopped": readonly [];
  /** Updating the engine… */
  readonly "engine_state_updating": readonly [];
  /** This version of the engine is not compatible with the app */
  readonly "engine_state_version_mismatch": readonly [];
  /** Incompatible */
  readonly "engine_status_incompatible": readonly [];
  /** {engine}: {status} */
  readonly "engine_status_label": readonly [engine: TextArgument, status: TextArgument];
  /** Unreachable */
  readonly "engine_status_unreachable": readonly [];
  /** An update is being installed. */
  readonly "engine_update_applying": readonly [];
  /** Available */
  readonly "engine_update_available": readonly [];
  /** Beta */
  readonly "engine_update_channel_beta": readonly [];
  /** Stable */
  readonly "engine_update_channel_stable": readonly [];
  /** This engine is a development build: it does not update itself. */
  readonly "engine_update_disabled_dev_build": readonly [];
  /** This engine is updated by the app it came with: it updates when the app does. */
  readonly "engine_update_disabled_managed_by_app": readonly [];
  /** This engine has no updates set up (its release key is missing). */
  readonly "engine_update_disabled_not_configured": readonly [];
  /** Updates are turned off on this engine. */
  readonly "engine_update_disabled_unknown": readonly [];
  /** an update is already being applied. */
  readonly "engine_update_error_conflict": readonly [];
  /** the new version could not be downloaded. */
  readonly "engine_update_error_download": readonly [];
  /** the new version could not be installed. */
  readonly "engine_update_error_install": readonly [];
  /** there is no version for this system. */
  readonly "engine_update_error_no_platform": readonly [];
  /** the engine's install folder is not writable. */
  readonly "engine_update_error_not_writable": readonly [];
  /** the update failed. */
  readonly "engine_update_error_other": readonly [];
  /** updates are not available on this engine. */
  readonly "engine_update_error_updater_off": readonly [];
  /** the downloaded version did not pass verification. */
  readonly "engine_update_error_verify": readonly [];
  /** The engine could not be updated: {reason} */
  readonly "engine_update_failed": readonly [reason: TextArgument];
  /** Version {version} was rolled back before: it only installs if you ask for it. */
  readonly "engine_update_held": readonly [version: TextArgument];
  /** Last failure ({when}): {reason} */
  readonly "engine_update_last_error": readonly [when: TextArgument, reason: TextArgument];
  /** Checking the updates… */
  readonly "engine_update_loading": readonly [];
  /** Not yet */
  readonly "engine_update_never_checked": readonly [];
  /** Update now */
  readonly "engine_update_now": readonly [];
  /** Updating to {version}: the engine restarts. */
  readonly "engine_update_outcome_now": readonly [version: TextArgument];
  /** The engine got the request. */
  readonly "engine_update_outcome_other": readonly [];
  /** It will update to {version} once the engine is idle. */
  readonly "engine_update_outcome_scheduled": readonly [version: TextArgument];
  /** The engine is already up to date ({version}). */
  readonly "engine_update_outcome_up_to_date": readonly [version: TextArgument];
  /** A restart was asked for and has not happened yet. */
  readonly "engine_update_restart_requested": readonly [];
  /** Version {version} was rolled back to {restoredTo} ({when}): {reason} */
  readonly "engine_update_rollback": readonly [version: TextArgument, restoredTo: TextArgument, when: TextArgument, reason: TextArgument];
  /** it kept crashing on start. */
  readonly "engine_update_rollback_crash_loop": readonly [];
  /** it did not confirm in time that it worked. */
  readonly "engine_update_rollback_deadline": readonly [];
  /** it did not start properly. */
  readonly "engine_update_rollback_other": readonly [];
  /** Up to date */
  readonly "engine_update_up_to_date": readonly [];
  /** An update or a restart waits for the engine to be idle. */
  readonly "engine_update_waiting_idle": readonly [];
  /** Version */
  readonly "engine_version_label": readonly [];
  /** Add engine… */
  readonly "engines_add": readonly [];
  /** Address */
  readonly "engines_add_address": readonly [];
  /** IP, name.local or Tailscale name */
  readonly "engines_add_address_placeholder": readonly [];
  /** Fingerprint */
  readonly "engines_add_fingerprint": readonly [];
  /** Looking for engines needs the local network permission: turn it on in System Settings › Privacy & Security › Local Network. You can still pair with a link or an address. */
  readonly "engines_add_local_network_denied": readonly [];
  /** Name */
  readonly "engines_add_name": readonly [];
  /** PIN */
  readonly "engines_add_pin": readonly [];
  /** Port */
  readonly "engines_add_port": readonly [];
  /** Try again */
  readonly "engines_add_try_again": readonly [];
  /** Checking… */
  readonly "engines_add_verifying": readonly [];
  /** The engine revoked this computer, or this computer's identity changed. It is not retried: pair it again with a new code from that engine, or remove it. */
  readonly "engines_forgotten_hint": readonly [];
  /** Without Pro, KoeCode works with one engine. Your other engines stay in Settings › Connection, where you can sign in to an account with Pro or unpair them. */
  readonly "engines_hidden_message": readonly [];
  /** Without Pro, KoeCode works with this computer's engine. Your other engines stay in Settings › Engines, where you can sign in to an account with Pro or remove them. */
  readonly "engines_hidden_message_computer": readonly [];
  /** Your other engines need Pro */
  readonly "engines_hidden_title": readonly [];
  /** This computer's identity for remote engines is not in the system keyring: it is kept in a file only you can read, because the system has no keyring. */
  readonly "engines_identity_in_file": readonly [];
  /** The system keyring no longer has this computer's identity, so remote engines stay disconnected. If you can get the keyring back, try again. If not, create another identity in Settings › Engines and pair those engines again. */
  readonly "engines_identity_lost": readonly [];
  /** Create another identity */
  readonly "engines_identity_replace": readonly [];
  /** The system keyring did not let the app read this computer's identity, so remote engines stay disconnected. Unlock the keyring and try again. */
  readonly "engines_identity_unreadable": readonly [];
  /** Without Pro, KoeCode doesn't connect to this engine. It stays paired and comes back as soon as you sign in to an account with Pro. */
  readonly "engines_needs_pro_hint": readonly [];
  /** Sign in */
  readonly "engines_needs_pro_sign_in": readonly [];
  /** Never */
  readonly "engines_never_connected": readonly [];
  /** From any network */
  readonly "engines_remote_access": readonly [];
  /** {engine} was removed from this computer, but it could not be told: it still has this computer as a paired device until you revoke it there (koecode devices revoke). */
  readonly "engines_removed_still_paired": readonly [engine: TextArgument];
  /** Removing… */
  readonly "engines_removing": readonly [];
  /** No longer recognizes this computer */
  readonly "engines_state_forgotten": readonly [];
  /** Needs Pro */
  readonly "engines_state_needs_pro": readonly [];
  /** This computer */
  readonly "engines_this_computer": readonly [];
  /** This computer · v{version} */
  readonly "engines_this_computer_version": readonly [version: TextArgument];
  /** The engines cannot be shown here: this window has no connection to the app's core. */
  readonly "engines_unavailable": readonly [];
  /** The engine's certificate is not the one paired: it was reinstalled, or another server answered. Pair it again if you trust it. */
  readonly "error_certificate_changed": readonly [];
  /** The connection with the engine was lost. */
  readonly "error_connection_lost": readonly [];
  /** This engine and this app do not share a protocol version. Update KoeCode on the engine's computer or on this device. */
  readonly "error_protocol_incompatible": readonly [];
  /** Error starting audio: {error} */
  readonly "error_starting_audio": readonly [error: TextArgument];
  /** The engine no longer knows this device. Pair it again. */
  readonly "error_unpaired": readonly [];
  /** Check that the computer running the engine is on and online. */
  readonly "error_unreachable": readonly [];
  /** Expanded */
  readonly "expanded": readonly [];
  /** +{additions} −{deletions} */
  readonly "file_change_lines": readonly [additions: TextArgument, deletions: TextArgument];
  /** Back to the file tree */
  readonly "files_back_to_tree": readonly [];
  /** Binary file ({size}). It is not shown in the viewer. */
  readonly "files_binary_file": readonly [size: TextArgument];
  /** Cancel the download */
  readonly "files_cancel_download": readonly [];
  /** Files changed */
  readonly "files_changed": readonly [];
  /** Could not copy to the clipboard */
  readonly "files_copy_failed": readonly [];
  /** Copy full path */
  readonly "files_copy_full_path": readonly [];
  /** Copy name */
  readonly "files_copy_name": readonly [];
  /** Discard */
  readonly "files_discard": readonly [];
  /** Download cancelled. {file}, not downloaded. */
  readonly "files_download_cancelled": readonly [file: TextArgument];
  /** The file changed on the engine while it was downloading. */
  readonly "files_download_changed": readonly [];
  /** There is not enough space on this device. */
  readonly "files_download_no_space": readonly [];
  /** Empty folder */
  readonly "files_empty_folder": readonly [];
  /** The file or its folder no longer exists on the engine. */
  readonly "files_error_gone": readonly [];
  /** This file is outside the project folder, so it cannot be saved. Ask the agent to open it again. */
  readonly "files_error_outside": readonly [];
  /** This is a folder. Select a file to see its contents. */
  readonly "files_folder_selected_hint": readonly [];
  /** {width} × {height} px */
  readonly "files_image_size": readonly [width: TextArgument, height: TextArgument];
  /** Could not display the image */
  readonly "files_image_unavailable": readonly [];
  /** Zoom {percent}% */
  readonly "files_image_zoom": readonly [percent: TextArgument];
  /** Pause */
  readonly "files_media_pause": readonly [];
  /** Play */
  readonly "files_media_play": readonly [];
  /** Position */
  readonly "files_media_position": readonly [];
  /** {position} of {duration} */
  readonly "files_media_time": readonly [position: TextArgument, duration: TextArgument];
  /** Could not play the file. This device may not support its format. */
  readonly "files_media_unavailable": readonly [];
  /** Unsaved changes */
  readonly "files_modified": readonly [];
  /** Could not open it on this computer */
  readonly "files_open_failed": readonly [];
  /** Open files */
  readonly "files_open_tabs": readonly [];
  /** Open with… */
  readonly "files_open_with": readonly [];
  /** Open with default app */
  readonly "files_open_with_default_app": readonly [];
  /** No app on this device opens this type of file. */
  readonly "files_open_with_none": readonly [];
  /** Overwrite */
  readonly "files_overwrite": readonly [];
  /** It was modified since you opened it. Overwrite it with your version? */
  readonly "files_overwrite_message": readonly [];
  /** The file has changed */
  readonly "files_overwrite_title": readonly [];
  /** Fit page */
  readonly "files_pdf_fit_page": readonly [];
  /** {index} of {count} */
  readonly "files_pdf_match": readonly [index: TextArgument, count: TextArgument];
  /** Next result */
  readonly "files_pdf_next_match": readonly [];
  /** No results */
  readonly "files_pdf_no_matches": readonly [];
  /** Page */
  readonly "files_pdf_page": readonly [];
  /** of {count} */
  readonly "files_pdf_page_count": readonly [count: TextArgument];
  /** Previous result */
  readonly "files_pdf_previous_match": readonly [];
  /** Search in PDF */
  readonly "files_pdf_search": readonly [];
  /** Could not display the PDF. It may be protected, damaged or empty. */
  readonly "files_pdf_unavailable": readonly [];
  /** This file can't be shown here. */
  readonly "files_preview_cannot_show": readonly [];
  /** Could not download the file. */
  readonly "files_preview_download_failed": readonly [];
  /** Downloading {name} */
  readonly "files_preview_downloading": readonly [name: TextArgument];
  /** Preview of {name} */
  readonly "files_preview_of": readonly [name: TextArgument];
  /** {received} of {total} */
  readonly "files_preview_progress": readonly [received: TextArgument, total: TextArgument];
  /** Rescan */
  readonly "files_rescan": readonly [];
  /** Select a file in the tree to view it. */
  readonly "files_select_file_hint": readonly [];
  /** Show in the file manager */
  readonly "files_show_in_file_manager": readonly [];
  /** Show formatted Markdown */
  readonly "files_show_markdown": readonly [];
  /** Show the open file */
  readonly "files_show_open_file": readonly [];
  /** Show preview */
  readonly "files_show_preview": readonly [];
  /** Show source text */
  readonly "files_show_source": readonly [];
  /** Show or hide the file tree */
  readonly "files_toggle_tree": readonly [];
  /** File too large ({size}) to display. */
  readonly "files_too_large": readonly [size: TextArgument];
  /** File tree */
  readonly "files_tree": readonly [];
  /** The explorer needs the project path. */
  readonly "files_unavailable": readonly [];
  /** Could not read the file. */
  readonly "files_unreadable": readonly [];
  /** If you don't save them, they will be lost. */
  readonly "files_unsaved_message": readonly [];
  /** Save the changes to “{file}”? */
  readonly "files_unsaved_title": readonly [file: TextArgument];
  /** Video {file} */
  readonly "files_video": readonly [file: TextArgument];
  /** Actual size (100%) */
  readonly "files_zoom_actual_size": readonly [];
  /** Fit */
  readonly "files_zoom_fit": readonly [];
  /** Fit to window */
  readonly "files_zoom_fit_help": readonly [];
  /** Zoom in */
  readonly "files_zoom_in": readonly [];
  /** Zoom out */
  readonly "files_zoom_out": readonly [];
  /** Active */
  readonly "filter_active_sessions": readonly [];
  /** Waiting for you */
  readonly "filter_inbox_sessions": readonly [];
  /** Finish */
  readonly "finish": readonly [];
  /** Finish voice mode */
  readonly "finish_voice_mode": readonly [];
  /** Folder: */
  readonly "folder": readonly [];
  /** Open a folder and choose “Use”: it will be the project's root folder, on the engine's computer. Folders that already belong to a project can't be chosen. */
  readonly "folder_browser_note": readonly [];
  /** Parent folder */
  readonly "folder_go_up": readonly [];
  /** A folder can't have that name. */
  readonly "folder_name_invalid": readonly [];
  /** There are no folders inside. */
  readonly "folder_no_subfolders": readonly [];
  /** The folder picker could not be opened */
  readonly "folder_picker_failed": readonly [];
  /** Already “{project}” */
  readonly "folder_taken_by": readonly [project: TextArgument];
  /** Don't Trust */
  readonly "folder_trust_decline": readonly [];
  /** {folder}\n\nAgents may run what this folder brings (settings, hooks, MCP servers). If you trust it, the engine passes it on to the agents that support it; others may still ask you. Trust it only if you know where it comes from. */
  readonly "folder_trust_message": readonly [folder: TextArgument];
  /** Waiting for you to trust the folder */
  readonly "folder_trust_pending": readonly [];
  /** Do you trust this folder? */
  readonly "folder_trust_title": readonly [];
  /** Trust */
  readonly "folder_trust_trust": readonly [];
  /** Use */
  readonly "folder_use": readonly [];
  /** There are more folders here than the ones shown. */
  readonly "folders_truncated": readonly [];
  /** Git did not do it: {reason} */
  readonly "git_action_failed": readonly [reason: TextArgument];
  /** Add to stage */
  readonly "git_add_to_stage": readonly [];
  /** +{count} */
  readonly "git_additions": readonly [count: TextArgument];
  /** Back to the working tree */
  readonly "git_back_to_working_tree": readonly [];
  /** No text changes to show (a binary file, or only its mode changed). */
  readonly "git_binary": readonly [];
  /** {position}/{total} */
  readonly "git_change_position": readonly [position: TextArgument, total: TextArgument];
  /** Changes */
  readonly "git_changes": readonly [];
  /** Commit */
  readonly "git_commit_action": readonly [];
  /** The commit was not made: {reason} */
  readonly "git_commit_failed": readonly [reason: TextArgument];
  /** Commit files */
  readonly "git_commit_files": readonly [];
  /** Commit message */
  readonly "git_commit_message_hint": readonly [];
  /** Commit with no visible changes */
  readonly "git_commit_no_visible_changes": readonly [];
  /** The commit may not exist in this repo, or it does not touch any files. */
  readonly "git_commit_no_visible_changes_hint": readonly [];
  /** Commit {sha} */
  readonly "git_commit_title": readonly [sha: TextArgument];
  /** This version of the file is too large to show here. */
  readonly "git_content_too_large": readonly [];
  /** Delete file */
  readonly "git_delete_file": readonly [];
  /** The file is not in git: it cannot be recovered. */
  readonly "git_delete_message": readonly [];
  /** Delete {name}? */
  readonly "git_delete_title": readonly [name: TextArgument];
  /** −{count} */
  readonly "git_deletions": readonly [count: TextArgument];
  /** Diff layout */
  readonly "git_diff_view": readonly [];
  /** The directory is clean */
  readonly "git_directory_clean": readonly [];
  /** Discard all changes */
  readonly "git_discard_all_changes": readonly [];
  /** Discard all changes? */
  readonly "git_discard_all_title": readonly [];
  /** Discard changes */
  readonly "git_discard_changes": readonly [];
  /** This cannot be undone. */
  readonly "git_discard_confirm_message": readonly [];
  /** Discard the changes to {file}? */
  readonly "git_discard_confirm_title": readonly [file: TextArgument];
  /** They cannot be recovered. */
  readonly "git_discard_message": readonly [];
  /** Inline */
  readonly "git_inline": readonly [];
  /** New file */
  readonly "git_new_file": readonly [];
  /** Next change */
  readonly "git_next_change": readonly [];
  /** No changes */
  readonly "git_no_changes": readonly [];
  /** The project has no Git repository or the engine did not respond. Check the connection and retry. */
  readonly "git_no_repository": readonly [];
  /** Open the changes view */
  readonly "git_open_changes": readonly [];
  /** Previous change */
  readonly "git_previous_change": readonly [];
  /** Reload */
  readonly "git_reload": readonly [];
  /** Renamed from: {path} */
  readonly "git_renamed_from": readonly [path: TextArgument];
  /** {count} repos */
  readonly "git_repos_count": readonly [count: TextArgument];
  /** / */
  readonly "git_root_folder": readonly [];
  /** The file was not saved: {reason} */
  readonly "git_save_failed": readonly [reason: TextArgument];
  /** Whole repo */
  readonly "git_scope_all_repo": readonly [];
  /** Other folders in the repo have changes */
  readonly "git_scope_hint_check_repo": readonly [];
  /** Scope */
  readonly "git_scope_menu_header": readonly [];
  /** No changes in this folder */
  readonly "git_scope_no_changes_in_folder": readonly [];
  /** Show whole repo */
  readonly "git_scope_show_all": readonly [];
  /** {count, plural, one {{count} staged outside scope} other {{count} staged outside scope}} */
  readonly "git_scope_staged_outside": readonly [count: number];
  /** Select a file */
  readonly "git_select_file": readonly [];
  /** Choose a file in the list to see its changes */
  readonly "git_select_file_hint": readonly [];
  /** Side by side */
  readonly "git_side_by_side": readonly [];
  /** Stage */
  readonly "git_stage": readonly [];
  /** Stage all */
  readonly "git_stage_all": readonly [];
  /** Staged Changes */
  readonly "git_staged_changes": readonly [];
  /** Switch repository */
  readonly "git_switch_repository": readonly [];
  /** Show or hide the file list */
  readonly "git_toggle_sidebar": readonly [];
  /** The file is too large to show. */
  readonly "git_too_large": readonly [];
  /** The changes are too large: some files are not shown. */
  readonly "git_truncated": readonly [];
  /** The Git viewer needs the project path. */
  readonly "git_unavailable": readonly [];
  /** … */
  readonly "git_unknown_branch": readonly [];
  /** The file could not be read. */
  readonly "git_unreadable": readonly [];
  /** Unstage */
  readonly "git_unstage": readonly [];
  /** Unstage all */
  readonly "git_unstage_all": readonly [];
  /** Working tree */
  readonly "git_working_tree": readonly [];
  /** Use my glasses */
  readonly "glasses_enabled": readonly [];
  /** Shows your Ray-Ban Meta glasses' camera in a take. Turning this on asks for Bluetooth, to find and connect to the glasses; the first take opens the Meta AI app to link KoeCode. */
  readonly "glasses_enabled_description": readonly [];
  /** Glasses camera resolution */
  readonly "glasses_stream_resolution": readonly [];
  /** High (720×1280) */
  readonly "glasses_stream_resolution_high": readonly [];
  /** Low (360×640) */
  readonly "glasses_stream_resolution_low": readonly [];
  /** Medium (504×896) */
  readonly "glasses_stream_resolution_medium": readonly [];
  /** Guide */
  readonly "guide": readonly [];
  /** User Guide */
  readonly "guide_open": readonly [];
  /** Open the KoeCode guide */
  readonly "guide_open_help": readonly [];
  /** Open “{page}” in the guide */
  readonly "guide_open_page": readonly [page: TextArgument];
  /** KoeCode Guide */
  readonly "guide_title": readonly [];
  /** This page isn't available right now. */
  readonly "guide_unavailable": readonly [];
  /** A thread pool has been stuck for several seconds. A diagnostic was saved in the debug panel. */
  readonly "health_warning_body": readonly [];
  /** The engine client has not read anything for a while although it is connected. A diagnostic was saved in the debug panel. */
  readonly "health_warning_engine_client_body": readonly [];
  /** KoeCode is not hearing the engine */
  readonly "health_warning_engine_client_title": readonly [];
  /** KoeCode is slow */
  readonly "health_warning_title": readonly [];
  /** Help */
  readonly "help": readonly [];
  /** About KoeCode */
  readonly "help_about": readonly [];
  /** Check for Updates… */
  readonly "help_check_updates": readonly [];
  /** Hide details */
  readonly "hide_details": readonly [];
  /** Hide Sidebar */
  readonly "hide_sidebar": readonly [];
  /** Koe could not open */
  readonly "home_ask_koe_failed": readonly [];
  /** Or just ask Koe: */
  readonly "home_ask_koe_lead": readonly [];
  /** “{prompt}” */
  readonly "home_ask_koe_quote": readonly [prompt: TextArgument];
  /** “{request}” */
  readonly "home_ask_koe_quoted": readonly [request: TextArgument];
  /** Create a project for my website and manage it for me. */
  readonly "home_ask_koe_request": readonly [];
  /** What Koe can do */
  readonly "home_koe_link": readonly [];
  /** Show QR code */
  readonly "home_phone_action": readonly [];
  /** Pair another device */
  readonly "home_phone_link_another": readonly [];
  /** {name}, paired */
  readonly "home_phone_linked_accessibility": readonly [name: TextArgument];
  /** {name} and {others} more */
  readonly "home_phone_linked_more": readonly [name: TextArgument, others: TextArgument];
  /** Paired. Carry on from your phone, wherever you are. */
  readonly "home_phone_linked_text": readonly [];
  /** Carry on from your phone, anywhere. */
  readonly "home_phone_text": readonly [];
  /** Pair your phone */
  readonly "home_phone_title": readonly [];
  /** Pick a folder and name it. That’s where you’ll start your agents’ sessions. */
  readonly "home_project_text": readonly [];
  /** Create your first project */
  readonly "home_project_title": readonly [];
  /** Your coding agents, by voice. Pick a way to begin. */
  readonly "home_subtitle": readonly [];
  /** Let’s get started */
  readonly "home_title": readonly [];
  /** In any session, use the voice button and talk. */
  readonly "home_voice_accessibility_text": readonly [];
  /** How voice works */
  readonly "home_voice_action": readonly [];
  /** the voice button */
  readonly "home_voice_button": readonly [];
  /** In any session, click {button} and talk. */
  readonly "home_voice_text": readonly [button: TextArgument];
  /** In any session, click ![](sf:waveform) and talk. */
  readonly "home_voice_text_click": readonly [];
  /** In any session, tap ![](sf:waveform) and talk. */
  readonly "home_voice_text_tap": readonly [];
  /** Talk to your agents */
  readonly "home_voice_title": readonly [];
  /** {host}:{port} */
  readonly "host_address": readonly [host: TextArgument, port: TextArgument];
  /** None */
  readonly "host_none": readonly [];
  /** Tailscale or ZeroTier name, or your own domain */
  readonly "host_remote_hint": readonly [];
  /** Could not save the additional address */
  readonly "host_remote_not_saved": readonly [];
  /** Additional address saved */
  readonly "host_remote_saved": readonly [];
  /** {engine} was unpaired. {reason} */
  readonly "host_removed_by_connection": readonly [engine: TextArgument, reason: TextArgument];
  /** Pair again */
  readonly "host_repair_action": readonly [];
  /** Engine certificate not recognised */
  readonly "host_status_certificate_rejected": readonly [];
  /** This engine needs an update */
  readonly "host_status_mac_needs_update": readonly [];
  /** This device is not paired with this engine */
  readonly "host_status_not_paired": readonly [];
  /** This engine needs to be paired again */
  readonly "host_status_repair_needed": readonly [];
  /** The engine has revoked this device’s access */
  readonly "host_status_revoked": readonly [];
  /** Cannot connect to the engine */
  readonly "host_status_unreachable": readonly [];
  /** Update KoeCode */
  readonly "host_status_update_koecode": readonly [];
  /** The engine could not be unpaired on this device. Try again. */
  readonly "host_unpair_failed": readonly [];
  /** Inactive */
  readonly "inactive": readonly [];
  /** Question {number} of {count} */
  readonly "inbox_answer_question_progress": readonly [number: TextArgument, count: TextArgument];
  /** Recommended */
  readonly "inbox_answer_recommended": readonly [];
  /** Incorrect PIN */
  readonly "incorrect_pin": readonly [];
  /** Initializing voice recognition... */
  readonly "initializing_voice_recognition": readonly [];
  /** Install */
  readonly "install": readonly [];
  /** The system did not allow the change. */
  readonly "keep_engine_failed": readonly [];
  /** Keep the engine running after logging out */
  readonly "keep_engine_running": readonly [];
  /** Your sessions keep running after you log out of the desktop. */
  readonly "keep_engine_running_description": readonly [];
  /** Unavailable on this computer. */
  readonly "keep_engine_unavailable_no_systemd": readonly [];
  /** This computer does not support this option. */
  readonly "keep_engine_unavailable_other": readonly [];
  /** Only while KoeCode is on screen. “Always” uses more battery. */
  readonly "keep_screen_help": readonly [];
  /** {count} minutes */
  readonly "keep_screen_minutes": readonly [count: TextArgument];
  /** Keep screen on */
  readonly "keep_screen_on": readonly [];
  /** System default */
  readonly "keep_screen_system": readonly [];
  /** Shift */
  readonly "key_shift": readonly [];
  /** Keyboard Shortcuts */
  readonly "keyboard_shortcuts": readonly [];
  /** Attached files */
  readonly "knowledge_attached_files": readonly [];
  /** You */
  readonly "knowledge_author_user": readonly [];
  /** The entry could not be read. */
  readonly "knowledge_body_failed": readonly [];
  /** {author} · {when} */
  readonly "knowledge_byline": readonly [author: TextArgument, when: TextArgument];
  /** Changed {when} */
  readonly "knowledge_changed": readonly [when: TextArgument];
  /** Changed {when} by Koe */
  readonly "knowledge_changed_by_orchestrator": readonly [when: TextArgument];
  /** Changed {when} by the session “{session}” */
  readonly "knowledge_changed_by_session": readonly [when: TextArgument, session: TextArgument];
  /** Changed {when} by you */
  readonly "knowledge_changed_by_user": readonly [when: TextArgument];
  /** This entry changed while you were editing it. If you save, your version will replace it. */
  readonly "knowledge_changed_while_editing": readonly [];
  /** Not written yet */
  readonly "knowledge_context_row_empty": readonly [];
  /** What the project is. Loaded whole into every session. */
  readonly "knowledge_context_row_summary": readonly [];
  /** Convert to note */
  readonly "knowledge_convert_to_note": readonly [];
  /** Convert to procedure */
  readonly "knowledge_convert_to_procedure": readonly [];
  /** It will be moved to the Trash and agents will stop seeing it. */
  readonly "knowledge_delete_message": readonly [];
  /** Delete “{title}”? */
  readonly "knowledge_delete_title": readonly [title: TextArgument];
  /** Edit entry */
  readonly "knowledge_edit_title": readonly [];
  /** Editing */
  readonly "knowledge_editing": readonly [];
  /** Keep here how things are done (procedures) and what's worth knowing (notes): agents see the index and read each entry when they need it. You can also ask Koe to save one. */
  readonly "knowledge_empty_message": readonly [];
  /** Nothing saved yet */
  readonly "knowledge_empty_title": readonly [];
  /** This entry no longer exists. */
  readonly "knowledge_error_not_found": readonly [];
  /** Another entry here already uses that name. */
  readonly "knowledge_error_slug_taken": readonly [];
  /** Content (Markdown) */
  readonly "knowledge_field_body": readonly [];
  /** Description: when to use it */
  readonly "knowledge_field_description": readonly [];
  /** Kind */
  readonly "knowledge_field_kind": readonly [];
  /** Identifier */
  readonly "knowledge_field_slug": readonly [];
  /** Optional. Lowercase letters, digits and hyphens; left empty, it comes from the title. It is the skill's name and how agents refer to the entry. */
  readonly "knowledge_field_slug_help": readonly [];
  /** Description */
  readonly "knowledge_field_summary": readonly [];
  /** One line: when to use it */
  readonly "knowledge_field_summary_prompt": readonly [];
  /** Tags */
  readonly "knowledge_field_tags": readonly [];
  /** Comma separated */
  readonly "knowledge_field_tags_prompt": readonly [];
  /** Title */
  readonly "knowledge_field_title": readonly [];
  /** Publish a release */
  readonly "knowledge_field_title_prompt": readonly [];
  /** Procedures and notes for all your projects. Every session sees them; only you and Koe write them. */
  readonly "knowledge_global_explanation": readonly [];
  /** What applies to all your projects lives in Koe's “Knowledge” tab. */
  readonly "knowledge_global_footnote": readonly [];
  /** What applies to all your projects is in Koe's knowledge: in the ⋯ menu of its chat, or by long-pressing its band in the list. */
  readonly "knowledge_global_footnote_iphone": readonly [];
  /** Global knowledge */
  readonly "knowledge_global_title": readonly [];
  /** Note */
  readonly "knowledge_kind_note": readonly [];
  /** Procedure */
  readonly "knowledge_kind_procedure": readonly [];
  /** The knowledge base could not be loaded. */
  readonly "knowledge_list_failed": readonly [];
  /** No entries */
  readonly "knowledge_list_none": readonly [];
  /** Couldn't load the knowledge base. */
  readonly "knowledge_load_failed": readonly [];
  /** Loading the knowledge base… */
  readonly "knowledge_loading": readonly [];
  /** Turn into a note */
  readonly "knowledge_make_note": readonly [];
  /** Turn into a procedure */
  readonly "knowledge_make_procedure": readonly [];
  /** Mark as reviewed */
  readonly "knowledge_mark_reviewed": readonly [];
  /** More actions */
  readonly "knowledge_more_actions": readonly [];
  /** Add */
  readonly "knowledge_new": readonly [];
  /** New note */
  readonly "knowledge_new_note": readonly [];
  /** New procedure */
  readonly "knowledge_new_procedure": readonly [];
  /** Not reviewed */
  readonly "knowledge_not_reviewed": readonly [];
  /** Koe wrote it and you haven't reviewed it yet. */
  readonly "knowledge_not_reviewed_by_orchestrator": readonly [];
  /** The session “{session}” wrote it and you haven't reviewed it yet. */
  readonly "knowledge_not_reviewed_by_session": readonly [session: TextArgument];
  /** You haven't reviewed it yet. */
  readonly "knowledge_not_reviewed_note": readonly [];
  /** Not saved */
  readonly "knowledge_not_saved_yet": readonly [];
  /** Information: a decision and its reasons, history, a detail. Agents see its description and read it when they need it. */
  readonly "knowledge_note_help": readonly [];
  /** How to do something. Agents see it as a skill and load it when needed; you can call it with {skill}. */
  readonly "knowledge_procedure_help": readonly [skill: TextArgument];
  /** Invalid request */
  readonly "knowledge_remote_invalid_request": readonly [];
  /** Loading the engine's knowledge base… */
  readonly "knowledge_remote_loading": readonly [];
  /** Not connected to the engine */
  readonly "knowledge_remote_no_connection": readonly [];
  /** The engine did not answer */
  readonly "knowledge_remote_no_response": readonly [];
  /** Global */
  readonly "knowledge_scope_global": readonly [];
  /** Search */
  readonly "knowledge_search": readonly [];
  /** Clear the search */
  readonly "knowledge_search_clear": readonly [];
  /** No entry has those words. */
  readonly "knowledge_search_empty": readonly [];
  /** Couldn't search the knowledge base. */
  readonly "knowledge_search_failed": readonly [];
  /** Knowledge base */
  readonly "knowledge_section_title": readonly [];
  /** Skill name: type it in the agent's terminal to load it. */
  readonly "knowledge_skill_name_help": readonly [];
  /** Knowledge */
  readonly "knowledge_tab": readonly [];
  /** Use the new one */
  readonly "knowledge_use_new": readonly [];
  /** Koe runs on {agent}: {state}. Koe does not start until you choose another agent or fix this one. */
  readonly "koe_agent_blocked": readonly [agent: TextArgument, state: TextArgument];
  /** Koe's agent did not change */
  readonly "koe_agent_change_failed": readonly [];
  /** Change agent */
  readonly "koe_agent_confirm_change": readonly [];
  /** Koe will start a new conversation in {agent} with a handoff of where it was. Its memory, mode and plans stay, and the previous conversation is kept. */
  readonly "koe_agent_confirm_message": readonly [agent: TextArgument];
  /** Move Koe to {agent}? */
  readonly "koe_agent_confirm_title": readonly [agent: TextArgument];
  /** Koe's agent */
  readonly "koe_agent_field": readonly [];
  /** None yet */
  readonly "koe_agent_none": readonly [];
  /** Cannot run Koe */
  readonly "koe_agent_state_not_eligible": readonly [];
  /** Koe does not start until you choose another agent or fix {agent}. */
  readonly "koe_agent_unavailable_note": readonly [agent: TextArgument];
  /** Could not change who looks after the session */
  readonly "koe_footprint_failed": readonly [];
  /** Koe, Look After It */
  readonly "koe_footprint_give": readonly [];
  /** Koe looks after it */
  readonly "koe_footprint_mark": readonly [];
  /** I'll Look After It */
  readonly "koe_footprint_take": readonly [];
  /** Koe is looking at it */
  readonly "koe_looking_at_it": readonly [];
  /** Koe options */
  readonly "koe_menu": readonly [];
  /** Pause Koe */
  readonly "koe_menu_pause": readonly [];
  /** Resume Koe */
  readonly "koe_menu_resume": readonly [];
  /** From Koe */
  readonly "koe_message_from": readonly [];
  /** To Koe */
  readonly "koe_message_to": readonly [];
  /** Koe's note */
  readonly "koe_note_lead": readonly [];
  /** Paused */
  readonly "koe_paused_note": readonly [];
  /** Loading Koe's settings… */
  readonly "koe_settings_loading": readonly [];
  /** This engine can't check that this app is yours, so it won't let you change this from here. Change it in KoeCode's Mac app or on a linked phone. */
  readonly "koe_settings_read_only_reason": readonly [];
  /** The engine did not allow this change from this connection. Nothing changed. */
  readonly "koe_settings_unauthorized": readonly [];
  /** Koe's voice */
  readonly "koe_voice": readonly [];
  /** Language */
  readonly "language_header": readonly [];
  /** Last connected: {when} */
  readonly "last_connected": readonly [when: TextArgument];
  /** License: {license} */
  readonly "license_label": readonly [license: TextArgument];
  /** Source */
  readonly "license_source": readonly [];
  /** License text */
  readonly "license_text": readonly [];
  /** Used for */
  readonly "license_use": readonly [];
  /** Version */
  readonly "license_version": readonly [];
  /** Website */
  readonly "license_website": readonly [];
  /** All licenses */
  readonly "licenses_back": readonly [];
  /** The app downloads it when it is needed: it is not inside the package. */
  readonly "licenses_downloaded": readonly [];
  /** The list of licenses could not be read. */
  readonly "licenses_failed": readonly [];
  /** KoeCode is free software under the GNU GPL version 3 or later. Open an entry to read its full license. */
  readonly "licenses_footer": readonly [];
  /** This app is built with the following software and resources */
  readonly "licenses_header": readonly [];
  /** KoeCode is free software: you can redistribute it and modify it under the terms of the GNU General Public License, version 3. */
  readonly "licenses_koecode_free_software": readonly [];
  /** GNU General Public License v3 */
  readonly "licenses_koecode_license": readonly [];
  /** Reading the licenses… */
  readonly "licenses_loading": readonly [];
  /** Source code */
  readonly "licenses_source_code": readonly [];
  /** The license list is not available in this build. */
  readonly "licenses_unavailable": readonly [];
  /** {count, plural, one {... {count} more line} other {... {count} more lines}} */
  readonly "lines_more": readonly [count: number];
  /** The engine could not open a pairing window. */
  readonly "link_device_error_generic": readonly [];
  /** The engine did not answer in time. */
  readonly "link_device_error_timeout": readonly [];
  /** No device was linked with it. Ask for a new code to link one. */
  readonly "link_device_expired_hint": readonly [];
  /** This computer's engine is not connected yet. The code is asked for by itself as soon as it connects. */
  readonly "link_device_no_engine": readonly [];
  /** Asking the engine for a code… */
  readonly "link_device_opening": readonly [];
  /** {device} linked */
  readonly "link_device_paired": readonly [device: TextArgument];
  /** You can now use KoeCode from this device. */
  readonly "link_device_paired_message": readonly [];
  /** PIN {pin} */
  readonly "link_device_pin_label": readonly [pin: TextArgument];
  /** The relay could not start. You can link the device on your network. */
  readonly "link_device_relay_failed": readonly [];
  /** Starting the relay… */
  readonly "link_device_relay_starting": readonly [];
  /** Linking... */
  readonly "linking": readonly [];
  /** Listening... */
  readonly "listening": readonly [];
  /** Front camera */
  readonly "live_video_source_front_camera": readonly [];
  /** Ray-Ban Meta glasses */
  readonly "live_video_source_glasses": readonly [];
  /** No live video */
  readonly "live_video_source_off": readonly [];
  /** Rear camera */
  readonly "live_video_source_rear_camera": readonly [];
  /** Loading... */
  readonly "loading": readonly [];
  /** Loading conversation… */
  readonly "loading_conversation": readonly [];
  /** Loading terminal... */
  readonly "loading_terminal": readonly [];
  /** Loading voices… */
  readonly "loading_voices": readonly [];
  /** Enter a host name or IP address with an optional port. Use brackets around an IPv6 address when adding a port. */
  readonly "local_network_address_invalid": readonly [];
  /** The engine advertises this address to all linked devices when direct connection is on. */
  readonly "local_network_address_scope": readonly [];
  /** Waiting for the app’s identity */
  readonly "local_network_awaiting_identity": readonly [];
  /** Port already in use */
  readonly "local_network_awaiting_port": readonly [];
  /** Opens a port on every network of the computer running the engine, including VPNs. Devices can connect directly and pair with a PIN. */
  readonly "local_network_footer": readonly [];
  /** Port open */
  readonly "local_network_listening": readonly [];
  /** This engine started without a network port, so the setting opens none. */
  readonly "local_network_no_port": readonly [];
  /** Another program holds the engine’s address ({address}). Close it and turn the switch on again. */
  readonly "local_network_port_taken": readonly [address: TextArgument];
  /** Could not change direct connection settings */
  readonly "local_network_set_failed": readonly [];
  /** Direct connection */
  readonly "local_network_title": readonly [];
  /** Turn on */
  readonly "local_network_turn_on": readonly [];
  /** The direct connection status is unknown. */
  readonly "local_network_unknown": readonly [];
  /** If you cancel, Windows will block direct connections and will not ask again. */
  readonly "local_network_windows_cancel": readonly [];
  /** Windows will ask whether “koecode”, KoeCode’s engine, may communicate on your network. Keep private networks (home or work) checked and select “Allow access”. */
  readonly "local_network_windows_message": readonly [];
  /** Before you open the engine to your network */
  readonly "local_network_windows_title": readonly [];
  /** Main Menu */
  readonly "main_menu": readonly [];
  /** Main */
  readonly "main_session_badge": readonly [];
  /** Make main session */
  readonly "make_main_session": readonly [];
  /** Server actions */
  readonly "mcp_actions": readonly [];
  /** Add argument */
  readonly "mcp_add_argument": readonly [];
  /** Only in this project, for all its agents */
  readonly "mcp_add_engine": readonly [];
  /** Add header */
  readonly "mcp_add_header": readonly [];
  /** Shared in the repository (.mcp.json) */
  readonly "mcp_add_project": readonly [];
  /** Add server */
  readonly "mcp_add_server": readonly [];
  /** Add variable */
  readonly "mcp_add_variable": readonly [];
  /** Address */
  readonly "mcp_address": readonly [];
  /** ACP agents */
  readonly "mcp_agent_acp": readonly [];
  /** Sessions of {agents} don't get it. */
  readonly "mcp_agents_skipping": readonly [agents: TextArgument];
  /** Sessions of {agents} don't get it: they don't support SSE servers. */
  readonly "mcp_agents_skipping_sse": readonly [agents: TextArgument];
  /** Built in: KoeCode's tools (tasks, sessions, plans, processes…). Always on; it cannot be edited. */
  readonly "mcp_built_in_description": readonly [];
  /** Always on */
  readonly "mcp_builtin_active": readonly [];
  /** Tasks, sessions, plans and processes */
  readonly "mcp_builtin_services": readonly [];
  /** The destination has changed. Re-enter these values before saving. */
  readonly "mcp_change_keys": readonly [];
  /** npx, node, uvx… */
  readonly "mcp_command_placeholder": readonly [];
  /** Customize in this project */
  readonly "mcp_customize": readonly [];
  /** Customized in this project */
  readonly "mcp_customized_here": readonly [];
  /** Only in this project: KoeCode keeps it, outside the repository and Claude Code's configuration, and every session of the project gets it. */
  readonly "mcp_destination_engine": readonly [];
  /** Just for you and just in this project: saved in your private Claude Code configuration (~/.claude.json) for each folder of the project. */
  readonly "mcp_destination_local": readonly [];
  /** Shared: saved in .mcp.json of the root folder, which goes into the repository. Whoever opens the project will have to approve it. */
  readonly "mcp_destination_project": readonly [];
  /** In all your projects: saved in your Claude Code user configuration (~/.claude.json). */
  readonly "mcp_destination_user": readonly [];
  /** Different in {folders} (changed outside KoeCode). Saving a change applies it to every folder. */
  readonly "mcp_differs_in": readonly [folders: TextArgument];
  /** To add or edit a server for this project, use KoeCode on your computer or ask Koe. */
  readonly "mcp_edit_elsewhere": readonly [];
  /** Edit in Settings */
  readonly "mcp_edit_user_servers": readonly [];
  /** Edit MCP server */
  readonly "mcp_editor_edit_title": readonly [];
  /** New MCP server */
  readonly "mcp_editor_new_title": readonly [];
  /** Turn this server on or off in the project's sessions */
  readonly "mcp_enabled_help": readonly [];
  /** Claude Code did not accept the change: {message} */
  readonly "mcp_error_cli_failed": readonly [message: TextArgument];
  /** Type the command that starts the server. */
  readonly "mcp_error_command_required": readonly [];
  /** The engine cannot find Claude Code (the claude command) on its computer. */
  readonly "mcp_error_engine_cli_not_found": readonly [];
  /** The engine cannot read Claude Code's configuration (~/.claude.json); it has not touched it. */
  readonly "mcp_error_engine_config_unreadable": readonly [];
  /** Another Claude Code process rewrote the configuration at the same time and the change was not saved. Try again. */
  readonly "mcp_error_engine_not_persisted": readonly [];
  /** The name can only have letters, numbers, hyphens, dots and underscores. */
  readonly "mcp_error_name_invalid": readonly [];
  /** Give it a name. */
  readonly "mcp_error_name_required": readonly [];
  /** There is already a server called “{name}”. */
  readonly "mcp_error_name_taken": readonly [name: TextArgument];
  /** Type the server's URL. */
  readonly "mcp_error_url_required": readonly [];
  /** Arguments */
  readonly "mcp_field_args": readonly [];
  /** Command */
  readonly "mcp_field_command": readonly [];
  /** Environment variables */
  readonly "mcp_field_env": readonly [];
  /** Headers */
  readonly "mcp_field_headers": readonly [];
  /** Name */
  readonly "mcp_field_key": readonly [];
  /** Name */
  readonly "mcp_field_name": readonly [];
  /** Type */
  readonly "mcp_field_type": readonly [];
  /** URL */
  readonly "mcp_field_url": readonly [];
  /** Value */
  readonly "mcp_field_value": readonly [];
  /** Add MCP… */
  readonly "mcp_global_add": readonly [];
  /** Edit… */
  readonly "mcp_global_edit": readonly [];
  /** Agents use these across projects. Add servers for just one project in its MCP tab. */
  readonly "mcp_global_footer": readonly [];
  /** Off in Settings */
  readonly "mcp_global_off": readonly [];
  /** Remove “{name}”? */
  readonly "mcp_global_remove": readonly [name: TextArgument];
  /** This deletes its configuration for every agent. To stop using it temporarily, turn it off instead. */
  readonly "mcp_global_remove_detail": readonly [];
  /** Hide tools */
  readonly "mcp_hide_tools": readonly [];
  /** Hide the value */
  readonly "mcp_hide_value": readonly [];
  /** Add */
  readonly "mcp_import_add": readonly [];
  /** Added */
  readonly "mcp_import_added": readonly [];
  /** Choose the MCP server to add. */
  readonly "mcp_import_choose": readonly [];
  /** npx -y docs-mcp --local\nhttps://docs.example.com/mcp */
  readonly "mcp_import_example": readonly [];
  /** Add “{name}” */
  readonly "mcp_import_named": readonly [name: TextArgument];
  /** Continue */
  readonly "mcp_import_next": readonly [];
  /** Review the details before adding it. */
  readonly "mcp_import_review": readonly [];
  /** Paste the command, address or configuration JSON. */
  readonly "mcp_import_text": readonly [];
  /** Add an MCP server */
  readonly "mcp_import_title": readonly [];
  /** .mcp.json goes into the repository: do not write secret values there. Use $'{'VARIABLE'}' in {keys} and set the variable in your environment. */
  readonly "mcp_literal_secrets_warning": readonly [keys: TextArgument];
  /** Reading the servers… */
  readonly "mcp_loading": readonly [];
  /** In this folder's Claude Code configuration */
  readonly "mcp_local_in_claude_config": readonly [];
  /** A value is missing */
  readonly "mcp_missing_value": readonly [];
  /** More information */
  readonly "mcp_more_info": readonly [];
  /** Enter a single command or address. Enter credentials in their own fields. */
  readonly "mcp_one_command": readonly [];
  /** Replaces the global one with the same name. */
  readonly "mcp_override_note": readonly [];
  /** Replaces the repository's one with the same name. */
  readonly "mcp_override_project_note": readonly [];
  /** Pending changes */
  readonly "mcp_pending": readonly [];
  /** Restart sessions… */
  readonly "mcp_pending_action": readonly [];
  /** Waiting for approval: turn it on to approve it in this project. */
  readonly "mcp_pending_approval": readonly [];
  /** Busy sessions won’t restart. You can restart them when they finish. */
  readonly "mcp_pending_busy": readonly [];
  /** New sessions already use the changes. */
  readonly "mcp_pending_detail": readonly [];
  /** Restart sessions? */
  readonly "mcp_pending_question": readonly [];
  /** Restart */
  readonly "mcp_pending_restart": readonly [];
  /** Open sessions still use the previous settings */
  readonly "mcp_pending_title": readonly [];
  /** Every session of the project, with any agent, gets them when it starts. */
  readonly "mcp_project_footer": readonly [];
  /** They apply to the whole project: {project} and its subfolders. */
  readonly "mcp_project_scope": readonly [project: TextArgument];
  /** They apply to the whole project: {project} and its subfolders, and also to {folders}, outside that folder. */
  readonly "mcp_project_scope_outside": readonly [project: TextArgument, folders: TextArgument];
  /** The servers this project's sessions get. */
  readonly "mcp_project_subtitle": readonly [];
  /** This connection can only see this engine's MCP configuration: changes are made from the engine's computer. */
  readonly "mcp_read_only": readonly [];
  /** Rejected in this project. */
  readonly "mcp_rejected": readonly [];
  /** Remove */
  readonly "mcp_remove": readonly [];
  /** Remove the server “{name}”? */
  readonly "mcp_remove_confirm": readonly [name: TextArgument];
  /** Remove */
  readonly "mcp_remove_row": readonly [];
  /** Later */
  readonly "mcp_restart_later": readonly [];
  /** Changes apply when the sessions restart. */
  readonly "mcp_restart_needed": readonly [];
  /** Open sessions: {sessions} */
  readonly "mcp_restart_running": readonly [sessions: TextArgument];
  /** Restart sessions */
  readonly "mcp_restart_sessions": readonly [];
  /** Not restarted because they are busy: {sessions}. Try again when they finish. */
  readonly "mcp_restart_skipped": readonly [sessions: TextArgument];
  /** Restarting… */
  readonly "mcp_restarting": readonly [];
  /** Show the value */
  readonly "mcp_reveal_value": readonly [];
  /** Remove the customization of “{name}” and go back to the global server? */
  readonly "mcp_revert_confirm": readonly [name: TextArgument];
  /** Back to global */
  readonly "mcp_revert_to_global": readonly [];
  /** Save in the project */
  readonly "mcp_save_to_project": readonly [];
  /** KoeCode */
  readonly "mcp_scope_built_in": readonly [];
  /** Local */
  readonly "mcp_scope_local": readonly [];
  /** Project */
  readonly "mcp_scope_project": readonly [];
  /** User */
  readonly "mcp_scope_user": readonly [];
  /** Built in */
  readonly "mcp_section_built_in": readonly [];
  /** None */
  readonly "mcp_section_empty": readonly [];
  /** This project's own */
  readonly "mcp_section_engine": readonly [];
  /** From the repository */
  readonly "mcp_section_repository": readonly [];
  /** They come from the .mcp.json file at the root of the repository. It goes with the code, so everyone who works on it shares them. */
  readonly "mcp_section_repository_info": readonly [];
  /** Global, in all your projects */
  readonly "mcp_section_user_all_projects": readonly [];
  /** The whole server is denied in this project's permissions. */
  readonly "mcp_server_denied": readonly [];
  /** MCP servers */
  readonly "mcp_servers_title": readonly [];
  /** Show tools */
  readonly "mcp_show_tools": readonly [];
  /** Project MCP servers */
  readonly "mcp_tip_edit_title": readonly [];
  /** Denied in another configuration file (settings.json); change it there. */
  readonly "mcp_tool_denied_elsewhere": readonly [];
  /** Allowed: the agent can use it. Turned off, it is added to the denied permissions of the project's folders. */
  readonly "mcp_tools_allowed_help": readonly [];
  /** The server offers no tools. */
  readonly "mcp_tools_empty": readonly [];
  /** They could not be listed: {reason} */
  readonly "mcp_tools_failed": readonly [reason: TextArgument];
  /** Asking for the tools… */
  readonly "mcp_tools_loading": readonly [];
  /** They cannot be listed without signing in: this server asks for a login, and only Claude Code holds it. */
  readonly "mcp_tools_need_auth": readonly [];
  /** Ask again */
  readonly "mcp_tools_refresh": readonly [];
  /** The tools of an SSE server cannot be listed. */
  readonly "mcp_tools_unsupported": readonly [];
  /** HTTP */
  readonly "mcp_type_http": readonly [];
  /** SSE */
  readonly "mcp_type_sse": readonly [];
  /** Local command (stdio) */
  readonly "mcp_type_stdio": readonly [];
  /** https://example.com/mcp */
  readonly "mcp_url_placeholder": readonly [];
  /** Turn it on or off in this project only */
  readonly "mcp_user_enabled_help": readonly [];
  /** Variables */
  readonly "mcp_variables": readonly [];
  /** Cancelled */
  readonly "message_cancelled": readonly [];
  /** Not sent */
  readonly "message_not_sent": readonly [];
  /** Queued */
  readonly "message_queued": readonly [];
  /** Another app is using the microphone */
  readonly "mic_in_use_by_other_app": readonly [];
  /** Microphone not available */
  readonly "mic_not_available": readonly [];
  /** Microphone permission */
  readonly "microphone_permission": readonly [];
  /** Microphone access is disabled. Enable it in Settings to use voice mode. */
  readonly "microphone_permission_denied": readonly [];
  /** Default */
  readonly "model_default": readonly [];
  /** Default ({model}) */
  readonly "model_default_named": readonly [model: TextArgument];
  /** Error loading voice models */
  readonly "model_load_error": readonly [];
  /** Other versions… */
  readonly "model_other_versions": readonly [];
  /** Move to project */
  readonly "move_to_project": readonly [];
  /** Mute */
  readonly "mute": readonly [];
  /** Mute microphone */
  readonly "mute_microphone": readonly [];
  /** Name: */
  readonly "name": readonly [];
  /** Home */
  readonly "navigation_home": readonly [];
  /** No connections yet */
  readonly "never_connected": readonly [];
  /** New folder */
  readonly "new_folder": readonly [];
  /** New folder… */
  readonly "new_folder_ellipsis": readonly [];
  /** It is created in the open folder, along with the project. */
  readonly "new_folder_note": readonly [];
  /** New name */
  readonly "new_name": readonly [];
  /** New project */
  readonly "new_project": readonly [];
  /** Continue */
  readonly "new_project_continue": readonly [];
  /** New project… */
  readonly "new_project_ellipsis": readonly [];
  /** Root folder */
  readonly "new_project_folder": readonly [];
  /** This folder is already the root of “{project}”. */
  readonly "new_project_folder_taken": readonly [project: TextArgument];
  /** You'll come back here to set up its session: the project is created with it. */
  readonly "new_project_for_session_note": readonly [];
  /** Picture */
  readonly "new_project_picture": readonly [];
  /** Use {file} */
  readonly "new_project_use_image": readonly [file: TextArgument];
  /** New session */
  readonly "new_session": readonly [];
  /** Creating… */
  readonly "new_session_creating": readonly [];
  /** Without a connection to the engine there is no project or agent to choose. */
  readonly "new_session_engine_offline": readonly [];
  /** Without a connection to the engine there is no project or agent to choose. Try again or choose another engine. */
  readonly "new_session_engine_offline_other": readonly [];
  /** Agent: */
  readonly "new_session_field_agent": readonly [];
  /** Engine: */
  readonly "new_session_field_engine": readonly [];
  /** Model: */
  readonly "new_session_field_model": readonly [];
  /** Project: */
  readonly "new_session_field_project": readonly [];
  /** Folder */
  readonly "new_session_folder": readonly [];
  /** /home/you/project */
  readonly "new_session_folder_hint": readonly [];
  /** This folder isn't in any project. Create one with it, and this session will be its main session. */
  readonly "new_session_folder_no_project": readonly [];
  /** Choose a folder inside “{folder}”. */
  readonly "new_session_folder_outside": readonly [folder: TextArgument];
  /** In the new project “{project}”, created with this session */
  readonly "new_session_in_new_project": readonly [project: TextArgument];
  /** In the project “{project}” */
  readonly "new_session_in_project": readonly [project: TextArgument];
  /** The engine does not accept that folder. Write the absolute path of a folder on its machine. */
  readonly "new_session_invalid_folder": readonly [];
  /** More agents… */
  readonly "new_session_more_agents": readonly [];
  /** Name */
  readonly "new_session_name": readonly [];
  /** Optional */
  readonly "new_session_name_optional": readonly [];
  /** No connected engine can create sessions. */
  readonly "new_session_no_engine": readonly [];
  /** No folder chosen */
  readonly "new_session_no_folder": readonly [];
  /** This folder isn't in any project of this engine. */
  readonly "new_session_no_project": readonly [];
  /** This engine has no projects yet. Create one to start. */
  readonly "new_session_no_projects": readonly [];
  /** The name is optional. The session will work in the project's root folder. */
  readonly "new_session_note": readonly [];
  /** Other folder… */
  readonly "new_session_other_folder": readonly [];
  /** The session works in the project's folder on that engine's machine. */
  readonly "new_session_remote_folder_note": readonly [];
  /** Next */
  readonly "next": readonly [];
  /** Next Session */
  readonly "next_session": readonly [];
  /** Next Thing Waiting for You */
  readonly "next_session_needing_you": readonly [];
  /** No active sessions */
  readonly "no_active_sessions": readonly [];
  /** Not connected */
  readonly "no_device_connected": readonly [];
  /** No devices paired */
  readonly "no_devices_paired": readonly [];
  /** No engine available */
  readonly "no_engines": readonly [];
  /** No microphone permission */
  readonly "no_mic_permission": readonly [];
  /** No root folder */
  readonly "no_project_root_folder": readonly [];
  /** No projects */
  readonly "no_projects": readonly [];
  /** No session */
  readonly "no_session": readonly [];
  /** No session selected */
  readonly "no_session_selected": readonly [];
  /** Choose a session in the sidebar, or create a new one. */
  readonly "no_session_selected_footer": readonly [];
  /** No sessions */
  readonly "no_sessions": readonly [];
  /** None */
  readonly "none": readonly [];
  /** Not now */
  readonly "not_now": readonly [];
  /** Check delivery */
  readonly "notice_check": readonly [];
  /** On this computer */
  readonly "notice_computer": readonly [];
  /** What you get notified about */
  readonly "notice_events": readonly [];
  /** Couldn’t save the change. Try again. */
  readonly "notice_failed": readonly [];
  /** When Koe writes to you */
  readonly "notice_koe": readonly [];
  /** Updates from Koe. Questions always reach you. */
  readonly "notice_koe_info": readonly [];
  /** Plans, messages from Koe and replies. */
  readonly "notice_other_detail": readonly [];
  /** Sound for other alerts */
  readonly "notice_other_sound": readonly [];
  /** When a plan finishes */
  readonly "notice_plan": readonly [];
  /** So you can review and merge it. */
  readonly "notice_plan_info": readonly [];
  /** Couldn’t play the sound. */
  readonly "notice_preview_failed": readonly [];
  /** Couldn’t open system settings. */
  readonly "notice_settings_failed": readonly [];
  /** System settings… */
  readonly "notice_system": readonly [];
  /** Sends you a test notification. */
  readonly "notice_test_detail": readonly [];
  /** Test */
  readonly "notice_try": readonly [];
  /** When a session finishes replying */
  readonly "notice_turn": readonly [];
  /** One per reply. You may get a lot of alerts. */
  readonly "notice_turn_info": readonly [];
  /** When something needs your reply */
  readonly "notice_waiting": readonly [];
  /** Also when Koe asks you a question. */
  readonly "notice_waiting_detail": readonly [];
  /** Permissions, questions and stalled sessions or plans. */
  readonly "notice_waiting_info": readonly [];
  /** Sound when waiting for your reply */
  readonly "notice_waiting_sound": readonly [];
  /** Disabled in system settings: KoeCode can’t notify you */
  readonly "notice_windows_disabled": readonly [];
  /** Allowed: {tool} */
  readonly "notification_answer_allowed": readonly [tool: TextArgument];
  /** Denied: {tool} */
  readonly "notification_answer_denied": readonly [tool: TextArgument];
  /** The answer did not reach the engine. Open the session to answer it. */
  readonly "notification_answer_failed": readonly [];
  /** Not sent: {engine} is not connected. Try again or open the session. */
  readonly "notification_answer_not_connected": readonly [engine: TextArgument];
  /** Answer sent */
  readonly "notification_answer_sent": readonly [];
  /** the engine */
  readonly "notification_answer_the_host": readonly [];
  /** the tool */
  readonly "notification_answer_the_tool": readonly [];
  /** Permission */
  readonly "notification_answer_title": readonly [];
  /** Sent to {engine}, not confirmed yet. Open the session to check it. */
  readonly "notification_answer_unconfirmed": readonly [engine: TextArgument];
  /** Answering… */
  readonly "notification_answering": readonly [];
  /** Open */
  readonly "notification_open": readonly [];
  /** Chime */
  readonly "notification_sound_chime": readonly [];
  /** Ping */
  readonly "notification_sound_ping": readonly [];
  /** None */
  readonly "notification_sound_silent": readonly [];
  /** Soft */
  readonly "notification_sound_soft": readonly [];
  /** Default */
  readonly "notification_sound_standard": readonly [];
  /** Notifications work. This is how an agent will reach you. */
  readonly "notification_test_body": readonly [];
  /** Sent */
  readonly "notification_test_sent": readonly [];
  /** Without push, notifications only reach you while KoeCode is open. */
  readonly "notifications_no_push": readonly [];
  /** KoeCode cannot notify you. Turn its notifications on in the system settings. */
  readonly "notifications_off_message": readonly [];
  /** Notifications are off */
  readonly "notifications_off_title": readonly [];
  /** Allowed */
  readonly "notifications_permission_allowed": readonly [];
  /** Loading the engine's settings… */
  readonly "notifications_switches_loading": readonly [];
  /** Connect an engine to choose what alerts you. */
  readonly "notifications_switches_no_engine": readonly [];
  /** This connection is not allowed to change them on the engine. */
  readonly "notifications_switches_not_allowed": readonly [];
  /** This is how KoeCode lets you know. */
  readonly "notifications_test_body": readonly [];
  /** It couldn't be sent. Check notifications in the system settings. */
  readonly "notifications_test_failed": readonly [];
  /** Sent. Not seeing it? Check notifications in the system settings. */
  readonly "notifications_test_sent": readonly [];
  /** This is a test notification. This is how KoeCode lets you know. */
  readonly "notifications_test_text": readonly [];
  /** OK */
  readonly "ok": readonly [];
  /** Speak naturally, without pressing buttons */
  readonly "onboarding_feature_1": readonly [];
  /** Koe keeps you updated and asks about what matters */
  readonly "onboarding_feature_2": readonly [];
  /** Follow along on your phone wherever you are */
  readonly "onboarding_feature_3": readonly [];
  /** Tell Koe what you want and your agent will code it. */
  readonly "onboarding_subtitle": readonly [];
  /** Put on your headphones. Code without looking. */
  readonly "onboarding_title_headphones": readonly [];
  /** Open inactive session */
  readonly "open_inactive_session": readonly [];
  /** Open sessions in */
  readonly "open_sessions_in": readonly [];
  /** Chat */
  readonly "open_sessions_in_chat": readonly [];
  /** Only on this computer. You can switch views at any time in each session. */
  readonly "open_sessions_in_computer_description": readonly [];
  /** Only on this device. You can switch views at any time in each session. */
  readonly "open_sessions_in_device_description": readonly [];
  /** Terminal */
  readonly "open_sessions_in_terminal": readonly [];
  /** Open Settings */
  readonly "open_settings": readonly [];
  /** Koe */
  readonly "orchestrator_session_name": readonly [];
  /** It could not be done. */
  readonly "organization_action_failed": readonly [];
  /** This engine does not allow it. */
  readonly "organization_action_unavailable": readonly [];
  /** It changed in the meantime. Try again. */
  readonly "organization_error_conflict": readonly [];
  /** The engine did not accept the data. */
  readonly "organization_error_invalid_params": readonly [];
  /** It no longer exists. */
  readonly "organization_error_not_found": readonly [];
  /** This connection is not allowed to do it. */
  readonly "organization_error_unauthorized": readonly [];
  /** The engine cannot do it now. */
  readonly "organization_error_unavailable": readonly [];
  /** Other sessions */
  readonly "other_sessions": readonly [];
  /** Switch overlay style */
  readonly "overlay_style_toggle": readonly [];
  /** Running (already started outside the app) */
  readonly "own_engine_adopted": readonly [];
  /** The engine is missing from the app */
  readonly "own_engine_error_binary_missing": readonly [];
  /** The engine stopped as it started */
  readonly "own_engine_error_exited": readonly [];
  /** The engine could not be launched */
  readonly "own_engine_error_launch_failed": readonly [];
  /** No data folder for the engine */
  readonly "own_engine_error_no_data_dir": readonly [];
  /** No engine is running (development: only adopted) */
  readonly "own_engine_error_not_running": readonly [];
  /** The engine's socket path is too long */
  readonly "own_engine_error_socket_too_long": readonly [];
  /** The engine did not answer in time */
  readonly "own_engine_error_timeout": readonly [];
  /** Unknown error */
  readonly "own_engine_error_unknown": readonly [];
  /** This system cannot run the engine */
  readonly "own_engine_error_unsupported_system": readonly [];
  /** How the engine runs */
  readonly "own_engine_how_it_runs": readonly [];
  /** Started by the app */
  readonly "own_engine_started": readonly [];
  /** Unknown */
  readonly "own_engine_unknown": readonly [];
  /** Pair */
  readonly "pair": readonly [];
  /** Pair device */
  readonly "pair_device": readonly [];
  /** Paired on {date} */
  readonly "paired_on": readonly [date: TextArgument];
  /** Pair */
  readonly "pairing": readonly [];
  /** Allow the camera */
  readonly "pairing_camera_allow": readonly [];
  /** Pairing certificate error */
  readonly "pairing_certificate_error": readonly [];
  /** The code has expired */
  readonly "pairing_code_expired": readonly [];
  /** Expires in {time} */
  readonly "pairing_code_expires_in": readonly [time: TextArgument];
  /** Addresses */
  readonly "pairing_details_addresses": readonly [];
  /** Cannot search this network. Paste the link or enter the address. */
  readonly "pairing_discovery_off": readonly [];
  /** The engine didn't present the certificate it claims to have. It wasn't paired. */
  readonly "pairing_error_certificate_mismatch": readonly [];
  /** Pairing isn't open on the engine. Open it there and try again. */
  readonly "pairing_error_closed": readonly [];
  /** Pairing has closed. Start pairing again on the engine and scan the new QR code or paste the new link. */
  readonly "pairing_error_closed_link": readonly [];
  /** Couldn't pair with the engine. */
  readonly "pairing_error_failed": readonly [];
  /** This device can't find the identity its linked engines know. Restart it and try again. If this goes on, create a new identity. */
  readonly "pairing_error_identity_lost": readonly [];
  /** This isn't a KoeCode pairing link. */
  readonly "pairing_error_invalid_link": readonly [];
  /** This code has already been used or has expired. Scan a new QR code from the engine or paste a new link. */
  readonly "pairing_error_invalid_token": readonly [];
  /** The engine that answered isn't the one in the link. Nothing was paired. */
  readonly "pairing_error_link_mismatch": readonly [];
  /** This link is no longer valid: it was already used or has expired. Start pairing again on the engine. */
  readonly "pairing_error_link_used": readonly [];
  /** The engine could not be saved on this device. Try again. */
  readonly "pairing_error_not_saved": readonly [];
  /** The server that answered is not the engine of this code. Check that you are on the right network and try again. */
  readonly "pairing_error_not_the_engine": readonly [];
  /** The engine's identity could not be verified: someone on this network may be in the middle. Pair with the engine's QR code instead. */
  readonly "pairing_error_not_verified": readonly [];
  /** This is this computer's own engine: it is always in the list and is not added again. */
  readonly "pairing_error_own_engine": readonly [];
  /** Too many attempts. Wait a moment and try again. */
  readonly "pairing_error_rate_limited": readonly [];
  /** Paired, but couldn't connect to the engine. It will try again. */
  readonly "pairing_error_reconnect_failed": readonly [];
  /** The engine refused the pairing. Start again on the engine. */
  readonly "pairing_error_refused": readonly [];
  /** You need KoeCode Pro to use other engines alongside this computer’s engine. */
  readonly "pairing_error_several_engines_pro_mac": readonly [];
  /** Too many attempts. Wait a few minutes and start again. */
  readonly "pairing_error_too_many_attempts": readonly [];
  /** Can't connect to the engine. Check that it's running and reachable from this device. */
  readonly "pairing_error_unreachable": readonly [];
  /** Couldn't verify that this is your engine: someone on the network may be impersonating it. Nothing was paired. Try the engine's QR code instead. */
  readonly "pairing_error_verification_failed": readonly [];
  /** Connecting to the engine… */
  readonly "pairing_finishing": readonly [];
  /** Link copied */
  readonly "pairing_link_copied": readonly [];
  /** New code */
  readonly "pairing_new_code": readonly [];
  /** Create a new identity */
  readonly "pairing_new_identity": readonly [];
  /** The engines you had linked won't recognize this device: you'll have to link each one again. */
  readonly "pairing_new_identity_message": readonly [];
  /** Paste link */
  readonly "pairing_paste_link": readonly [];
  /** For a KoeCode engine: scan the code it shows when you pair it, or paste its link. */
  readonly "pairing_qr_message": readonly [];
  /** Scan again */
  readonly "pairing_scan_again": readonly [];
  /** Point the camera at the pairing QR code the engine shows. */
  readonly "pairing_scan_hint": readonly [];
  /** Scan QR code */
  readonly "pairing_scan_qr": readonly [];
  /** This device can't scan QR codes. Paste the engine's link instead. */
  readonly "pairing_scan_unavailable": readonly [];
  /** Already have Pro? Sign In */
  readonly "pairing_several_engines_sign_in": readonly [];
  /** Use a PIN */
  readonly "pairing_use_pin": readonly [];
  /** Choose a session */
  readonly "pane_no_session": readonly [];
  /** It opens here, next to the list. */
  readonly "pane_no_session_detail": readonly [];
  /** Panel closed: {tab} */
  readonly "panel_announce_closed": readonly [tab: TextArgument];
  /** Moved to another panel: {tab} */
  readonly "panel_announce_moved": readonly [tab: TextArgument];
  /** New panel: {tab} */
  readonly "panel_announce_split": readonly [tab: TextArgument];
  /** Divider between {before} and {after} */
  readonly "panel_divider_label": readonly [before: TextArgument, after: TextArgument];
  /** {percent}% */
  readonly "panel_divider_value": readonly [percent: TextArgument];
  /** the session's panels */
  readonly "panel_drop_target": readonly [];
  /** Panel below */
  readonly "panel_focus_down": readonly [];
  /** Panel on the left */
  readonly "panel_focus_left": readonly [];
  /** Panel on the right */
  readonly "panel_focus_right": readonly [];
  /** Panel above */
  readonly "panel_focus_up": readonly [];
  /** Split down */
  readonly "panel_split_down": readonly [];
  /** Split left */
  readonly "panel_split_left": readonly [];
  /** Split right */
  readonly "panel_split_right": readonly [];
  /** Split up */
  readonly "panel_split_up": readonly [];
  /** Whole window */
  readonly "panel_whole_window": readonly [];
  /** Delete… */
  readonly "parakeet_delete": readonly [];
  /** Paused */
  readonly "paused": readonly [];
  /** a background task */
  readonly "peer_message_background_task": readonly [];
  /** Koe, on your behalf */
  readonly "peer_message_delegated_by_koe": readonly [];
  /** Message from {name} */
  readonly "peer_message_from": readonly [name: TextArgument];
  /** Message from another session awaiting approval */
  readonly "peer_message_held": readonly [];
  /** Let me know when you finish */
  readonly "peer_message_notify_when_idle": readonly [];
  /** Show less */
  readonly "peer_message_show_less": readonly [];
  /** Show more */
  readonly "peer_message_show_more": readonly [];
  /** a subagent */
  readonly "peer_message_subagent": readonly [];
  /** Message to {name} */
  readonly "peer_message_to": readonly [name: TextArgument];
  /** another session */
  readonly "peer_message_unknown_session": readonly [];
  /** Pending */
  readonly "pending": readonly [];
  /** Allowed */
  readonly "permission_allowed": readonly [];
  /** Always allowed */
  readonly "permission_allowed_always": readonly [];
  /** Closed */
  readonly "permission_closed": readonly [];
  /** Denied */
  readonly "permission_denied": readonly [];
  /** Accept Edits */
  readonly "permission_mode_accept_edits": readonly [];
  /** Auto-accept file edits, still prompt for shell commands */
  readonly "permission_mode_accept_edits_desc": readonly [];
  /** Auto Mode */
  readonly "permission_mode_auto": readonly [];
  /** Claude decides permissions automatically with safety checks */
  readonly "permission_mode_auto_desc": readonly [];
  /** Bypass Permissions */
  readonly "permission_mode_bypass": readonly [];
  /** Skip all permission prompts (use with caution) */
  readonly "permission_mode_bypass_desc": readonly [];
  /** Default */
  readonly "permission_mode_default": readonly [];
  /** Standard permission prompts for all operations */
  readonly "permission_mode_default_desc": readonly [];
  /** Waiting for an answer */
  readonly "permission_pending": readonly [];
  /** Permission required */
  readonly "permission_required": readonly [];
  /** Permission: {tool} */
  readonly "permission_tool": readonly [tool: TextArgument];
  /** Files */
  readonly "picture_from_files": readonly [];
  /** Photos */
  readonly "picture_from_photos": readonly [];
  /** Abort */
  readonly "plan_abort": readonly [];
  /** Abort the plan “{title}”? The agents stop; the branch and the work done are kept. */
  readonly "plan_abort_confirm": readonly [title: TextArgument];
  /** The action could not be completed */
  readonly "plan_action_failed": readonly [];
  /** {agents}, with {time} of agent time */
  readonly "plan_agents_worked": readonly [agents: TextArgument, time: TextArgument];
  /** {agents}, with {time} of agent time and {turns} turns */
  readonly "plan_agents_worked_turns": readonly [agents: TextArgument, time: TextArgument, turns: TextArgument];
  /** All reviewed */
  readonly "plan_all_reviewed": readonly [];
  /** Answer and continue */
  readonly "plan_answer_send": readonly [];
  /** Archive plan */
  readonly "plan_archive": readonly [];
  /** Fold the block */
  readonly "plan_block_fold": readonly [];
  /** Unfold the block */
  readonly "plan_block_unfold": readonly [];
  /** {done}/{total} */
  readonly "plan_card_progress": readonly [done: TextArgument, total: TextArgument];
  /** {title} · {status} */
  readonly "plan_chip": readonly [title: TextArgument, status: TextArgument];
  /** +{count} */
  readonly "plan_chips_more": readonly [count: TextArgument];
  /** More open plans: {plans} */
  readonly "plan_chips_more_help": readonly [plans: TextArgument];
  /** Shows the other plans to pick another */
  readonly "plan_choose_hint": readonly [];
  /** {title} · {when} */
  readonly "plan_closed_item": readonly [title: TextArgument, when: TextArgument];
  /** Closed plans */
  readonly "plan_closed_plans": readonly [];
  /** Closed ({count}) */
  readonly "plan_closed_plans_count": readonly [count: TextArgument];
  /** Step */
  readonly "plan_column_step": readonly [];
  /** Time */
  readonly "plan_column_time": readonly [];
  /** Type */
  readonly "plan_column_type": readonly [];
  /** Approving it starts “{step}”. */
  readonly "plan_contract_approve_starts": readonly [step: TextArgument];
  /** {count, plural, one {It has {count} criterion.} other {It has {count} criteria.}} */
  readonly "plan_contract_criteria": readonly [count: number];
  /** Waiting for the engine… */
  readonly "plan_control_busy": readonly [];
  /** {count, plural, one {{count} round of corrections} other {{count} rounds of corrections}} */
  readonly "plan_correction_rounds": readonly [count: number];
  /** Criteria */
  readonly "plan_criteria_title": readonly [];
  /** Agents */
  readonly "plan_data_agents": readonly [];
  /** Branch */
  readonly "plan_data_branch": readonly [];
  /** Cost (as the agents tell it) */
  readonly "plan_data_cost": readonly [];
  /** {count, plural, one {Worktree} other {Worktrees}} */
  readonly "plan_data_worktrees": readonly [count: number];
  /** Delete plan */
  readonly "plan_delete": readonly [];
  /** Delete the plan “{title}”? Its state and steps are removed for good. */
  readonly "plan_delete_confirm": readonly [title: TextArgument];
  /** Depends on {list} */
  readonly "plan_depends_on": readonly [list: TextArgument];
  /** Paused for lack of disk: {free} free, and a build needs about {need} on top of the {minimum} kept free. Free some space and resume it. */
  readonly "plan_disk_paused": readonly [free: TextArgument, need: TextArgument, minimum: TextArgument];
  /** Waiting for disk: the next step needs about {need} and {free} are free ({minimum} kept free). It starts when another build ends. */
  readonly "plan_disk_waiting": readonly [need: TextArgument, free: TextArgument, minimum: TextArgument];
  /** Running for {duration} */
  readonly "plan_elapsed_going": readonly [duration: TextArgument];
  /** Took {duration} */
  readonly "plan_elapsed_took": readonly [duration: TextArgument];
  /** {count, plural, one {{count} blocking} other {{count} blocking}} */
  readonly "plan_findings_blocking": readonly [count: number];
  /** Blocking */
  readonly "plan_findings_blocking_title": readonly [];
  /** {count, plural, one {{count} note} other {{count} notes}} */
  readonly "plan_findings_notes": readonly [count: number];
  /** Notes */
  readonly "plan_findings_notes_title": readonly [];
  /** {count, plural, one {{count} preexisting} other {{count} preexisting}} */
  readonly "plan_findings_preexisting": readonly [count: number];
  /** Preexisting */
  readonly "plan_findings_preexisting_title": readonly [];
  /** This plan was deleted or archived. */
  readonly "plan_gone": readonly [];
  /** No connection to the service for {agent}. The plan will try again at {retryAt}. */
  readonly "plan_hold_network": readonly [agent: TextArgument, retryAt: TextArgument];
  /** Integrate */
  readonly "plan_integrate": readonly [];
  /** Brings the plan branch into your branch. It stops without touching anything of yours on conflicts or uncommitted changes in the way; when done it removes the worktree, the builds and the branch. */
  readonly "plan_integrate_help": readonly [];
  /** Integrate unreviewed */
  readonly "plan_integrate_unreviewed_accept": readonly [];
  /** This plan is unreviewed */
  readonly "plan_integrate_unreviewed_title": readonly [];
  /** Couldn't load the plan. */
  readonly "plan_load_failed": readonly [];
  /** The engine's computer slept {duration} while the plan ran: its agents were frozen and carried on after waking. */
  readonly "plan_mac_slept": readonly [duration: TextArgument];
  /** Approve the plan and go on */
  readonly "plan_mode_approve": readonly [];
  /** The agent only plans while in plan mode. Approve the plan so it carries it out in the same conversation. */
  readonly "plan_mode_card_detail": readonly [];
  /** Plan mode */
  readonly "plan_mode_card_title": readonly [];
  /** More plan data */
  readonly "plan_more_data": readonly [];
  /** No open plans */
  readonly "plan_no_open_plans": readonly [];
  /** This plan has no steps yet. Ask Koe, or the agent that drafted it, to add them; once it has some you can launch it. */
  readonly "plan_no_steps": readonly [];
  /** A plan without steps cannot be launched. */
  readonly "plan_no_steps_to_launch": readonly [];
  /** This engine's machine is on battery: if it sleeps, the plan stops until it wakes up. */
  readonly "plan_on_battery_engine": readonly [];
  /** {count, plural, one {{count} open plan} other {{count} open plans}} */
  readonly "plan_open_plans": readonly [count: number];
  /** Can't start while the plan “{title}” ({status}) works in {folders} */
  readonly "plan_overlap_blocks_start": readonly [title: TextArgument, status: TextArgument, folders: TextArgument];
  /** The plan “{title}” is completed but not integrated and also works in {folders}: integrating both may conflict */
  readonly "plan_overlap_unintegrated": readonly [title: TextArgument, folders: TextArgument];
  /** each block in its worktree */
  readonly "plan_parallel_worktrees": readonly [];
  /** Pause */
  readonly "plan_pause": readonly [];
  /** {total, plural, one {{done} of {total} piece} other {{done} of {total} pieces}} */
  readonly "plan_pieces_progress": readonly [done: TextArgument, total: number];
  /** Resume */
  readonly "plan_resume": readonly [];
  /** #{fix} corrected it, and review #{review} judges it. */
  readonly "plan_review_fix_done": readonly [fix: TextArgument, review: TextArgument];
  /** #{fix} corrects it, and review #{review} judges it afterwards. */
  readonly "plan_review_fix_going": readonly [fix: TextArgument, review: TextArgument];
  /** #{fix} corrected it in round {round}, and review #{review} does not pass: {met} of {total}. */
  readonly "plan_review_fix_not_passed": readonly [fix: TextArgument, review: TextArgument, round: TextArgument, met: TextArgument, total: TextArgument];
  /** #{fix} corrected it in round {round}, and review #{review} passes {met} of {total}. */
  readonly "plan_review_fix_passed": readonly [fix: TextArgument, review: TextArgument, round: TextArgument, met: TextArgument, total: TextArgument];
  /** Not passed */
  readonly "plan_review_not_passed": readonly [];
  /** Outdated */
  readonly "plan_review_outdated": readonly [];
  /** Passed */
  readonly "plan_review_passed": readonly [];
  /** Show less */
  readonly "plan_show_less": readonly [];
  /** Show all */
  readonly "plan_show_more": readonly [];
  /** Show plan */
  readonly "plan_show_plan": readonly [];
  /** {count, plural, one {{count} agent} other {{count} agents}} */
  readonly "plan_spend_agents": readonly [count: number];
  /** Agents launched for its steps and the time they worked, as the engine measures it */
  readonly "plan_spend_agents_help": readonly [];
  /** Start plan */
  readonly "plan_start": readonly [];
  /** Aborted */
  readonly "plan_status_aborted": readonly [];
  /** Archived */
  readonly "plan_status_archived": readonly [];
  /** Completed */
  readonly "plan_status_completed": readonly [];
  /** Drafting */
  readonly "plan_status_drafting": readonly [];
  /** Integrated */
  readonly "plan_status_merged": readonly [];
  /** Needs attention */
  readonly "plan_status_needs_attention": readonly [];
  /** Paused */
  readonly "plan_status_paused": readonly [];
  /** Running */
  readonly "plan_status_running": readonly [];
  /** Accept */
  readonly "plan_step_accept": readonly [];
  /** Added by #{number} */
  readonly "plan_step_added_by": readonly [number: TextArgument];
  /** Added by an agent */
  readonly "plan_step_added_by_agent": readonly [];
  /** Added by the engine */
  readonly "plan_step_added_by_engine": readonly [];
  /** Agent time */
  readonly "plan_step_agent_time": readonly [];
  /** With a text, a fresh agent does the step again with your answer. */
  readonly "plan_step_answer_hint": readonly [];
  /** Your answer for its next agent */
  readonly "plan_step_answer_placeholder": readonly [];
  /** Approve */
  readonly "plan_step_approve_contract": readonly [];
  /** Approve this contract? */
  readonly "plan_step_approve_question": readonly [];
  /** Brief */
  readonly "plan_step_brief": readonly [];
  /** Answer */
  readonly "plan_step_card_answer": readonly [];
  /** Review contract */
  readonly "plan_step_card_contract": readonly [];
  /** Review */
  readonly "plan_step_card_review": readonly [];
  /** Approving it freezes it, and what is left of the step is done and judged against it. */
  readonly "plan_step_changed_contract_hint": readonly [];
  /** A fresh agent writes the contract again with what you write. */
  readonly "plan_step_changes_hint": readonly [];
  /** Contract */
  readonly "plan_step_contract": readonly [];
  /** The contract comes when its agent closes the step. */
  readonly "plan_step_contract_later": readonly [];
  /** What must change in the contract */
  readonly "plan_step_contract_placeholder": readonly [];
  /** Cost (as the agent tells it) */
  readonly "plan_step_cost": readonly [];
  /** {total, plural, one {{met} of {total} criterion} other {{met} of {total} criteria}} */
  readonly "plan_step_criteria_met": readonly [met: TextArgument, total: number];
  /** Checked by: {check} */
  readonly "plan_step_criterion_check": readonly [check: TextArgument];
  /** Met */
  readonly "plan_step_criterion_met": readonly [];
  /** Not met */
  readonly "plan_step_criterion_not_met": readonly [];
  /** Criterion {number} */
  readonly "plan_step_criterion_number": readonly [number: TextArgument];
  /** Deliver as it is */
  readonly "plan_step_deliver_as_is": readonly [];
  /** What it leaves done */
  readonly "plan_step_deliverable": readonly [];
  /** Finished {date} */
  readonly "plan_step_finished": readonly [date: TextArgument];
  /** Go on as it is */
  readonly "plan_step_go_on": readonly [];
  /** The plan no longer has this step. */
  readonly "plan_step_gone": readonly [];
  /** Handoff */
  readonly "plan_step_handoff": readonly [];
  /** What it decided on its own */
  readonly "plan_step_handoff_deviations": readonly [];
  /** What it did */
  readonly "plan_step_handoff_done": readonly [];
  /** Doubts */
  readonly "plan_step_handoff_doubts": readonly [];
  /** The handoff comes when its agent closes the step. */
  readonly "plan_step_handoff_later": readonly [];
  /** For the next one */
  readonly "plan_step_handoff_next": readonly [];
  /** The step could not be read */
  readonly "plan_step_load_failed": readonly [];
  /** It only holds other steps: it has no brief of its own. */
  readonly "plan_step_no_brief": readonly [];
  /** No findings */
  readonly "plan_step_no_findings": readonly [];
  /** This step has not started yet. */
  readonly "plan_step_not_started": readonly [];
  /** This step ended without leaving it. */
  readonly "plan_step_nothing_left": readonly [];
  /** The whole plan is paused, not only this step: it goes on where it left off when you resume the plan with “{resume}”. */
  readonly "plan_step_on_hold": readonly [resume: TextArgument];
  /** Show the step */
  readonly "plan_step_open": readonly [];
  /** Planned: {what} */
  readonly "plan_step_planned": readonly [what: TextArgument];
  /** Copy in use. Starts automatically */
  readonly "plan_step_ready_busy": readonly [];
  /** Agent needs sign-in */
  readonly "plan_step_ready_credentials": readonly [];
  /** Waiting for disk space. Starts automatically */
  readonly "plan_step_ready_disk": readonly [];
  /** The computer is under heavy load. Starts automatically */
  readonly "plan_step_ready_load": readonly [];
  /** Agent offline. Starts automatically */
  readonly "plan_step_ready_network": readonly [];
  /** Preparing copy. Starts automatically */
  readonly "plan_step_ready_preparing": readonly [];
  /** Project agent limit. Starts automatically */
  readonly "plan_step_ready_project": readonly [];
  /** Agent out of quota. Starts automatically */
  readonly "plan_step_ready_quota": readonly [];
  /** Service unavailable. Starts automatically */
  readonly "plan_step_ready_service": readonly [];
  /** Overall agent limit. Starts automatically */
  readonly "plan_step_ready_total": readonly [];
  /** Agent unavailable */
  readonly "plan_step_ready_unavailable": readonly [];
  /** Its agent was cut off and launched again once */
  readonly "plan_step_relaunched": readonly [];
  /** Request changes */
  readonly "plan_step_request_changes": readonly [];
  /** Try again */
  readonly "plan_step_retry": readonly [];
  /** Try again without answering */
  readonly "plan_step_retry_unanswered": readonly [];
  /** Round {round} */
  readonly "plan_step_round": readonly [round: TextArgument];
  /** Send changes */
  readonly "plan_step_send_changes": readonly [];
  /** Skip the step */
  readonly "plan_step_skip": readonly [];
  /** The plan goes on without it. The steps it holds are skipped with it: their agents are stopped, what they committed stays on its branch and what they left uncommitted is set aside. */
  readonly "plan_step_skip_message": readonly [];
  /** Skip step #{number}? */
  readonly "plan_step_skip_title": readonly [number: TextArgument];
  /** Skipped {date} */
  readonly "plan_step_skipped_at": readonly [date: TextArgument];
  /** Known once its agent closes the step. */
  readonly "plan_step_spend_later": readonly [];
  /** Started {date} */
  readonly "plan_step_started": readonly [date: TextArgument];
  /** Done */
  readonly "plan_step_status_done": readonly [];
  /** Pending */
  readonly "plan_step_status_pending": readonly [];
  /** Ready; waits for a free agent */
  readonly "plan_step_status_ready": readonly [];
  /** Working */
  readonly "plan_step_status_running": readonly [];
  /** Skipped */
  readonly "plan_step_status_skipped": readonly [];
  /** Stopped */
  readonly "plan_step_status_stopped": readonly [];
  /** Its agent cannot be run */
  readonly "plan_step_stop_agent": readonly [];
  /** Waiting for approval */
  readonly "plan_step_stop_approval": readonly [];
  /** Its agent says it cannot be done */
  readonly "plan_step_stop_cannot": readonly [];
  /** A checkpoint to accept */
  readonly "plan_step_stop_checkpoint": readonly [];
  /** A contract to approve */
  readonly "plan_step_stop_contract": readonly [];
  /** Its agent was cut off twice */
  readonly "plan_step_stop_cut_off": readonly [];
  /** Git failed in its working copy */
  readonly "plan_step_stop_git": readonly [];
  /** Its agent asked for more steps than the plan allows */
  readonly "plan_step_stop_growth": readonly [];
  /** It changed another step's files */
  readonly "plan_step_stop_ownership": readonly [];
  /** Its agent asks */
  readonly "plan_step_stop_question": readonly [];
  /** A review with blocking findings left */
  readonly "plan_step_stop_rounds": readonly [];
  /** Accept as it is */
  readonly "plan_step_take_as_is": readonly [];
  /** What it spent */
  readonly "plan_step_took": readonly [];
  /** Turns */
  readonly "plan_step_turns": readonly [];
  /** Block */
  readonly "plan_step_type_block": readonly [];
  /** Build */
  readonly "plan_step_type_build": readonly [];
  /** Contract */
  readonly "plan_step_type_contract": readonly [];
  /** Correction */
  readonly "plan_step_type_fix": readonly [];
  /** In parallel */
  readonly "plan_step_type_parallel": readonly [];
  /** Planner */
  readonly "plan_step_type_planner": readonly [];
  /** Review */
  readonly "plan_step_type_review": readonly [];
  /** Work */
  readonly "plan_step_type_work": readonly [];
  /** Verdict */
  readonly "plan_step_verdict": readonly [];
  /** The verdict comes when the reviewer closes the step. */
  readonly "plan_step_verdict_later": readonly [];
  /** It judged a contract that was changed since: it covers nothing. */
  readonly "plan_step_verdict_outdated": readonly [];
  /** What it judged, against the contract before */
  readonly "plan_step_verdict_outdated_judged": readonly [];
  /** Outdated review */
  readonly "plan_step_verdict_outdated_title": readonly [];
  /** To approve */
  readonly "plan_step_waits_approval": readonly [];
  /** Waits for Koe */
  readonly "plan_step_waits_koe": readonly [];
  /** Waits for you */
  readonly "plan_step_waits_person": readonly [];
  /** Fold all */
  readonly "plan_steps_fold_all": readonly [];
  /** {blocks, plural, one {{steps} in {blocks} block} other {{steps} in {blocks} blocks}} */
  readonly "plan_steps_in_blocks": readonly [steps: TextArgument, blocks: number];
  /** {done} of {total} steps finished */
  readonly "plan_steps_progress": readonly [done: TextArgument, total: TextArgument];
  /** {total, plural, one {{done} of {total} step} other {{done} of {total} steps}} */
  readonly "plan_steps_settled": readonly [done: TextArgument, total: number];
  /** Steps */
  readonly "plan_steps_title": readonly [];
  /** Unfold all */
  readonly "plan_steps_unfold_all": readonly [];
  /** for {duration} */
  readonly "plan_time_going": readonly [duration: TextArgument];
  /** {duration} ago */
  readonly "plan_time_waiting": readonly [duration: TextArgument];
  /** Integrating it brings the branch {branch} into yours. */
  readonly "plan_to_integrate_detail": readonly [branch: TextArgument];
  /** Done and reviewed: it's yours to integrate */
  readonly "plan_to_integrate_title": readonly [];
  /** Done: it's yours to integrate */
  readonly "plan_to_integrate_unreviewed_title": readonly [];
  /** Tokens */
  readonly "plan_tokens": readonly [];
  /** {count} cache read */
  readonly "plan_tokens_cache_read": readonly [count: TextArgument];
  /** {count} cache write */
  readonly "plan_tokens_cache_write": readonly [count: TextArgument];
  /** Tokens as each agent splits them. A count no agent gave is not shown */
  readonly "plan_tokens_help": readonly [];
  /** {count} in */
  readonly "plan_tokens_input": readonly [count: TextArgument];
  /** {count} out */
  readonly "plan_tokens_output": readonly [count: TextArgument];
  /** as {told} of {agents} agents told */
  readonly "plan_tokens_told_by": readonly [told: TextArgument, agents: TextArgument];
  /** Tokens not told */
  readonly "plan_tokens_untold": readonly [];
  /** Equivalent API cost as reported by Claude Code; not charged separately on a subscription */
  readonly "plan_total_cost_help": readonly [];
  /** Time since the plan was launched */
  readonly "plan_total_elapsed_help": readonly [];
  /** Unreviewed */
  readonly "plan_unreviewed": readonly [];
  /** A step changed files that no review covers */
  readonly "plan_unreviewed_help": readonly [];
  /** No review covers what these steps changed: */
  readonly "plan_unreviewed_steps": readonly [];
  /** waiting for {duration} */
  readonly "plan_waiting_since": readonly [duration: TextArgument];
  /** {count, plural, one {{count} waits for you} other {{count} wait for you}} */
  readonly "plan_waits_person_count": readonly [count: number];
  /** {count} working */
  readonly "plan_working_count": readonly [count: TextArgument];
  /** The plan's own */
  readonly "plan_worktree_own": readonly [];
  /** {count}: the plan's own and one for each parallel block */
  readonly "plan_worktrees_lanes": readonly [count: TextArgument];
  /** {count}: one per repository */
  readonly "plan_worktrees_repositories": readonly [count: TextArgument];
  /** {count}: one per repository and one for each parallel block */
  readonly "plan_worktrees_repositories_lanes": readonly [count: TextArgument];
  /** Playing response... */
  readonly "playing_response": readonly [];
  /** Port: 8765 */
  readonly "port": readonly [];
  /** Preferred language */
  readonly "preferred_language": readonly [];
  /** Previous */
  readonly "previous": readonly [];
  /** Previous Session */
  readonly "previous_session": readonly [];
  /** Activate Pro on this computer */
  readonly "pro_desktop_activate": readonly [];
  /** Your email */
  readonly "pro_desktop_address": readonly [];
  /** Sign in with your email to use Pro. */
  readonly "pro_desktop_again": readonly [];
  /** Notifications when the app is closed */
  readonly "pro_desktop_alerts": readonly [];
  /** Your phone lets you know when an agent needs you or finishes. */
  readonly "pro_desktop_alerts_info": readonly [];
  /** Sign out on all devices… */
  readonly "pro_desktop_all": readonly [];
  /** Sign out on {device}? */
  readonly "pro_desktop_ask": readonly [device: TextArgument];
  /** Sign out everywhere, including the web? */
  readonly "pro_desktop_ask_all": readonly [];
  /** Sign out on this computer? */
  readonly "pro_desktop_ask_here": readonly [];
  /** Finish in your browser */
  readonly "pro_desktop_browser": readonly [];
  /** Subscribe */
  readonly "pro_desktop_buy": readonly [];
  /** Canceled */
  readonly "pro_desktop_cancel": readonly [];
  /** You’ve canceled. You won’t be charged again. */
  readonly "pro_desktop_cancelled": readonly [];
  /** Change email */
  readonly "pro_desktop_change": readonly [];
  /** You’ll be charged {amount} on {date} unless you cancel first. */
  readonly "pro_desktop_charge": readonly [date: TextArgument, amount: TextArgument];
  /** That’s the limit. To sign in here, choose where to sign out. */
  readonly "pro_desktop_choose": readonly [];
  /** Keep Pro… */
  readonly "pro_desktop_continue": readonly [];
  /** One day left */
  readonly "pro_desktop_day": readonly [];
  /** {count} days left */
  readonly "pro_desktop_days": readonly [count: TextArgument];
  /** Email */
  readonly "pro_desktop_email": readonly [];
  /** Your Pro ended on {date}. */
  readonly "pro_desktop_ended": readonly [date: TextArgument];
  /** Enter the email you used for Pro. We’ll send you a code. */
  readonly "pro_desktop_existing": readonly [];
  /** KoeCode Free */
  readonly "pro_desktop_free": readonly [];
  /** These apps are on Free. They’ll get Pro back automatically when you return. */
  readonly "pro_desktop_free_apps": readonly [];
  /** You won’t see {names}. They stay linked and return when you sign in with Pro. */
  readonly "pro_desktop_hidden": readonly [names: TextArgument];
  /** Use KoeCode on this computer with no time limit or account. */
  readonly "pro_desktop_intro": readonly [];
  /** Your Pro continues. To cancel, use Manage subscription. */
  readonly "pro_desktop_keep": readonly [];
  /** Sign out… */
  readonly "pro_desktop_leave": readonly [];
  /** If you can’t sign in, sign out on another computer and request a new code. */
  readonly "pro_desktop_legacy": readonly [];
  /** You’re using this account on {count} devices */
  readonly "pro_desktop_limit": readonly [count: TextArgument];
  /** Manage your subscription… */
  readonly "pro_desktop_manage": readonly [];
  /** Multiple engines at once */
  readonly "pro_desktop_many": readonly [];
  /** Use this computer, a server and others from the same app. */
  readonly "pro_desktop_many_info": readonly [];
  /** Couldn’t load prices. */
  readonly "pro_desktop_missing": readonly [];
  /** {amount} a month */
  readonly "pro_desktop_month": readonly [amount: TextArgument];
  /** Use this email for Pro on all your devices. We’ll send you a code. No password needed. */
  readonly "pro_desktop_new": readonly [];
  /** Can’t reach the accounts service. You can use this computer’s engine for now. The others will return automatically. */
  readonly "pro_desktop_offline": readonly [];
  /** I already have Pro */
  readonly "pro_desktop_own": readonly [];
  /** Free trial */
  readonly "pro_desktop_period": readonly [];
  /** My plan */
  readonly "pro_desktop_plan": readonly [];
  /** Price */
  readonly "pro_desktop_price": readonly [];
  /** Your phone stops sending notifications when the app is closed. */
  readonly "pro_desktop_push": readonly [];
  /** The app will switch to Free. Nothing will be deleted. */
  readonly "pro_desktop_remote": readonly [];
  /** Sign in there again to use Pro. Nothing will be deleted. */
  readonly "pro_desktop_remote_free": readonly [];
  /** Next renewal */
  readonly "pro_desktop_renew": readonly [];
  /** Reopen page */
  readonly "pro_desktop_reopen": readonly [];
  /** Sign out there and sign in here */
  readonly "pro_desktop_replace": readonly [];
  /** Get Pro again */
  readonly "pro_desktop_return": readonly [];
  /** Check your email. It may take a minute. */
  readonly "pro_desktop_sent": readonly [];
  /** Where you’re signed in */
  readonly "pro_desktop_sessions": readonly [];
  /** Taxes excluded. */
  readonly "pro_desktop_tax": readonly [];
  /** 14 days free with a card. Cancel anytime. */
  readonly "pro_desktop_terms": readonly [];
  /** Ends today */
  readonly "pro_desktop_today": readonly [];
  /** On trial */
  readonly "pro_desktop_trial": readonly [];
  /** Try free for 14 days */
  readonly "pro_desktop_try": readonly [];
  /** Unverified */
  readonly "pro_desktop_unknown": readonly [];
  /** Signing out won’t change when Pro ends. */
  readonly "pro_desktop_until": readonly [];
  /** Upgrade to Pro */
  readonly "pro_desktop_upgrade": readonly [];
  /** KoeCode apps using Pro with this email. */
  readonly "pro_desktop_used": readonly [];
  /** We opened the checkout page. Pro activates here automatically when you finish. */
  readonly "pro_desktop_wait": readonly [];
  /** {amount} a year */
  readonly "pro_desktop_year": readonly [amount: TextArgument];
  /** Sign out on this device? */
  readonly "pro_mobile_ask": readonly [];
  /** That’s the limit. Choose where to sign out to use this device. */
  readonly "pro_mobile_choose": readonly [];
  /** Free */
  readonly "pro_mobile_free": readonly [];
  /** KoeCode works without an account. If you have KoeCode Pro, sign in with the same email to activate it on this device. */
  readonly "pro_mobile_info": readonly [];
  /** Signing out keeps your Pro active. */
  readonly "pro_mobile_keep": readonly [];
  /** This email doesn’t have Pro. */
  readonly "pro_mobile_never": readonly [];
  /** No connection. For now you can use the first engine you linked. */
  readonly "pro_mobile_offline": readonly [];
  /** This device stops sending notifications when the app is closed. */
  readonly "pro_mobile_push": readonly [];
  /** You stop receiving notifications when the app is closed on all your devices. */
  readonly "pro_mobile_push_all": readonly [];
  /** That device will continue on Free. Nothing will be deleted. */
  readonly "pro_mobile_replace": readonly [];
  /** We’ll send you a code. No password needed. */
  readonly "pro_mobile_send": readonly [];
  /** My account */
  readonly "pro_mobile_title": readonly [];
  /** Process actions */
  readonly "process_actions": readonly [];
  /** Add process */
  readonly "process_add": readonly [];
  /** npm run dev */
  readonly "process_command_placeholder": readonly [];
  /** Delete the process “{name}”? It will be stopped if it is running. */
  readonly "process_delete_confirm": readonly [name: TextArgument];
  /** Edit process */
  readonly "process_edit": readonly [];
  /** Type the command to run. */
  readonly "process_error_command_required": readonly [];
  /** The folder {path} does not exist. */
  readonly "process_error_folder_missing": readonly [path: TextArgument];
  /** Could not launch “{command}”. */
  readonly "process_error_launch": readonly [command: TextArgument];
  /** Give the process a name. */
  readonly "process_error_name_required": readonly [];
  /** There is already a process called “{name}” in this project. */
  readonly "process_error_name_taken": readonly [name: TextArgument];
  /** The project has no root folder: use an absolute folder. */
  readonly "process_error_no_root": readonly [];
  /** Command */
  readonly "process_field_command": readonly [];
  /** Folder */
  readonly "process_field_folder": readonly [];
  /** Name */
  readonly "process_field_name": readonly [];
  /** URL */
  readonly "process_field_url": readonly [];
  /** Relative to the project root (optional) */
  readonly "process_folder_placeholder": readonly [];
  /** Web */
  readonly "process_name_placeholder": readonly [];
  /** Open in browser */
  readonly "process_open_url": readonly [];
  /** Open in the web view */
  readonly "process_open_webview": readonly [];
  /** Restart */
  readonly "process_restart": readonly [];
  /** Start */
  readonly "process_start": readonly [];
  /** Failed (exit {code}) */
  readonly "process_state_failed": readonly [code: TextArgument];
  /** Finished */
  readonly "process_state_finished": readonly [];
  /** Not started */
  readonly "process_state_idle": readonly [];
  /** Running */
  readonly "process_state_running": readonly [];
  /** Stopped */
  readonly "process_state_stopped": readonly [];
  /** Stopping… */
  readonly "process_state_stopping": readonly [];
  /** Stop */
  readonly "process_stop": readonly [];
  /** http://localhost:4200 (optional) */
  readonly "process_url_placeholder": readonly [];
  /** Close the processes panel */
  readonly "processes_close": readonly [];
  /** This project has no processes yet: its long-running commands, like a dev server or a watcher. Ask the agent, e.g. “define a process to run the website”, or add one here. */
  readonly "processes_empty": readonly [];
  /** Couldn't load the processes. */
  readonly "processes_load_failed": readonly [];
  /** Loading the processes… */
  readonly "processes_loading": readonly [];
  /** Resize the processes panel */
  readonly "processes_resize": readonly [];
  /** {count, plural, one {{count} process running} other {{count} processes running}} */
  readonly "processes_running": readonly [count: number];
  /** Pick a process to see its output. */
  readonly "processes_select_hint": readonly [];
  /** Some failed */
  readonly "processes_some_failed": readonly [];
  /** Processing... */
  readonly "processing": readonly [];
  /** Project */
  readonly "project": readonly [];
  /** Project actions */
  readonly "project_actions": readonly [];
  /** Project agent */
  readonly "project_agent": readonly [];
  /** The one its new sessions will use. You can choose another in each of them. */
  readonly "project_agent_note": readonly [];
  /** Color */
  readonly "project_color": readonly [];
  /** Gray */
  readonly "project_color_gray": readonly [];
  /** Green */
  readonly "project_color_green": readonly [];
  /** Red */
  readonly "project_color_red": readonly [];
  /** Yellow */
  readonly "project_color_yellow": readonly [];
  /** Project context */
  readonly "project_context": readonly [];
  /** Changed {when} */
  readonly "project_context_changed": readonly [when: TextArgument];
  /** Changed {when} by Koe */
  readonly "project_context_changed_by_koe": readonly [when: TextArgument];
  /** Changed {when} by the orchestrator */
  readonly "project_context_changed_by_orchestrator": readonly [when: TextArgument];
  /** Changed {when} by the session “{session}” */
  readonly "project_context_changed_by_session": readonly [when: TextArgument, session: TextArgument];
  /** Changed {when} by you */
  readonly "project_context_changed_by_user": readonly [when: TextArgument];
  /** The context changed while you were editing it. Saving replaces it with your version. */
  readonly "project_context_changed_while_editing": readonly [];
  /** Discard */
  readonly "project_context_discard": readonly [];
  /** Discard your changes? */
  readonly "project_context_discard_title": readonly [];
  /** Say what the project is about, who it's for and how its parts fit together: every session reads it when it starts. Markdown works. */
  readonly "project_context_empty_message": readonly [];
  /** This project has no context yet */
  readonly "project_context_empty_title": readonly [];
  /** It's added to the instructions of every session of this project and of its plan agents when they start. Sessions already running get it once they're closed and opened again. */
  readonly "project_context_explanation": readonly [];
  /** Keep editing */
  readonly "project_context_keep_editing": readonly [];
  /** {count} / {limit} characters */
  readonly "project_context_length": readonly [count: TextArgument, limit: TextArgument];
  /** Saved. */
  readonly "project_context_saved": readonly [];
  /** Saved. One running session keeps the previous context until it's closed and opened again. */
  readonly "project_context_saved_one_running": readonly [];
  /** Saved. {count} running sessions keep the previous context until they're closed and opened again. */
  readonly "project_context_saved_running": readonly [count: TextArgument];
  /** Only the first {limit} characters will be saved */
  readonly "project_context_too_long": readonly [limit: TextArgument];
  /** Use the new one */
  readonly "project_context_use_new": readonly [];
  /** Write the context */
  readonly "project_context_write": readonly [];
  /** Could not create the project “{name}” */
  readonly "project_create_failed_title": readonly [name: TextArgument];
  /** Customize */
  readonly "project_customize": readonly [];
  /** {error}. {problem} */
  readonly "project_delete_failed": readonly [error: TextArgument, problem: TextArgument];
  /** Could not delete the project “{name}” */
  readonly "project_delete_failed_title": readonly [name: TextArgument];
  /** Icon */
  readonly "project_icon": readonly [];
  /** Icon… */
  readonly "project_icon_choose": readonly [];
  /** The engine did not accept the picture: it must be a PNG, JPEG or GIF of at most 8192 pixels. */
  readonly "project_image_rejected": readonly [];
  /** Could not set the main session of “{name}” */
  readonly "project_main_session_failed_title": readonly [name: TextArgument];
  /** More */
  readonly "project_more": readonly [];
  /** Project name */
  readonly "project_name": readonly [];
  /** The folder could not be opened. */
  readonly "project_open_folder_failed": readonly [];
  /** Open in File Explorer */
  readonly "project_open_in_explorer": readonly [];
  /** Open in File Manager */
  readonly "project_open_in_file_manager": readonly [];
  /** Open in Finder */
  readonly "project_open_in_finder": readonly [];
  /** View project */
  readonly "project_overview": readonly [];
  /** Change… */
  readonly "project_picture_change": readonly [];
  /** Shown instead of the icon. PNG, JPEG or GIF. */
  readonly "project_picture_note": readonly [];
  /** Remove */
  readonly "project_picture_remove": readonly [];
  /** Choose picture… */
  readonly "project_picture_select": readonly [];
  /** This project has no plan yet. Ask Koe for one, e.g. “let's plan the migration”, and its steps and how they go will show up here. */
  readonly "project_plans_placeholder": readonly [];
  /** Project processes */
  readonly "project_processes": readonly [];
  /** Could not change the order of the projects */
  readonly "project_reorder_failed_title": readonly [];
  /** Couldn't change the root folder */
  readonly "project_root_change_failed": readonly [];
  /** Root folder... */
  readonly "project_root_folder": readonly [];
  /** The root folder of “{project}” cannot be changed: the engine keeps it as the project was created. */
  readonly "project_root_kept_by_engine": readonly [project: TextArgument];
  /** The project's main session moves with its folder. Close it before changing it. */
  readonly "project_root_main_session_running": readonly [];
  /** {count} running */
  readonly "project_sessions_running": readonly [count: TextArgument];
  /** Context */
  readonly "project_tab_context": readonly [];
  /** MCP */
  readonly "project_tab_mcp": readonly [];
  /** Plan */
  readonly "project_tab_plan": readonly [];
  /** Processes */
  readonly "project_tab_processes": readonly [];
  /** Could not save the changes to “{name}” */
  readonly "project_update_failed_title": readonly [name: TextArgument];
  /** Projects */
  readonly "projects": readonly [];
  /** Provider */
  readonly "provider": readonly [];
  /** Codex */
  readonly "provider_codex": readonly [];
  /** OpenCode */
  readonly "provider_opencode": readonly [];
  /** You have a new alert. Open KoeCode to see it. */
  readonly "push_alert_fallback": readonly [];
  /** Check on your devices */
  readonly "push_alerts_check": readonly [];
  /** Sends them a test notification. */
  readonly "push_alerts_detail": readonly [];
  /** Access expired. Open KoeCode and sign in again. */
  readonly "push_alerts_result_invalid_permit": readonly [];
  /** Alerts aren’t active yet. Open KoeCode with your Pro account and connect to this engine. */
  readonly "push_alerts_result_no_permit": readonly [];
  /** Alerts while the app is closed aren’t available. Check your Pro account. */
  readonly "push_alerts_result_not_entitled": readonly [];
  /** Couldn’t send the notification. Try again in a few minutes. */
  readonly "push_alerts_result_other": readonly [];
  /** The notification was rejected. Open KoeCode and check notification permissions. */
  readonly "push_alerts_result_refused": readonly [];
  /** Couldn’t reach the notification service. Check your internet connection and try again. */
  readonly "push_alerts_result_unreachable": readonly [];
  /** This device no longer receives alerts. Open KoeCode and reconnect to this engine. */
  readonly "push_alerts_result_unregistered": readonly [];
  /** Sent */
  readonly "push_alerts_sent": readonly [];
  /** Too many notifications are pending. Try again in a few minutes. */
  readonly "push_alerts_test_busy": readonly [];
  /** Alerts are off. Allow notifications and open KoeCode on your mobile device with this engine connected. */
  readonly "push_alerts_test_no_devices": readonly [];
  /** This engine can’t send alerts. Update KoeCode on the computer. */
  readonly "push_alerts_test_no_relay": readonly [];
  /** Still sending. Wait a few minutes before trying again. */
  readonly "push_alerts_test_pending": readonly [];
  /** No name */
  readonly "push_alerts_unnamed": readonly [];
  /** Test alert */
  readonly "push_test_alert_title": readonly [];
  /** Question */
  readonly "question": readonly [];
  /** The agent asked you a question that has not reached this app yet. Answer it in the agent's terminal, or wait here until it arrives. */
  readonly "question_not_arrived": readonly [];
  /** {position}/{total} */
  readonly "question_position": readonly [position: TextArgument, total: TextArgument];
  /** The agent asked you a question that has not reached this phone yet. Answer it on {engine}, or wait here until it arrives. */
  readonly "question_unknown": readonly [engine: TextArgument];
  /** {count, plural, one {{count} message waiting} other {{count} messages waiting}} */
  readonly "queue_count": readonly [count: number];
  /** {count} messages waiting: from {senders} */
  readonly "queue_line": readonly [count: TextArgument, senders: TextArgument];
  /** 1 message waiting: from {senders} */
  readonly "queue_line_one": readonly [senders: TextArgument];
  /** Hide the waiting messages */
  readonly "queue_list_hide": readonly [];
  /** Show the waiting messages */
  readonly "queue_list_show": readonly [];
  /** Another session */
  readonly "queue_sender_session": readonly [];
  /** You */
  readonly "queue_sender_user": readonly [];
  /** Waiting messages */
  readonly "queue_sheet_title": readonly [];
  /** Goes after the messages before it */
  readonly "queue_waits_behind": readonly [];
  /** Held while Koe is paused */
  readonly "queue_waits_held": readonly [];
  /** Goes in at the turn's next pause */
  readonly "queue_waits_safe_point": readonly [];
  /** Goes when the session has started */
  readonly "queue_waits_starting": readonly [];
  /** Goes when the session ends its turn */
  readonly "queue_waits_turn_end": readonly [];
  /** Goes when you answer */
  readonly "queue_waits_user": readonly [];
  /** Goes when you stop typing or speaking */
  readonly "queue_waits_user_typing": readonly [];
  /** Quit and Stop the Sessions */
  readonly "quit_and_stop_sessions": readonly [];
  /** There are {count} active sessions that will be closed. */
  readonly "quit_confirm_message": readonly [count: TextArgument];
  /** {count} sessions are working. They keep going in the engine. */
  readonly "quit_confirm_message_sessions_go_on": readonly [count: TextArgument];
  /** Quit */
  readonly "quit_confirm_quit": readonly [];
  /** Quit KoeCode? */
  readonly "quit_confirm_title": readonly [];
  /** The engine of this computer can go on with your sessions after the app closes, or stop them. */
  readonly "quit_engine_message": readonly [];
  /** Couldn't stop the engine */
  readonly "quit_stop_failed": readonly [];
  /** {files}\n\nThe changes will be lost if you quit. */
  readonly "quit_unsaved_files": readonly [files: TextArgument];
  /** And {count} more */
  readonly "quit_unsaved_more": readonly [count: TextArgument];
  /** Quit Without Saving */
  readonly "quit_unsaved_quit": readonly [];
  /** There are unsaved files */
  readonly "quit_unsaved_title": readonly [];
  /** Reading... */
  readonly "reading": readonly [];
  /** Ready */
  readonly "ready": readonly [];
  /** Reconnecting… */
  readonly "reconnecting": readonly [];
  /** Change… */
  readonly "recording_export_change_folder": readonly [];
  /** Choose folder… */
  readonly "recording_export_choose_folder": readonly [];
  /** Choose where to save the audio tracks of takes you record by holding the voice button. */
  readonly "recording_export_description": readonly [];
  /** The folder is no longer accessible. Choose it again. */
  readonly "recording_export_folder_unavailable": readonly [];
  /** Take export */
  readonly "recording_export_header": readonly [];
  /** Remove */
  readonly "recording_export_remove_folder": readonly [];
  /** From any network */
  readonly "remote_access": readonly [];
  /** Details */
  readonly "remote_access_details": readonly [];
  /** The relay was set at engine startup and cannot be changed here. */
  readonly "remote_access_fixed": readonly [];
  /** KoeCode (recommended) */
  readonly "remote_access_koecode": readonly [];
  /** Without a relay, other devices need a direct connection even when “From any network” is on. */
  readonly "remote_access_none_hint": readonly [];
  /** Custom */
  readonly "remote_access_own": readonly [];
  /** Relay */
  readonly "remote_access_relay": readonly [];
  /** Could not verify the relay. The previous setting is unchanged. */
  readonly "remote_access_relay_failed": readonly [];
  /** Change the remote address */
  readonly "remote_access_rotate": readonly [];
  /** Change address */
  readonly "remote_access_rotate_confirm": readonly [];
  /** The old address will stop working. Devices that miss the new address will need to connect directly or pair again. */
  readonly "remote_access_rotate_confirm_message": readonly [];
  /** Change the engine's remote address? */
  readonly "remote_access_rotate_confirm_title": readonly [];
  /** Could not change the remote address */
  readonly "remote_access_rotate_failed": readonly [];
  /** New address: the next pairing codes carry it */
  readonly "remote_access_rotated": readonly [];
  /** Could not change “From any network” */
  readonly "remote_access_set_failed": readonly [];
  /** Not available */
  readonly "remote_access_state_failed": readonly [];
  /** Status */
  readonly "remote_access_state_label": readonly [];
  /** Off */
  readonly "remote_access_state_off": readonly [];
  /** Running */
  readonly "remote_access_state_running": readonly [];
  /** Starting */
  readonly "remote_access_state_starting": readonly [];
  /** The status of “From any network” is unknown. */
  readonly "remote_access_unknown": readonly [];
  /** Relay URL */
  readonly "remote_access_url": readonly [];
  /** Enter a valid HTTPS URL for the relay. */
  readonly "remote_access_url_invalid": readonly [];
  /** This session's engine is not connected: what you dictate waits until it is back. */
  readonly "remote_dictation_waits": readonly [];
  /** Remove custom image */
  readonly "remove_custom_image": readonly [];
  /** Rename */
  readonly "rename": readonly [];
  /** Rename project */
  readonly "rename_project": readonly [];
  /** Rename session */
  readonly "rename_session": readonly [];
  /** Restore sessions on launch */
  readonly "restore_sessions": readonly [];
  /** Reopen the sessions that were active when you closed the app. */
  readonly "restore_sessions_description": readonly [];
  /** Retry */
  readonly "retry": readonly [];
  /** Try again */
  readonly "retry_test": readonly [];
  /** Save */
  readonly "save": readonly [];
  /** Saving the take… */
  readonly "saving_take_progress": readonly [];
  /** Select a folder... */
  readonly "select_folder": readonly [];
  /** Choose the project folder: its main session will live there or in a folder inside it */
  readonly "select_new_project_folder": readonly [];
  /** Select project folder */
  readonly "select_project_folder": readonly [];
  /** Choose the project root folder: its main session lives there and new sessions start there */
  readonly "select_project_root_folder": readonly [];
  /** Select a session */
  readonly "select_session": readonly [];
  /** Session */
  readonly "session": readonly [];
  /** The engine did not do it. Try again. */
  readonly "session_action_failed": readonly [];
  /** Session actions */
  readonly "session_actions": readonly [];
  /** Agent: {agent} */
  readonly "session_agent": readonly [agent: TextArgument];
  /** Attached to the background session */
  readonly "session_attached": readonly [];
  /** Blocked */
  readonly "session_blocked": readonly [];
  /** {blocked} · available again: {time} */
  readonly "session_blocked_retry": readonly [blocked: TextArgument, time: TextArgument];
  /** Blocked: {reason} */
  readonly "session_blocked_with_reason": readonly [reason: TextArgument];
  /** Could not clear the session “{name}” */
  readonly "session_clear_failed_title": readonly [name: TextArgument];
  /** Could not close the session “{name}” */
  readonly "session_close_failed_title": readonly [name: TextArgument];
  /** {session} (copy) */
  readonly "session_copy_name": readonly [session: TextArgument];
  /** {count, plural, one {{count} session} other {{count} sessions}} */
  readonly "session_count": readonly [count: number];
  /** Could not create the session “{name}” */
  readonly "session_create_failed_title": readonly [name: TextArgument];
  /** Could not delete the session “{name}” */
  readonly "session_delete_failed_title": readonly [name: TextArgument];
  /** Mark as seen */
  readonly "session_dismiss": readonly [];
  /** Session ended */
  readonly "session_ended": readonly [];
  /** Agent finished while you were away */
  readonly "session_finished_while_away": readonly [];
  /** List view */
  readonly "session_list_view_picker": readonly [];
  /** Mark as read */
  readonly "session_mark_read": readonly [];
  /** Session name */
  readonly "session_name": readonly [];
  /** The session has no project, and the engine keeps sessions per project. */
  readonly "session_no_project_reason": readonly [];
  /** Closing… */
  readonly "session_phase_closing": readonly [];
  /** Stopped */
  readonly "session_phase_stopped": readonly [];
  /** Session resumed */
  readonly "session_resumed": readonly [];
  /** {agent} needs you to sign in */
  readonly "session_sign_in": readonly [agent: TextArgument];
  /** Open a terminal on {computer}, run this command, then select Retry. */
  readonly "session_sign_in_command": readonly [computer: TextArgument];
  /** Open a terminal on this computer, run this command, then select Retry. */
  readonly "session_sign_in_command_local": readonly [];
  /** Sign in to {agent} on {computer}, then select Retry. */
  readonly "session_sign_in_host": readonly [agent: TextArgument, computer: TextArgument];
  /** Sign in to {agent} on this computer, then select Retry. */
  readonly "session_sign_in_local": readonly [agent: TextArgument];
  /** Start */
  readonly "session_start": readonly [];
  /** Session started */
  readonly "session_started": readonly [];
  /** Files */
  readonly "session_tab_files": readonly [];
  /** Git */
  readonly "session_tab_git": readonly [];
  /** Shell */
  readonly "session_tab_shell": readonly [];
  /** Web */
  readonly "session_tab_web": readonly [];
  /** Session tabs */
  readonly "session_tabs": readonly [];
  /** Unavailable */
  readonly "session_unavailable": readonly [];
  /** Terminal */
  readonly "session_view_terminal": readonly [];
  /** Sessions */
  readonly "sessions": readonly [];
  /** Pair an engine to get started */
  readonly "sessions_empty_message": readonly [];
  /** Sessions */
  readonly "sessions_section": readonly [];
  /** Settings */
  readonly "settings": readonly [];
  /** No engines paired yet */
  readonly "settings_connection_empty": readonly [];
  /** Conversation */
  readonly "settings_conversation": readonly [];
  /** Diagnostics */
  readonly "settings_diagnostics": readonly [];
  /** Engine for these settings */
  readonly "settings_engine_picker": readonly [];
  /** {section} on {engine} */
  readonly "settings_engine_title": readonly [section: TextArgument, engine: TextArgument];
  /** Engines */
  readonly "settings_engines": readonly [];
  /** General */
  readonly "settings_general": readonly [];
  /** Help and About */
  readonly "settings_help_about": readonly [];
  /** Koe */
  readonly "settings_koe": readonly [];
  /** Licenses */
  readonly "settings_licenses": readonly [];
  /** Notifications */
  readonly "settings_notifications": readonly [];
  /** Privacy policy */
  readonly "settings_privacy_policy": readonly [];
  /** Recording */
  readonly "settings_recording": readonly [];
  /** Show settings for */
  readonly "settings_view_engine": readonly [];
  /** The shell closed */
  readonly "shell_closed": readonly [];
  /** Open a new shell */
  readonly "shell_open_new": readonly [];
  /** General */
  readonly "shortcuts_general": readonly [];
  /** or */
  readonly "shortcuts_or": readonly [];
  /** Panels */
  readonly "shortcuts_panels": readonly [];
  /** Copy in a terminal */
  readonly "shortcuts_terminal_copy": readonly [];
  /** Paste in a terminal */
  readonly "shortcuts_terminal_paste": readonly [];
  /** Show Chat */
  readonly "show_chat": readonly [];
  /** Show details */
  readonly "show_details": readonly [];
  /** Show earlier ({count} hidden) */
  readonly "show_earlier_messages": readonly [count: TextArgument];
  /** Show in Finder */
  readonly "show_in_finder": readonly [];
  /** Show Sidebar */
  readonly "show_sidebar": readonly [];
  /** Sidebar width */
  readonly "sidebar_divider": readonly [];
  /** Silence before sending */
  readonly "silence_duration_recording": readonly [];
  /** During recording, this replaces the usual silence duration. */
  readonly "silence_duration_recording_description": readonly [];
  /** Conversation while recording */
  readonly "silence_duration_recording_header": readonly [];
  /** Skip */
  readonly "skip": readonly [];
  /** Prevent sleep */
  readonly "sleep_prevention": readonly [];
  /** Always */
  readonly "sleep_prevention_always": readonly [];
  /** The computer never sleeps, even with the lid closed. Requires external power. */
  readonly "sleep_prevention_always_description": readonly [];
  /** The computer never sleeps. */
  readonly "sleep_prevention_desktop_description": readonly [];
  /** The system did not let the app keep it awake. */
  readonly "sleep_prevention_failed": readonly [];
  /** Idle only */
  readonly "sleep_prevention_idle_only": readonly [];
  /** The computer stays awake when idle. */
  readonly "sleep_prevention_idle_only_description": readonly [];
  /** Keeps the computer awake when idle or when you close the lid, even on battery power. */
  readonly "sleep_prevention_linux_always": readonly [];
  /** Never */
  readonly "sleep_prevention_never": readonly [];
  /** The computer sleeps as usual. */
  readonly "sleep_prevention_never_description": readonly [];
  /** Speaker */
  readonly "speaker": readonly [];
  /** Speaker Off */
  readonly "speaker_off": readonly [];
  /** Speed */
  readonly "speed": readonly [];
  /** Start */
  readonly "start": readonly [];
  /** Start at login */
  readonly "start_at_login": readonly [];
  /** Open KoeCode automatically when you sign in. */
  readonly "start_at_login_description": readonly [];
  /** Starting with the system could not be changed. */
  readonly "start_at_login_failed": readonly [];
  /** Only available in the installed app. */
  readonly "start_at_login_unavailable": readonly [];
  /** Start each session when you use it */
  readonly "start_on_use": readonly [];
  /** Sessions stay open, and their agents start when you enter a session or send it a message. This helps KoeCode open faster and use less memory. */
  readonly "start_on_use_description": readonly [];
  /** Record */
  readonly "start_recording_take": readonly [];
  /** Start test */
  readonly "start_test": readonly [];
  /** Starting... */
  readonly "starting": readonly [];
  /** Starting session... */
  readonly "starting_session": readonly [];
  /** Status */
  readonly "status": readonly [];
  /** Cancelled */
  readonly "status_cancelled": readonly [];
  /** Note */
  readonly "status_note": readonly [];
  /** Stop */
  readonly "stop": readonly [];
  /** Stop recording */
  readonly "stop_recording_take": readonly [];
  /** A new version of KoeCode is available. */
  readonly "store_update": readonly [];
  /** View update */
  readonly "store_update_open": readonly [];
  /** Add service */
  readonly "streaming_add_service": readonly [];
  /** Connecting… */
  readonly "streaming_connecting": readonly [];
  /** Could not connect to the service */
  readonly "streaming_error_connect_failed": readonly [];
  /** Stream lost: could not reconnect */
  readonly "streaming_error_connection_lost": readonly [];
  /** The ingest URL is not valid */
  readonly "streaming_error_invalid_url": readonly [];
  /** Enter the stream key for this service on this device */
  readonly "streaming_error_missing_key": readonly [];
  /** No streaming service configured */
  readonly "streaming_error_no_service": readonly [];
  /** The overlay is not active */
  readonly "streaming_error_not_ready": readonly [];
  /** The stream key can't be read right now. Unlock this device and try again. */
  readonly "streaming_error_unreadable_key": readonly [];
  /** LIVE */
  readonly "streaming_live": readonly [];
  /** Reconnecting… */
  readonly "streaming_reconnecting": readonly [];
  /** Stream key */
  readonly "streaming_service_key": readonly [];
  /** The key could not be saved on this device. Try again. */
  readonly "streaming_service_key_not_saved": readonly [];
  /** Stored on this device only. On Twitch, append ?bandwidthtest=true to test without going live. */
  readonly "streaming_service_key_note": readonly [];
  /** The saved key was for another address. Enter the key for this one. */
  readonly "streaming_service_key_other_server": readonly [];
  /** Name */
  readonly "streaming_service_name": readonly [];
  /** Unnamed */
  readonly "streaming_service_unnamed": readonly [];
  /** Ingest URL (rtmp://…) */
  readonly "streaming_service_url": readonly [];
  /** The name and ingest URL sync with your settings; the stream key is stored only in this device's keychain. */
  readonly "streaming_services_footer": readonly [];
  /** Live streaming */
  readonly "streaming_services_header": readonly [];
  /** Go live */
  readonly "streaming_start": readonly [];
  /** Stop streaming */
  readonly "streaming_stop": readonly [];
  /** Running {tool} */
  readonly "subagent_current_tool": readonly [tool: TextArgument];
  /** Done */
  readonly "subagent_finished": readonly [];
  /** Subagent report */
  readonly "subagent_report_title": readonly [];
  /** {count, plural, one {{count} tool} other {{count} tools}} */
  readonly "subagent_tool_count": readonly [count: number];
  /** Claude Code guide */
  readonly "subagent_type_claude_code_guide": readonly [];
  /** Exploration */
  readonly "subagent_type_explore": readonly [];
  /** General subagent */
  readonly "subagent_type_general_purpose": readonly [];
  /** Planning */
  readonly "subagent_type_plan": readonly [];
  /** Status line setup */
  readonly "subagent_type_statusline_setup": readonly [];
  /** Working */
  readonly "subagent_working": readonly [];
  /** Subagents working... */
  readonly "subagents_working": readonly [];
  /** Account */
  readonly "subscription_account": readonly [];
  /** Checked {when} */
  readonly "subscription_checked": readonly [when: TextArgument];
  /** Checked {hours} h ago */
  readonly "subscription_checked_hours": readonly [hours: TextArgument];
  /** Checked {minutes} min ago */
  readonly "subscription_checked_minutes": readonly [minutes: TextArgument];
  /** Checked just now */
  readonly "subscription_checked_now": readonly [];
  /** {percent} {left} */
  readonly "subscription_compact": readonly [percent: TextArgument, left: TextArgument];
  /** Subscription usage: {compact} */
  readonly "subscription_compact_accessibility": readonly [compact: TextArgument];
  /** {days}d */
  readonly "subscription_left_days": readonly [days: TextArgument];
  /** {hours}h */
  readonly "subscription_left_hours": readonly [hours: TextArgument];
  /** {minutes}m */
  readonly "subscription_left_minutes": readonly [minutes: TextArgument];
  /** {window} limit reached */
  readonly "subscription_limit_reached": readonly [window: TextArgument];
  /** {percent}% */
  readonly "subscription_percent": readonly [percent: TextArgument];
  /** {percent} {resets} */
  readonly "subscription_percent_resets_in": readonly [percent: TextArgument, resets: TextArgument];
  /** Resets {when} */
  readonly "subscription_resets": readonly [when: TextArgument];
  /** resets {day} at {time} */
  readonly "subscription_resets_on": readonly [day: TextArgument, time: TextArgument];
  /** resets at {time} */
  readonly "subscription_resets_today": readonly [time: TextArgument];
  /** Subscription usage */
  readonly "subscription_usage_title": readonly [];
  /** Close to the {window} limit: {percent} used */
  readonly "subscription_warning_near": readonly [window: TextArgument, percent: TextArgument];
  /** {window} limit */
  readonly "subscription_window": readonly [window: TextArgument];
  /** {label} {percent}% */
  readonly "subscription_window_percent": readonly [label: TextArgument, percent: TextArgument];
  /** Syncing with {name}... */
  readonly "syncing_with_mac": readonly [name: TextArgument];
  /** System */
  readonly "system": readonly [];
  /** Close panel */
  readonly "tab_context_close_panel": readonly [];
  /** {label} — drag, ⌘+click or right-click to split */
  readonly "tab_tooltip_split": readonly [label: TextArgument];
  /** {label} — drag, Ctrl+click or right-click to split */
  readonly "tab_tooltip_split_ctrl": readonly [label: TextArgument];
  /** Area */
  readonly "task_board_area": readonly [];
  /** Done */
  readonly "task_board_column_done": readonly [];
  /** In progress */
  readonly "task_board_column_in_progress": readonly [];
  /** To do */
  readonly "task_board_column_pending": readonly [];
  /** Columns */
  readonly "task_board_columns": readonly [];
  /** All */
  readonly "task_board_filter_all": readonly [];
  /** General */
  readonly "task_board_filter_general": readonly [];
  /** Has notes */
  readonly "task_board_has_notes": readonly [];
  /** Move to… */
  readonly "task_board_move_to": readonly [];
  /** New… */
  readonly "task_board_new_area": readonly [];
  /** A part of the project, such as web, app or docs. */
  readonly "task_board_new_area_message": readonly [];
  /** Area name */
  readonly "task_board_new_area_placeholder": readonly [];
  /** New area */
  readonly "task_board_new_area_title": readonly [];
  /** No area */
  readonly "task_board_no_area": readonly [];
  /** Notes */
  readonly "task_board_notes": readonly [];
  /** P1 */
  readonly "task_board_priority_high": readonly [];
  /** P2 */
  readonly "task_board_priority_medium": readonly [];
  /** Session area */
  readonly "task_board_session_area": readonly [];
  /** The tasks open filtered by it, new tasks get it under "All" and the session's agent works with its tasks plus the general ones */
  readonly "task_board_session_area_help": readonly [];
  /** Show more */
  readonly "task_board_show_more": readonly [];
  /** Task actions */
  readonly "task_board_task_menu": readonly [];
  /** The task's texts could not be loaded. */
  readonly "task_board_texts_failed": readonly [];
  /** Title */
  readonly "task_board_title_placeholder": readonly [];
  /** Tasks */
  readonly "tasks": readonly [];
  /** Add task */
  readonly "tasks_add": readonly [];
  /** Delete task */
  readonly "tasks_delete_task": readonly [];
  /** The tasks could not be loaded. */
  readonly "tasks_load_failed": readonly [];
  /** Loading the tasks… */
  readonly "tasks_loading": readonly [];
  /** New task... */
  readonly "tasks_new_placeholder": readonly [];
  /** No priority */
  readonly "tasks_no_priority": readonly [];
  /** This session is not in a project. Tasks belong to a project. */
  readonly "tasks_no_project": readonly [];
  /** Priority */
  readonly "tasks_priority": readonly [];
  /** Resolution */
  readonly "tasks_resolution": readonly [];
  /** What's left to do in the project */
  readonly "tasks_subtitle": readonly [];
  /** Copied from the terminal */
  readonly "terminal_copied": readonly [];
  /** The terminal could not be opened */
  readonly "terminal_failed": readonly [];
  /** Pasting image… */
  readonly "terminal_images_pasting": readonly [];
  /** Ctrl */
  readonly "terminal_key_ctrl": readonly [];
  /** Down */
  readonly "terminal_key_down": readonly [];
  /** Esc */
  readonly "terminal_key_esc": readonly [];
  /** Left */
  readonly "terminal_key_left": readonly [];
  /** Right */
  readonly "terminal_key_right": readonly [];
  /** Tab */
  readonly "terminal_key_tab": readonly [];
  /** Up */
  readonly "terminal_key_up": readonly [];
  /** A terminal shows on one device at a time. */
  readonly "terminal_one_device_at_a_time": readonly [];
  /** Open here */
  readonly "terminal_open_here": readonly [];
  /** Open on {device} */
  readonly "terminal_open_on": readonly [device: TextArgument];
  /** Open on another device */
  readonly "terminal_open_on_another_device": readonly [];
  /** Test Koe's voice */
  readonly "test_koe_voice": readonly [];
  /** Test notification */
  readonly "test_notification": readonly [];
  /** Test voice */
  readonly "test_voice": readonly [];
  /** Dark */
  readonly "theme_dark": readonly [];
  /** Light */
  readonly "theme_light": readonly [];
  /** System */
  readonly "theme_system": readonly [];
  /** The diff is cut: only its start is shown */
  readonly "thread_diff_truncated": readonly [];
  /** Exited with {code} */
  readonly "thread_exit_code": readonly [code: TextArgument];
  /** Ended by {signal} */
  readonly "thread_exit_signal": readonly [signal: TextArgument];
  /** and searched «{query}» */
  readonly "thread_group_and_searched_query": readonly [query: TextArgument];
  /** {count, plural, one {and searched once} other {and searched # times}} */
  readonly "thread_group_and_searched_times": readonly [count: number];
  /** {count, plural, one {# file} other {# files}} */
  readonly "thread_group_files": readonly [count: number];
  /** {count, plural, one {Read # file} other {Read # files}} */
  readonly "thread_group_read": readonly [count: number];
  /** Searched «{query}» */
  readonly "thread_group_searched_query": readonly [query: TextArgument];
  /** {count, plural, one {Searched once} other {Searched # times}} */
  readonly "thread_group_searched_times": readonly [count: number];
  /** {count, plural, one {# search} other {# searches}} */
  readonly "thread_group_searches": readonly [count: number];
  /** line {line} */
  readonly "thread_line": readonly [line: TextArgument];
  /** Open in Files */
  readonly "thread_open_in_files": readonly [];
  /** {count, plural, one {Last line} other {Last # lines}} */
  readonly "thread_output_last_lines": readonly [count: number];
  /** Create this file? */
  readonly "thread_permission_create_file": readonly [];
  /** Edit this file? */
  readonly "thread_permission_edit_file": readonly [];
  /** Run this command? */
  readonly "thread_permission_run_command": readonly [];
  /** High priority */
  readonly "thread_plan_high_priority": readonly [];
  /** {done} of {total} */
  readonly "thread_plan_progress": readonly [done: TextArgument, total: TextArgument];
  /** Plan */
  readonly "thread_plan_title": readonly [];
  /** Created */
  readonly "thread_step_created": readonly [];
  /** Deleted */
  readonly "thread_step_deleted": readonly [];
  /** Edited */
  readonly "thread_step_edited": readonly [];
  /** Editing */
  readonly "thread_step_editing": readonly [];
  /** Fetched */
  readonly "thread_step_fetched": readonly [];
  /** Moved */
  readonly "thread_step_moved": readonly [];
  /** Ran */
  readonly "thread_step_ran": readonly [];
  /** Read */
  readonly "thread_step_read": readonly [];
  /** Running */
  readonly "thread_step_running": readonly [];
  /** Searched */
  readonly "thread_step_searched": readonly [];
  /** Thinking… · {duration} */
  readonly "thread_thinking": readonly [duration: TextArgument];
  /** {range} · {duration} · {count, plural, one {# step} other {# steps}} */
  readonly "thread_turn_meta": readonly [range: TextArgument, duration: TextArgument, count: number];
  /** Working · {duration} */
  readonly "thread_working": readonly [duration: TextArgument];
  /** User Guide */
  readonly "tips_title": readonly [];
  /** Approved automatically (always allowed) */
  readonly "tool_approved_always": readonly [];
  /** Approved automatically */
  readonly "tool_approved_automatically": readonly [];
  /** Blocked by the agent's automatic mode */
  readonly "tool_blocked_by_auto_mode": readonly [];
  /** Denied */
  readonly "tool_denied": readonly [];
  /** Changes */
  readonly "tool_diff": readonly [];
  /** Failed */
  readonly "tool_failed": readonly [];
  /** in {path} */
  readonly "tool_in_path": readonly [path: TextArgument];
  /** Input */
  readonly "tool_input": readonly [];
  /** {count} lines (from line {start}) of {total} */
  readonly "tool_lines_from_of": readonly [count: TextArgument, start: TextArgument, total: TextArgument];
  /** {count} of {total} lines */
  readonly "tool_lines_of": readonly [count: TextArgument, total: TextArgument];
  /** {count} files */
  readonly "tool_n_files": readonly [count: TextArgument];
  /** {count} files (truncated) */
  readonly "tool_n_files_truncated": readonly [count: TextArgument];
  /** {count} lines */
  readonly "tool_n_lines": readonly [count: TextArgument];
  /** {count} results */
  readonly "tool_n_results": readonly [count: TextArgument];
  /** 1 file */
  readonly "tool_one_file": readonly [];
  /** 1 line */
  readonly "tool_one_line": readonly [];
  /** 1 result */
  readonly "tool_one_result": readonly [];
  /** Result */
  readonly "tool_result": readonly [];
  /** Running */
  readonly "tool_running": readonly [];
  /** Done */
  readonly "tool_succeeded": readonly [];
  /** Transcribing... */
  readonly "transcribing": readonly [];
  /** Transcription error: {detail} */
  readonly "transcription_error": readonly [detail: TextArgument];
  /** {label} ({count}) */
  readonly "tray_needs_you_count": readonly [label: TextArgument, count: TextArgument];
  /** Open {app} */
  readonly "tray_open": readonly [app: TextArgument];
  /** {session} · {engine} */
  readonly "tray_session_on_engine": readonly [session: TextArgument, engine: TextArgument];
  /** Apple */
  readonly "tts_provider_apple": readonly [];
  /** Unmute */
  readonly "unmute": readonly [];
  /** Unpair */
  readonly "unpair": readonly [];
  /** Unpair all */
  readonly "unpair_all": readonly [];
  /** Unpair device */
  readonly "unpair_device": readonly [];
  /** Update */
  readonly "update": readonly [];
  /** KoeCode {version} is available. */
  readonly "update_available": readonly [version: TextArgument];
  /** Check now */
  readonly "update_check_button": readonly [];
  /** Checking for updates… */
  readonly "update_checking": readonly [];
  /** Downloading KoeCode {version}… */
  readonly "update_downloading": readonly [version: TextArgument];
  /** Downloading KoeCode {version}… {percent} % */
  readonly "update_downloading_percent": readonly [version: TextArgument, percent: TextArgument];
  /** The update could not be installed. */
  readonly "update_error_failed": readonly [];
  /** The update server could not be reached. Check the connection and try again. */
  readonly "update_error_network": readonly [];
  /** The update server has no version of KoeCode for this system. */
  readonly "update_error_no_build": readonly [];
  /** The update was not installed: it needs the administrator's permission. */
  readonly "update_error_permission_denied": readonly [];
  /** The update was not installed: its signature is not valid. */
  readonly "update_error_signature": readonly [];
  /** Install and restart */
  readonly "update_install_button": readonly [];
  /** Installing KoeCode {version}… */
  readonly "update_installing": readonly [version: TextArgument];
  /** Download the latest version from the same source and reinstall KoeCode. */
  readonly "update_manual": readonly [];
  /** This build's update server is not secure (https), so it does not look for updates. */
  readonly "update_off_insecure_config": readonly [];
  /** This build has no update server, so it does not look for updates. */
  readonly "update_off_no_endpoint": readonly [];
  /** This build has no key to check updates with, so it does not look for them. */
  readonly "update_off_no_key": readonly [];
  /** This installation cannot update itself. */
  readonly "update_off_not_packaged": readonly [];
  /** Updates could not start in this app. */
  readonly "update_off_updater_failed": readonly [];
  /** KoeCode {version} is installed. Restarting… */
  readonly "update_restarting": readonly [version: TextArgument];
  /** KoeCode is up to date. */
  readonly "update_up_to_date": readonly [];
  /** Cache read */
  readonly "usage_cache_read": readonly [];
  /** Cache write */
  readonly "usage_cache_write": readonly [];
  /** Auto-compact window */
  readonly "usage_compaction_window": readonly [];
  /** {percent} of the auto-compact window */
  readonly "usage_compaction_window_help": readonly [percent: TextArgument];
  /** The agent compacts before 100%, and also when the session has been idle for a while. */
  readonly "usage_compaction_window_note": readonly [];
  /** {percent} used */
  readonly "usage_compaction_window_used": readonly [percent: TextArgument];
  /** Context */
  readonly "usage_context": readonly [];
  /** Cost */
  readonly "usage_cost": readonly [];
  /** {millions}M */
  readonly "usage_count_millions": readonly [millions: TextArgument];
  /** {thousands}K */
  readonly "usage_count_thousands": readonly [thousands: TextArgument];
  /** {amount} credits */
  readonly "usage_credits": readonly [amount: TextArgument];
  /** Input */
  readonly "usage_input": readonly [];
  /** Model */
  readonly "usage_model": readonly [];
  /** Output */
  readonly "usage_output": readonly [];
  /** Resets in {left} · {when} */
  readonly "usage_resets_in": readonly [left: TextArgument, when: TextArgument];
  /** Usage */
  readonly "usage_sheet_title": readonly [];
  /** Show usage */
  readonly "usage_show_detail": readonly [];
  /** Token usage */
  readonly "usage_title": readonly [];
  /** The agent has not reported its usage yet */
  readonly "usage_unavailable": readonly [];
  /** View full usage */
  readonly "usage_view_full": readonly [];
  /** VAD not initialized */
  readonly "vad_not_initialized": readonly [];
  /** Unknown */
  readonly "version_unknown": readonly [];
  /** View chat */
  readonly "view_chat": readonly [];
  /** View Git changes */
  readonly "view_git_changes": readonly [];
  /** View terminal */
  readonly "view_terminal": readonly [];
  /** Voice */
  readonly "voice": readonly [];
  /** The microphone could not be recovered */
  readonly "voice_audio_recovery_failed": readonly [];
  /** Interrupt Koe by talking */
  readonly "voice_barge_in": readonly [];
  /** Talk while Koe speaks and it stops to listen to you. If it only hears an «okay» or its own voice, it carries on. It turns on after Koe has spoken for a few seconds, once it has learned to tell its own voice apart */
  readonly "voice_barge_in_description": readonly [];
  /** The microphone is busy: another app is using it. */
  readonly "voice_capture_busy": readonly [];
  /** The microphone was disconnected. */
  readonly "voice_capture_device_lost": readonly [];
  /** The microphone could not be opened. */
  readonly "voice_capture_failed": readonly [];
  /** No microphone found. Connect one to use voice mode. */
  readonly "voice_capture_no_device": readonly [];
  /** The system does not let the app use the microphone. */
  readonly "voice_capture_permission_denied": readonly [];
  /** The system's audio service stopped. */
  readonly "voice_capture_server_lost": readonly [];
  /** Default */
  readonly "voice_default": readonly [];
  /** Voice error */
  readonly "voice_error": readonly [];
  /** Voice mode ran into a problem. */
  readonly "voice_failure_unknown": readonly [];
  /** The headphones disconnected: voice mode stopped. */
  readonly "voice_headphones_lost": readonly [];
  /** I can't hear you. Is the microphone muted or the lid closed? */
  readonly "voice_hearing_silence": readonly [];
  /** Voice services failed to load */
  readonly "voice_init_failed": readonly [];
  /** Keep the audio of what you say */
  readonly "voice_keep_audio": readonly [];
  /** Saves each phrase and its transcript to review speech recognition. Both stay on this computer. */
  readonly "voice_keep_audio_description": readonly [];
  /** Microphone muted */
  readonly "voice_mic_muted": readonly [];
  /** Microphone muted · {state} */
  readonly "voice_mic_muted_state": readonly [state: TextArgument];
  /** Continue */
  readonly "voice_mic_prompt_continue": readonly [];
  /** Voice mode */
  readonly "voice_mode": readonly [];
  /** Download */
  readonly "voice_model_download": readonly [];
  /** Downloading {model}… {done} of {total} */
  readonly "voice_model_downloading": readonly [model: TextArgument, done: TextArgument, total: TextArgument];
  /** The download of {model} was damaged and was deleted. Try again. */
  readonly "voice_model_failed_checksum": readonly [model: TextArgument];
  /** There is not enough space for {model}. */
  readonly "voice_model_failed_disk_full": readonly [model: TextArgument];
  /** The download of {model} was interrupted. Try again to resume it. */
  readonly "voice_model_failed_network": readonly [model: TextArgument];
  /** Could not save {model} on this computer. */
  readonly "voice_model_failed_storage": readonly [model: TextArgument];
  /** Installing {model}… */
  readonly "voice_model_installing": readonly [model: TextArgument];
  /** To use voice mode, {model} ({size}) must be downloaded. */
  readonly "voice_model_missing": readonly [model: TextArgument, size: TextArgument];
  /** the Parakeet speech recognizer */
  readonly "voice_model_parakeet": readonly [];
  /** the voice {voice} */
  readonly "voice_model_voice": readonly [voice: TextArgument];
  /** {language} · Voice {letter} */
  readonly "voice_name": readonly [language: TextArgument, letter: TextArgument];
  /** Needs internet: the text is sent away to be turned into speech */
  readonly "voice_needs_internet": readonly [];
  /** The speech recognizer is not downloaded. Download Parakeet in Settings › Conversation. */
  readonly "voice_no_recognizer": readonly [];
  /** Speech recognition isn't available on this device right now. You can go on without voice and use KoeCode with the keyboard, and turn voice on later in Settings. */
  readonly "voice_not_available": readonly [];
  /** Works offline */
  readonly "voice_offline": readonly [];
  /** Voice off */
  readonly "voice_phase_inactive": readonly [];
  /** Listening */
  readonly "voice_phase_listening": readonly [];
  /** Permission pending */
  readonly "voice_phase_permission": readonly [];
  /** Processing */
  readonly "voice_phase_processing": readonly [];
  /** Speaking */
  readonly "voice_phase_speaking": readonly [];
  /** Starting… */
  readonly "voice_phase_starting": readonly [];
  /** Thinking */
  readonly "voice_phase_thinking": readonly [];
  /** high quality */
  readonly "voice_quality_high": readonly [];
  /** low quality */
  readonly "voice_quality_low": readonly [];
  /** normal quality */
  readonly "voice_quality_normal": readonly [];
  /** very high quality */
  readonly "voice_quality_very_high": readonly [];
  /** Checking… */
  readonly "voice_recognizer_checking": readonly [];
  /** Delete {model}? It frees {size}. You can download it again later. */
  readonly "voice_settings_delete_confirm": readonly [model: TextArgument, size: TextArgument];
  /** Not downloaded · {size} */
  readonly "voice_settings_model_absent": readonly [size: TextArgument];
  /** Downloading… {done} of {total} */
  readonly "voice_settings_model_downloading": readonly [done: TextArgument, total: TextArgument];
  /** Downloaded · {size} */
  readonly "voice_settings_model_installed": readonly [size: TextArgument];
  /** Installing… */
  readonly "voice_settings_model_installing": readonly [];
  /** Development copy · {path} */
  readonly "voice_settings_model_local_copy": readonly [path: TextArgument];
  /** Download paused: {done} of {total} */
  readonly "voice_settings_model_partial": readonly [done: TextArgument, total: TextArgument];
  /** There are no voices for this language. */
  readonly "voice_settings_no_voices": readonly [];
  /** Speech recognition */
  readonly "voice_settings_recognizer": readonly [];
  /** Could not save this setting. */
  readonly "voice_settings_save_failed": readonly [];
  /** {speed}× */
  readonly "voice_settings_speed_value": readonly [speed: TextArgument];
  /** End voice mode to try the voices. */
  readonly "voice_settings_test_busy": readonly [];
  /** {seconds} s */
  readonly "voice_silence_value": readonly [seconds: TextArgument];
  /** “{text}” */
  readonly "voice_test_heard": readonly [text: TextArgument];
  /** Say something to Koe and check that Koe hears you and responds */
  readonly "voice_test_ready": readonly [];
  /** Perfect, voice is working correctly */
  readonly "voice_test_success": readonly [];
  /** the voice */
  readonly "voice_test_the_voice": readonly [];
  /** Voice Test */
  readonly "voice_test_title": readonly [];
  /** Transcription timed out */
  readonly "voice_transcription_timeout": readonly [];
  /** Unmute microphone */
  readonly "voice_unmute_microphone": readonly [];
  /** The voice detector could not load */
  readonly "voice_vad_failed": readonly [];
  /** {percent}% */
  readonly "voice_volume_value": readonly [percent: TextArgument];
  /** Waiting... */
  readonly "waiting": readonly [];
  /** {title}, {count} */
  readonly "waiting_accessibility_count": readonly [title: TextArgument, count: TextArgument];
  /** Waiting for your answer */
  readonly "waiting_answer": readonly [];
  /** Waiting for connection */
  readonly "waiting_connection": readonly [];
  /** Seems to be waiting in its terminal */
  readonly "waiting_dialog_on_screen": readonly [];
  /** Nothing is waiting for you */
  readonly "waiting_empty_title": readonly [];
  /** Your answer */
  readonly "waiting_escalation_answer": readonly [];
  /** The answer did not reach the engine */
  readonly "waiting_escalation_answer_failed": readonly [];
  /** Answer in your own words */
  readonly "waiting_escalation_answer_placeholder": readonly [];
  /** Done */
  readonly "waiting_escalation_done": readonly [];
  /** Go to the Session */
  readonly "waiting_escalation_go_to_session": readonly [];
  /** Options */
  readonly "waiting_escalation_options": readonly [];
  /** Send */
  readonly "waiting_escalation_send": readonly [];
  /** Waiting for its background work */
  readonly "waiting_for_background_work": readonly [];
  /** Waiting for you */
  readonly "waiting_for_user": readonly [];
  /** Koe asks you */
  readonly "waiting_kind_escalation": readonly [];
  /** Plan */
  readonly "waiting_kind_plan": readonly [];
  /** Session */
  readonly "waiting_kind_session": readonly [];
  /** What's waiting for you */
  readonly "waiting_list": readonly [];
  /** Waiting for permission */
  readonly "waiting_permission": readonly [];
  /** The plan needs you */
  readonly "waiting_reason_plan": readonly [];
  /** Clear the context of “{name}”? */
  readonly "watch_clear_confirm": readonly [name: TextArgument];
  /** Opens the KoeCode voice remote */
  readonly "watch_complication_description": readonly [];
  /** Not connected to the engine */
  readonly "watch_mac_disconnected": readonly [];
  /** Open the iPhone app */
  readonly "watch_open_iphone": readonly [];
  /** Page address */
  readonly "web_address": readonly [];
  /** Annotate the page */
  readonly "web_annotate": readonly [];
  /** Back */
  readonly "web_back": readonly [];
  /** Close the page */
  readonly "web_close": readonly [];
  /** Forward */
  readonly "web_forward": readonly [];
  /** Previous page */
  readonly "web_go_back": readonly [];
  /** Next page */
  readonly "web_go_forward": readonly [];
  /** Enter an address that starts with http:// or https:// */
  readonly "web_invalid_address": readonly [];
  /** This session has no page open. When its agent opens one, it shows here. */
  readonly "web_no_page": readonly [];
  /** Open in the browser */
  readonly "web_open_in_browser": readonly [];
  /** This device isn't connected to the engine now, so pages from its computer can't load. Reload the page when it's connected again. */
  readonly "web_preview_engine_offline_message": readonly [];
  /** Engine not connected */
  readonly "web_preview_engine_offline_title": readonly [];
  /** Pages served over https on the engine's computer can't be shown on this device. Open the server's http address instead. */
  readonly "web_preview_https_loopback_message": readonly [];
  /** HTTPS pages can't be shown */
  readonly "web_preview_https_loopback_title": readonly [];
  /** The page comes from the engine's computer. */
  readonly "web_preview_opening_message": readonly [];
  /** Opening {page} */
  readonly "web_preview_opening_title": readonly [page: TextArgument];
  /** Port {port} is in use on this device by another app. */
  readonly "web_preview_port_busy_message": readonly [port: TextArgument];
  /** Port in use */
  readonly "web_preview_port_busy_title": readonly [];
  /** The engine doesn't serve port {port} to this device: no server of yours is listening on it, or it's a port the engine never serves (below 1024, its own or another user's). Start the server and reload the page. */
  readonly "web_preview_port_not_served_message": readonly [port: TextArgument];
  /** Port not served */
  readonly "web_preview_port_not_served_title": readonly [];
  /** The page opened more connections to the engine's computer than it allows at once. Reload it in a moment. */
  readonly "web_preview_too_many_connections_message": readonly [];
  /** Too many connections */
  readonly "web_preview_too_many_connections_title": readonly [];
  /** This device can't show pages from the engine's computer. */
  readonly "web_preview_unavailable_message": readonly [];
  /** Not available on this device */
  readonly "web_preview_unavailable_title": readonly [];
  /** This engine can't show pages from its localhost on this device. Update it to the latest version of KoeCode. */
  readonly "web_preview_update_engine_message": readonly [];
  /** Update the engine */
  readonly "web_preview_update_engine_title": readonly [];
  /** This device's WebView can't show pages from the engine's computer. Update Android System WebView. */
  readonly "web_preview_update_webview_message": readonly [];
  /** Waiting for the connection to the engine. The page opens as soon as it connects. */
  readonly "web_preview_waiting_for_engine_message": readonly [];
  /** Reload */
  readonly "web_reload": readonly [];
  /** Stop loading */
  readonly "web_stop": readonly [];
  /** Page navigation */
  readonly "web_toolbar": readonly [];
  /** The page failed to load */
  readonly "webview_load_failed": readonly [];
  /** Enter the address */
  readonly "welcome_address": readonly [];
  /** For example, 192.168.1.20 or studio.local. If the port isn’t 8765, add a colon followed by the port. */
  readonly "welcome_address_example": readonly [];
  /** Computer name or IP address */
  readonly "welcome_address_field": readonly [];
  /** Find it in KoeCode on your computer: */
  readonly "welcome_address_hint": readonly [];
  /** Settings › Engines */
  readonly "welcome_address_path": readonly [];
  /** Installed another one? */
  readonly "welcome_agents_another": readonly [];
  /** Default */
  readonly "welcome_agents_default": readonly [];
  /** You can change the default agent in {settings} › Agents or when you create each session. */
  readonly "welcome_agents_default_hint": readonly [settings: TextArgument];
  /** KoeCode works with the agents you already have on this computer. */
  readonly "welcome_agents_found": readonly [];
  /** Hide other agents */
  readonly "welcome_agents_hide_others": readonly [];
  /** Already installed it? */
  readonly "welcome_agents_installed": readonly [];
  /** KoeCode needs an agent to work. Install one to get started. */
  readonly "welcome_agents_none": readonly [];
  /** Recommended */
  readonly "welcome_agents_recommended": readonly [];
  /** Search again */
  readonly "welcome_agents_rescan": readonly [];
  /** Looking for your agents… */
  readonly "welcome_agents_searching": readonly [];
  /** See other agents ({count}) */
  readonly "welcome_agents_show_others": readonly [count: TextArgument];
  /** Your agents */
  readonly "welcome_agents_title": readonly [];
  /** Notifications */
  readonly "welcome_alerts": readonly [];
  /** Android will now ask for permission to send you notifications. */
  readonly "welcome_alerts_android": readonly [];
  /** A task is done */
  readonly "welcome_alerts_done": readonly [];
  /** When the agent finishes its turn. */
  readonly "welcome_alerts_done_hint": readonly [];
  /** KoeCode lets you know when a session needs you. */
  readonly "welcome_alerts_hint": readonly [];
  /** Your iPad will now ask for permission to send you notifications. */
  readonly "welcome_alerts_ipad": readonly [];
  /** Your iPhone will now ask for permission to send you notifications. */
  readonly "welcome_alerts_iphone": readonly [];
  /** A permission request */
  readonly "welcome_alerts_permission": readonly [];
  /** Grant it right from the notification. */
  readonly "welcome_alerts_permission_hint": readonly [];
  /** A question */
  readonly "welcome_alerts_question": readonly [];
  /** Choose your answer right from the notification. */
  readonly "welcome_alerts_question_hint": readonly [];
  /** Don’t miss a thing */
  readonly "welcome_alerts_title": readonly [];
  /** Almost ready */
  readonly "welcome_almost_ready": readonly [];
  /** Camera access needed */
  readonly "welcome_camera": readonly [];
  /** KoeCode uses your camera to scan the QR code on your computer. */
  readonly "welcome_camera_allow": readonly [];
  /** Allow access in Settings to scan the QR code on your computer, or paste the link. */
  readonly "welcome_camera_settings": readonly [];
  /** Works with */
  readonly "welcome_compatible": readonly [];
  /** Connect to your computer */
  readonly "welcome_connect": readonly [];
  /** Can’t scan it? */
  readonly "welcome_connect_alternatives": readonly [];
  /** Download it at koecode.ai */
  readonly "welcome_connect_download": readonly [];
  /** Open KoeCode on your computer, click “Pair device” and scan the code. */
  readonly "welcome_connect_hint": readonly [];
  /** Don’t have KoeCode on your computer yet? */
  readonly "welcome_connect_install": readonly [];
  /** Paste the link */
  readonly "welcome_connect_paste": readonly [];
  /** Scan code */
  readonly "welcome_connect_scan": readonly [];
  /** No sessions yet */
  readonly "welcome_empty": readonly [];
  /** Sessions you open on your computer will appear here. You can also ask Koe to start one. */
  readonly "welcome_empty_hint": readonly [];
  /** The KoeCode engine couldn’t start */
  readonly "welcome_engine_failed": readonly [];
  /** It’s the part that works with your agents. Try again. If it still fails, quit KoeCode and reopen it. */
  readonly "welcome_engine_retry_hint": readonly [];
  /** Go back */
  readonly "welcome_error_back": readonly [];
  /** Couldn’t connect */
  readonly "welcome_error_connect": readonly [];
  /** Make sure your computer is on and KoeCode is open, then try again. */
  readonly "welcome_error_connect_hint": readonly [];
  /** This code is no longer valid */
  readonly "welcome_error_expired": readonly [];
  /** It’s already been used or has expired. Scan the code now shown on your computer. */
  readonly "welcome_error_expired_hint": readonly [];
  /** This isn’t a KoeCode link */
  readonly "welcome_error_link": readonly [];
  /** Open “Pair device” on your computer and scan the code. */
  readonly "welcome_error_link_hint": readonly [];
  /** The engine only accepts connections on your network. Allow local network access in Settings or turn on “From any network” on your computer. */
  readonly "welcome_error_local": readonly [];
  /** You can now follow your sessions from here. */
  readonly "welcome_follow": readonly [];
  /** Pair with this computer? */
  readonly "welcome_link_confirm": readonly [];
  /** Only continue if you opened this link yourself. */
  readonly "welcome_link_confirm_hint": readonly [];
  /** It’s optional. You can do it later in {settings} › {devices}. */
  readonly "welcome_link_phone_later": readonly [settings: TextArgument, devices: TextArgument];
  /** Use your sessions from your phone: install KoeCode and scan the code. */
  readonly "welcome_link_phone_message": readonly [];
  /** Link your phone */
  readonly "welcome_link_phone_title": readonly [];
  /** Paired to {name} */
  readonly "welcome_linked": readonly [name: TextArgument];
  /** Connect from anywhere */
  readonly "welcome_network": readonly [];
  /** Your iPad will now ask for local network access. If you decline, KoeCode will connect over the internet. */
  readonly "welcome_network_ipad": readonly [];
  /** Your iPhone will now ask for local network access. If you decline, KoeCode will connect over the internet. */
  readonly "welcome_network_iphone": readonly [];
  /** On the same network */
  readonly "welcome_network_local": readonly [];
  /** A direct connection, the fastest option. */
  readonly "welcome_network_local_hint": readonly [];
  /** On any other network */
  readonly "welcome_network_other": readonly [];
  /** Over the internet, with end-to-end encryption. */
  readonly "welcome_network_other_hint": readonly [];
  /** Page {page} of {count} */
  readonly "welcome_page_indicator": readonly [page: TextArgument, count: TextArgument];
  /** Enter the PIN */
  readonly "welcome_pin": readonly [];
  /** Pairing starts when you enter the last digit. */
  readonly "welcome_pin_auto": readonly [];
  /** That PIN is incorrect. Check the PIN now shown on your computer. */
  readonly "welcome_pin_error": readonly [];
  /** You’ll see it in the pairing window on your computer. */
  readonly "welcome_pin_hint": readonly [];
  /** Default agent */
  readonly "welcome_summary_agent": readonly [];
  /** Off */
  readonly "welcome_summary_alerts_off": readonly [];
  /** On */
  readonly "welcome_summary_alerts_on": readonly [];
  /** Paired from any network */
  readonly "welcome_summary_any": readonly [];
  /** You can turn them on anytime in Settings. */
  readonly "welcome_summary_hint": readonly [];
  /** Paired */
  readonly "welcome_summary_linked": readonly [];
  /** Paired on your network */
  readonly "welcome_summary_local": readonly [];
  /** Phone */
  readonly "welcome_summary_mobile": readonly [];
  /** None installed */
  readonly "welcome_summary_no_agent": readonly [];
  /** Not set up yet */
  readonly "welcome_summary_pending": readonly [];
  /** Tested and ready */
  readonly "welcome_summary_ready": readonly [];
  /** You’re ready to start coding. */
  readonly "welcome_summary_start": readonly [];
  /** Not paired */
  readonly "welcome_summary_unlinked": readonly [];
  /** Welcome to KoeCode */
  readonly "welcome_title": readonly [];
  /** The microphone is unavailable. Check your system sound settings. */
  readonly "welcome_voice_linux": readonly [];
  /** You’ll be asked for microphone access. Allow it to talk to Koe. */
  readonly "welcome_voice_permission": readonly [];
  /** Getting voice ready */
  readonly "welcome_voice_preparing": readonly [];
  /** KoeCode needs an agent to work. Once you install one, it will appear in Settings › Agents. */
  readonly "welcome_without_agent": readonly [];
  /** See all versions */
  readonly "whats_new_all_versions": readonly [];
  /** Rather hear it? Ask Koe what's new. */
  readonly "whats_new_ask_koe": readonly [];
  /** Continue */
  readonly "whats_new_continue": readonly [];
  /** Show the What's New screen */
  readonly "whats_new_debug_show": readonly [];
  /** Draft */
  readonly "whats_new_draft": readonly [];
  /** There's nothing new to show yet. */
  readonly "whats_new_empty": readonly [];
  /** How to use it */
  readonly "whats_new_how_to": readonly [];
  /** What's New */
  readonly "whats_new_menu": readonly [];
  /** More changes */
  readonly "whats_new_more": readonly [];
  /** This version has no notes. */
  readonly "whats_new_none": readonly [];
  /** This version has no notes of its own: these are the latest. */
  readonly "whats_new_none_yet": readonly [];
  /** In the guide: {page} */
  readonly "whats_new_open_guide": readonly [page: TextArgument];
  /** iPad */
  readonly "whats_new_platform_ipad": readonly [];
  /** iPhone */
  readonly "whats_new_platform_iphone": readonly [];
  /** Mac */
  readonly "whats_new_platform_mac": readonly [];
  /** What you can do now and how to use it. */
  readonly "whats_new_subtitle": readonly [];
  /** What's new */
  readonly "whats_new_title": readonly [];
  /** KoeCode {version} */
  readonly "whats_new_version_heading": readonly [version: TextArgument];
  /** What's new in KoeCode {version} */
  readonly "whats_new_version_title": readonly [version: TextArgument];
  /** Will detect when you stop speaking */
  readonly "will_detect_automatically": readonly [];
  /** Maximize */
  readonly "window_maximize": readonly [];
  /** Window */
  readonly "window_menu": readonly [];
  /** Minimize */
  readonly "window_minimize": readonly [];
  /** Restore */
  readonly "window_restore": readonly [];
  /** Working in the background */
  readonly "working_in_background": readonly [];
  /** Open changes view */
  readonly "workspace_repos_open_changes": readonly [];
  /** Repositories */
  readonly "workspace_repos_title": readonly [];
}

/** A key of the catalog that reaches the desktop app. */
export type TextKey = keyof TextArguments;

/** The plurals: each key with the position of the argument its form is chosen by (Intl.PluralRules). */
export const PLURAL_ARGUMENTS: Readonly<Partial<Record<TextKey, number>>> = {
  "autonomy_log_context_folded": 0,
  "git_scope_staged_outside": 0,
  "lines_more": 0,
  "plan_contract_criteria": 0,
  "plan_correction_rounds": 0,
  "plan_data_worktrees": 0,
  "plan_findings_blocking": 0,
  "plan_findings_notes": 0,
  "plan_findings_preexisting": 0,
  "plan_open_plans": 0,
  "plan_pieces_progress": 1,
  "plan_spend_agents": 0,
  "plan_step_criteria_met": 1,
  "plan_steps_in_blocks": 1,
  "plan_steps_settled": 1,
  "plan_waits_person_count": 0,
  "processes_running": 0,
  "queue_count": 0,
  "session_count": 0,
  "subagent_tool_count": 0,
  "thread_group_and_searched_times": 0,
  "thread_group_files": 0,
  "thread_group_read": 0,
  "thread_group_searched_times": 0,
  "thread_group_searches": 0,
  "thread_output_last_lines": 0,
  "thread_turn_meta": 2,
};

/**
 * The phrases of the voice that reach the desktop app (../assets/texts/source/spoken.<lang>.arb, assets/texts/README.md,
 * «The voice»), each with its arguments: none, or an object of them by name. `spokenText(language, key, ...args)`
 * of @koe/voice takes exactly these.
 */
export interface SpokenArguments {
  /** Compacting session. */
  readonly "spoken_compacting_session": readonly [];
  /** Message not sent. */
  readonly "spoken_message_not_sent": readonly [];
  /** I need permission to run. */
  readonly "spoken_permission_bash": readonly [];
  /** I need permission to run: {detail}. */
  readonly "spoken_permission_bash_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to edit. */
  readonly "spoken_permission_edit": readonly [];
  /** I need permission to edit {detail}. */
  readonly "spoken_permission_edit_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to search files. */
  readonly "spoken_permission_glob": readonly [];
  /** I need permission to search files with {detail}. */
  readonly "spoken_permission_glob_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to search content. */
  readonly "spoken_permission_grep": readonly [];
  /** I need permission to search content: {detail}. */
  readonly "spoken_permission_grep_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I didn't understand. {options} */
  readonly "spoken_permission_not_understood": readonly [arguments: { readonly "options": TextArgument }];
  /** Say: allow or cancel. */
  readonly "spoken_permission_options": readonly [];
  /** Say: allow, cancel, or always. */
  readonly "spoken_permission_options_always": readonly [];
  /** I need permission for {tool}. */
  readonly "spoken_permission_other": readonly [arguments: { readonly "tool": TextArgument }];
  /** I need permission for {tool}: {detail}. */
  readonly "spoken_permission_other_detail": readonly [arguments: { readonly "tool": TextArgument; readonly "detail": TextArgument }];
  /** I need permission to read. */
  readonly "spoken_permission_read": readonly [];
  /** I need permission to read {detail}. */
  readonly "spoken_permission_read_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to run a task. */
  readonly "spoken_permission_task": readonly [];
  /** I need permission to access a website. */
  readonly "spoken_permission_webfetch": readonly [];
  /** I need permission to access {detail}. */
  readonly "spoken_permission_webfetch_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to search the web. */
  readonly "spoken_permission_websearch": readonly [];
  /** I need permission to search the web: {detail}. */
  readonly "spoken_permission_websearch_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** I need permission to write. */
  readonly "spoken_permission_write": readonly [];
  /** I need permission to write {detail}. */
  readonly "spoken_permission_write_detail": readonly [arguments: { readonly "detail": TextArgument }];
  /** Speak now */
  readonly "spoken_speak_now": readonly [];
  /** Hello, this is a voice test in English. */
  readonly "spoken_test_phrase": readonly [];
  /** You said: {text} */
  readonly "spoken_test_response": readonly [arguments: { readonly "text": TextArgument }];
}

/** A phrase of the voice that reaches the desktop app. */
export type SpokenKey = keyof SpokenArguments;
