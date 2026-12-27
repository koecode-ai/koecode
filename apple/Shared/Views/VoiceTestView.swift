// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Shared component for the voice test in onboarding and Conversation settings.
// Used on both iOS and macOS.

import SwiftUI

// MARK: - Animated Check

/// Green check that appears with a scale and opacity animation.
struct AnimatedCheck: View {
    var size: CGFloat = 60
    @State private var visible = false

    var body: some View {
        Image(systemName: "checkmark.circle.fill")
            .font(.system(size: size))
            .foregroundColor(.green)
            .scaleEffect(visible ? 1 : 0.3)
            .opacity(visible ? 1 : 0)
            .onAppear {
                withAnimation(.spring(response: 0.5, dampingFraction: 0.6)) {
                    visible = true
                }
            }
    }
}

// MARK: - Voice Test View

struct VoiceTestView: View {
    let audioCapture: SharedAudioCapture
    let asrService: SharedASRService
    let ttsService: SharedTTSService

    /// Tell the parent how the test is going.
    @Binding var canContinue: Bool
    @Binding var isCompleted: Bool

    // MARK: - Internal State

    @State private var state: VoiceTestState = .idle
    @Environment(\.openURL) private var openURL
    @State private var transcription: String = ""
    #if os(macOS)
    @Environment(\.colorScheme) private var appearance
    #endif

    /// Settings can run the test after voice has already been configured.
    struct CaptureState {
        let config: VoiceDetectionConfig
        let onSpeechEnd: (() -> Void)?

        @MainActor init(_ capture: SharedAudioCapture) {
            config = capture.config
            onSpeechEnd = capture.onSpeechEnd
        }

        @MainActor func restore(_ capture: SharedAudioCapture) {
            capture.onSpeechEnd = onSpeechEnd
            capture.config = config
        }
    }

    @State private var previousCapture: CaptureState?
    @State private var loadingTask: Task<Void, Never>?

    /// The listening in course, to cancel it in `cleanup`.
    @State private var listeningTask: Task<Void, Never>?

    @State private var selectedTestLanguage: String = ""
    /// Languages that both speech synthesis and recognition support.
    @State private var availableLanguages: [(code: String, name: String)] = []

    /// Loading steps done.
    @State private var micReady = false
    @State private var vadReady = false
    @State private var asrReady = false
    @State private var ttsReady = false

    private enum VoiceTestError: Error {
        case micDenied
    }

    enum VoiceTestState: Equatable {
        case idle
        case loadingModels
        case modelsReady
        case listening
        case transcribing
        case speaking
        case completed
        case error(String)
        /// The system denies the microphone: «Open Settings» (its privacy pane) and «Retry».
        case microphoneDenied
        case voiceUnavailable

        /// Reaching this state turns «Next» on for good. Without a speech
        /// recognizer (a VM, an unsupported Mac) there is nothing to test,
        /// but the onboarding goes on: voice can be set up later.
        var unlocksContinue: Bool {
            switch self {
            case .modelsReady, .completed, .voiceUnavailable: true
            default: false
            }
        }
    }

    // MARK: - Platform Sizes

    #if os(macOS)
    private let iconSize: CGFloat = 70
    private let titleFont: Font = .system(size: 38, weight: .bold)
    private let subtitleFont: Font = .title2
    private let transcriptionFont: Font = .title3
    private let pagePadding: CGFloat = 40
    private let cardMaxWidth: CGFloat = 400
    #else
    private let iconSize: CGFloat = 60
    private let titleFont: Font = .system(size: 32, weight: .bold)
    private let subtitleFont: Font = .title3
    private let transcriptionFont: Font = .body
    private let pagePadding: CGFloat = 32
    private let cardMaxWidth: CGFloat = .infinity
    #endif

    // MARK: - Body

