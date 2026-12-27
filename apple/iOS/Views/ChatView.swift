// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The agent's chat on the iPhone and the iPad, with the pending permission's card in its thread
// and the question and plan cards over its foot.

import SwiftUI
import UIKit

struct ChatView: View {
    /// The session of this view. Permissions and questions are answered for it, not for
    /// `appState.activeSessionId`.
    let sessionId: UUID
    /// This session's own store, read instead of `appState.sessions[...]` so that another
    /// session's event does not re-render this chat.
    let session: ObservedSession
    @Environment(iOSServices.self) private var services
    var host: HostConnection
    var actionDispatcher: ActionDispatcher
    var appState: AppState
    /// The iPhone's chat bar, at the chat's foot. Nil on the iPad, whose bar is the session's
    /// (at the foot of every tab).
    var bar: ChatBar?
    /// The on-screen keyboard is up: a tap on the conversation puts it down.
    var isKeyboardVisible = false
    /// Shows the agent's terminal in the chat's place.
    let onViewTerminal: () -> Void

    private var isLoadingHistory: Bool {
        session.messages.isEmpty && appState.historyLoadingSessionIds.contains(sessionId)
    }

    var body: some View {
        // Only with the keyboard up: otherwise the conversation takes no tap of its own.
        let hidesKeyboard: (() -> Void)? = isKeyboardVisible ? { Self.hideKeyboard() } : nil
        return SharedChatView(messages: session.messages, isThinking: session.isThinking, usesACPToolTitles: session.usesACPToolTitles,
                       isBackgroundTurn: session.isBackgroundTurn,
                       // Voice talks to the active session: what is said shows in its chat.
                       showsLiveTranscript: appState.showsLiveTranscript && appState.activeSessionId == sessionId,
                       sessionId: sessionId, projectFolder: session.fullPath,
                       pendingPermission: session.threadPendingPermission,
                       isStarting: session.isSessionStarting && !isLoadingHistory,
                       onViewTerminal: session.hasAgentTerminal ? onViewTerminal : nil,
                       onUnansweredTap: hidesKeyboard)
            .environment(\.imageSession, session)
            // A link to a page of the engine's computer opens in the app's preview.
            .environment(\.openURL, EngineLinkOpener.action(engine: host, sessionId: sessionId, appState: appState))
            .environment(\.chatUnfoldsMessages, Self.unfoldsMessages)
            .environment(\.answerPermission, AnswerPermissionAction(sessionId: sessionId) { [actionDispatcher] in
                actionDispatcher.dispatch($0)
            })
            .environment(\.retryMessage, RetryMessageAction { [actionDispatcher, sessionId] message in
                actionDispatcher.dispatch(.retryPrompt(sessionId: sessionId, messageId: message.id))
            })
            // Fresh scroll state per session
            .id(sessionId)
            .overlay {
                if isLoadingHistory {
                    VStack(spacing: 10) {
                        ProgressView()
                        Text(L10n.loadingConversation)
                            .font(.callout)
                            .foregroundStyle(.secondary)
                    }
                    .transition(.opacity)
                    // A tap on «loading» is a tap on the chat: it hides the keyboard.
                    .allowsHitTesting(false)
                }
            }
            .safeAreaInset(edge: .bottom, spacing: 0) {
                foot
            }
    }

    /// The iPad reserves this gap in place of its separate bar.
    private static let barSpacing: CGFloat = 8

    /// The bar, with the waiting messages' line on it and the cards standing right above both
    /// whatever their height: they move with the keyboard and do not push the conversation, and a
    /// question never hides what waits behind it.
    private var foot: some View {
        VStack(spacing: 0) {
            // The agent's plan while the turn works: a card over the iPhone's voice bar, a strip
            // over the iPad's.
            if let planBar = session.planBar {
                ThreadPlanBarView(bar: planBar, style: bar == nil ? .strip : .card)
            }
            queueLine
            footBar
        }
        .overlay(alignment: .top) {
            // A frame of no height at the bar's top edge, the cards growing up from it.
            prompts
                .fixedSize(horizontal: false, vertical: true)
                .padding(.bottom, bar == nil ? 0 : Self.barSpacing)
                .frame(height: 0, alignment: .bottom)
        }
    }

    /// The capture scene that shows a subagent's report open.
    private static var unfoldsMessages: Bool {
        #if DEBUG
        ScreenshotDemo.opensSubagentReport
        #else
        false
        #endif
    }

    private var queueLine: SessionQueueLineView {
        #if DEBUG
        if let entries = ScreenshotDemo.queueEntries {
            return SessionQueueLineView(sessionId: sessionId, queuedMessages: session.queuedMessages, engine: nil,
                                        previewEntries: entries, startsExpanded: ScreenshotDemo.opensQueue)
        }
        #endif
        return SessionQueueLineView(sessionId: sessionId, queuedMessages: session.queuedMessages,
                                    engine: { [client = host.client] in client })
    }

    @ViewBuilder
    private var footBar: some View {
        if let bar {
            bar
        } else {
            Color.clear.frame(height: Self.barSpacing)
        }
    }

    @ViewBuilder
    private var prompts: some View {
        ZStack(alignment: .bottom) {
            // AskUserQuestion shows here, over the input; a permission's card is in the thread.
            if session.needsAgentSignIn, let id = session.catalogAgentID {
                let owner = host.connectionForSession?(sessionId) ?? host
                AgentSignInCard(agentID: id, catalog: owner.agentCatalog.list,
                                computer: services.engineName(appState.sessionEngines[sessionId] ?? owner.engineId),
                                connected: owner.isConnected) {
                    _ = await owner.sessionFeed.startSession(sessionId)
                }
                .id(sessionId)
            } else if session.pendingPermissionTool != nil {
                if let requestId = session.pendingPermissionRequestId, let questionData = session.pendingAskUserQuestion {
                    SharedAskUserQuestionView(
                        questionData: questionData,
                        routing: session.pendingRequestRouting,
                        onSelectOption: { index in
                            actionDispatcher.dispatch(.answerAskUserQuestion(sessionId: sessionId, requestId: requestId,
                                                             questionIndex: questionData.currentIndex, optionIndex: index))
                        },
                        onCancel: {
                            actionDispatcher.dispatch(.cancelAskUserQuestion(sessionId: sessionId, requestId: requestId))
                        }
                    )
                    .transition(.move(edge: .bottom).combined(with: .opacity))
                    .animation(.easeInOut(duration: 0.25), value: session.pendingPermissionTool != nil)
                }
            }

            if session.offersPlanApproval {
                PlanApprovalCard {
                    await host.approvePlan(sessionId: sessionId)
                }
                // A fresh card per session, so one waiting for its answer does not show on another.
                .id(sessionId)
                .transition(.move(edge: .bottom).combined(with: .opacity))
            }
        }
        .animation(.easeInOut(duration: 0.25), value: session.offersPlanApproval)
    }

    private static func hideKeyboard() {
        UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
    }
}
