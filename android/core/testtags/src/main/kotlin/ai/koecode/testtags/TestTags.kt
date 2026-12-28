// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testtags

// The app's test tags: the instrumented tests (app/src/androidTest) and the minified build's smoke test
// (testing/minified-smoke, which cannot see the app's classes) find the screens' parts by them. MainActivity
// turns `testTagsAsResourceId` on, so they are resource ids too. Keys that come from the app's types (a
// session's `SessionRef.key`, an enum's name) are taken as text here; the app adds overloads with its types.

/** Test tags of the settings. */
object SettingsTestTags {
    const val ADD_HOST = "settings_add_host"
    const val HOST = "settings_host"
    const val HIDDEN_HOST = "settings_hidden_host"
    const val LICENSES = "settings_licenses"
    const val PRIVACY_POLICY = "settings_privacy_policy"
    const val AGENTS = "settings_agents"
    const val MCP = "settings_mcp"
    const val NOTIFICATIONS = "settings_notifications"
    const val ABOUT = "settings_about"
    const val GUIDE = "settings_guide"
    const val WHATS_NEW = "settings_whats_new"
    const val ACCOUNT = "settings_account"
    const val CONNECTION = "settings_connection"
    const val CONVERSATION = "settings_conversation"
    const val GENERAL = "settings_general"
    const val START_ON_USE = "settings_start_on_use"
}

/** Test tags of Settings › Account. */
object AccountTestTags {
    const val SCREEN = "account"
    const val ADDRESS = "account_address"
    const val SEND_CODE = "account_send_code"
    const val CODE = "account_code"
    const val STATE = "account_state"
    const val SIGN_OUT = "account_sign_out"
    const val FAILURE = "account_failure"
    const val HIDDEN_ENGINES = "account_hidden_engines"
}

/** Test tags of Settings › Help and About › User Guide. */
object GuideTestTags {
    const val SCREEN = "guide"
    const val PAGE = "guide_page"
    const val WHATS_NEW = "guide_whats_new"

    fun page(id: String) = "guide_page_$id"

    fun section(id: String) = "guide_section_$id"
}

/** Test tags of What's new (after an update, or from Settings). */
object WhatsNewTestTags {
    const val SCREEN = "whats_new"
    const val CONTINUE = "whats_new_continue"

    fun version(version: String) = "whats_new_version_$version"

    fun notes(version: String) = "whats_new_notes_$version"
}

/** Test tags of Settings › Notificaciones. */
object NotificationSettingsTestTags {
    const val SCREEN = "notification_settings"
    const val PERMISSION = "notification_settings_permission"
    const val PERMISSION_BUTTON = "notification_settings_permission_button"
    const val NEEDS_YOU = "notification_settings_needs_you"
    const val PLAN = "notification_settings_plan"
    const val KOE = "notification_settings_koe"
    const val TURN = "notification_settings_turn"
    const val SWITCHES_LOCKED = "notification_settings_switches_locked"
    const val TEST = "notification_settings_test"
    fun sound(key: String) = "notification_settings_sound_$key"
}

/** Test tags of Settings › Acerca de. */
object AboutTestTags {
    const val SCREEN = "about"
    const val VERSION = "about_version"
}

/** Koe's agent under Defaults. */
object KoeSettingsTestTags {
    const val AGENT = "koe_settings_agent"
    const val AGENT_CONFIRM = "koe_settings_agent_confirm"

    /** The row of agent [id] in the agent picker. */
    fun agent(id: String) = "koe_settings_agent_$id"
}

/** Test tags of «What Koe did». */
object KoeLogTestTags {
    const val LIST = "koe_log_list"
    const val RETRY = "koe_log_retry"

    /** The item [id]. */
    fun item(id: String) = "koe_log_item_$id"

    /** «Go to session» of the item [id]. */
    fun goToSession(id: String) = "koe_log_go_$id"

    /** «Show the change» of the context change [id]. */
    fun contextToggle(id: String) = "koe_log_context_toggle_$id"

    /** The lines of the context change [id], once shown. */
    fun context(id: String) = "koe_log_context_$id"
}