    var body: some View {
        VStack(spacing: 24) {
            Spacer()

            if state == .completed {
                AnimatedCheck(size: iconSize)
            } else {
                Image(systemName: iconName)
                    .font(.system(size: iconSize))
                    .foregroundColor(iconColor)
                    .symbolEffect(.pulse, isActive: state == .loadingModels || state == .listening || state == .transcribing)
            }

            Text(testTitle)
                .font(titleFont)
                .multilineTextAlignment(.center)

            switch state {
            case .idle, .loadingModels:
                loadingView

            case .modelsReady:
                readyView

            case .listening:
                listeningView

            case .transcribing:
                transcribingView

            case .speaking:
                speakingView

            case .completed:
                completedView

            case .error(let message):
                errorView(message: message)

            case .microphoneDenied:
                microphoneDeniedView

            case .voiceUnavailable:
                voiceUnavailableView
            }

            Spacer()
        }
        #if os(iOS)
        .frame(maxWidth: 500)
        #endif
        .padding(pagePadding)
        .onAppear { startModelLoading() }
        .onDisappear { cleanup() }
        .onChange(of: state) { _, newState in
            if newState.unlocksContinue { canContinue = true }
        }
    }

    // MARK: - Icon

    private var testTitle: String {
        if state == .idle || state == .loadingModels { return L10n.welcomeVoicePreparing }
        return L10n.voiceTestTitle
    }

    private var iconName: String {
        switch state {
        case .idle, .loadingModels:
            "mic.circle"
        case .modelsReady: "mic.circle"
        case .listening: "waveform.circle"
        case .transcribing: "text.bubble"
        case .speaking: "speaker.wave.2.circle"
        case .completed: "checkmark.circle.fill"
        case .error: "exclamationmark.circle"
        case .microphoneDenied, .voiceUnavailable: "mic.slash.circle"
        }
    }

    private var iconColor: Color {
        switch state {
        case .idle, .loadingModels, .modelsReady, .listening: .blue
        case .transcribing: .orange
        case .speaking, .completed: .green
        case .error: .red
        case .microphoneDenied, .voiceUnavailable: .secondary
        }
    }

    // MARK: - State Views

    private var loadingView: some View {
        VStack(spacing: 34) {
            Text(L10n.welcomeVoicePermission)
                .font(subtitleFont)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
                .balancedLines(maxWidth: 540)
            ProgressView(value: Double([micReady, vadReady, asrReady, ttsReady].filter { $0 }.count), total: 4)
                .progressViewStyle(.linear)
                .frame(width: 280)
        }
    }

