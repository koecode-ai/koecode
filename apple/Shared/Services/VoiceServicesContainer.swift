// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Voice services container for iOS and macOS.
// Provides access to the audio services and coordinates their initialization.
//
// NOTE: voice transitions and state are handled by the Voice FSM.
// This manager only groups the services and provides convenience methods.

import Foundation
import Combine
import os

/// Groups the voice services of iOS and macOS, with convenience methods for the FSM.
@MainActor
@Observable
public class VoiceServicesContainer {

    // MARK: - Services (Public for FSM access)

    @ObservationIgnored
    public let audioCapture: SharedAudioCapture
    @ObservationIgnored
    public let asrService: SharedASRService
    @ObservationIgnored
    public let ttsService: SharedTTSService
    @ObservationIgnored
    public let headphoneService: HeadphoneControlService
    @ObservationIgnored
    public let feedbackSounds: FeedbackSounds

    // MARK: - Observable State (for UI bindings)

    public private(set) var audioLevel: Float = 0.0 {
        didSet {
            audioLevelSubject.send(audioLevel)
        }
    }

    /// The user denied the microphone; the UI shows an alert.
    public var permissionDenied: Bool = false {
        didSet {
            if permissionDenied != oldValue {
                permissionDeniedSubject.send(permissionDenied)
            }
        }
    }

    // MARK: - Combine Subjects (ActionDispatcher observes with Combine)

    @ObservationIgnored
    private let audioLevelSubject = PassthroughSubject<Float, Never>()

    @ObservationIgnored
    private let permissionDeniedSubject = PassthroughSubject<Bool, Never>()

    public var permissionDeniedPublisher: AnyPublisher<Bool, Never> {
        permissionDeniedSubject.eraseToAnyPublisher()
    }

    // MARK: - Audio Interruption Callbacks

    /// Another app took the audio, or it failed silently.
    public var onAudioInterrupted: (() -> Void)?

    public var onAudioRecovered: (() -> Void)?

    /// The audio could not be recovered: no retries left, or another app holds the microphone.
    public var onAudioRecoveryFailed: ((String) -> Void)?

    /// The Bluetooth headphones went away with nothing in their place and the setting to end the
    /// voice on disconnection is on (iOS).
    public var onBluetoothHeadphonesLost: (() -> Void)?

    /// Lasting silence began or ended (a microphone muted at its source, a closed lid). The UI shows
    /// it on the microphone button.
    public var onHearingSilenceChanged: ((Bool) -> Void)?

    public var voiceConfig: VoiceDetectionConfig {
        get { audioCapture.config }
        set { audioCapture.config = newValue }
    }

    /// Pads short recordings with silence, for one-word answers (permissions).
    public var useShortWordPadding: Bool = false

    // MARK: - Private

    @ObservationIgnored
    private var cancellables = Set<AnyCancellable>()
    @ObservationIgnored
    private(set) var _servicesLoaded = false

    public var servicesLoaded: Bool { _servicesLoaded }
    @ObservationIgnored
    private var _isInitializing = false

    // MARK: - Initialization

    public init(
        audioCapture: SharedAudioCapture,
        asrService: SharedASRService,
        ttsService: SharedTTSService,
        headphoneService: HeadphoneControlService,
        feedbackSounds: FeedbackSounds
    ) {
        self.audioCapture = audioCapture
        self.asrService = asrService
        self.ttsService = ttsService
        self.headphoneService = headphoneService
        self.feedbackSounds = feedbackSounds

        ttsService.audioCapture = audioCapture

        setupBindings()
    }

    // MARK: - Service Initialization

    /// Why the last initialization failed, for the FSM.
    @ObservationIgnored
    public private(set) var lastInitError: String?

