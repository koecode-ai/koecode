// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The one bar at the foot of a session on the Mac, the iPhone and the iPad: the text field with one button that starts voice or sends, and in
// voice mode the voice controls in the same frame.

import SwiftUI
import KoeWire
import UniformTypeIdentifiers
#if os(iOS)
import PhotosUI
#endif
#if os(macOS)
import AppKit
#else
import UIKit
#endif

/// What the bar does, given by the platform: the iPhone starts its Live Activity with voice
/// mode, the Mac routes a prompt to its session's engine.
struct ChatBarActions {
    /// Sends the text to the session (or queues it while the engine is away). False keeps it in
    /// the field: no session to take it.
    var send: (String) -> Bool
    /// Starts voice mode, or ends it.
    var toggleVoice: () -> Void
    /// The long press on the voice button: voice mode recording the take.
    #if os(iOS)
    var startVoiceRecording: () -> Void
    #endif
    /// The voice controls' actions: microphone, speaker, stop and skip.
    var dispatch: (AppAction) -> Void
}

struct ChatBar: View {
    enum Content {
        /// The field with its buttons: the Mac's and the iPad's bar on every tab but the agent's terminal, the
        /// iPhone's chat.
        case field
        /// The agent's terminal (and the iPhone's overlay), which has its own input: the stop during a turn and
        /// voice, no field.
        case voiceOnly
    }

    let content: Content
    #if os(macOS)
    var showsChat = false
    #endif
    let appState: AppState
    /// The session the bar talks to; nil with none.
    let session: ObservedSession?
    /// Each session's unsent text.
    let drafts: ChatDrafts<UUID>
    /// The session's engine is connected. Without it the field stays editable and a prompt waits
    /// in the outbox.
    let isConnected: Bool
    let actions: ChatBarActions
    /// The microphone's error, for the touch screens, which have no tooltip to explain it.
    var voiceError: String?
    /// The bar floats over the content (the iPhone's chat, terminal and preview): Liquid Glass, as
    /// iOS draws its bars. On the iPad's opaque foot it takes the field's surface, as on the Mac.
    var floats = true

    private var text: String { sessionId.map(drafts.draft(for:)) ?? "" }
    private var textBinding: Binding<String> {
        Binding(get: { text }, set: { value in
            if let sessionId { drafts.setDraft(value, for: sessionId) }
        })
    }
    /// The buttons capture this stable reference rather than the transient `actions`: a gesture
    /// in flight while the body runs again could reach a released closure
    /// (EXC_BAD_ACCESS in `_ButtonGesture.internalBody.getter`).
    @State private var stable = StableChatBarActions()
    #if os(macOS)
    @State private var fieldHeight: CGFloat = ChatBarTextView.minimumHeight
    #else
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize
    private var lineHeight: CGFloat { ChatBarTextView.lineHeight(for: dynamicTypeSize) }
    @Environment(LiveVideoSourceManager.self) private var liveVideoSourceManager
    #endif

    var body: some View {
        let _ = stable.update(actions)
        VStack(spacing: 0) {
            notes
            row
                .frame(maxWidth: .infinity)
                .padding(.horizontal, Metrics.sideInset)
                .padding(.vertical, verticalInset)
        }
        .animation(.easeInOut(duration: 0.2), value: isVoice)
        .animation(.easeInOut(duration: 0.2), value: canStop)
    }

    private var sessionId: UUID? { session?.id ?? appState.activeSessionId }

    static func showsVoiceControls(in state: AppState) -> Bool {
        state.isVoiceModeActive && !state.isVoiceInitializing
    }

    private var isVoice: Bool { Self.showsVoiceControls(in: appState) }

    private var canStop: Bool { session?.isStoppableTurn == true }

    /// The voice row: as high as «Finalizar» where it is higher than the field (the Mac's 34, the
    /// iPhone's 48), the field's height otherwise.
    private var voiceRowHeight: CGFloat { max(rowHeight, FinishStyle(floats: floats).height) }

    /// The field's height at one line. The bar that floats (the iPhone's) is taller: 48, with the voice
    /// button as high beside it.
    private var rowHeight: CGFloat {
        #if os(iOS)
        return max(floats ? Metrics.phoneRowHeight : Metrics.rowHeight, lineHeight)
        #else
        return Metrics.rowHeight
        #endif
    }

    private var voiceControlSize: CGFloat {
        #if os(iOS)
        if floats { return Metrics.phoneVoiceControlSize }
        #endif
        return Metrics.voiceControlSize
    }

    private var voiceGlyph: Font {
        #if os(iOS)
        if floats { return Metrics.phoneVoiceGlyph }
        #endif
        return Metrics.voiceGlyph
    }

    /// Above and below the row. Where the bar has a surface of its own (the Mac and the iPad) it keeps
    /// its height in voice mode: the taller «Finalizar» takes it from these insets. The iPhone's bar
    /// floats, so its voice row may grow.
    private var verticalInset: CGFloat {
        guard isVoice, hasSurface else { return Metrics.verticalInset }
        return max(0, Metrics.verticalInset - (voiceRowHeight - rowHeight) / 2)
    }