    private var readyView: some View {
        VStack(spacing: 16) {
            Text(L10n.voiceTestReady)
                .font(subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            if availableLanguages.count > 1 {
                Picker(L10n.preferredLanguage, selection: $selectedTestLanguage) {
                    ForEach(availableLanguages, id: \.code) { lang in
                        Text(lang.name).tag(lang.code)
                    }
                }
                .pickerStyle(.menu)
                #if os(macOS)
                .frame(maxWidth: 300)
                #endif
                .onChange(of: selectedTestLanguage) { _, newLanguage in
                    ttsService.selectedLanguage = newLanguage
                }
            }

            Button { startListening() } label: {
                HStack {
                    Image(systemName: "mic.fill")
                    Text(L10n.startTest)
                }
                #if os(iOS)
                .frame(maxWidth: .infinity)
                .padding()
                .background(Color.blue)
                .foregroundColor(.white)
                .cornerRadius(12)
                #endif
            }
            #if os(macOS)
            .buttonStyle(.borderedProminent)
            .controlSize(.large)
            #endif
            .padding(.top, 8)
        }
    }

    private var listeningView: some View {
        VStack(spacing: 16) {
            Text(L10n.listening)
                .font(subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            VUMeterView(audioLevel: audioCapture.audioLevel, isActive: true, size: .regular)
                #if os(macOS)
                .frame(width: 300, height: 40)
                #else
                .frame(height: 40)
                .padding(.horizontal)
                #endif

            Text(L10n.willDetectAutomatically)
                .font(.caption)
                .foregroundColor(.secondary)
                .padding(.top, 8)
        }
    }

    private var transcribingView: some View {
        VStack(spacing: 16) {
            Text(L10n.transcribing)
                .font(subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            ProgressView()
                .scaleEffect(1.2)
        }
    }

    private var speakingView: some View {
        VStack(spacing: 16) {
            Text(L10n.playingResponse)
                .font(subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            Text("\"\(transcription)\"")
                #if os(macOS)
                .foregroundStyle(appearance == .dark ? Color.white : Color.black)
                #endif
                .font(transcriptionFont)
                .italic()
                .multilineTextAlignment(.center)
                .padding()
                .frame(maxWidth: cardMaxWidth)
                .compatGlassEffect()
        }
    }

    private var completedView: some View {
        VStack(spacing: 16) {
            Text(L10n.voiceTestSuccess)
                .font(subtitleFont)
                .foregroundColor(.secondary)
                .multilineTextAlignment(.center)

            Text("\"\(transcription)\"")
                #if os(macOS)
                .foregroundStyle(appearance == .dark ? Color.white : Color.black)
                #endif
                .font(transcriptionFont)
                .italic()
                .multilineTextAlignment(.center)
                .padding()
                .frame(maxWidth: cardMaxWidth)
                .compatGlassEffect()

            Button { retryTest() } label: {
                HStack {
                    Image(systemName: "arrow.clockwise")
                    Text(L10n.retryTest)
                }
                .font(.subheadline)
            }
            .buttonStyle(.bordered)
            .padding(.top, 8)
        }
    }

    private func errorView(message: String) -> some View {
        VStack(spacing: 16) {
            Text(message)
                .font(.body)
                .foregroundColor(.red)
                .multilineTextAlignment(.center)

            Button { retryTest() } label: {
                HStack {
                    Image(systemName: "arrow.clockwise")
                    Text(L10n.retry)
                }
            }
            .buttonStyle(.borderedProminent)
        }
    }

    /// Where the system lets the user give the microphone back: its privacy pane on the Mac, the
    /// app's settings on the iPhone and iPad (a denied permission is never asked again).
    static var microphoneSettingsURL: URL? {
        #if os(macOS)
        URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone")
        #else
        URL(string: UIApplication.openSettingsURLString)
        #endif
    }

    /// The microphone denied: why, «Open Settings» to give it back and «Retry», as the desktop's.
    private var microphoneDeniedView: some View {
        VStack(spacing: 16) {
            Text(L10n.microphonePermissionDenied)
                .font(.body)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)

            HStack(spacing: 12) {
                if let url = Self.microphoneSettingsURL {
                    Button(L10n.openSettings) { openURL(url) }
                        .buttonStyle(.borderedProminent)
                }
                Button { retryTest() } label: {
                    HStack {
                        Image(systemName: "arrow.clockwise")
                        Text(L10n.retry)
                    }
                }
                .buttonStyle(.bordered)
            }
        }
    }

    private var voiceUnavailableView: some View {
        VStack(spacing: 16) {
            Text(L10n.voiceNotAvailable)
                .font(.body)
                .foregroundStyle(.secondary)
                .multilineTextAlignment(.center)
        }
    }

    // MARK: - Actions

    #if DEBUG
    static var captureState: VoiceTestState?
    #endif

    private func startModelLoading() {
        guard state == .idle else { return }
        #if DEBUG
        if let fixture = Self.captureState {
            state = fixture
            micReady = true
            vadReady = true
            transcription = "Hola, ¿cómo estás?"
            canContinue = fixture.unlocksContinue
            isCompleted = fixture == .completed
            return
        }
        #endif

        loadingTask = Task {
            // Lets the page transition end before the heavy loading starts.
            try? await Task.sleep(nanoseconds: 400_000_000)
            guard !Task.isCancelled else { return }

            #if targetEnvironment(simulator)
            state = .voiceUnavailable
            #else
            // Check SpeechTranscriber availability before anything else
            guard await SpeechLocaleResolver.isAvailable else {
                state = .voiceUnavailable
                return
            }
            await continueModelLoading()
            #endif
        }
    }

    private func continueModelLoading() async {
        // Compute unified languages and select default
        let unified = await SpeechLocaleResolver.unifiedLanguages()
        guard !Task.isCancelled else { return }
        availableLanguages = unified

        let existingPref = ttsService.selectedLanguage
        let systemLang = Locale.current.language.languageCode?.identifier ?? "en"
        if unified.contains(where: { $0.code == existingPref }) {
            selectedTestLanguage = existingPref
        } else if unified.contains(where: { $0.code == systemLang }) {
            selectedTestLanguage = systemLang
        } else {
            selectedTestLanguage = unified.first?.code ?? "en"
        }
        ttsService.selectedLanguage = selectedTestLanguage

        state = .loadingModels

        do {
            let stepDelay: UInt64 = 500_000_000 // each step shows for at least 500 ms

            async let micWork: Void = {
                let ok = await audioCapture.requestPermission()
                guard ok else { throw VoiceTestError.micDenied }
            }()
            async let micDelay: Void = Task.sleep(nanoseconds: stepDelay)
            let _ = try await (micWork, micDelay)
            withAnimation { micReady = true }

            async let vadWork: Void = audioCapture.initializeVAD()
            async let vadDelay: Void = Task.sleep(nanoseconds: stepDelay)
            let _ = try await (vadWork, vadDelay)
            withAnimation { vadReady = true }

            async let asrWork: Void = asrService.initialize(userLanguage: selectedTestLanguage)
            async let asrDelay: Void = Task.sleep(nanoseconds: stepDelay)
            let _ = try await (asrWork, asrDelay)
            guard asrService.isReady else {
                state = .error(asrService.errorMessage ?? L10n.modelLoadError)
                return
            }
            withAnimation { asrReady = true }

            async let ttsWork: Void = ttsService.warmup()
            async let ttsDelay: Void = Task.sleep(nanoseconds: stepDelay)
            let _ = try await (ttsWork, ttsDelay)
            withAnimation { ttsReady = true }

            // Lets the user see the last check before the view changes.
            try await Task.sleep(nanoseconds: stepDelay)

            state = .modelsReady
        } catch is VoiceTestError {
            state = .microphoneDenied
        } catch {
            state = .error(error.localizedDescription)
        }
    }

    private func startListening() {
        state = .listening

        listeningTask = Task {
            ttsService.speak(VoiceLocalization.speakNow(language: ttsService.selectedLanguage))

            while ttsService.isSpeaking {
                try? await Task.sleep(nanoseconds: 100_000_000)
                guard !Task.isCancelled else { return }
            }

            guard !Task.isCancelled else { return }
            try? await Task.sleep(nanoseconds: 300_000_000)
            guard !Task.isCancelled else { return }

            if previousCapture == nil { previousCapture = CaptureState(audioCapture) }
            audioCapture.config = VoiceDetectionConfig(postSpeechSilenceDuration: 1.0)
            audioCapture.onSpeechEnd = { [self] in
                DispatchQueue.main.async {
                    stopListeningAndTranscribe()
                }
            }

            await audioCapture.startRecording()
        }
    }

    private func stopListeningAndTranscribe() {
        guard state == .listening, listeningTask != nil else { return }
        state = .transcribing

        // Read before stopRecording, which clears it.
        let text = audioCapture.pendingTranscription
        _ = audioCapture.stopRecording()

        if let text, !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            transcription = text
            state = .speaking

            let response = VoiceLocalization.voiceTestResponse(text, language: ttsService.selectedLanguage)
            ttsService.speak(response)

            listeningTask = Task {
                while ttsService.isSpeaking {
                    try? await Task.sleep(nanoseconds: 100_000_000)
                    guard !Task.isCancelled else { return }
                }
                guard !Task.isCancelled else { return }
                state = .completed
                isCompleted = true
            }
        } else {
            state = .error(L10n.couldNotTranscribe)
        }
    }

    private func retryTest() {
        transcription = ""
        isCompleted = false
        if !asrService.isReady {
            state = .idle
            startModelLoading()
        } else {
            state = .listening
            startListening()
        }
    }

    func cleanup() {
        listeningTask?.cancel()
        listeningTask = nil
        loadingTask?.cancel()
        if let previousCapture {
            if audioCapture.isRecording { _ = audioCapture.stopRecording() }
            previousCapture.restore(audioCapture)
            self.previousCapture = nil
        }
        if state == .listening || state == .speaking { ttsService.stop() }
    }
}