    /// Loads the VAD and the speech recognition the first time and starts the audio. False when
    /// they are not working: `lastInitError` says why, for the FSM's `.initializationFailed`.
    @discardableResult
    public func initializeIfNeeded() async -> Bool {
        // Another call is already loading (a quick session change): wait for its result.
        let isWaiting = _isInitializing
        while _isInitializing {
            try? await Task.sleep(nanoseconds: 100_000_000)
            if Task.isCancelled { return false }
        }
        if _servicesLoaded { return true }
        // It failed. Without a reason, voice was turned off meanwhile: this call loads them.
        if isWaiting, lastInitError != nil { return false }

        _isInitializing = true
        lastInitError = nil

        Logger.voiceServices.info("Starting service loading")

        // Voice mode cannot work without the VAD.
        do {
            try await audioCapture.initializeVAD()
        } catch {
            Logger.voiceServices.error("Error VAD: \(error, privacy: .public)")
            if !Task.isCancelled {
                lastInitError = (error as? SpeechRecognitionProblem)?.localizedDescription ?? L10n.voiceInitFailed
            }
            _isInitializing = false
            return false
        }

        guard !Task.isCancelled else {
            _isInitializing = false
            return false
        }

        await asrService.initialize(userLanguage: CloudSettingsService.shared.ttsLanguage)

        guard !Task.isCancelled else {
            _isInitializing = false
            return false
        }

        guard asrService.isReady else {
            Logger.voiceServices.error("ASR failed to initialize: \(self.asrService.errorMessage ?? "unknown", privacy: .public)")
            lastInitError = asrService.errorMessage ?? L10n.voiceInitFailed
            _isInitializing = false
            return false
        }

        // The tones play through the capture's engine.
        feedbackSounds.configure(audioCapture: audioCapture)

        ttsService.audioCapture = audioCapture

        // Ask for the microphone when it is not granted, or startRecording fails without the
        // system's dialog ever showing. macOS forgets the permission when the build's signature
        // changes. When it is granted, this returns at once with no dialog.
        if !audioCapture.hasPermission {
            let granted = await audioCapture.requestPermission()
            guard granted else {
                Logger.voiceServices.error("Microphone permission not granted")
                lastInitError = L10n.noMicPermission
                _isInitializing = false
                return false
            }
        }

        guard !Task.isCancelled else {
            _isInitializing = false
            return false
        }

        // Start the audio engine with the VAD paused, so the ready tone plays before listening
        // begins. Paused before the start: doing it after would undo a resumeVAD from the FSM that
        // arrives during the await.
        audioCapture.pauseProcessing()
        await audioCapture.startRecording()

        guard !Task.isCancelled else {
            _ = audioCapture.stopRecording()
            _isInitializing = false
            return false
        }

        guard audioCapture.isRecording else {
            // Another app has the microphone, there is no permission, or there is no device.
            Logger.voiceServices.error("Audio engine failed to start: \(self.audioCapture.errorMessage ?? "unknown", privacy: .public)")
            lastInitError = audioCapture.errorMessage ?? L10n.voiceInitFailed
            _isInitializing = false
            return false
        }

        Logger.voiceServices.info("Audio engine started, VAD paused")

        _servicesLoaded = true
        _isInitializing = false
        Logger.voiceServices.info("Services initialized")
        return true
    }

    // MARK: - Audio Control (called by FSM via VoiceServicesAdapter)

    /// Starts the audio capture with the VAD paused until the FSM resumes it.
    public func startListening() {
        Logger.voiceServices.debug("startListening")

        guard _servicesLoaded else {
            if !_isInitializing {
                Task {
                    if await initializeIfNeeded() {
                        startListening()
                    }
                }
            }
            return
        }

        guard asrService.isReady else {
            Logger.voiceServices.debug("ASR not ready")
            return
        }

        guard audioCapture.hasPermission else {
            Logger.voiceServices.debug("No microphone permission")
            Task {
                let granted = await audioCapture.requestPermission()
                if granted {
                    permissionDenied = false
                    startListening()
                } else {
                    permissionDenied = true
                }
            }
            return
        }

        if audioCapture.isRecording {
            Logger.voiceServices.debug("Audio already recording")
            return
        }

        feedbackSounds.configure(audioCapture: audioCapture)
        ttsService.audioCapture = audioCapture

        // The VAD starts paused and the FSM resumes it after the tone. Paused here and not inside the
        // Task: a resumeVAD in the same pass (unmuting emits startVAD and resumeVAD) would run before
        // the Task and be undone, leaving the capture on with the VAD paused.
        audioCapture.pauseProcessing()
        Task {
            await audioCapture.startRecording()
            guard audioCapture.isRecording else {
                Logger.voiceServices.error("Audio failed to start correctly")
                return
            }
            Logger.voiceServices.info("Audio started, VAD paused")
        }
    }

    public func stopListening() {
        _ = audioCapture.stopRecording()
        Logger.voiceServices.info("Audio capture stopped")
    }

    public func pauseListening() {
        audioCapture.pauseProcessing()
    }

    public func resumeListening() {
        audioCapture.resumeProcessing()
    }