    /// The bar on a surface of its own: always on the Mac, on iOS where it does not float (the iPad).
    private var hasSurface: Bool {
        #if os(macOS)
        true
        #else
        !floats
        #endif
    }

    private var target: ChatImageDraft? {
        guard let session, session.imageInput else { return nil }
        return session.imageDraft
    }

    private var attachments: [ChatAttachment] {
        session?.imageDraft.images ?? []
    }

    private var sendableText: String? {
        guard content == .field else { return nil }
        return ChatComposerRules.sendableText(text) ?? (attachments.isEmpty ? nil : "")
    }

    private var sendBlocked: Bool {
        session?.imageDraft.busy == true ||
            (!attachments.isEmpty && session?.imageInput != true)
    }

    private func send() {
        guard let sessionId, !sendBlocked, let prompt = sendableText else { return }
        if attachments.isEmpty {
            if stable.send(prompt) { drafts.setDraft("", for: sessionId) }
        } else if let session {
            let original = text
            let voice = isVoice
            Task {
                if await session.imageDraft.submit(prompt, session: session, isVoice: voice, drafts: drafts, dictated: false, originalText: original),
                   appState.isVoiceSpeaking, appState.activeSessionId == session.id { stable.dispatch(.skipTTS) }
            }
        }
    }

    private func stop() {
        if let sessionId { stable.dispatch(.cancelExecution(sessionId: sessionId)) }
    }

    // MARK: - Lines above the bar

    /// Notes over the bar: the microphone, an annotation waiting to go. This is also where a line
    /// about the session's waiting messages goes, right above the bar. The engine being away shows
    /// in the field instead, so the bar keeps its height.
    @ViewBuilder
    private var notes: some View {
        VStack(spacing: 6) {
            if let failure = appState.voiceFailure {
                note(failure, systemImage: "exclamationmark.triangle", color: .red)
            } else {
                #if os(iOS)
                if isVoice, let voiceError {
                    note(voiceError, systemImage: "exclamationmark.triangle", color: .red)
                } else if isVoice, appState.isMicHearingSilence, !appState.isMicMuted {
                    // The red microphone without its slash: the cause is outside the app.
                    note(L10n.voiceHearingSilence, systemImage: "mic.badge.xmark", color: .red)
                }
                #endif
            }
        }
        .padding(.horizontal, Metrics.sideInset)
    }

    @ViewBuilder
    private func imageOverlay(inset: CGFloat) -> some View {
        if let session {
            let draft = session.imageDraft
            VStack(alignment: .leading, spacing: 6) {
                if draft.busy { ProgressView().controlSize(.small) }
                if !attachments.isEmpty && !session.imageInput {
                    Text(L10n.chatImageUnavailable).font(.caption).foregroundStyle(.secondary)
                }
                if let problem = draft.problem,
                   !(problem == L10n.chatImageUnavailable && !session.imageInput && !attachments.isEmpty) {
                    Button(problem) { draft.problem = nil }.font(.caption).foregroundStyle(.secondary)
                }
                if !attachments.isEmpty {
                    DraftPhotoStrip(draft: draft)
                }
            }
            .fixedSize(horizontal: false, vertical: true)
            .padding(.bottom, inset + 8)
            .frame(height: 0, alignment: .bottom)
        }
    }