/** Test tags of Settings › Agentes. */
object AgentsTestTags {
    const val ENGINE = "agents_engine"
    const val RECHECK = "agents_recheck"
    const val ADD = "agents_add"
    const val ADD_NAME = "agents_add_name"
    const val ADD_COMMAND = "agents_add_command"
    const val ADD_CONFIRM = "agents_add_confirm"
    const val MODE = "agents_mode"
    const val MODEL = "agents_model"
    const val NEW_SESSION = "agents_new_session"
    const val PLANS = "agents_plans"
    const val EFFORT = "agents_effort"
    const val REMOVE = "agents_remove"
    const val SESSION_AGENT = "agents_session_agent"
    const val PLAN_AGENT = "agents_plan_agent"
    const val CO_AUTHORSHIP = "agents_co_authorship"

    /** The row of agent [id] in the list of the others. */
    fun agent(id: String) = "agents_agent_$id"
}

/** Test tags of the pairing screen (the instrumented test pairs by link). */
object PairingTestTags {
    const val PAIRED = "pairing_paired"
    const val FAILED = "pairing_failed"
    const val PIN_FIELD = "pairing_pin"
    const val HOST_FIELD = "pairing_host"
    const val SCAN = "pairing_scan"
    const val CONFIRM_LINK = "pairing_confirm_link"
    const val NEEDS_PRO = "pairing_needs_pro"
}

/** Test tags of the task board. */
object TasksTestTags {
    const val BOARD = "tasks_board"
    const val NEW_TASK = "tasks_new"
    const val SHOW_MORE = "tasks_show_more"
    /** A column of the board, by its `TaskColumn` name. */
    fun column(name: String) = "tasks_column_$name"
    fun area(name: String) = "tasks_area_$name"
    fun card(id: String) = "tasks_card_$id"
    fun menu(id: String) = "tasks_menu_$id"
    /** «Mover a» a column, by its `TaskColumn` name. */
    fun moveTo(columnName: String) = "tasks_move_$columnName"
}

/** Test tags of the chat (the instrumented tests find its parts by them). */
object ChatTestTags {
    const val PAGER = "chat_pager"

    /** A page's conversation: its messages, or what it shows while it has none. */
    const val CONVERSATION = "chat_conversation"
    const val INPUT = "chat_input"
    const val SEND = "chat_send"
    /** The chat bar's ■, which stops the turn. */
    const val STOP = "chat_stop"
    /** The field's offline glyph, shown while the engine is away. */
    const val OFFLINE = "chat_offline"
    /** The top bar's «⋯» menu, which holds the entries below. */
    const val MORE = "chat_more"

    /** The «⋯» menu's entry between the chat and the agent's terminal. */
    const val TERMINAL_TOGGLE = "chat_terminal_toggle"

    /** In place of the chat and the terminal, while the engine decides which one a session just opened shows. */
    const val DECIDING = "chat_deciding"

    /** «Chat only», in the terminal entry's place of a session whose agent has no terminal. */
    const val CHAT_ONLY = "chat_only"

    /** An entry of the «⋯» menu, by its `ProjectPlace` name in lower case. */
    fun place(name: String) = "chat_place_$name"

    /** The mark under a prompt, by its message id: its description says its delivery. */
    fun delivery(messageId: String) = "chat_delivery_$messageId"

    const val PERMISSION_CARD = "chat_permission"

    const val ALLOW = "chat_allow"
    const val QUESTION_CARD = "chat_question"

    /** The question card's mark «Koe lo está mirando», while the engine routes the question to Koe. */
    const val QUESTION_WITH_KOE = "chat_question_with_koe"

    /** Koe's note on a question (`koe_note`), on its card. */
    const val QUESTION_KOE_NOTE = "chat_question_koe_note"

    /** A page of the pager: one session's chat, by the session's `SessionRef.key`. */
    fun page(key: String) = "chat_page_$key"

    /** A page of the pager showing its agent's terminal, by the session's `SessionRef.key`. */
    fun terminal(key: String) = "chat_terminal_$key"

    /** An entry of the chat, by its id. */
    fun entry(id: String) = "chat_entry_$id"