    /// Stops the whole voice system.
    /// - Parameter unloadModels: Whether to free the models' memory too.
    public func stopAll(unloadModels: Bool = true) {
        Logger.voiceServices.info("stopAll (unloadModels=\(unloadModels, privacy: .public))")

        ttsService.stop()

        _ = audioCapture.stopRecording()

        // The audio engine stays: recreating it gives CoreAudio HALC errors.
        if unloadModels {
            Logger.voiceServices.debug("Releasing models from memory...")
            audioCapture.unloadVAD()
            asrService.unload()
            _servicesLoaded = false
        }
    }

    /// Does nothing but log: the mute state lives in `AppState`.
    public func toggleMute() {
        Logger.voiceServices.debug("toggleMute called")
    }

    // MARK: - Permission Mode

    /// Sets the VAD for short answers (permissions).
    public func startWaitingPermission() {
        voiceConfig = .permission
        useShortWordPadding = true
        // Set contextual vocabulary for permission words
        let language = Locale.current.language.languageCode?.identifier ?? "en"
        audioCapture.setPermissionContext(language: language)
        Logger.voiceServices.debug("VAD configured for permissions (lang=\(language))")
    }

    public func stopWaitingPermission() {
        voiceConfig = .default
        useShortWordPadding = false
        audioCapture.clearPermissionContext()
        Logger.voiceServices.debug("VAD config restored")
    }

    // MARK: - Transcription

    /// Does nothing but log: the FSM handles the transcription.
    public func clearLastTranscription() {
        Logger.voiceServices.debug("clearLastTranscription called")
    }

    // MARK: - Computed Properties

    public var isReady: Bool {
        asrService.isReady && audioCapture.isVadReady
    }

    public var isInitializing: Bool {
        _isInitializing
    }

    public var hasPermission: Bool {
        audioCapture.hasPermission
    }

    public var isSpeechDetected: Bool {
        audioCapture.isSpeechDetected
    }

    // MARK: - Private Methods

    private func setupBindings() {
        // Wire audio interruption callbacks from audioCapture
        audioCapture.onAudioInterrupted = { [weak self] in
            self?.onAudioInterrupted?()
        }
        audioCapture.onAudioRecovered = { [weak self] in
            self?.onAudioRecovered?()
        }
        audioCapture.onAudioRecoveryFailed = { [weak self] reason in
            self?.onAudioRecoveryFailed?(reason)
        }
        audioCapture.onBluetoothHeadphonesLost = { [weak self] in
            self?.onBluetoothHeadphonesLost?()
        }
        audioCapture.onHearingSilenceChanged = { [weak self] hearing in
            self?.onHearingSilenceChanged?(hearing)
        }

        audioCapture.audioLevelPublisher
            .receive(on: DispatchQueue.main)
            .sink { [weak self] level in
                self?.audioLevel = level
            }
            .store(in: &cancellables)

        // Local and remote voice settings use the same notification.
        NotificationCenter.default.publisher(for: .voiceSettingsChanged)
            .receive(on: DispatchQueue.main)
            .sink { [weak self] _ in
                self?.applyVoiceSettings()
            }
            .store(in: &cancellables)

        applyVoiceSettings()
    }

    private func applyVoiceSettings() {
        let config = VoiceDetectionConfig(
            postSpeechSilenceDuration: CloudSettingsService.shared.silenceDuration,
            postSpeechSilenceDurationRecording: CloudSettingsService.shared.silenceDurationRecording
        )
        audioCapture.config = config
        Logger.voiceServices.debug("Applied config: silenceDuration=\(config.postSpeechSilenceDuration)s recording=\(String(describing: config.postSpeechSilenceDurationRecording))s")
    }
}

// MARK: - Platform-specific (macOS)

#if os(macOS)
extension VoiceServicesContainer {
    var servicesInitialized: Bool { isReady }
    var isInitializingServices: Bool { isInitializing }

    public func initializeServicesIfNeeded() async {
        await initializeIfNeeded()
    }
}
#endif

// MARK: - VoiceManagerProtocol Conformance

extension VoiceServicesContainer: VoiceManagerProtocol {
    /// Publisher for audio level changes
    public var audioLevelPublisher: AnyPublisher<Float, Never> {
        audioLevelSubject.eraseToAnyPublisher()
    }

    /// Publisher for speech detection changes
    public var isSpeechDetectedPublisher: AnyPublisher<Bool, Never> {
        audioCapture.isSpeechDetectedPublisher
    }
}