    private func note(_ text: String, systemImage: String, color: Color) -> some View {
        Label(text, systemImage: systemImage)
            .font(.caption)
            .foregroundStyle(color)
            .multilineTextAlignment(.leading)
            #if os(iOS)
            .padding(.horizontal, 14)
            .padding(.vertical, 8)
            .glassEffect(.regular, in: .capsule)
            #endif
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.top, 6)
            .transition(.opacity)
    }

    // MARK: - The row

    /// One row the whole width. Out of voice: stop during a turn on the left, the field in
    /// the middle (on every tab of the Mac and the iPad but the agent's terminal; nothing over a terminal), the voice
    /// button on the right. In voice mode, the same on every tab: one group on the left with microphone, speaker, stop during a
    /// turn and skip while a reply is read; the field in the Mac chat; «Finalizar» whole on
    /// the right, its colour and meter saying what voice is doing.
    @ViewBuilder
    private var row: some View {
        if isVoice {
            HStack(spacing: Metrics.groupSpacing) {
                voiceGroup
                #if os(macOS)
                if showsChat { middle } else { Spacer(minLength: 0) }
                #else
                Spacer(minLength: 0)
                #endif
                finishButton
            }
            .frame(minHeight: voiceRowHeight)
        } else {
            HStack(alignment: .bottom, spacing: Metrics.groupSpacing) {
                if canStop {
                    stopButton
                        .disabled(!isConnected)
                        .frame(height: rowHeight)
                        .transition(.scale.combined(with: .opacity))
                }
                middle
                if sendsFromVoicePlace {
                    voicePlaceSendButton
                        .transition(.scale.combined(with: .opacity))
                } else {
                    voiceButton
                }
            }
            .animation(.easeInOut(duration: 0.15), value: sendsFromVoicePlace)
        }
    }

    /// Where send shows (`ChatComposerRules.sendPlacement`): on the iPhone and the iPad in the voice button's place
    /// once the field holds sendable text, as in WhatsApp, giving it back when the field empties; on the Mac inside
    /// the field.
    private var sendPlacement: ChatComposerRules.SendPlacement {
        #if os(iOS)
        ChatComposerRules.sendPlacement(hasSendableText: sendableText != nil, touchScreen: true)
        #else
        ChatComposerRules.sendPlacement(hasSendableText: sendableText != nil, touchScreen: false)
        #endif
    }

    private var sendsFromVoicePlace: Bool { sendPlacement == .voicePlace }

    private var sendsInsideField: Bool { sendPlacement == .insideField }

    // MARK: Left: voice's group

    /// Microphone, speaker, stop and skip, in one group and one style: glyphs alone on the Mac, glyphs in one pill of
    /// the field's surface on a touch screen (with the iPad's recording controls in recording mode).
    @ViewBuilder
    private var voiceGroup: some View {
        #if os(macOS)
        HStack(spacing: Metrics.voiceGroupSpacing) {
            voiceGroupButtons
        }
        #else
        HStack(spacing: Metrics.voiceGroupSpacing) {
            voiceGroupButtons
            if showsRecordingControls {
                recordingControls
            }
        }
        .padding(.horizontal, 6)
        .frame(height: voiceRowHeight)
        .modifier(BarSurface(shape: Capsule(), glass: floats))
        #endif
    }

    @ViewBuilder
    private var voiceGroupButtons: some View {
        micButton
        speakerButton
        if canStop {
            roundButton("stop.fill", help: L10n.stop, glyph: Metrics.groupGlyph, action: stop)
                .disabled(!isConnected)
                .transition(.scale.combined(with: .opacity))
        }
        if appState.isVoiceSpeaking {
            roundButton("forward.fill", help: L10n.skip, glyph: Metrics.skipGlyph) { stable.dispatch(.skipTTS) }
                .transition(.scale.combined(with: .opacity))
        }
    }

    // MARK: Middle: the field

    @ViewBuilder
    private var middle: some View {
        switch content {
        case .field: fieldBox
        case .voiceOnly: Spacer(minLength: 0).frame(height: rowHeight)
        }
    }

    /// The field, also in voice mode: typing never waits for voice to end. On the Mac send sits inside its trailing
    /// end once there is text, as in Messages; on the iPhone and the iPad it takes the voice button's place.
    private var fieldBox: some View {
        #if os(macOS)
        HStack(alignment: .bottom, spacing: 4) {
            if !isConnected {
                offlineGlyph
                    .frame(height: ChatBarTextView.minimumHeight)
            }
            ZStack(alignment: .topLeading) {
                ChatBarTextView(text: textBinding, height: $fieldHeight, onSubmit: send, imageDraft: target)
                    // A text view of its own per session: no undo or composition carried across.
                    .id(sessionId)
                    .frame(height: isVoice ? ChatBarTextView.minimumHeight : fieldHeight)
                if text.isEmpty {
                    Text(fieldHint)
                        .foregroundStyle(.tertiary)
                        .lineLimit(1)
                        .padding(.leading, ChatBarTextView.textInset.width)
                        .padding(.top, ChatBarTextView.textInset.height)
                        .allowsHitTesting(false)
                }
            }
            .overlay(alignment: .topLeading) {
                imageOverlay(inset: Metrics.buttonInset).padding(.leading, ChatBarTextView.textInset.width)
            }
            if sendsInsideField {
                sendButton
                    .transition(.scale.combined(with: .opacity))
            }
        }
        .padding(.leading, 10)
        .padding(.trailing, Metrics.buttonInset)
        // As high as the voice button beside it: 28 at one line.
        .padding(.vertical, Metrics.buttonInset)
        .modifier(BarSurface(shape: RoundedRectangle(cornerRadius: Metrics.rowHeight / 2), glass: false))
        .animation(.easeInOut(duration: 0.15), value: sendableText != nil)
        #else
        HStack(alignment: .bottom, spacing: 4) {
            HStack(alignment: .bottom, spacing: 8) {
                if !isConnected {
                    offlineGlyph
                        .frame(height: lineHeight)
                }
                if let target {
                    ChatPhotoMenu(draft: target).id(sessionId)
                        .frame(width: 22, height: lineHeight)
                }
                textField
                    .overlay(alignment: .topLeading) {
                        imageOverlay(inset: (rowHeight - lineHeight) / 2)
                    }
            }
            // Messages' inset: the text reaches as close to the end as it starts; one line of body
            // text centred in the row. Send is never inside it: it takes the voice button's place.
            .padding(.horizontal, 12)
            .padding(.vertical, (rowHeight - lineHeight) / 2)
        }
        .frame(minHeight: rowHeight)
        // A capsule at one line, a rounded rectangle as it grows.
        .modifier(BarSurface(shape: RoundedRectangle(cornerRadius: rowHeight / 2), glass: floats))
        #endif
    }

    /// The placeholder: what to do, or, with the engine away, that a prompt waits for it.
    private var fieldHint: String {
        isConnected ? L10n.chatMessageHint : L10n.chatBarOfflineHint
    }

    /// The engine is away: said in the field, the bar's one
    /// place for it, with the whole sentence as its tooltip.
    private var offlineGlyph: some View {
        Image(systemName: "bolt.horizontal.circle")
            .foregroundStyle(.secondary)
            .help(L10n.chatComposerOffline)
            .accessibilityLabel(L10n.chatComposerOffline)
    }

    #if os(iOS)
    /// The field's text and its placeholder. Its own text view (`ChatBarTextView`), as on the Mac: a hardware
    /// keyboard's Return sends and the keyboard stays in the field for the next message.
    private var textField: some View {
        ZStack(alignment: .topLeading) {
            ChatBarTextView(text: textBinding, accessibilityLabel: fieldHint, onSubmit: send,
                            lineHeight: lineHeight, imageDraft: target)
            if text.isEmpty {
                Text(fieldHint)
                    .foregroundStyle(Color(uiColor: .placeholderText))
                    .lineLimit(1)
                    .frame(minHeight: lineHeight)
                    .allowsHitTesting(false)
                    .accessibilityHidden(true)
            }
        }
        // The whole width the field has.
        .frame(maxWidth: .infinity, alignment: .leading)
    }
    #endif

    // MARK: Right: voice

    /// The voice button, or «Finalizar» with the meter in voice mode.
    @ViewBuilder
    private var voiceControl: some View {
        if isVoice {
            finishButton
        } else {
            voiceButton
        }
    }

    private var micButton: some View {
        // Red when the app does not hear the user; the shape says why: a slash for the user's
        // mute (a tap fixes it), a question mark for silence at the source (outside the app).
        let hearsSilence = appState.isMicHearingSilence && !appState.isMicMuted
        let isRed = appState.isMicMuted || hearsSilence
        let label = hearsSilence ? L10n.voiceHearingSilence
            : (appState.isMicMuted ? L10n.activateMicrophone : L10n.muteMicrophone)
        return roundButton(appState.isMicMuted ? "mic.slash.fill" : "mic.fill", help: label,
                           color: isRed ? .red : .primary) {
            stable.dispatch(.toggleMicrophone)
        }
        .overlay(alignment: .topTrailing) {
            if hearsSilence {
                Image(systemName: "questionmark.circle.fill")
                    .font(.system(size: Metrics.badgeSize, weight: .bold))
                    .foregroundStyle(.white, .red)
                    .allowsHitTesting(false)
            }
        }
    }

    private var speakerButton: some View {
        roundButton(appState.isSpeakerMuted ? "speaker.slash.fill" : "speaker.wave.2.fill",
                    help: appState.isSpeakerMuted ? L10n.speakerOff : L10n.speaker,
                    color: appState.isSpeakerMuted ? .red : .primary) {
            stable.dispatch(.toggleSpeaker)
        }
    }

    /// «Finalizar» with the level meter, in the voice state's color (green hearing, blue ready, orange
    /// busy, grey with the microphone muted): on the Mac and the iPad filled with the color, white meter
    /// and word, 34 high; on the iPhone, glass tinted with the color at 20 %, meter and word in the
    /// color, 48 high.
    private var finishButton: some View {
        let color = appState.buttonColor
        let canSpeak = session.map { appState.canSpeak(sessionReady: $0.isSessionReady, compacting: $0.isCompacting) }
            ?? appState.canSpeak
        let style = FinishStyle(floats: floats)
        return Button { stable.toggleVoice() } label: {
            HStack(spacing: style.spacing) {
                ChatBarVUMeter(isActive: canSpeak, compact: !style.tinted, color: style.tinted ? color : .white)
                Text(L10n.finish)
                    .font(.system(size: style.fontSize, weight: .semibold))
                    .lineLimit(1)
                    .fixedSize()
            }
            .foregroundStyle(style.tinted ? color : .white)
            .padding(.horizontal, style.padding)
            .frame(height: style.height)
            .modifier(FinishSurface(color: color, tinted: style.tinted))
            .touchArea(.vertical)
        }
        .buttonStyle(.plain)
        .touchAreaLayout(.vertical)
        .fixedSize()
        .help(L10n.finishVoiceMode)
        .accessibilityLabel(L10n.finishVoiceMode)
    }

    // MARK: Buttons

    /// Starts voice mode: a tap, or a long press for voice mode recording the take. While voice
    /// starts, a spinner.
    @ViewBuilder
    private var voiceButton: some View {
        if appState.isVoiceInitializing {
            voiceCircle { voiceSpinner }
                .accessibilityLabel(L10n.activateVoiceMode)
        } else {
            #if os(macOS)
            Button(action: stable.toggleVoice) {
                voiceCircle { Image(systemName: "waveform").font(voiceGlyph) }
                    .touchArea()
            }
            .buttonStyle(.plain)
            .touchAreaLayout()
            .help(L10n.activateVoiceMode)
            .accessibilityLabel(L10n.activateVoiceMode)
            #else
            // Gestures rather than a Button, so the long press (voice mode recording the take)
            // and the tap do not step on each other.
            voiceCircle {
                Image(systemName: "waveform").font(voiceGlyph)
            }
            .touchArea()
            .gesture(
                LongPressGesture(minimumDuration: 2.5)
                    .onEnded { _ in
                        Self.playTakeRecordingHaptic()
                        stable.startVoiceRecording()
                    }
                    .exclusively(before: TapGesture().onEnded { stable.toggleVoice() })
            )
            .touchAreaLayout()
            .help(L10n.activateVoiceMode)
            .accessibilityAddTraits(.isButton)
            .accessibilityLabel(L10n.activateVoiceMode)
            #endif
        }
    }

    /// Send in the voice button's place (the iPhone and the iPad): the voice button's circle and glyph size, with
    /// send's arrow.
    private var voicePlaceSendButton: some View {
        Button(action: send) {
            voiceCircle { Image(systemName: "arrow.up").font(voiceGlyph) }
                .touchArea()
        }
        .buttonStyle(.plain)
        .touchAreaLayout()
        .disabled(sendBlocked)
        .help(L10n.chatSend)
        .accessibilityLabel(L10n.chatSend)
    }

    #if os(macOS)
    /// Send, inside the field's end once it holds sendable text (the Mac).
    private var sendButton: some View {
        Button(action: send) {
            accentCircle(size: Metrics.sendSize) { Image(systemName: "arrow.up").font(Metrics.mainGlyph) }
                .touchArea(outset: Metrics.sendTouchOutset)
        }
        .buttonStyle(.plain)
        .touchAreaLayout(outset: Metrics.sendTouchOutset)
        .disabled(sendBlocked)
        .help(L10n.chatSend)
        .accessibilityLabel(L10n.chatSend)
    }
    #endif

    /// The voice button's circle. On the Mac, 32 across in the
    /// system's control background, the glyph in the text colour, a thin border of the secondary colour at 30 %; 4
    /// higher than the field, it takes 2 of the bar's 10 above and below, so the bar keeps its 48. On iOS filled with
    /// the accent.
    @ViewBuilder
    private func voiceCircle<Glyph: View>(@ViewBuilder _ glyph: () -> Glyph) -> some View {
        #if os(macOS)
        glyph()
            .foregroundStyle(.primary)
            .frame(width: voiceControlSize, height: voiceControlSize)
            .background(Color(nsColor: .controlBackgroundColor), in: Circle())
            .overlay(Circle().stroke(Color.secondary.opacity(0.3), lineWidth: 1))
            .contentShape(Circle())
            .frame(height: rowHeight)
        #else
        accentCircle(size: voiceControlSize, glyph)
        #endif
    }

    /// While voice starts: a spinner on the voice button's circle.
    private var voiceSpinner: some View {
        #if os(macOS)
        ProgressView().controlSize(.small)
        #else
        ProgressView().controlSize(.small).tint(.white)
        #endif
    }

    private func accentCircle<Glyph: View>(size: CGFloat, @ViewBuilder _ glyph: () -> Glyph) -> some View {
        glyph()
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .modifier(FilledSurface(shape: Circle(), color: .accentColor, glass: floats))
            .contentShape(Circle())
    }

    /// Stops the turn only; «Finalizar» ends voice mode. Neutral: red is the microphone's.
    private var stopButton: some View {
        secondaryButton("stop.fill", help: L10n.stop, action: stop)
    }

    /// Stop and skip: neutral, the same in the field and in voice mode. Inside the field on the
    /// Mac, a circle of the text colour at 10%; a finger's circle of the field's surface on iOS.
    @ViewBuilder
    private func secondaryButton(_ symbol: String, help: String, action: @escaping () -> Void) -> some View {
        #if os(macOS)
        roundButton(symbol, help: help, glyph: Metrics.secondaryGlyph, size: Metrics.buttonSize,
                    background: Color.primary.opacity(0.1), action: action)
        #else
        Button(action: action) {
            Image(systemName: symbol)
                .font(Metrics.secondaryGlyph)
                .foregroundStyle(Color(.label))
                .frame(width: Metrics.buttonSize, height: Metrics.buttonSize)
                .modifier(BarSurface(shape: Circle(), glass: floats, interactive: true))
                .touchArea()
        }
        .buttonStyle(.plain)
        .touchAreaLayout()
        .help(help)
        .accessibilityLabel(help)
        #endif
    }

    /// A control of the voice row (or the Mac's stop and skip): a glyph, in a circle when it has a
    /// background.
    private func roundButton(_ symbol: String, help: String, glyph: Font = Metrics.controlGlyph,
                             size: CGFloat? = nil, color: Color = .primary, background: Color? = nil,
                             action: @escaping () -> Void) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(glyph)
                .foregroundStyle(color)
                .frame(width: size ?? Metrics.controlWidth, height: size ?? Metrics.controlSize)
                .background(Circle().fill(background ?? .clear))
                // Side by side in the voice row: wider than high, so the touch grows only up and down.
                .touchArea(.vertical)
        }
        .buttonStyle(.plain)
        .touchAreaLayout(.vertical)
        .help(help)
        .accessibilityLabel(help)
    }

    #if os(iOS)
    private static func playTakeRecordingHaptic() {
        UIImpactFeedbackGenerator(style: .heavy).impactOccurred()
    }

    /// Camera, record and stream, only in recording mode (voice mode started with the long press) and only on the iPad: the iPhone has them in its toolbar.
    private var showsRecordingControls: Bool {
        UIDevice.current.userInterfaceIdiom == .pad && FeatureFlags.liveVideoSourceEnabled
            && appState.isRecordingModeActive
    }

    @ViewBuilder
    private var recordingControls: some View {
        roundButton(appState.isVoiceTakeRecording ? "record.circle.fill" : "record.circle",
                    help: appState.isVoiceTakeRecording ? L10n.stopRecordingTake : L10n.startRecordingTake,
                    color: appState.isVoiceTakeRecording ? .red : .primary) {
            stable.dispatch(appState.isVoiceTakeRecording ? .stopRecordingTake : .startRecordingTake)
        }
        if FeatureFlags.contentOverlayRecordingEnabled && FeatureFlags.liveStreamingEnabled {
            let publisher = LiveStreamPublisher.shared
            roundButton("antenna.radiowaves.left.and.right",
                        help: publisher.isActive ? L10n.streamingStop : L10n.streamingStart,
                        color: Self.liveStreamColor(publisher.state)) {
                if publisher.isActive {
                    publisher.stop()
                } else if let sessionId {
                    publisher.start(sessionId: sessionId)
                }
            }
        }
        roundButton(liveVideoSourceManager.activeKind?.iconName ?? "video.slash",
                    help: liveVideoSourceManager.activeKind?.displayName ?? L10n.liveVideoSourceOff) {
            liveVideoSourceManager.cycleToNextSource()
        }
    }

    /// The overlay's health colours: green publishing, amber connecting, red only on a failure.
    private static func liveStreamColor(_ state: LiveStreamPublisher.State) -> Color {
        switch state {
        case .publishing: .green
        case .connecting, .reconnecting: .orange
        case .failed: .red
        case .idle: .primary
        }
    }
    #endif

    // MARK: - Metrics

    private enum Metrics {
        // On the Mac, 48 in all with a field of 28.
        #if os(macOS)
        static let rowHeight: CGFloat = 28
        /// The voice button: a circle of 32, 4 higher than the field (`voiceCircle`).
        static let voiceControlSize: CGFloat = 32
        static let sendSize: CGFloat = 22
        static let sendTouchOutset: CGFloat = 0
        /// Microphone, speaker, stop and skip in voice mode: 32 across, 8 apart, glyphs of 16 (skip 14),
        /// a badge of 11.
        static let controlSize: CGFloat = 32
        static let controlWidth: CGFloat = 32
        static let voiceGroupSpacing: CGFloat = 8
        /// The stop out of voice mode: a circle as high as the field and the voice button beside it.
        static let buttonSize: CGFloat = 28
        static let buttonInset: CGFloat = 3
        static let groupSpacing: CGFloat = 8
        static let sideInset: CGFloat = 12
        static let verticalInset: CGFloat = 10
        static let mainGlyph = Font.system(size: 10, weight: .bold)
        static let voiceGlyph = Font.system(size: 16, weight: .medium)
        static let controlGlyph = Font.system(size: 16)
        static let secondaryGlyph = Font.system(size: 11, weight: .bold)
        /// Stop and skip among the microphone and the speaker.
        static let groupGlyph = Font.system(size: 16)
        static let skipGlyph = Font.system(size: 14)
        static let badgeSize: CGFloat = 11
        #else
        static let rowHeight: CGFloat = 36
        static let voiceControlSize: CGFloat = 36
        /// The iPhone's field and voice button: 48, a glyph of 20.
        static let phoneRowHeight: CGFloat = 48
        static let phoneVoiceControlSize: CGFloat = 48
        static let phoneVoiceGlyph = Font.system(size: 20, weight: .semibold)
        static let buttonSize: CGFloat = 36
        static let controlSize: CGFloat = 36
        static let controlWidth: CGFloat = 44
        static let voiceGroupSpacing: CGFloat = 0
        static let buttonInset: CGFloat = 0
        static let groupSpacing: CGFloat = 10
        static let sideInset: CGFloat = 12
        static let verticalInset: CGFloat = 6
        static let mainGlyph = Font.system(size: 13, weight: .bold)
        static let voiceGlyph = Font.system(size: 15, weight: .semibold)
        static let controlGlyph = Font.system(size: 16)
        static let secondaryGlyph = Font.system(size: 13)
        /// Stop and skip among the microphone and the speaker.
        static let groupGlyph = Font.system(size: 14)
        static let skipGlyph = Font.system(size: 14)
        static let badgeSize: CGFloat = 10
        #endif
    }
}