    /** The unfolded detail of a tool's entry. */
    fun toolDetail(id: String) = "chat_tool_detail_$id"

    /** The «approved automatically» mark of a tool call (`ChatTool.approval`). */
    fun toolApproval(id: String) = "chat_tool_approval_$id"

    /** The note under a tool call the agent's automatic mode blocked, with its reason. */
    fun toolBlocked(id: String) = "chat_tool_blocked_$id"

    /** A subagent's report, folded until it is tapped (`peer_kind` `subagent`). */
    fun subagentReport(id: String) = "chat_subagent_report_$id"

    /** The agent the chat's header names (any but Claude Code). */
    const val AGENT = "chat_agent"

    /** The fox in the header of Koe's session. */
    const val KOE_FOX = "chat_koe_fox"

    /** The 🦊 next to the name in the header of a session Koe looks after (`koe_footprint` `koe`). */
    const val KOE_FOOTPRINT = "chat_koe_footprint"

    /** The 🦊 of a message Koe sent to the session (`peer` `koe`). */
    const val PEER_KOE = "chat_peer_koe"

    /** Retry of a prompt that was not sent. */
    fun retry(id: String) = "chat_retry_$id"

    /** A button of the permission card in the work thread, by its option's id (the first allow is [ALLOW]). */
    fun permissionOption(id: String) = "chat_permission_option_$id"

    /** A file link in a step, diff header or list of reads. */
    fun openInFiles(path: String) = "chat_open_in_files_$path"

    /** A turn's line at its end: its times and steps, or «Trabajando». */
    fun turnLine(id: String) = "chat_turn_line_$id"

    /** The plan bar above the chat bar. */
    const val PLAN_BAR = "chat_plan_bar"

    /** An option of the question card. */
    fun option(index: Int) = "chat_option_$index"

    /** The question card's «Cancel»: it declines the question. */
    const val QUESTION_CANCEL = "chat_question_cancel"

    /** The «plan ready» card of an agent's session in plan mode. */
    const val PLAN_CARD = "chat_plan"

    /** Its «Approve the plan and continue». */
    const val PLAN_APPROVE = "chat_plan_approve"

    /** The user's order Koe relayed, drawn in the chat as an order (KoeWire `peer` of kind `order`). */
    fun order(id: String) = "chat_order_$id"

    /** The line of the messages waiting for the session, above the chat bar; a tap opens [QUEUE_SHEET]. */
    const val QUEUE_LINE = "chat_queue_line"

    /** The sheet listing the waiting messages in delivery order. */
    const val QUEUE_SHEET = "chat_queue_sheet"

    /** The usage indicators above the chat bar (the subscription and the context); a tap opens [USAGE_DETAIL]. */
    const val USAGE = "chat_usage"

    /** The usage sheet: every agent's subscription windows and the session's context and tokens. */
    const val USAGE_DETAIL = "chat_usage_detail"

    /** The session's agent's subscription indicator ([USAGE]): its icon, «36% 6d 7h». */
    const val SUBSCRIPTION = "chat_subscription"

    /** The session's context indicator ([USAGE]): its bar and «42%». */
    const val CONTEXT = "chat_context"

    /** The warning under the status line when a window of the agent's subscription is near or at its limit. */
    const val SUBSCRIPTION_WARNING = "chat_subscription_warning"

    /** The session's own entries of the «⋯» menu: «Clear context» and «Close session». */
    const val CLEAR = "chat_clear"
    const val CLOSE = "chat_close"

    /** «Llévala tú, Koe» and «La llevo yo» of the «⋯» menu. */
    const val GIVE_TO_KOE = "chat_give_to_koe"
    const val TAKE_FROM_KOE = "chat_take_from_koe"
}

/** Test tags of a host's detail. */
object EngineDetailTestTags {
    const val OVERVIEW = "host_overview"
    const val UNPAIR = "host_unpair"
    const val NEEDS_PRO = "host_needs_pro"
    const val SIGN_IN = "host_sign_in"
}

/** Test tags of the licenses. */
object LicensesTestTags {
    const val LIST = "licenses_list"
    const val SOURCE_CODE = "licenses_source_code"
    const val KOECODE_LICENSE = "licenses_koecode_license"
    const val TEXT = "license_text"

