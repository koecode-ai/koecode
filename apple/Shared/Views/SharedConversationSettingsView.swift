// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

public struct SharedConversationSettingsView: View {
    @Environment(SharedTTSService.self) private var tts
    @Environment(CloudSettingsService.self) private var cloud
    @AppStorage(LaunchVoice.key) private var startWithVoice = false
    @State private var languages: [(code: String, name: String)] = []
    @State private var feedbackDraft: Float?
    @State private var toolDraft: Float?
    @State private var processingDraft: Float?
    @State private var showingTest = false

    public init() {}

    public var body: some View {
        @Bindable var settings = cloud
        @Bindable var speech = tts

        Form {
            Section {
                if languages.isEmpty {
                    ProgressView(L10n.loadingVoices)
                } else {
                    Picker(selection: $speech.selectedLanguage) {
                        ForEach(languages, id: \.code) { language in
                            Text(language.name).tag(language.code)
                        }
                    } label: {
                        title(L10n.languageHeader, L10n.conversationLanguageHint)
                    }
                    .pickerStyle(.menu)
                }
                SharedSettingToggleRow(title: L10n.conversationTransfer, description: L10n.conversationTransferHint,
                                       isOn: $settings.voiceHandoff)
                SharedSettingToggleRow(title: L10n.conversationHeadphones, description: L10n.conversationHeadphonesHint,
                                       isOn: $settings.stopVoiceOnHeadphonesLoss)
                SharedSettingToggleRow(title: L10n.conversationLaunch, description: L10n.conversationLaunchHint,
                                       isOn: $startWithVoice)
            } header: {
                Label(L10n.voiceMode, systemImage: "waveform")
            }

            Section {
                sliderRow {
                    title(L10n.conversationSilence, L10n.conversationSilenceHint)
                } reading: {
                    Text(cloud.silenceDuration.formatted(.number.precision(.fractionLength(1))) + " s")
                        .monospacedDigit()
                } control: {
                    SettingsSlider(value: $settings.silenceDuration, bounds: 0.5...3, step: 0.1)
                        .accessibilityLabel(L10n.conversationSilence)
                        .onChange(of: cloud.silenceDuration) { _, _ in
                            NotificationCenter.default.post(name: .voiceSettingsChanged, object: nil)
                        }
                }
                SharedSettingToggleRow(title: L10n.conversationTranscript, description: L10n.conversationTranscriptHint,
                                       isOn: $settings.showLiveTranscript)
                HStack {
                    title(L10n.conversationCheck, L10n.conversationCheckHint)
                    Spacer()
                    Button(L10n.conversationTry) { showingTest = true }
                        .buttonStyle(.bordered)
                }
            } header: {
                Label(L10n.conversationInput, systemImage: "mic")
            }

            Section {
                if tts.isVoicesReady && tts.isTtsAvailable {
                    voicePicker($speech.selectedVoice, koe: false)
                    voicePicker($speech.koeVoice, koe: true)
                    HStack {
                        Text(L10n.speed)
                        SettingsSlider(value: $speech.voiceSpeed, bounds: 0.5...2, step: 0.1)
                            .accessibilityLabel(L10n.speed)
                        Text(tts.voiceSpeed.formatted(.number.precision(.fractionLength(1))) + "×")
                            .monospacedDigit()
                    }
                }
                SharedSettingToggleRow(title: L10n.conversationRead, description: L10n.conversationReadHint,
                                       isOn: $settings.autoReadLastMessage)
            } header: {
                Label(L10n.conversationReply, systemImage: "speaker.wave.2")
            } footer: {
                #if os(macOS)
                Text(L10n.conversationMacVoices)
                #else
                Text(L10n.downloadVoicesHint)
                #endif
            }

            Section {
                SharedSettingToggleRow(title: L10n.conversationTones, description: L10n.conversationTonesHint,
                                       isOn: $settings.feedbackEnabled)
                if cloud.feedbackEnabled {
                    volume(L10n.conversationSpeechVolume, $settings.feedbackVolume, $feedbackDraft)
                    volume(L10n.conversationToolVolume, $settings.toolVolume, $toolDraft)
                    volume(L10n.conversationWorkVolume, $settings.processingVolume, $processingDraft)
                }
                SharedSettingToggleRow(title: L10n.conversationNotify, description: L10n.conversationNotifyHint,
                                       isOn: $settings.backgroundSessionReadyTone)
            } header: {
                Label(L10n.conversationSounds, systemImage: "bell")
            }
        }
        .formStyle(.grouped)
        #if os(macOS)
        .scrollContentBackground(.hidden)
        #endif
        .task {
            await tts.warmUpVoices()
            languages = await SpeechLocaleResolver.unifiedLanguages()
        }
        .sheet(isPresented: $showingTest) { ConversationVoiceTest() }
    }