// MARK: - Pieces

/// A finger's target larger than its drawing: Apple's least, 44, around a button drawn
/// at 36. `touchArea` grows what answers to a touch by the outset on `edges`, inside the button; `touchAreaLayout`, on
/// the button, takes the outset back from its layout, so the bar keeps its height. Nothing on the Mac: a pointer hits
/// the drawing.
private enum TouchArea {
    #if os(macOS)
    static let outset: CGFloat = 0
    #else
    static let outset: CGFloat = 4
    #endif
}

private extension View {
    func touchArea(_ edges: Edge.Set = .all, outset: CGFloat = TouchArea.outset) -> some View {
        padding(edges, outset).contentShape(Rectangle())
    }

    func touchAreaLayout(_ edges: Edge.Set = .all, outset: CGFloat = TouchArea.outset) -> some View {
        padding(edges, -outset)
    }
}

/// The bar's colours.
enum BarColors {
    /// The field's surface: white in light, white at 8% over the bar in dark.
    static let field = dynamic(light: .white, dark: .white.opacity(0.08))
    /// Its hairline border, and the voice row's separator.
    static let border = dynamic(light: .black.opacity(0.12), dark: .white.opacity(0.12))

    private static func dynamic(light: Color, dark: Color) -> Color {
        #if os(macOS)
        Color(nsColor: NSColor(name: nil) { appearance in
            appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? NSColor(dark) : NSColor(light)
        })
        #else
        Color(uiColor: UIColor { $0.userInterfaceStyle == .dark ? UIColor(dark) : UIColor(light) })
        #endif
    }
}