    /** A third-party component's row, by its id in the catalog. */
    fun component(id: String) = "license_$id"
}

/** Test tags of the in-app browser. */
object WebViewTestTags {
    const val PAGE = "web_page"
    const val HOST = "web_host"
    const val LOAD_ERROR = "web_load_error"
    const val CLOSE = "web_close"
}

/** Test tags of a process's screen. */
object ProcessTestTags {
    const val START = "process_start"
}

/** Test tags of the process list and its editor. */
object ProcessesTestTags {
    const val LIST = "processes_list"
    const val ADD = "processes_add"
    const val EDITOR = "process_editor"
    const val EDITOR_NAME = "process_editor_name"
    const val EDITOR_COMMAND = "process_editor_command"
    const val EDITOR_SAVE = "process_editor_save"
    const val CONFIRM_DELETE = "process_confirm_delete"
    const val MENU_STOP = "process_menu_stop"
    const val MENU_DELETE = "process_menu_delete"

    /** The tags of a process's row and its menu, by its id. */
    fun row(id: String) = "process_row_$id"
    fun menu(id: String) = "process_menu_$id"
}

/** Test tags of the terminal view and its key row. */
object TerminalTestTags {
    const val VIEW = "terminal_view"
    const val KEY_ESC = "terminal_key_esc"
    const val KEY_CTRL = "terminal_key_ctrl"
}

/** Test tags of a remote terminal (the process's and the agent's: one component). */
object RemoteTerminalTestTags {
    const val LOADING = "terminal_loading"
    const val PASTING = "terminal_pasting"

    /** «Abierta en ‹dispositivo›» in place of a terminal open on another device, and its «Abrir aquí». */
    const val OPEN_ELSEWHERE = "terminal_open_elsewhere"
    const val OPEN_HERE = "terminal_open_here"
}

/** Test tags of the two panes of a wide window: the list's, the right one's and its empty state. */
object PaneTestTags {
    const val LIST = "pane_list"
    /** The sections of Settings, in the list's place. */
    const val SETTINGS = "pane_settings"
    const val DETAIL = "pane_detail"
    const val EMPTY = "pane_empty"
}

/** Test tags of the session list (the instrumented tests find rows, sections and actions by them). */
object SessionsTestTags {
    const val EMPTY = "sessions_empty"
    const val PAIR = "sessions_pair"
    const val LIST = "sessions_list"
    /** «Lo que te espera»: its list, and its count on the view selector. */
    const val WAITING = "sessions_waiting"
    const val WAITING_COUNT = "sessions_waiting_count"

    /** In place of the list, until an engine answers: connecting, or why it cannot. */
    const val CONNECTING = "sessions_connecting"

    /** A project's plan card, by the plan's number. */
    fun plan(number: Long) = "sessions_plan_$number"

    /** The card above the list filtered to an engine that is not connected: its name, its state, why and what to do. */
    fun engine(engineId: String) = "engine_$engineId"

    /** The card's «Engine details». */
    const val ENGINE_DETAILS = "sessions_engine_details"

    /** The card's connection state line (connectionStateText). */
    const val ENGINE_STATE = "sessions_engine_state"

    /** The list's box that refreshes when pulled down. */
    const val REFRESH = "sessions_refresh"

    /** Inside a project, the processes icon of the top bar and its badge (the number running). */
    const val PROJECT_PROCESSES = "sessions_project_processes"
    const val PROJECT_PROCESSES_BADGE = "sessions_project_processes_badge"

    /** The full screen shown when no paired engine is connected. */
    const val OFFLINE = "sessions_offline"

    /** A session's row in its engine's section, by its `SessionRef.key` (`<engine>/<session>`). */
    const val SESSION_PREFIX = "session_"

    fun session(key: String) = SESSION_PREFIX + key

    /** An item of «Lo que te espera», by its engine and its alert's id. */
    fun waiting(engineId: String, alertId: String) = "waiting_${engineId}_$alertId"

