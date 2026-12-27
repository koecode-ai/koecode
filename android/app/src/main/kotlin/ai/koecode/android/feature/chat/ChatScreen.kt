// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.chat

import ai.koecode.android.R
import ai.koecode.android.common.key
import ai.koecode.android.feature.BackTopBar
import ai.koecode.android.feature.common.PlaceOpening
import ai.koecode.android.feature.common.ProjectPlace
import ai.koecode.android.feature.common.hidesKeyboard
import ai.koecode.android.feature.common.rememberHideKeyboard
import ai.koecode.android.feature.common.rememberProblemSnackbar
import ai.koecode.android.feature.common.rememberSessionUriHandler
import ai.koecode.android.feature.common.sessionStatusText
import ai.koecode.android.feature.sessions.KoeFootprintMark
import ai.koecode.android.feature.sessions.SessionAction
import ai.koecode.android.feature.terminal.EmulatorScreen
import ai.koecode.android.feature.terminal.TerminalBackground
import ai.koecode.android.feature.voice.VoiceViewModel
import ai.koecode.android.navigation.FilesRoute
import ai.koecode.android.notifications.VisibleSession
import ai.koecode.state.PermissionDecision
import ai.koecode.state.SessionPhase
import ai.koecode.state.SessionRef
import ai.koecode.state.chat.ChatThreadBlock
import ai.koecode.testtags.ChatTestTags
import ai.koecode.ui.EmptyState
import ai.koecode.ui.KoeFox
import ai.koecode.ui.LoadingState
import ai.koecode.ui.MenuButton
import ai.koecode.ui.scaffoldContent
import ai.koecode.ui.theme.KcScaffold
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.foundation.text.input.TextFieldState
import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.compose.LifecycleStartEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.withResumed
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch

/** [ref]'s page of the pager: its chat. */
fun ChatTestTags.page(ref: SessionRef) = page(ref.key)

/** [ref]'s page of the pager showing its agent's terminal. */
fun ChatTestTags.terminal(ref: SessionRef) = terminal(ref.key)

/** The «⋯» menu's entry of [place]. */
fun ChatTestTags.place(place: ProjectPlace) = this.place(place.name.lowercase())

/**
 * The chat: the open sessions of every engine side by side in a [HorizontalPager] (the iPhone's
 * pattern), starting on the one entered from the list. Each page is a session's conversation, its
 * permission or question card, and the chat bar; or, chosen in the top bar's «⋯» menu, its agent's
 * terminal ([AgentTerminal], from [terminals]; no entry without them). When the session on screen is
 * closed, back to the list once the chat is the screen on top ([onBack] then leaves the chat itself, never a
 * screen opened over it); when a terminal ends, back to its chat with a notice.
 */