/// The field's surface and border, or, where the bar floats over the content (the iPhone),
/// Liquid Glass.
private struct BarSurface<S: InsettableShape>: ViewModifier {
    let shape: S
    let glass: Bool
    var interactive = false

    func body(content: Content) -> some View {
        #if os(iOS)
        if glass {
            content.glassEffect(interactive ? .regular.interactive() : .regular, in: shape)
        } else {
            content.background(surface)
        }
        #else
        content.background(surface)
        #endif
    }

    /// The border as a filled ring: a stroke leaves stray lines where AppKit caches the view.
    private var surface: some View {
        ZStack {
            shape.inset(by: 1).fill(BarColors.field)
            shape.subtracting(shape.inset(by: 1)).fill(BarColors.border)
        }
    }
}

/// «Finalizar»'s measures: tinted glass on the iPhone, a filled pill on the Mac and the iPad.
private struct FinishStyle {
    let tinted: Bool
    let height: CGFloat
    let padding: CGFloat
    let spacing: CGFloat
    let fontSize: CGFloat

    init(floats: Bool) {
        #if os(iOS)
        if floats {
            tinted = true; height = 48; padding = 16; spacing = 8; fontSize = 16
            return
        }
        #endif
        // 34: the compact meter's 22 and 6 above and below.
        tinted = false; height = 34; padding = 12; spacing = 6; fontSize = 13
    }
}