    /** The «⋯» of Koe's band, and «What Koe did» in its menu. */
    const val KOE_MENU = "sessions_koe_menu"
    const val KOE_LOG = "sessions_koe_log"
    const val KOE_PAUSE = "sessions_koe_pause"
    const val KOE_PAUSED = "sessions_koe_paused"


    /** An item's detail: its sheet, an option by index, the free answer, «Send», «Done»/«Mark as seen». */
    const val DECISION_DETAIL = "sessions_decision_detail"

    fun decisionOption(index: Int) = "sessions_decision_option_$index"

    const val DECISION_TEXT = "sessions_decision_text"
    const val DECISION_SEND = "sessions_decision_send"
    const val DECISION_DONE = "sessions_decision_done"

    /** A session's card, with its menu (opened by a long press). */
    fun actions(key: String) = "session_actions_$key"

    /** An item of a session's menu, by its `SessionAction` name in lower case. */
    fun action(name: String) = "session_action_$name"

    /** A view of the list, by its `SessionListFilter` name in lower case (`projects`, `active`, `inbox`). */
    fun filter(name: String) = "sessions_filter_$name"

    /** A project's card on the first level, by its id. */
    fun project(projectId: String) = "sessions_project_$projectId"

    /** The back button of an open project: to the first level. */
    const val PROJECT_BACK = "sessions_project_back"

    /** The engine strip above the general lists, its «All» chip and an engine's chip. */
    const val ENGINE_STRIP = "sessions_engine_strip"
    const val ENGINE_ALL = "sessions_engine_all"

    fun engineChip(engineId: String) = "sessions_engine_chip_$engineId"

    /** The engine's name on a row, while the list mixes engines. */
    const val ENGINE_LABEL = "sessions_engine_label"

    /** Koe's band of an engine, at the foot of the list. */
    fun koeBand(engineId: String) = "sessions_koe_band_$engineId"

    /**
     * «Nueva sesión»: its Create button, the agent field ([AGENT]), an agent of its menu by its catalogue id, and its
     * notes.
     */
    const val CREATE = "sessions_create"

    /** «+» of the list's bar, which opens «Nueva sesión». */
    const val NEW_SESSION = "sessions_new_session"

    /** The dot of an engine in «Nueva sesión»'s «Motor», by its id. */
    fun createEngine(engineId: String) = "sessions_create_engine_$engineId"

    /** «Nueva sesión» on an engine not connected: its explanation, its note and its action (Retry or Pair again). */
    const val CREATE_OFFLINE = "sessions_create_offline"
    const val CREATE_OFFLINE_NOTE = "sessions_create_offline_note"
    const val CREATE_OFFLINE_ACTION = "sessions_create_offline_action"

    const val AGENT = "sessions_agent"

    fun agent(agentId: String) = "sessions_agent_$agentId"

    const val AGENTS_LOADING = "sessions_agents_loading"
    const val AGENT_BLOCKED = "sessions_agent_blocked"
    const val MORE_AGENTS = "sessions_more_agents"
    const val FOLDER = "sessions_folder"
    const val FOLDER_PLACE = "sessions_folder_place"
    const val NEW_PROJECT = "sessions_new_project"
    const val PROJECT_NAME = "sessions_project_name"
    const val PROJECT_FOLDER = "sessions_project_folder"
    const val PROJECT_PROBLEM = "sessions_project_problem"
    const val CREATE_PROJECT = "sessions_create_project"

    fun folderSuggestion(projectId: String) = "sessions_folder_suggestion_$projectId"

    /** The agent a session's row names (any but Claude Code). */
    fun agentLabel(sessionId: String) = "sessions_agent_label_$sessionId"

    /** The count of the messages waiting for a session, on its row. */
    fun queued(sessionId: String) = "sessions_queued_$sessionId"

    /** The block of a session's row, with its reason. */
    fun blocked(sessionId: String) = "sessions_blocked_$sessionId"

    /** The 🦊 of a session's row that Koe looks after (`koe_footprint` `koe`). */
    fun koeFootprint(sessionId: String) = "sessions_koe_footprint_$sessionId"
}

