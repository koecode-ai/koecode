// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.text

import ai.koecode.android.R
import ai.koecode.android.text.EngineTextArg.Duration
import ai.koecode.android.text.EngineTextArg.Nested
import ai.koecode.android.text.EngineTextArg.NestedList
import ai.koecode.android.text.EngineTextArg.Number
import ai.koecode.android.text.EngineTextArg.Plain
import ai.koecode.android.text.EngineTextArg.Time
import ai.koecode.koewire.CatalogText

/*
 * Each code of the catalog (protocol/schema/koewire/texts.yaml, the generated CatalogText) with its string resource
 * (engine_text_<code>, in values/ and values-es/) and its arguments in the order of `args` in texts.yaml,
 * which is the order of their markers (%1$s, %2$s…). The `when` is exhaustive over the sealed CatalogText: a
 * code added by a sync of KoeWire does not compile until it has its case here (and EngineTextsCatalogTest fails
 * until it has its translations).
 */

/** The string resource of [text] and its arguments in order; null for a code this app does not know. */
internal fun EngineTextTemplate.Companion.of(text: CatalogText): EngineTextTemplate? = when (text) {
    is CatalogText.Unknown -> null
    is CatalogText.AgentCheckLogin -> EngineTextTemplate(R.string.engine_text_agent_check_login, Plain(text.agent))
    is CatalogText.AgentCheckTimeout -> EngineTextTemplate(R.string.engine_text_agent_check_timeout, Plain(text.agent))
    is CatalogText.AgentNotAcp -> EngineTextTemplate(R.string.engine_text_agent_not_acp, Plain(text.agent))
    is CatalogText.AlertPermission -> EngineTextTemplate(R.string.engine_text_alert_permission, Plain(text.request))
    is CatalogText.AlertQuestion -> EngineTextTemplate(R.string.engine_text_alert_question, Plain(text.question))
    is CatalogText.AlertQuestionNote ->
        EngineTextTemplate(R.string.engine_text_alert_question_note, Plain(text.question), Plain(text.note))
    is CatalogText.AlertBlocked -> EngineTextTemplate(R.string.engine_text_alert_blocked)
    is CatalogText.AlertBlockedStartupDialog -> EngineTextTemplate(R.string.engine_text_alert_blocked_startup_dialog)
    is CatalogText.AlertBlockedAgentDialog -> EngineTextTemplate(R.string.engine_text_alert_blocked_agent_dialog)
    is CatalogText.AlertBlockedUsageLimit -> EngineTextTemplate(R.string.engine_text_alert_blocked_usage_limit)
    is CatalogText.AlertBlockedCredentials -> EngineTextTemplate(R.string.engine_text_alert_blocked_credentials)
    is CatalogText.AlertBlockedService -> EngineTextTemplate(R.string.engine_text_alert_blocked_service)
    is CatalogText.AlertBlockedAgentExited -> EngineTextTemplate(R.string.engine_text_alert_blocked_agent_exited)
    is CatalogText.AlertBlockedMessageNotDelivered -> EngineTextTemplate(R.string.engine_text_alert_blocked_message_not_delivered)
    is CatalogText.AlertBlockedAutoModeDenied -> EngineTextTemplate(R.string.engine_text_alert_blocked_auto_mode_denied)
    is CatalogText.AlertBlockedPlanNeedsAttention -> EngineTextTemplate(R.string.engine_text_alert_blocked_plan_needs_attention)
    is CatalogText.AlertTurnEnded -> EngineTextTemplate(R.string.engine_text_alert_turn_ended)
    is CatalogText.AlertPlanAgentHeld -> EngineTextTemplate(R.string.engine_text_alert_plan_agent_held, Plain(text.agent), Nested(text.reason))
    is CatalogText.AlertPlanDiskPaused -> EngineTextTemplate(R.string.engine_text_alert_plan_disk_paused, Number(text.freeGb), Number(text.needGb), Number(text.minGb))
    is CatalogText.AlertPlanFinished -> EngineTextTemplate(R.string.engine_text_alert_plan_finished)
    is CatalogText.AlertPlanStepStopped ->
        EngineTextTemplate(R.string.engine_text_alert_plan_step_stopped, Number(text.number), Plain(text.title), Nested(text.why))
    is CatalogText.AlertKoeMessage -> EngineTextTemplate(R.string.engine_text_alert_koe_message, Plain(text.text))
    is CatalogText.AlertDecision -> EngineTextTemplate(R.string.engine_text_alert_decision, Plain(text.title))
    is CatalogText.AlertAction -> EngineTextTemplate(R.string.engine_text_alert_action, Plain(text.title))
    is CatalogText.AcpAgentRestarted -> EngineTextTemplate(R.string.engine_text_acp_agent_restarted, Plain(text.agent))
    is CatalogText.AcpLoginRequired -> EngineTextTemplate(R.string.engine_text_acp_login_required, Plain(text.agent), Plain(text.command))
    is CatalogText.AcpModelNotApplied -> EngineTextTemplate(R.string.engine_text_acp_model_not_applied, Plain(text.agent), Plain(text.model))
    is CatalogText.AcpNoResume -> EngineTextTemplate(R.string.engine_text_acp_no_resume, Plain(text.agent))
    is CatalogText.AcpProtocolVersion -> EngineTextTemplate(R.string.engine_text_acp_protocol_version, Plain(text.agent), Number(text.version), Number(text.supported))
    is CatalogText.AgentAdapterRejected -> EngineTextTemplate(R.string.engine_text_agent_adapter_rejected, Plain(text.command))
    is CatalogText.AgentSettingsDefaultHidden -> EngineTextTemplate(R.string.engine_text_agent_settings_default_hidden, Plain(text.agent))
    is CatalogText.AgentSettingsDefaultNotInPlans -> EngineTextTemplate(R.string.engine_text_agent_settings_default_not_in_plans, Plain(text.agent))
    is CatalogText.AgentSettingsModeNotOffered -> EngineTextTemplate(R.string.engine_text_agent_settings_mode_not_offered, Plain(text.agent), Plain(text.mode))
    is CatalogText.AgentSettingsModelNotOffered -> EngineTextTemplate(R.string.engine_text_agent_settings_model_not_offered, Plain(text.agent), Plain(text.model))
    is CatalogText.AgentSettingsNoModels -> EngineTextTemplate(R.string.engine_text_agent_settings_no_models, Plain(text.agent))
    is CatalogText.AgentSettingsNotUnattended -> EngineTextTemplate(R.string.engine_text_agent_settings_not_unattended, Plain(text.agent))
    is CatalogText.McpClaudeFailed -> EngineTextTemplate(R.string.engine_text_mcp_claude_failed)
    is CatalogText.McpClaudeMissing -> EngineTextTemplate(R.string.engine_text_mcp_claude_missing)
    is CatalogText.McpInvalidName -> EngineTextTemplate(R.string.engine_text_mcp_invalid_name)
    is CatalogText.McpPasteConfig -> EngineTextTemplate(R.string.engine_text_mcp_paste_config)
    is CatalogText.McpPasteInvalid -> EngineTextTemplate(R.string.engine_text_mcp_paste_invalid)
    is CatalogText.McpPasteQuotes -> EngineTextTemplate(R.string.engine_text_mcp_paste_quotes)
    is CatalogText.McpServerSkipped -> EngineTextTemplate(R.string.engine_text_mcp_server_skipped, Plain(text.agent), Plain(text.server), Plain(text.transport))
    is CatalogText.PlanAgentNotAllowed -> EngineTextTemplate(R.string.engine_text_plan_agent_not_allowed, Plain(text.agent))
    is CatalogText.PlanAgentNotUnattended -> EngineTextTemplate(R.string.engine_text_plan_agent_not_unattended, Plain(text.agent))
    is CatalogText.PlanHoldNotAllowed -> EngineTextTemplate(R.string.engine_text_plan_hold_not_allowed, Plain(text.agent))
    is CatalogText.AgentCommandRequired -> EngineTextTemplate(R.string.engine_text_agent_command_required)
    is CatalogText.AgentIdTaken -> EngineTextTemplate(R.string.engine_text_agent_id_taken, Plain(text.id))
    is CatalogText.AgentIncludedNotRemovable -> EngineTextTemplate(R.string.engine_text_agent_included_not_removable, Plain(text.agent))
    is CatalogText.AgentLauncherRejected -> EngineTextTemplate(R.string.engine_text_agent_launcher_rejected, Plain(text.command))
    is CatalogText.AgentLimitationsAntigravity -> EngineTextTemplate(R.string.engine_text_agent_limitations_antigravity)
    is CatalogText.AgentLimitationsCopilot -> EngineTextTemplate(R.string.engine_text_agent_limitations_copilot)
    is CatalogText.AgentLimitationsGrok -> EngineTextTemplate(R.string.engine_text_agent_limitations_grok)
    is CatalogText.AgentLimitationsGeminiCli -> EngineTextTemplate(R.string.engine_text_agent_limitations_gemini_cli)
    is CatalogText.AgentNameRequired -> EngineTextTemplate(R.string.engine_text_agent_name_required)
    is CatalogText.AgentProviderMismatch -> EngineTextTemplate(R.string.engine_text_agent_provider_mismatch, Plain(text.agent), Plain(text.provider))
    is CatalogText.AgentRemoved -> EngineTextTemplate(R.string.engine_text_agent_removed, Plain(text.agent))
    is CatalogText.AgentUnknown -> EngineTextTemplate(R.string.engine_text_agent_unknown, Plain(text.agent))
    is CatalogText.AgentModelNotOffered -> EngineTextTemplate(R.string.engine_text_agent_model_not_offered, Plain(text.agent), Plain(text.model))
    is CatalogText.KoeAgentAutoModeRules -> EngineTextTemplate(R.string.engine_text_koe_agent_auto_mode_rules, Plain(text.agent))
    is CatalogText.KoeAgentAutoModeSandbox -> EngineTextTemplate(R.string.engine_text_koe_agent_auto_mode_sandbox, Plain(text.agent))
    is CatalogText.KoeAgentBusy -> EngineTextTemplate(R.string.engine_text_koe_agent_busy)
    is CatalogText.KoeAgentNotEligible -> EngineTextTemplate(R.string.engine_text_koe_agent_not_eligible, Plain(text.agent))
    is CatalogText.SessionNameNotAllowed -> EngineTextTemplate(R.string.engine_text_session_name_not_allowed)
    is CatalogText.KoeAgentNotInstalled -> EngineTextTemplate(R.string.engine_text_koe_agent_not_installed, Plain(text.agent))
    is CatalogText.KoeAgentSignedOut -> EngineTextTemplate(R.string.engine_text_koe_agent_signed_out, Plain(text.agent))
    is CatalogText.KoeAgentUnknown -> EngineTextTemplate(R.string.engine_text_koe_agent_unknown, Plain(text.agent))
    is CatalogText.KoeNotDeletable -> EngineTextTemplate(R.string.engine_text_koe_not_deletable)
    is CatalogText.KoePermissionModeFixed -> EngineTextTemplate(R.string.engine_text_koe_permission_mode_fixed)
    is CatalogText.PlanAgentWaiting -> EngineTextTemplate(R.string.engine_text_plan_agent_waiting, Plain(text.agent), Plain(text.role), Nested(text.reason))
    is CatalogText.PlanHoldCredentials -> EngineTextTemplate(R.string.engine_text_plan_hold_credentials, Plain(text.agent), Time(text.retryAt))
    is CatalogText.PlanHoldOther -> EngineTextTemplate(R.string.engine_text_plan_hold_other, Plain(text.agent), Nested(text.reason), Time(text.retryAt))
    is CatalogText.PlanHoldUsageLimit -> EngineTextTemplate(R.string.engine_text_plan_hold_usage_limit, Plain(text.agent), Time(text.resetsAt))
    is CatalogText.PlanHoldUsageLimitUnknown -> EngineTextTemplate(R.string.engine_text_plan_hold_usage_limit_unknown, Plain(text.agent), Time(text.retryAt))
    is CatalogText.PlanModelNotOffered -> EngineTextTemplate(R.string.engine_text_plan_model_not_offered, Plain(text.agent), Plain(text.model))
    is CatalogText.AnnouncementConflict -> EngineTextTemplate(R.string.engine_text_announcement_conflict)
    is CatalogText.AnnouncementDenied -> EngineTextTemplate(R.string.engine_text_announcement_denied)
    is CatalogText.AnnouncementUnavailable -> EngineTextTemplate(R.string.engine_text_announcement_unavailable)
    is CatalogText.RemoteAwaitingIdentity -> EngineTextTemplate(R.string.engine_text_remote_awaiting_identity)
    is CatalogText.RemoteKeysUnreadable -> EngineTextTemplate(R.string.engine_text_remote_keys_unreadable)
    is CatalogText.RemoteNoRelay -> EngineTextTemplate(R.string.engine_text_remote_no_relay)
    is CatalogText.RemoteRelayMapUnavailable -> EngineTextTemplate(R.string.engine_text_remote_relay_map_unavailable, Plain(text.url))
    is CatalogText.RemoteRelayUnreachable -> EngineTextTemplate(R.string.engine_text_remote_relay_unreachable)
    is CatalogText.RemoteRetrying -> EngineTextTemplate(R.string.engine_text_remote_retrying, Nested(text.reason))
    is CatalogText.RemoteStartFailed -> EngineTextTemplate(R.string.engine_text_remote_start_failed, Plain(text.error))
    is CatalogText.RemoteWaitingForDevice -> EngineTextTemplate(R.string.engine_text_remote_waiting_for_device)
    is CatalogText.AgentError -> EngineTextTemplate(R.string.engine_text_agent_error, Plain(text.message))
    is CatalogText.AgentNotFound -> EngineTextTemplate(R.string.engine_text_agent_not_found, Plain(text.agent), Plain(text.command))
    is CatalogText.AgentVersionTooOld -> EngineTextTemplate(R.string.engine_text_agent_version_too_old, Plain(text.agent), Plain(text.found), Plain(text.required), Plain(text.command))
    is CatalogText.AgentVersionUnknown -> EngineTextTemplate(R.string.engine_text_agent_version_unknown, Plain(text.agent), Plain(text.required), Plain(text.command))
    is CatalogText.AgentVersionTimeout -> EngineTextTemplate(R.string.engine_text_agent_version_timeout, Plain(text.agent), Duration(text.timeout))
    is CatalogText.AgentConversationUnknown -> EngineTextTemplate(R.string.engine_text_agent_conversation_unknown, Plain(text.agent))
    is CatalogText.AgentServerDisconnected -> EngineTextTemplate(R.string.engine_text_agent_server_disconnected, Plain(text.agent))
    is CatalogText.AgentServerExited -> EngineTextTemplate(R.string.engine_text_agent_server_exited, Plain(text.agent), Number(text.exitCode))
    is CatalogText.AgentTerminalUnavailable -> EngineTextTemplate(R.string.engine_text_agent_terminal_unavailable, Plain(text.agent))
    is CatalogText.AgentTerminalUntrusted -> EngineTextTemplate(R.string.engine_text_agent_terminal_untrusted, Plain(text.agent))
    is CatalogText.AgentStartFailed -> EngineTextTemplate(R.string.engine_text_agent_start_failed, Plain(text.agent), Plain(text.error))
    is CatalogText.AgentStartTimeout -> EngineTextTemplate(R.string.engine_text_agent_start_timeout, Plain(text.agent), Duration(text.timeout), Plain(text.error))
    is CatalogText.AlertsUnavailable -> EngineTextTemplate(R.string.engine_text_alerts_unavailable)
    is CatalogText.AgentSettingsEffortNotOffered -> EngineTextTemplate(R.string.engine_text_agent_settings_effort_not_offered, Plain(text.agent), Plain(text.effort))
    is CatalogText.ChatCommandUnsupported -> EngineTextTemplate(R.string.engine_text_chat_command_unsupported, Plain(text.agent), Plain(text.command))
    is CatalogText.ChatVoiceEndedByAgent -> EngineTextTemplate(R.string.engine_text_chat_voice_ended_by_agent, Plain(text.reason))
    is CatalogText.EngineNameInvalid -> EngineTextTemplate(R.string.engine_text_engine_name_invalid, Number(text.max))
    is CatalogText.SessionInputInUse -> EngineTextTemplate(R.string.engine_text_session_input_in_use)
    is CatalogText.SessionModeBusy -> EngineTextTemplate(R.string.engine_text_session_mode_busy)
    is CatalogText.SessionModeKoe -> EngineTextTemplate(R.string.engine_text_session_mode_koe)
    is CatalogText.SessionModeNotOffered -> EngineTextTemplate(R.string.engine_text_session_mode_not_offered, Plain(text.agent))
    is CatalogText.SessionModeUnsupported -> EngineTextTemplate(R.string.engine_text_session_mode_unsupported, Plain(text.agent))
    is CatalogText.SubscriptionUsageWarning -> EngineTextTemplate(R.string.engine_text_subscription_usage_warning, Plain(text.agent), Nested(text.window), Number(text.percent), Time(text.resetsAt))
    is CatalogText.SubscriptionUsageWarningNear -> EngineTextTemplate(R.string.engine_text_subscription_usage_warning_near, Plain(text.agent), Nested(text.window), Time(text.resetsAt))
    is CatalogText.TerminalChatOnly -> EngineTextTemplate(R.string.engine_text_terminal_chat_only, Plain(text.agent))
    is CatalogText.UsageWindowDuration -> EngineTextTemplate(R.string.engine_text_usage_window_duration, Duration(text.duration))
    is CatalogText.UsageWindowFiveHour -> EngineTextTemplate(R.string.engine_text_usage_window_five_hour)
    is CatalogText.UsageWindowOther -> EngineTextTemplate(R.string.engine_text_usage_window_other)
    is CatalogText.UsageWindowMonthly -> EngineTextTemplate(R.string.engine_text_usage_window_monthly)
    is CatalogText.UsageWindowWeekly -> EngineTextTemplate(R.string.engine_text_usage_window_weekly)
    is CatalogText.UsageWindowWeeklyModel -> EngineTextTemplate(R.string.engine_text_usage_window_weekly_model, Plain(text.model))
    is CatalogText.CodexModelUnreachable -> EngineTextTemplate(R.string.engine_text_codex_model_unreachable, Plain(text.error))
    is CatalogText.CodexSpendLimitApiKey -> EngineTextTemplate(R.string.engine_text_codex_spend_limit_api_key)
    is CatalogText.CodexSpendLimitProject -> EngineTextTemplate(R.string.engine_text_codex_spend_limit_project)
    is CatalogText.CodexSpendLimitOrganization -> EngineTextTemplate(R.string.engine_text_codex_spend_limit_organization)
    is CatalogText.CodexUsagePolicy -> EngineTextTemplate(R.string.engine_text_codex_usage_policy)
    is CatalogText.CodexInferenceHookDenied -> EngineTextTemplate(R.string.engine_text_codex_inference_hook_denied)
    is CatalogText.DeviceNotFound -> EngineTextTemplate(R.string.engine_text_device_not_found, Plain(text.device))
    is CatalogText.DeviceUnpaired -> EngineTextTemplate(R.string.engine_text_device_unpaired)
    is CatalogText.PairingUnavailable -> EngineTextTemplate(R.string.engine_text_pairing_unavailable)
    is CatalogText.PermissionEdit -> EngineTextTemplate(R.string.engine_text_permission_edit, Plain(text.file))
    is CatalogText.PermissionEditFile -> EngineTextTemplate(R.string.engine_text_permission_edit_file)
    is CatalogText.PermissionMessage -> EngineTextTemplate(R.string.engine_text_permission_message, Plain(text.message))
    is CatalogText.PermissionRequired -> EngineTextTemplate(R.string.engine_text_permission_required, Plain(text.tool))
    is CatalogText.PermissionRun -> EngineTextTemplate(R.string.engine_text_permission_run, Plain(text.command))
    is CatalogText.PermissionRunBash -> EngineTextTemplate(R.string.engine_text_permission_run_bash)
    is CatalogText.PermissionWrite -> EngineTextTemplate(R.string.engine_text_permission_write, Plain(text.file))
    is CatalogText.PermissionWriteFile -> EngineTextTemplate(R.string.engine_text_permission_write_file)
    is CatalogText.PlanAgentFailure -> EngineTextTemplate(R.string.engine_text_plan_agent_failure, Plain(text.failure))
    is CatalogText.PlanStopQuestion -> EngineTextTemplate(R.string.engine_text_plan_stop_question, Plain(text.question))
    is CatalogText.PlanStopCannot -> EngineTextTemplate(R.string.engine_text_plan_stop_cannot, Plain(text.reason))
    is CatalogText.PlanStopContractWritten ->
        EngineTextTemplate(R.string.engine_text_plan_stop_contract_written, Number(text.number), Plain(text.title), Number(text.criteria))
    is CatalogText.PlanStopContractChanged ->
        EngineTextTemplate(R.string.engine_text_plan_stop_contract_changed, Number(text.criteria))
    is CatalogText.PlanStopCheckpoint -> EngineTextTemplate(R.string.engine_text_plan_stop_checkpoint)
    is CatalogText.PlanStopCutOff -> EngineTextTemplate(R.string.engine_text_plan_stop_cut_off, Nested(text.reason))
    is CatalogText.PlanStopCutOffSilent -> EngineTextTemplate(R.string.engine_text_plan_stop_cut_off_silent)
    is CatalogText.PlanStepAgentNotClosed -> EngineTextTemplate(R.string.engine_text_plan_step_agent_not_closed)
    is CatalogText.PlanStepAgentLaunchFailed ->
        EngineTextTemplate(R.string.engine_text_plan_step_agent_launch_failed, Plain(text.error))
    is CatalogText.PlanStopAgentCannotRun ->
        EngineTextTemplate(R.string.engine_text_plan_stop_agent_cannot_run, Plain(text.error))
    is CatalogText.PlanStopCopyNotMade ->
        EngineTextTemplate(R.string.engine_text_plan_stop_copy_not_made, Plain(text.error))
    is CatalogText.PlanStopGitFailed ->
        EngineTextTemplate(R.string.engine_text_plan_stop_git_failed, Plain(text.path), Plain(text.error))
    is CatalogText.PlanStopMergeUnresolved ->
        EngineTextTemplate(R.string.engine_text_plan_stop_merge_unresolved, Plain(text.path), Plain(text.files))
    is CatalogText.PlanStopMergeUnresolvedMore ->
        EngineTextTemplate(R.string.engine_text_plan_stop_merge_unresolved_more, Plain(text.path), Plain(text.files), Number(text.more))
    is CatalogText.PlanStopMergeConflict ->
        EngineTextTemplate(R.string.engine_text_plan_stop_merge_conflict, Plain(text.branch), Plain(text.path), Plain(text.files))
    is CatalogText.PlanStopMergeConflictMore ->
        EngineTextTemplate(R.string.engine_text_plan_stop_merge_conflict_more, Plain(text.branch), Plain(text.path), Plain(text.files), Number(text.more))
    is CatalogText.PlanStopLeftoversNotSetAside ->
        EngineTextTemplate(R.string.engine_text_plan_stop_leftovers_not_set_aside, Plain(text.path), Plain(text.error))
    is CatalogText.PlanStopLeftoversOffBranch ->
        EngineTextTemplate(R.string.engine_text_plan_stop_leftovers_off_branch, Nested(text.place))
    is CatalogText.PlanStopRoundsSpent ->
        EngineTextTemplate(R.string.engine_text_plan_stop_rounds_spent, Number(text.blocking), Number(text.rounds))
    is CatalogText.PlanStopRoundsNoRoom ->
        EngineTextTemplate(R.string.engine_text_plan_stop_rounds_no_room, Number(text.blocking), Number(text.limit))
    is CatalogText.PlanStopOthersFiles ->
        EngineTextTemplate(R.string.engine_text_plan_stop_others_files, Number(text.files), NestedList(text.owners))
    is CatalogText.PlanStopFilesOfStep ->
        EngineTextTemplate(R.string.engine_text_plan_stop_files_of_step, Number(text.count), Number(text.number), Plain(text.title), Plain(text.files))
    is CatalogText.PlanStopFilesOfStepMore ->
        EngineTextTemplate(
            R.string.engine_text_plan_stop_files_of_step_more,
            Number(text.count), Number(text.number), Plain(text.title), Plain(text.files), Number(text.more),
        )
    is CatalogText.PlanStopGrowth ->
        EngineTextTemplate(R.string.engine_text_plan_stop_growth, Number(text.asked), Number(text.added), Number(text.limit))
    is CatalogText.PlanCopyOnOtherBranch ->
        EngineTextTemplate(R.string.engine_text_plan_copy_on_other_branch, Plain(text.path), Plain(text.branch), Plain(text.other))
    is CatalogText.PlanCopyDetached ->
        EngineTextTemplate(R.string.engine_text_plan_copy_detached, Plain(text.path), Plain(text.branch), Plain(text.commit))
    is CatalogText.PlanStepCorrectionTitle ->
        EngineTextTemplate(R.string.engine_text_plan_step_correction_title, Number(text.review))
    is CatalogText.PlanStepCorrectionReviewTitle ->
        EngineTextTemplate(R.string.engine_text_plan_step_correction_review_title, Number(text.review))
    is CatalogText.PlanStepRef ->
        EngineTextTemplate(R.string.engine_text_plan_step_ref, Number(text.number), Plain(text.title))
    is CatalogText.PlanListMore -> EngineTextTemplate(R.string.engine_text_plan_list_more, Number(text.more))
    is CatalogText.PlanErrorPlanNotFound -> EngineTextTemplate(R.string.engine_text_plan_error_plan_not_found)
    is CatalogText.PlanErrorPlanNotLaunched -> EngineTextTemplate(R.string.engine_text_plan_error_plan_not_launched)
    is CatalogText.PlanErrorNoSteps -> EngineTextTemplate(R.string.engine_text_plan_error_no_steps)
    is CatalogText.PlanErrorStepNotFound -> EngineTextTemplate(R.string.engine_text_plan_error_step_not_found)
    is CatalogText.PlanErrorStepNotStopped ->
        EngineTextTemplate(R.string.engine_text_plan_error_step_not_stopped, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorAnswerTooLong ->
        EngineTextTemplate(R.string.engine_text_plan_error_answer_too_long, Number(text.limit))
    is CatalogText.PlanErrorAnswerChangedContract ->
        EngineTextTemplate(R.string.engine_text_plan_error_answer_changed_contract, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorAnswerHoldsSteps ->
        EngineTextTemplate(R.string.engine_text_plan_error_answer_holds_steps, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorAnswerQuestionNeedsText ->
        EngineTextTemplate(R.string.engine_text_plan_error_answer_question_needs_text, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorStepAlreadyDone ->
        EngineTextTemplate(R.string.engine_text_plan_error_step_already_done, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorStepAlreadySkipped ->
        EngineTextTemplate(R.string.engine_text_plan_error_step_already_skipped, Number(text.number), Plain(text.title))
    is CatalogText.PlanErrorSkipContractStep ->
        EngineTextTemplate(R.string.engine_text_plan_error_skip_contract_step, Number(text.number), Plain(text.title), Number(text.holderNumber), Plain(text.holderTitle))
    is CatalogText.PlanErrorNotCompleted -> EngineTextTemplate(R.string.engine_text_plan_error_not_completed)
    is CatalogText.PlanErrorUnreviewed ->
        EngineTextTemplate(R.string.engine_text_plan_error_unreviewed, NestedList(text.steps))
    is CatalogText.PlanErrorIntegrateWrongBranch ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_wrong_branch, Plain(text.repo), Plain(text.current), Plain(text.base))
    is CatalogText.PlanErrorIntegrateUncommitted ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_uncommitted, Plain(text.repo), Plain(text.files))
    is CatalogText.PlanErrorIntegrateUncommittedMore ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_uncommitted_more, Plain(text.repo), Plain(text.files), Number(text.more))
    is CatalogText.PlanErrorIntegrateIgnored ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_ignored, Plain(text.repo), Plain(text.files))
    is CatalogText.PlanErrorIntegrateIgnoredMore ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_ignored_more, Plain(text.repo), Plain(text.files), Number(text.more))
    is CatalogText.PlanErrorIntegrateConflict ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_conflict, Plain(text.files), Plain(text.base), Plain(text.branch), Plain(text.worktree))
    is CatalogText.PlanErrorIntegrateConflictMore ->
        EngineTextTemplate(
            R.string.engine_text_plan_error_integrate_conflict_more,
            Plain(text.files), Plain(text.base), Plain(text.branch), Plain(text.worktree), Number(text.more),
        )
    is CatalogText.PlanErrorIntegrating -> EngineTextTemplate(R.string.engine_text_plan_error_integrating)
    is CatalogText.PlanErrorRepoUnreadable ->
        EngineTextTemplate(R.string.engine_text_plan_error_repo_unreadable, Plain(text.repo))
    is CatalogText.PlanErrorIntegrateNoBranch ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_no_branch, Plain(text.repo))
    is CatalogText.PlanErrorIntegrateWorktreeUncommitted ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_worktree_uncommitted, Plain(text.worktree))
    is CatalogText.PlanErrorIntegrateNotUndone ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_not_undone, Plain(text.error), Plain(text.left))
    is CatalogText.PlanErrorIntegrateFailed ->
        EngineTextTemplate(R.string.engine_text_plan_error_integrate_failed, Plain(text.error))
    is CatalogText.ProcessErrorCommandRequired -> EngineTextTemplate(R.string.engine_text_process_error_command_required)
    is CatalogText.ProcessErrorFolderMissing -> EngineTextTemplate(R.string.engine_text_process_error_folder_missing, Plain(text.folder))
    is CatalogText.ProcessErrorIdTaken -> EngineTextTemplate(R.string.engine_text_process_error_id_taken)
    is CatalogText.ProcessErrorLaunch -> EngineTextTemplate(R.string.engine_text_process_error_launch, Plain(text.command))
    is CatalogText.ProcessErrorNameRequired -> EngineTextTemplate(R.string.engine_text_process_error_name_required)
    is CatalogText.ProcessErrorNameTaken -> EngineTextTemplate(R.string.engine_text_process_error_name_taken, Plain(text.name))
    is CatalogText.ProcessErrorNoRoot -> EngineTextTemplate(R.string.engine_text_process_error_no_root)
    is CatalogText.ProcessErrorNotFound -> EngineTextTemplate(R.string.engine_text_process_error_not_found)
    is CatalogText.ProcessErrorSlotBusy -> EngineTextTemplate(R.string.engine_text_process_error_slot_busy, Plain(text.name))
    is CatalogText.ProjectBadPath -> EngineTextTemplate(R.string.engine_text_project_bad_path, Plain(text.path), Plain(text.error))
    is CatalogText.ProjectNotFound -> EngineTextTemplate(R.string.engine_text_project_not_found, Plain(text.project))
    is CatalogText.ProjectBusy -> EngineTextTemplate(R.string.engine_text_project_busy, Plain(text.project), Plain(text.session))
    is CatalogText.ProjectMainNotItsSession -> EngineTextTemplate(R.string.engine_text_project_main_not_its_session, Plain(text.session), Plain(text.project))
    is CatalogText.ProjectOrderMismatch -> EngineTextTemplate(R.string.engine_text_project_order_mismatch, Number(text.count))
    is CatalogText.ProjectNameNotAllowed -> EngineTextTemplate(R.string.engine_text_project_name_not_allowed)
    is CatalogText.ProjectModelWithoutAgent -> EngineTextTemplate(R.string.engine_text_project_model_without_agent)
    is CatalogText.FileChanged -> EngineTextTemplate(R.string.engine_text_file_changed)
    is CatalogText.FolderNotFound -> EngineTextTemplate(R.string.engine_text_folder_not_found, Plain(text.path))
    is CatalogText.FolderNotAFolder -> EngineTextTemplate(R.string.engine_text_folder_not_a_folder, Plain(text.path))
    is CatalogText.FolderNoPermission -> EngineTextTemplate(R.string.engine_text_folder_no_permission, Plain(text.path))
    is CatalogText.ProviderUnavailable -> EngineTextTemplate(R.string.engine_text_provider_unavailable, Plain(text.agent))
    is CatalogText.PushBadEnvironment -> EngineTextTemplate(R.string.engine_text_push_bad_environment, Plain(text.environment))
    is CatalogText.PushNoEnvironment -> EngineTextTemplate(R.string.engine_text_push_no_environment)
    is CatalogText.PushProviderUnavailable -> EngineTextTemplate(R.string.engine_text_push_provider_unavailable, Plain(text.provider))
    is CatalogText.PushRelayBadToken -> EngineTextTemplate(R.string.engine_text_push_relay_bad_token)
    is CatalogText.PushRelayBadKeys -> EngineTextTemplate(R.string.engine_text_push_relay_bad_keys)
    is CatalogText.PushRelayBadPermit -> EngineTextTemplate(R.string.engine_text_push_relay_bad_permit)
    is CatalogText.PushRelaySaveFailed -> EngineTextTemplate(R.string.engine_text_push_relay_save_failed)
    is CatalogText.PushTitle -> EngineTextTemplate(R.string.engine_text_push_title, Plain(text.title))
    is CatalogText.SessionActionFailed -> EngineTextTemplate(R.string.engine_text_session_action_failed, Plain(text.error))
    is CatalogText.SessionEmptyPrompt -> EngineTextTemplate(R.string.engine_text_session_empty_prompt)
    is CatalogText.SessionImageChannelUnsupported ->
        EngineTextTemplate(R.string.engine_text_session_image_channel_unsupported)
    is CatalogText.SessionImageRefused -> EngineTextTemplate(R.string.engine_text_session_image_refused)
    is CatalogText.SessionImageNotSaved -> EngineTextTemplate(R.string.engine_text_session_image_not_saved)
    is CatalogText.SessionStartFailed -> EngineTextTemplate(R.string.engine_text_session_start_failed, Plain(text.error))
    is CatalogText.TerminalImageNotSaved -> EngineTextTemplate(R.string.engine_text_terminal_image_not_saved)
    is CatalogText.TerminalImageRefused -> EngineTextTemplate(R.string.engine_text_terminal_image_refused)
    is CatalogText.TerminalInputFull -> EngineTextTemplate(R.string.engine_text_terminal_input_full)
    is CatalogText.TerminalNotSubscribed -> EngineTextTemplate(R.string.engine_text_terminal_not_subscribed, Plain(text.slot))
    is CatalogText.TerminalUnknownSlot -> EngineTextTemplate(R.string.engine_text_terminal_unknown_slot, Plain(text.slot))
    is CatalogText.AlertsTestPush -> EngineTextTemplate(R.string.engine_text_alerts_test_push, Plain(text.engine))
    is CatalogText.UpdateAvailableNotice -> EngineTextTemplate(R.string.engine_text_update_available_notice, Plain(text.version))
    is CatalogText.UpdateStatusUnavailable -> EngineTextTemplate(R.string.engine_text_update_status_unavailable)
}