/// «Finalizar»'s surface: filled with the voice state's color, or, on the iPhone, glass tinted with
/// it at 20 % (plain glass in grey).
private struct FinishSurface: ViewModifier {
    let color: Color
    let tinted: Bool

    func body(content: Content) -> some View {
        #if os(iOS)
        if tinted {
            content.glassEffect(color == .gray ? .regular.interactive() : .regular.tint(color.opacity(0.2)).interactive(), in: .capsule)
        } else {
            content.background(Capsule().fill(color))
        }
        #else
        content.background(Capsule().fill(color))
        #endif
    }
}

/// The voice button and send: filled with their colour, glass tinted with it where the bar floats.
private struct FilledSurface<S: Shape>: ViewModifier {
    let shape: S
    let color: Color
    let glass: Bool

    func body(content: Content) -> some View {
        #if os(iOS)
        if glass {
            content.glassEffect(.regular.tint(color).interactive(), in: shape)
        } else {
            content.background(shape.fill(color))
        }
        #else
        content.background(shape.fill(color))
        #endif
    }
}

/// The level meter of «Finalizar», observing the audio level itself so the bar does not run
/// again with every level change.
private struct ChatBarVUMeter: View {
    var audioLevelState = AudioLevelState.shared
    let isActive: Bool
    /// The Mac's and the iPad's meter (bars of 3, 22 high); the iPhone's is the regular one.
    let compact: Bool
    let color: Color