/** Test tags of the chat bar's voice parts (the instrumented tests find them by these). */
object VoiceBarTestTags {
    /** The wave: the bar's main button while the field is empty (or alone on the terminal), which turns voice on. */
    const val WAVE = "voice_wave"
    /** Voice mode's «Finalizar». */
    const val FINISH = "voice_finish"
    /** Voice's error note above the bar. */
    const val ERROR = "voice_error"
}

/** Test tags of the voice test. */
object VoiceTestTestTags {
    const val SKIP = "voice_test_skip"
}

/** Test tags of the knowledge base. */
/** Test tags of the header shared by the project's own screens (Plan, the knowledge base). */
object ProjectHeaderTestTags {
    const val TITLE = "project_header_title"
    const val HELP = "project_header_help"
}

object PlanTestTags {
    const val VIEW = "plan_view"
    const val STATUS = "plan_status"
    const val PROGRESS = "plan_progress"
    const val START = "plan_start"
    const val PAUSE = "plan_pause"
    const val RESUME = "plan_resume"
    const val ABORT = "plan_abort"
    const val CONFIRM_ABORT = "plan_confirm_abort"
    const val MENU = "plan_menu"
    const val ARCHIVE = "plan_archive"
    const val DELETE = "plan_delete"
    const val CONFIRM_DELETE = "plan_confirm_delete"
    const val TITLE = "plan_title"
    const val GOAL = "plan_goal"
    const val GOAL_MORE = "plan_goal_more"
    const val TO_INTEGRATE = "plan_to_integrate"
    const val MORE_DATA = "plan_more_data"
    const val PICKER = "plan_picker"
    const val INTEGRATE = "plan_integrate"
    const val UNFOLD_ALL = "plan_unfold_all"
    const val NO_STEPS = "plan_no_steps"

    /** A step's own screen. */
    const val STEP = "plan_step"
    const val STEP_MENU = "plan_step_menu"
    const val STEP_STOP = "plan_step_stop"
    const val STEP_SEQUEL = "plan_step_sequel"
    const val STEP_SPEND = "plan_step_spend"
    const val STEP_WRITE = "plan_step_write"
    const val STEP_CANCEL = "plan_step_cancel"
    const val STEP_ANSWER = "plan_step_answer"
    const val STEP_AS_IS = "plan_step_as_is"
    const val STEP_SEND = "plan_step_send"
    const val STEP_SKIP = "plan_step_skip"
    const val CONFIRM_SKIP = "plan_confirm_skip"
    const val GONE = "plan_gone"

    /** A step of the plan, by its number. */
    fun planStep(number: Long) = "plan_step_$number"

    /** A tab of a step's screen, by its `StepTab` name. */
    fun stepTab(name: String) = "plan_step_tab_${name.lowercase()}"

    /** A stopped step's card at the top of the plan, by its number. */
    fun stoppedStep(number: Long) = "plan_stopped_step_$number"

    /** A plan in the plan picker, by its number. */
    fun pickerPlan(number: Long) = "plan_picker_plan_$number"
}

object KnowledgeTestTags {
    const val SEARCH = "knowledge_search"
    const val CLEAR = "knowledge_search_clear"
    const val MARK_REVIEWED = "knowledge_mark_reviewed"
    const val BANNER = "knowledge_unreviewed_banner"
    const val SKILL = "knowledge_skill_name"
    const val NEW = "knowledge_new"
    const val NEW_PROCEDURE = "knowledge_new_procedure"
    const val NEW_NOTE = "knowledge_new_note"
    const val EDIT = "knowledge_edit"
    const val MORE = "knowledge_more"
    const val SET_KIND = "knowledge_set_kind"
    const val DELETE = "knowledge_delete"
    const val DELETE_CONFIRM = "knowledge_delete_confirm"

    /** A tab, by its `KnowledgeTab` name in lower case. */
    fun tab(name: String) = "knowledge_tab_$name"

    /** An entry's row, by its title. */
    fun row(title: String) = "knowledge_row_$title"
}