    private func title(_ text: String, _ detail: String) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(text)
            Text(detail).font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }

    private func voicePicker(_ selection: Binding<String>, koe: Bool) -> some View {
        HStack {
            if koe {
                title(L10n.koeVoice, L10n.conversationKoeHint)
            } else {
                Text(L10n.voice)
            }
            Spacer(minLength: 4)
            Picker(koe ? L10n.koeVoice : L10n.voice, selection: selection) {
                if koe { Text(L10n.conversationSame).tag("") }
                ForEach(tts.currentAvailableVoices) { voice in
                    Text(voice.name).tag(voice.id)
                }
            }
            .labelsHidden()
            .pickerStyle(.menu)
            .layoutPriority(1)
            Button {
                if tts.isSpeaking {
                    tts.stop()
                } else {
                    tts.speak(Spoken.testPhrase(language: tts.selectedLanguage), asKoe: koe)
                }
            } label: {
                Image(systemName: tts.isSpeaking ? "stop.fill" : "play.fill")
                    #if os(iOS)
                    .frame(width: 36, height: 44)
                    .contentShape(Rectangle())
                    #endif
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(tts.isSpeaking ? L10n.stop : (koe ? L10n.testKoeVoice : L10n.testVoice))
        }
    }

    private func sliderRow<Title: View, Reading: View, Control: View>(
        @ViewBuilder title: () -> Title, @ViewBuilder reading: () -> Reading,
        @ViewBuilder control: () -> Control
    ) -> some View {
        #if os(macOS)
        HStack {
            title()
            Spacer()
            control().frame(width: 140)
            reading().frame(minWidth: 48, alignment: .trailing)
        }
        #else
        VStack {
            HStack {
                title()
                Spacer()
                reading()
            }
            control()
        }
        #endif
    }

    private func volume(_ label: String, _ value: Binding<Float>, _ draft: Binding<Float?>) -> some View {
        sliderRow {
            Text(label)
        } reading: {
            Text(draft.wrappedValue ?? value.wrappedValue, format: .percent.precision(.fractionLength(0)))
                .foregroundStyle(.secondary).monospacedDigit()
        } control: {
            SettingsSlider(value: value, bounds: 0...1, step: 0.05, draft: draft)
                .accessibilityLabel(label)
        }
    }
}

private struct ConversationVoiceTest: View {
    @Environment(SharedServices.self) private var services
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack {
            VoiceTestView(audioCapture: services.audioCapture, asrService: services.asrService,
                          ttsService: services.ttsService, canContinue: .constant(false), isCompleted: .constant(false))
            Button(L10n.done) { dismiss() }
                .keyboardShortcut(.cancelAction)
        }
        .padding()
        #if os(macOS)
        .frame(width: 480, height: 560)
        #endif
    }
}

/// A stepped Slider draws a tick at every stop, even on the shortest sound controls.
/// Keep its track continuous and snap both dragging and assistive adjustments.
struct SettingsSlider<Value: BinaryFloatingPoint>: View where Value.Stride: BinaryFloatingPoint {
    let value: Binding<Value>
    let bounds: ClosedRange<Value>
    let step: Value
    var draft: Binding<Value?>? = nil

    private var displayed: Value { draft?.wrappedValue ?? value.wrappedValue }

    func editingChanged(_ editing: Bool) {
        guard !editing, let draft, let final = draft.wrappedValue else { return }
        draft.wrappedValue = nil
        if final != value.wrappedValue { value.wrappedValue = final }
    }

    func set(_ proposed: Value) {
        let scale = 1 / step
        let snapped = (proposed * scale).rounded() / scale
        let next = min(bounds.upperBound, max(bounds.lowerBound, snapped))
        guard next != displayed else { return }
        if let draft { draft.wrappedValue = next }
        else { value.wrappedValue = next }
    }

    func adjust(_ direction: AccessibilityAdjustmentDirection) {
        defer { editingChanged(false) }
        switch direction {
        case .increment: set(displayed + step)
        case .decrement: set(displayed - step)
        @unknown default: break
        }
    }

    var body: some View {
        Slider(value: Binding(get: { displayed }, set: set), in: bounds, onEditingChanged: editingChanged)
            .accessibilityAdjustableAction(adjust)
    }
}