    var body: some View {
        VUMeterView(audioLevel: audioLevelState.level, isActive: isActive, size: compact ? .compact : .regular, color: color)
    }
}

/// See `ChatBar.stable`.
private final class StableChatBarActions {
    private var actions: ChatBarActions?

    func update(_ actions: ChatBarActions) {
        self.actions = actions
    }

    func send(_ text: String) -> Bool { actions?.send(text) ?? false }
    func toggleVoice() { actions?.toggleVoice() }
    #if os(iOS)
    func startVoiceRecording() { actions?.startVoiceRecording() }
    #endif
    func dispatch(_ action: AppAction) { actions?.dispatch(action) }
}

struct ChatPhoto: View {
    let data: Data
    @Binding var showing: Bool
    var attachment: DraftAttachment?
    @State private var bitmap: CGImage?

    struct DraftAttachment {
        let draft: ChatImageDraft
        let id: ChatAttachment.ID
        let position: Int
    }

    func close(removing: Bool = false) {
        showing = false
        if removing, let attachment { attachment.draft.remove(attachment.id) }
    }

    private var preview: some View {
        VStack(spacing: 0) {
            HStack {
                if let attachment {
                    Button(L10n.chatImageRemoveFromMessage) { close(removing: true) }
                        .disabled(attachment.draft.busy)
                }
                Spacer()
                Button { close() } label: {
                    Image(systemName: "xmark.circle.fill")
                        #if os(iOS)
                        .frame(minWidth: 44, minHeight: 44)
                        .contentShape(Rectangle())
                        #endif
                }
                .accessibilityLabel(L10n.close)
                .keyboardShortcut(.cancelAction)
            }
            #if os(iOS)
            .padding(.leading, 10)
            #else
            .padding(10)
            #endif
            ImagePreviewView(data: data, url: URL(fileURLWithPath: data.first == 137 ? "image.png" : "image.jpg"), chat: true)
        }
    }