/** Test tags of the knowledge entry editor. */
object KnowledgeEditorTestTags {
    const val KIND_PROCEDURE = "knowledge_editor_kind_procedure"
    const val KIND_NOTE = "knowledge_editor_kind_note"
    const val TITLE = "knowledge_editor_title"
    const val DESCRIPTION = "knowledge_editor_description"
    const val TAGS = "knowledge_editor_tags"
    const val SLUG = "knowledge_editor_slug"
    const val BODY = "knowledge_editor_body"
    const val SAVE = "knowledge_editor_save"
    const val CANCEL = "knowledge_editor_cancel"
    const val ERROR = "knowledge_editor_error"
}

/** Test tags of the «Descartar cambios / Seguir editando» dialog of an editor. */
object EditorTestTags {
    const val DISCARD = "editor_discard"
    const val KEEP_EDITING = "editor_keep_editing"
}

/** Test tags of the project's files. */
object FilesTestTags {
    const val LIST = "files_list"
    const val TEXT = "files_text"
    const val IMAGE = "files_image"
    const val IMAGE_INFO = "files_image_info"
    const val PLACEHOLDER = "files_placeholder"
    const val COPY_PATH = "files_copy_path"
    const val EDIT = "files_edit"
    const val EDITOR = "files_editor"
    const val SAVE = "files_save"
    const val CANCEL = "files_cancel"
    const val ERROR = "files_error"
    const val OVERWRITE = "files_overwrite"
    const val OVERWRITE_KEEP_EDITING = "files_overwrite_keep_editing"

    /** A file shown from a copy on the device: its download, its progress and its buttons. */
    const val DOWNLOAD = "files_download"
    const val DOWNLOAD_PROGRESS = "files_download_progress"
    const val DOWNLOAD_CANCEL = "files_download_cancel"
    const val DOWNLOAD_RETRY = "files_download_retry"
    const val DOWNLOAD_ERROR = "files_download_error"
    const val OPEN_WITH = "files_open_with"

    /** A file the viewer chose to show inside but cannot (a protected or damaged PDF…): its message. */
    const val CANNOT_SHOW = "files_cannot_show"

    /** The PDF viewer, and each of its pages (from 0). */
    const val PDF = "files_pdf"

    fun pdfPage(index: Int) = "files_pdf_page_$index"

    /** The video and audio players; their play/pause button, position bar and times («0:12» and «1:30»). */
    const val VIDEO = "files_video"
    const val AUDIO = "files_audio"
    const val MEDIA_PLAY = "files_media_play"
    const val MEDIA_POSITION = "files_media_position"
    const val MEDIA_ELAPSED = "files_media_elapsed"
    const val MEDIA_DURATION = "files_media_duration"

    /** A folder's entry, by its name. */
    fun row(name: String) = "files_row_$name"
}

/** Test tags of the repository screen. */
object GitTestTags {
    const val LIST = "git_list"
    const val MESSAGE = "git_commit_message"
    const val COMMIT = "git_commit"
    const val DIFF = "git_diff"
    const val CONFIRM = "git_confirm"
    const val CLEAN = "git_clean"

    /** The folder filter: its chip, the chip menu's two entries, and the staged-outside warning. */
    const val SCOPE = "git_scope"
    const val SCOPE_FOLDER = "git_scope_folder"
    const val SCOPE_ALL = "git_scope_all"
    const val STAGED_OUTSIDE = "git_staged_outside"

    /** The tags of a file's row and its buttons, by `GitFile.key` (`staged:<path>`, `changes:<path>`). */
    fun row(key: String) = "git_row_$key"
    fun stage(key: String) = "git_stage_$key"
    fun discard(key: String) = "git_discard_$key"
}

object OnboardingTestTags {
    const val WELCOME = "onboarding_welcome"
    const val ALERTS = "onboarding_alerts"
    const val ALERTS_NEXT = "onboarding_alerts_next"
    const val START = "onboarding_start"
    const val FINAL = "onboarding_final"
    const val FINAL_ENGINE = "onboarding_final_engine"
    const val FINAL_VOICE = "onboarding_final_voice"
    const val FINISH = "onboarding_finish"
}

/** Empty session list and Koe opening error. */
object HomeTestTags {
    const val SCREEN = "home"
    const val ASK_KOE_FAILED = "home_ask_koe_failed"
}