@Composable
fun ChatScreen(
    viewModel: ChatViewModel,
    onBack: () -> Unit,
    onRetryEngine: (String) -> Unit = {},
    onRepair: (String) -> Unit = {},
    onEngineDetails: (String) -> Unit = {},
    visibleSession: VisibleSession? = null,
    /** Opens a project screen of the session on screen (its top bar's entries). */
    onPlace: (PlaceOpening) -> Unit = {},
    /** Voice mode, in each page's chat bar; none without it (the bar only sends). */
    voice: VoiceViewModel? = null,
    /** The agents' terminals; null: the chat offers none. */
    terminals: AgentTerminals<EmulatorScreen>? = null,
    /** Opens a file of a session in its Files viewer: the work thread's «Abrir en Archivos» ([ThreadFileOpener]). */
    onOpenFile: (FilesRoute) -> Unit = {},
) {
    val model by viewModel.model.collectAsStateWithLifecycle()

    // The session on screen, while the chat is started: it is never notified.
    if (visibleSession != null) {
        val current = model.current
        LifecycleStartEffect(visibleSession, current) {
            visibleSession.show(current)
            onStopOrDispose { visibleSession.hide(current) }
        }
    }
    val snackbar = rememberProblemSnackbar(viewModel)
    val resources = LocalResources.current
    val scope = rememberCoroutineScope()
    val hideKeyboard = rememberHideKeyboard()

    // A state, so a chat closed under another screen (Git, a process, the web page, or while Back's animation peeks
    // at it) leaves when it is on top again (resumed), and not before: the screen over it stays.
    val closed by viewModel.closed.collectAsStateWithLifecycle()
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(closed, lifecycle) { if (closed) lifecycle.withResumed(onBack) }

    val pages = model.refs
    val current = model.currentPage
    if (current != null && current.online && current.dormant) {
        LaunchedEffect(current.ref, lifecycle) {
            lifecycle.withResumed { viewModel.wakeVisible(current.ref) }
        }
    }

    KcScaffold(
        topBar = {
            BackTopBar(
                onBack = onBack,
                actions = {
                    current?.let { page ->
                        MoreMenu(
                            page = page,
                            offersTerminal = terminals != null && page.hasTerminal,
                            onToggleTerminal = {
                                // As on the iPhone, the keyboard goes: the other side opens without it.
                                hideKeyboard()
                                viewModel.toggleTerminal(page.ref)
                            },
                            onPlace = onPlace,
                            onAction = viewModel::perform,
                        )
                    }
                },
            ) {
                if (current == null) {
                    Text(text = stringResource(R.string.session))
                } else {
                    val position = stringResource(R.string.chat_page_position, model.currentIndex + 1, pages.size)
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        SessionAvatar(current, onRetryEngine, onRepair, onEngineDetails)
                        Column(modifier = Modifier.semantics(mergeDescendants = true) { stateDescription = position }) {
                            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(text = current.name, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                                if (current.hasKoeFootprint) KoeFootprintMark(Modifier.testTag(ChatTestTags.KOE_FOOTPRINT), size = 18.dp)
                            }
                            Text(
                                text = stringResource(R.string.dot_joined, current.engineName, sessionStatusText(current.phase, current.block, current.background)),
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }
                }
            }
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        if (model.waiting) {
            EmptyState(
                title = stringResource(R.string.waiting_connection),
                message = stringResource(R.string.chat_waiting_message),
                modifier = Modifier.padding(padding),
                image = { KoeFox(size = 64.dp) },
                action = {
                    Text(
                        text = stringResource(R.string.dot_joined, model.current.engineId, model.current.sessionId),
                        style = MaterialTheme.typography.labelMedium,
                        color = MaterialTheme.colorScheme.outline,
                    )
                },
            )
        } else {
            // The bars' insets are in padding already: only the keyboard's remainder is added.
            ChatPager(
                model = model,
                viewModel = viewModel,
                voice = voice,
                terminals = terminals,
                onTerminalClosed = { ref ->
                    viewModel.terminalClosed(ref)
                    scope.launch { snackbar.showSnackbar(resources.getString(R.string.agent_terminal_closed)) }
                },
                onOpenFile = onOpenFile,
                modifier = Modifier.scaffoldContent(padding),
            )
        }
    }
}

@Composable
private fun ChatPager(
    model: ChatScreenModel,
    viewModel: ChatViewModel,
    voice: VoiceViewModel?,
    terminals: AgentTerminals<EmulatorScreen>?,
    onTerminalClosed: (SessionRef) -> Unit,
    onOpenFile: (FilesRoute) -> Unit,
    modifier: Modifier,
) {
    val pages = model.refs
    val pagerState = rememberPagerState(initialPage = model.currentIndex.coerceAtLeast(0)) { pages.size }

    // A swipe that settles on another session makes it the current one. Not restarted when the pages change:
    // it would read the old settled index against the new pages before the pager moves to its key (leaving an
    // answered session of «Te necesitan» skipped the next one).
    val currentPages by rememberUpdatedState(pages)
    LaunchedEffect(pagerState) {
        snapshotFlow { pagerState.settledPage }
            .distinctUntilChanged()
            .collect { index -> currentPages.getOrNull(index)?.let { viewModel.select(it) } }
    }
    // Sessions that come or go before it move the current one: the pager follows it.
    LaunchedEffect(model.currentIndex) {
        val index = model.currentIndex
        if (index >= 0 && index != pagerState.currentPage && !pagerState.isScrollInProgress) pagerState.scrollToPage(index)
    }
    // The page on screen and its neighbours come live (chat.watch); the list widens it again when it is back.
    val settled = pagerState.settledPage
    val visible = pages.filterIndexed { index, _ -> index in (settled - 1)..(settled + 1) }.toSet()
    LaunchedEffect(visible) { viewModel.watch(visible) }

    HorizontalPager(
        state = pagerState,
        key = { index -> pages.getOrNull(index)?.key ?: index },
        beyondViewportPageCount = 0,
        modifier = modifier.fillMaxSize().testTag(ChatTestTags.PAGER),
    ) { index ->
        val ref = pages.getOrNull(index) ?: return@HorizontalPager
        val page = model.pages.firstOrNull { it.ref == ref } ?: return@HorizontalPager
        // Out here: the draft outlives a turn to the terminal, which unmounts the chat.
        val editor = rememberDraftEditor(viewModel.pictures(page.ref))
        // A page that slid in already shows its chat, which is not taken away while its engine decides.
        val slidIn = remember(page.ref) { page.ref != model.current }
        when {
            terminals != null && page.deciding && !slidIn -> DecidingView(Modifier.testTag(ChatTestTags.DECIDING))
            terminals == null || !page.showsTerminal || page.deciding -> ChatPage(page, viewModel, voice, editor.text.toString(), onDraft = { editor.setTextAndPlaceCursorAtEnd(it) }, onOpenFile = onOpenFile)
            // Only the page on screen follows its terminal: a neighbour sliding in is its background until it
            // lands. By session, not index: sessions coming or going before it shift the indexes for a frame.
            page.ref != model.current -> Box(Modifier.fillMaxSize().background(TerminalBackground))
            else -> AgentTerminal(page, terminals, voice, onStop = { viewModel.cancel(page.ref) }, onClosed = { onTerminalClosed(page.ref) })
        }
    }
}

/** Neither view yet: the screen's background, and the loading indicator once the engine takes long enough to be noticed. */
@Composable
private fun DecidingView(modifier: Modifier) {
    var waits by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(DECIDING_INDICATOR_MS)
        waits = true
    }
    Box(modifier.fillMaxSize()) { if (waits) LoadingState(null) }
}

private const val DECIDING_INDICATOR_MS = 400L

/**
 * One session's chat: its entries (newest at the bottom) and, in voice mode, what the user is saying as their
 * provisional message; its prompt card; and the chat bar ([ChatBar]) with the session's draft. The cards tapped
 * with voice on answer through voice mode, so its machine moves on as when the answer is spoken.
 */
@Composable
private fun ChatPage(
    page: ChatPageModel,
    viewModel: ChatViewModel,
    voice: VoiceViewModel?,
    draft: String,
    onDraft: (String) -> Unit,
    onOpenFile: (FilesRoute) -> Unit,
) {
    val ref = page.ref
    val pictures = viewModel.pictures(ref)
    LaunchedEffect(pictures.dictation) {
        pictures.takeDictation()?.let { onDraft(listOf(draft, it).filter { part -> part.isNotBlank() }.joinToString(" ")) }
    }
    LaunchedEffect(page.entries, pictures.busy) { pictures.reconcile(page.entries, draft, onDraft) }
    val scope = rememberCoroutineScope()
    // A link in the chat: a `localhost` one opens in the session's preview.
    val uris = rememberSessionUriHandler(ref)
    val thread = ThreadList(page.blocks)
    val entries = thread.entries
    val spoken = voice?.spokenIn(ref)
    // The history control comes first. The trailing spacer is the bottom scroll target.
    val end = 1 + entries.size + (if (spoken != null) 1 else 0) + (if (page.processingLine) 1 else 0)
    val listState = rememberLazyListState(initialFirstVisibleItemIndex = end)
    val indexOf: (String) -> Int = { id -> entries.indexOfFirst { it.id == id }.let { if (it < 0) it else it + 1 } }

    // Something new at the bottom while the user left the bottom on screen: keep it there.
    val follower = rememberBottomFollower(listState)
    LaunchedEffect(spoken != null) {
        if (spoken != null) listState.apply(follower.on(ChatScrollRule.Event.Sent), indexOf)
    }
    // A permission that arrives while the chat is scrolled up is brought into view.
    val waiting = page.blocks.lastOrNull { it is ChatThreadBlock.Permission }?.id?.takeIf { page.permission != null }
    LaunchedEffect(waiting) {
        if (waiting != null) listState.apply(follower.on(ChatScrollRule.Event.PermissionArrived(waiting)), indexOf)
    }
    val actions = ThreadActions(
        online = page.online,
        usesACPToolTitles = page.usesACPToolTitles,
        loadWholeItem = { viewModel.loadWholeItem(ref, it) },
        onRetry = { viewModel.retry(ref, it) },
        openFile = { file -> ThreadFileOpener.route(ref, page.folder, file.path, file.line)?.let { route -> { onOpenFile(route) } } },
        permission = page.permission,
        onAnswer = { button ->
            page.permission?.let { card ->
                val taken = viewModel.answerPermission(ref, card.requestId, button.option)
                voice?.permissionTapped(ref, card.requestId, button.decision, taken)
            }
        },
    )

    PictureLayer(pictures, page.imageInput, Modifier.fillMaxSize().testTag(ChatTestTags.page(ref))) { anchor ->
        // The conversation, also while empty or loading: a tap or a drag down into the bar hides the keyboard.
        Box(modifier = Modifier.weight(1f).fillMaxWidth().hidesKeyboard(rememberHideKeyboard()).testTag(ChatTestTags.CONVERSATION)) {
            when {
                !page.loaded && page.entries.isEmpty() -> if (page.online) {
                    LoadingState(stringResource(R.string.loading_conversation))
                } else {
                    EmptyState(message = stringResource(R.string.chat_waiting_message))
                }
                page.loaded && page.entries.isEmpty() && !page.processing && spoken == null -> EmptyState(message = stringResource(R.string.chat_empty))
                else -> ChatHistoryColumn(
                    listState, follower, Modifier.fillMaxSize(), entries, page.loaded, page.hasMoreBefore,
                    loadOlder = { viewModel.loadOlder(ref) },
                    row = { block ->
                        CompositionLocalProvider(LocalUriHandler provides uris, LocalPictures provides pictures, LocalChatOnline provides page.online) {
                            ThreadBlockItem(block, thread.footerFor(block), actions, Modifier.padding(top = 12.dp))
                        }
                    },
                ) {
                    if (page.processingLine) {
                        item(key = "processing") {
                            Box(Modifier.padding(top = 12.dp)) {
                                ProcessingItem(
                                    compacting = page.phase == SessionPhase.Compacting,
                                    background = page.background,
                                )
                            }
                        }
                    }
                    if (spoken != null && voice != null) {
                        item(key = "spoken") { SpokenMessage(spoken, voice.level, floating = false, modifier = Modifier.animateItem().padding(top = 12.dp)) }
                    }
                }
            }
        }
        if (page.usage != null || page.subscription != null) {
            UsageIndicators(page.usage, page.subscription, page.subscriptions, onOpenDetail = { viewModel.openedUsage(ref) })
        }
        page.signIn?.let { SignInPrompt(it, page.engineName) { viewModel.retryStart(ref) } }
        page.plan?.let { card -> PlanReadyCard(card, onApprove = { viewModel.approvePlan(ref) }) }
        // The agent's plan while the user's turn works, also while a permission waits; the permission itself is a card
        // in the thread.
        page.planBar?.let { PlanBar(it) }
        page.question?.let { card ->
            QuestionPromptCard(
                card,
                hostName = page.engineName,
                onChoose = { option ->
                    val taken = viewModel.answerQuestion(ref, card.requestId, card.questionIndex, option)
                    voice?.questionTapped(ref, card.requestId, card.questionIndex, taken)
                },
                onCancel = {
                    val taken = viewModel.cancelQuestion(ref, card.requestId)
                    voice?.permissionTapped(ref, card.requestId, PermissionDecision.Deny, taken)
                },
            )
        }
        page.queue?.let { SessionQueueLine(it) }
        ChatBar(
            ref = ref,
            voice = voice,
            canCancel = page.canCancel,
            onStop = { viewModel.cancel(ref) },
            field = ChatBarField(
                text = draft,
                onText = onDraft,
                pictures = pictures,
                pictureAnchor = anchor,
                acceptsImages = page.imageInput == true,
                imageSendEnabled = !pictures.busy && (pictures.draft.isEmpty() || page.imageInput == true),
                online = page.notice == ai.koecode.connection.engine.ConnectionNotice.Connected,
                onSend = {
                    scope.launch {
                        val sent = if (pictures.draft.isEmpty() && !pictures.retrying(draft.trim())) viewModel.send(ref, draft) else pictures.send(draft.trim()) != null
                        if (sent) {
                            pictures.editor.removeSentPrefix(draft)
                            listState.apply(follower.on(ChatScrollRule.Event.Sent), indexOf)
                        }
                    }
                },
            ),
        )
    }
}

/**
 * The top bar's «⋯» menu, its only button so the session's name keeps the room: first the chat ⇄ terminal entry
 * ([offersTerminal]; «Chat only», which does nothing, in its place for a session whose agent has no terminal of its
 * own), then the project's screens of [page] (the tasks first) and the session's own actions.
 */
@Composable
private fun MoreMenu(
    page: ChatPageModel,
    offersTerminal: Boolean,
    onToggleTerminal: () -> Unit,
    onPlace: (PlaceOpening) -> Unit,
    onAction: (SessionRef, SessionAction) -> Unit,
) {
    val terminalEntry = page.chatOnly || offersTerminal
    if (!terminalEntry && page.places.isEmpty() && page.sessionActions.isEmpty()) return
    MenuButton(rememberVectorPainter(Icons.Filled.MoreVert), stringResource(R.string.project_more), Modifier.testTag(ChatTestTags.MORE)) {
        if (page.chatOnly) {
            item(stringResource(R.string.chat_only), Modifier.testTag(ChatTestTags.CHAT_ONLY), enabled = false) {}
        } else if (offersTerminal) {
            item(
                stringResource(if (page.showsTerminal) R.string.show_chat else R.string.agent_terminal),
                Modifier.testTag(ChatTestTags.TERMINAL_TOGGLE),
                enabled = page.online || page.showsTerminal,
                onClick = onToggleTerminal,
            )
        }
        if (terminalEntry && page.places.isNotEmpty()) divider()
        page.places.forEach { place ->
            item(stringResource(place.title), Modifier.testTag(ChatTestTags.place(place))) { onPlace(PlaceOpening(place, page.ref, page.projectId)) }
        }
        if ((terminalEntry || page.places.isNotEmpty()) && page.sessionActions.isNotEmpty()) divider()
        page.sessionActions.forEach { action ->
            when (action) {
                SessionAction.Clear -> item(stringResource(R.string.clear_context), Modifier.testTag(ChatTestTags.CLEAR)) { onAction(page.ref, action) }
                SessionAction.Close -> item(stringResource(R.string.close_session), Modifier.testTag(ChatTestTags.CLOSE)) { onAction(page.ref, action) }
                SessionAction.GiveToKoe ->
                    item(stringResource(R.string.koe_footprint_give), Modifier.testTag(ChatTestTags.GIVE_TO_KOE)) { onAction(page.ref, action) }
                SessionAction.TakeFromKoe ->
                    item(stringResource(R.string.koe_footprint_take), Modifier.testTag(ChatTestTags.TAKE_FROM_KOE)) { onAction(page.ref, action) }
                else -> Unit
            }
        }
    }
}

/** A chronological list keeps the first visible item's top on remeasurement and history loads. */
@Composable
internal fun ChatColumn(
    state: LazyListState,
    follower: BottomFollower,
    modifier: Modifier,
    content: LazyListScope.() -> Unit,
) {
    CompositionLocalProvider(LocalChatDisclosure provides { follower.on(ChatScrollRule.Event.Disclosure); Unit }) {
        LazyColumn(
            state = state,
            contentPadding = PaddingValues(
                start = 12.dp, end = 12.dp,
                top = 8.dp + with(LocalDensity.current) { follower.leadingSpace.toDp() },
            ),
            verticalArrangement = Arrangement.Bottom,
            modifier = modifier,
        ) {
            content()
            item(key = "end") { Spacer(Modifier.height(8.dp)) }
        }
    }
}

@Composable
internal fun ChatHistoryColumn(
    listState: LazyListState,
    follower: BottomFollower,
    modifier: Modifier,
    entries: List<ChatThreadBlock>,
    loaded: Boolean,
    hasMoreBefore: Boolean,
    loadOlder: () -> Unit,
    row: @Composable (ChatThreadBlock) -> Unit,
    tail: LazyListScope.() -> Unit = {},
) {
    // The permanent history control cannot anchor a prepend: its key stays at index zero.
    // Use the last layout's message offset for the upcoming measure. Elsewhere Compose
    // already keeps the first visible message by key.
    SideEffect {
        val visible = listState.layoutInfo.visibleItemsInfo
        if (visible.firstOrNull()?.key == "start") {
            val message = visible.getOrNull(1) ?: return@SideEffect
            val index = entries.indexOfFirst { it.id == message.key }
            if (index > 0) listState.requestScrollToItem(index + 1, -message.offset)
        }
    }

    // One request on entering the history area, even across index 1 -> 0 or a page update.
    val request by rememberUpdatedState(loadOlder)
    LaunchedEffect(listState, hasMoreBefore) {
        if (hasMoreBefore) {
            snapshotFlow { listState.layoutInfo.visibleItemsInfo.firstOrNull()?.index in 0..1 }
                .collect { nearStart -> if (nearStart) request() }
        }
    }
    ChatColumn(listState, follower, modifier) {
        item(key = "start") {
            if (hasMoreBefore) {
                TextButton(
                    onClick = loadOlder,
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(text = stringResource(R.string.chat_load_older)) }
            } else if (loaded) {
                Text(
                    text = stringResource(R.string.chat_no_older),
                    style = MaterialTheme.typography.labelSmall,
                    color = MaterialTheme.colorScheme.outline,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp),
                )
            }
        }
        items(entries, key = { it.id }, contentType = { it::class }) { block ->
            row(block)
        }
        tail()
    }
}


// Keep the application editor across navigation. Only its text belongs in
// saved instance state: picker and IME grants can die with the process.
@Composable
internal fun rememberDraftEditor(pictures: ChatPictures): TextFieldState {
    val editor = pictures.editor
    return rememberSaveable(editor, saver = Saver<TextFieldState, String>(
        save = { it.text.toString() },
        restore = { saved ->
            if (editor.text.isEmpty()) editor.setTextAndPlaceCursorAtEnd(saved)
            editor
        },
    )) { editor }
}

internal fun TextFieldState.removeSentPrefix(sent: String) {
    // Preserve new keystrokes and their cursor. If the original was edited
    // in place, the replacement is a new draft.
    if (sent.isNotEmpty() && text.startsWith(sent)) edit { replace(0, sent.length, "") }
}