    var body: some View {
        Button { showing = true } label: {
            Color.secondary.opacity(0.1).overlay {
                if let bitmap { Image(decorative: bitmap, scale: 1).resizable().scaledToFill() }
            }
            .clipped()
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(attachment.map { L10n.chatImageOpenAt(position: $0.position) } ?? L10n.chatImageOpen)
        #if os(macOS)
        .sheet(isPresented: $showing) {
            preview.frame(minWidth: 360).fixedSize()
        }
        #else
        .fullScreenCover(isPresented: $showing) { preview }
        #endif
        .task(id: data) {
            let bytes = data
            bitmap = await Task.detached { PromptImageEncoding.decode(bytes, side: 320) }.value
        }
    }
}

#if os(iOS)
private struct ChatPhotoMenu: View {
    let draft: ChatImageDraft
    @State private var files = false
    @State private var photos = false
    @State private var selection: [PhotosPickerItem] = []

    var body: some View {
        Menu {
            Button(L10n.chatImagePhotos, systemImage: "photo") { photos = true }
            Button(L10n.chatImageFiles, systemImage: "folder") { files = true }
        } label: {
            Image(systemName: "paperclip").foregroundStyle(.secondary)
        }
        .accessibilityLabel(L10n.chatImageAttach)
        .photosPicker(isPresented: $photos, selection: $selection, maxSelectionCount: 16,
                      selectionBehavior: .ordered, matching: .images)
        .onChange(of: selection) { _, items in
            guard !items.isEmpty else { return }
            selection = []
            draft.load(items.count) { try await items[$0].loadTransferable(type: Data.self) }
        }
        .fileImporter(isPresented: $files, allowedContentTypes: [.image], allowsMultipleSelection: true) {
            if case .success(let urls) = $0 { draft.addFiles(urls) }
        }
    }
}
#endif

private struct DraftPhoto: View {
    let attachment: ChatAttachment
    let draft: ChatImageDraft
    let position: Int
    @State private var showing = false

    var body: some View {
        ChatPhoto(data: attachment.image.data, showing: $showing,
                  attachment: .init(draft: draft, id: attachment.id, position: position))
    }
}

@MainActor
private struct DraftPhotoStrip: View {
    let draft: ChatImageDraft
    @State private var offset: CGFloat = 0

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: DraftPhotoTargets.gap) { chatImageRows(draft) }
                .padding(.top, DraftPhotoTargets.headroom)
                .padding(.bottom, 6)
        }
        .scrollClipDisabled()
        .padding(.horizontal, 6)
        .clipped()
        .padding(.horizontal, -6)
        .onScrollGeometryChange(for: CGFloat.self) { $0.contentOffset.x } action: { _, x in offset = x }
        // Keep the underlying process buttons reachable between photos, even mid-scroll.
        .contentShape(DraftPhotoTargets(count: draft.images.count, offset: offset))
        .padding(.bottom, -6)
    }
}

struct DraftPhotoTargets: Shape {
    static let side: CGFloat = 56
    static let gap: CGFloat = 8
    #if os(iOS)
    static let headroom: CGFloat = 18
    #else
    static let headroom: CGFloat = 6
    #endif
    let count: Int
    let offset: CGFloat

    func path(in rect: CGRect) -> Path {
        var path = Path()
        for index in 0..<count {
            let tile = CGRect(x: CGFloat(index) * (Self.side + Self.gap) - offset,
                              y: Self.headroom, width: Self.side, height: Self.side)
            #if os(iOS)
            let button = CGRect(x: tile.maxX - 44, y: 0, width: 44, height: Self.headroom).intersection(rect)
            if !button.isNull { path.addRect(button) }
            #endif
            let visible = tile.intersection(rect)
            if !visible.isNull { path.addRect(visible) }
        }
        return path
    }
}

@MainActor
func chatImageRows(_ draft: ChatImageDraft) -> ForEach<[(offset: Int, element: ChatAttachment)], ChatAttachment.ID, some View> {
    ForEach(Array(draft.images.enumerated()), id: \.element.id) { index, attachment in
        DraftPhoto(attachment: attachment, draft: draft, position: index + 1)
            .frame(width: DraftPhotoTargets.side, height: DraftPhotoTargets.side)
            .clipShape(RoundedRectangle(cornerRadius: 10))
            .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(.primary.opacity(0.18), lineWidth: 1).allowsHitTesting(false) }
            .shadow(color: .black.opacity(0.28), radius: 4, y: 2)
            .overlay(alignment: .topTrailing) {
                Button { draft.remove(attachment.id) } label: {
                    Image(systemName: "xmark.circle.fill").symbolRenderingMode(.palette)
                        .foregroundStyle(.white, .black.opacity(0.7))
                        .font(.system(size: 17))
                        #if os(iOS)
                        .offset(x: 10, y: 8)
                        .frame(width: 44, height: 44)
                        #else
                        .padding(4)
                        #endif
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                #if os(iOS)
                .offset(y: -DraftPhotoTargets.headroom)
                #endif
                .accessibilityLabel(L10n.chatImageRemoveAt(position: index + 1))
            }
    }
}
