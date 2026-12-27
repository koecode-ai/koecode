// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Measures how the live recognizer writes the names of a session, with and without the
// engine's vocabulary as contextual strings. It is built with
// the app's own SpeechContextStrings, VoiceLocalization and LiveSpeechTranscriber, so the
// context and the live configuration it measures are the app's. scripts/voice-bench.sh
// builds and runs it.
//
// Every phrase of the corpus is spoken by a system voice (`say`) into a temporary file, read
// into memory and deleted at once: no audio is kept. Each configuration then gets a fresh
// SpeechAnalyzer per phrase, as the app gets one per utterance, fed through an input
// sequence with the context set after `start`, in the app's order. Only documented Speech
// API: SpeechTranscriber, DictationTranscriber, SpeechAnalyzer, AnalysisContext and
// AssetInventory.

import AVFoundation
import Foundation
import Speech

struct Corpus: Decodable {
    struct Phrase: Decodable {
        let text: String
        let expect: [String]
    }
    struct Language: Decodable {
        let locale: String
        let voice: String
        let names: [Phrase]
        let control: [String]
    }
    let terms: String
    let languages: [Language]
}

struct TermsFile: Decodable {
    struct Vocabulary: Decodable {
        let terms: [String]
    }
    let voice_vocabulary: Vocabulary
}

enum Module: String, CaseIterable {
    case speech = "SpeechTranscriber"
    case dictation = "DictationTranscriber"
}

/// Which reporting options SpeechTranscriber runs with: the app's (LiveSpeechTranscriber, the
/// default), or one of the candidates it is compared with.
enum PresetChoice: String, CaseIterable {
    /// LiveSpeechTranscriber.preset, from the app's own file.
    case app
    /// Volatile results only.
    case volatile
    /// Apple's preset for live audio, `SpeechTranscriber.Preset.progressiveTranscription`.
    case progressive

    var preset: SpeechTranscriber.Preset {
        switch self {
        case .app: return LiveSpeechTranscriber.preset
        case .volatile:
            return SpeechTranscriber.Preset(transcriptionOptions: [], reportingOptions: [.volatileResults], attributeOptions: [])
        case .progressive: return .progressiveTranscription
        }
    }

    var summary: String {
        let p = preset
        return "\(rawValue): transcription \(p.transcriptionOptions), reporting \(p.reportingOptions), attributes \(p.attributeOptions)"
    }
}

struct Configuration {
    let module: Module
    let withTerms: Bool
    var label: String { "\(module.rawValue) \(withTerms ? "with terms" : "no terms")" }
}

/// What one analyzer gave for one phrase.
struct Transcript {
    var finals: [String] = []
    var lastVolatile = ""
    var volatileCount = 0
    /// Seconds from the first audio fed to the first non-empty volatile result.
    var firstVolatile: Double?
    /// Seconds from the end of the audio to the end of the results (finalize included).
    var drain: Double = 0
    /// Every result as the app shows it (the final segments and the newest partial one), with
    /// the seconds since the first audio fed: what the provisional bubble draws, and when.
    var timeline: [(time: Double, text: String)] = []
    /// When each chunk of audio was fed, in the same seconds.
    var fedAt: [Double] = []
    var text: String {
        let final = finals.joined(separator: " ").trimmingCharacters(in: .whitespaces)
        return final.isEmpty ? lastVolatile : final
    }
    var finalArrived: Bool { !finals.joined().trimmingCharacters(in: .whitespaces).isEmpty }
}

struct Failure: Error, CustomStringConvertible {
    let description: String
}

// MARK: - Scoring

enum Score {
    /// Lowercased words, punctuation taken out (apostrophes and hyphens inside a word stay).
    static func words(_ text: String) -> [String] {
        var cleaned = ""
        for scalar in text.lowercased().unicodeScalars {
            if CharacterSet.letters.contains(scalar) || CharacterSet.decimalDigits.contains(scalar)
                || scalar == "'" || scalar == "’" || scalar == "-" {
                cleaned.unicodeScalars.append(scalar)
            } else {
                cleaned.append(" ")
            }
        }
        return cleaned.split(separator: " ").map { String($0).trimmingCharacters(in: CharacterSet(charactersIn: "-'’")) }
            .filter { !$0.isEmpty }
    }

    /// Word-level edit distance.
    static func errors(reference: [String], hypothesis: [String]) -> Int {
        if reference.isEmpty { return hypothesis.count }
        var previous = Array(0...hypothesis.count)
        for (i, r) in reference.enumerated() {
            var current = [i + 1] + Array(repeating: 0, count: hypothesis.count)
            for (j, h) in hypothesis.enumerated() {
                current[j + 1] = min(previous[j + 1] + 1, current[j] + 1, previous[j] + (r == h ? 0 : 1))
            }
            previous = current
        }
        return previous[hypothesis.count]
    }

    /// How many of `expect` the transcript has with the expected spelling, ignoring case: each
    /// name as whole words («Koe» is not found inside «KoeCode»), as many times as expected.
    static func namesHit(expect: [String], transcript: String) -> Int {
        let said = words(transcript)
        var counts: [String: Int] = [:]
        for name in expect { counts[name.lowercased(), default: 0] += 1 }
        var hits = 0
        for (name, wanted) in counts {
            let target = words(name)
            guard !target.isEmpty, said.count >= target.count else { continue }
            var found = 0
            var i = 0
            while i + target.count <= said.count {
                if Array(said[i..<(i + target.count)]) == target {
                    found += 1
                    i += target.count
                } else {
                    i += 1
                }
            }
            hits += min(found, wanted)
        }
        return hits
    }

    static func punctuated(_ text: String) -> Bool {
        text.unicodeScalars.contains { ".,;:?!¿¡".unicodeScalars.contains($0) }
    }
}

// MARK: - Audio

enum Audio {
    /// The phrase spoken by `voice` as 16 kHz mono, with half a second of silence after it so
    /// the recognizer hears the end as the app's voice activity detection would give it.
    static func synthesize(_ text: String, voice: String, scratch: URL) throws -> AVAudioPCMBuffer {
        let file = scratch.appendingPathComponent(UUID().uuidString + ".wav")
        defer { try? FileManager.default.removeItem(at: file) }
        let say = Process()
        say.executableURL = URL(fileURLWithPath: "/usr/bin/say")
        say.arguments = ["-v", voice, "-o", file.path, "--file-format=WAVE", "--data-format=LEI16@16000", text]
        try say.run()
        say.waitUntilExit()
        guard say.terminationStatus == 0 else { throw Failure(description: "say failed for voice \(voice)") }
        let audio = try AVAudioFile(forReading: file)
        let frames = AVAudioFrameCount(audio.length)
        let silence = AVAudioFrameCount(audio.processingFormat.sampleRate / 2)
        guard let buffer = AVAudioPCMBuffer(pcmFormat: audio.processingFormat, frameCapacity: frames + silence) else {
            throw Failure(description: "no buffer")
        }
        try audio.read(into: buffer)
        if let channels = buffer.floatChannelData {
            for c in 0..<Int(buffer.format.channelCount) {
                for i in Int(buffer.frameLength)..<Int(frames + silence) { channels[c][i] = 0 }
            }
        }
        buffer.frameLength = frames + silence
        return buffer
    }

    /// `buffer` converted to `format` and cut in chunks of a tenth of a second, as the app's
    /// tap hands it over.
    static func chunks(_ buffer: AVAudioPCMBuffer, format: AVAudioFormat) throws -> [AVAudioPCMBuffer] {
        let converted: AVAudioPCMBuffer
        if buffer.format == format {
            converted = buffer
        } else {
            guard let converter = AVAudioConverter(from: buffer.format, to: format) else {
                throw Failure(description: "no converter to \(format)")
            }
            let capacity = AVAudioFrameCount(Double(buffer.frameLength) * format.sampleRate / buffer.format.sampleRate) + 1024
            guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: capacity) else { throw Failure(description: "no buffer") }
            var given = false
            var error: NSError?
            converter.convert(to: out, error: &error) { _, status in
                if given {
                    status.pointee = .endOfStream
                    return nil
                }
                given = true
                status.pointee = .haveData
                return buffer
            }
            if let error { throw error }
            converted = out
        }
        let step = AVAudioFrameCount(format.sampleRate / 10)
        var result: [AVAudioPCMBuffer] = []
        var start: AVAudioFrameCount = 0
        while start < converted.frameLength {
            let count = min(step, converted.frameLength - start)
            guard let chunk = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: count) else { break }
            chunk.frameLength = count
            let bytesPerFrame = Int(format.streamDescription.pointee.mBytesPerFrame)
            for b in 0..<Int(format.isInterleaved ? 1 : format.channelCount) {
                let src = UnsafeMutableAudioBufferListPointer(converted.mutableAudioBufferList)[b]
                let dst = UnsafeMutableAudioBufferListPointer(chunk.mutableAudioBufferList)[b]
                memcpy(dst.mData!, src.mData!.advanced(by: Int(start) * bytesPerFrame), Int(count) * bytesPerFrame)
            }
            result.append(chunk)
            start += count
        }
        return result
    }
}

// MARK: - Recognition

final class Clock: @unchecked Sendable {
    private let lock = NSLock()
    private var origin = Date()
    func reset() { lock.lock(); origin = Date(); lock.unlock() }
    func now() -> Double { lock.lock(); defer { lock.unlock() }; return Date().timeIntervalSince(origin) }
}

enum Recognizer {
    /// The SpeechTranscriber preset of this run (`--preset`); the app's unless asked otherwise.
    nonisolated(unsafe) static var preset = PresetChoice.app

    static func module(_ module: Module, locale: Locale) -> any SpeechModule {
        switch module {
        case .speech:
            // The app's live configuration, from the app's own file, unless --preset names a candidate.
            return preset == .app ? LiveSpeechTranscriber.make(locale: locale)
                : SpeechTranscriber(locale: locale, preset: preset.preset)
        case .dictation:
            return DictationTranscriber(locale: locale, contentHints: [], transcriptionOptions: [.punctuation],
                                        reportingOptions: [.volatileResults], attributeOptions: [])
        }
    }

    /// Installs the model of `module` for `locale` when it is missing, and reserves the locale.
    static func prepare(_ module: Module, locale: Locale) async throws -> Locale {
        let supported: Locale?
        switch module {
        case .speech: supported = await SpeechTranscriber.supportedLocale(equivalentTo: locale)
        case .dictation: supported = await DictationTranscriber.supportedLocale(equivalentTo: locale)
        }
        guard let supported else { throw Failure(description: "\(module.rawValue) does not support \(locale.identifier)") }
        let transcriber = Self.module(module, locale: supported)
        if let request = try await AssetInventory.assetInstallationRequest(supporting: [transcriber]) {
            FileHandle.standardError.write("Asking AssetInventory to install or update the \(module.rawValue) model for \(supported.identifier)…\n".data(using: .utf8)!)
            try await request.downloadAndInstall()
        }
        _ = try? await AssetInventory.reserve(locale: supported)
        return supported
    }

    static func transcribe(_ audio: AVAudioPCMBuffer, module kind: Module, locale: Locale, context: [String],
                           realtime: Bool) async throws -> Transcript {
        let module = Self.module(kind, locale: locale)
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [module]) else {
            throw Failure(description: "no audio format for \(kind.rawValue)")
        }
        let chunks = try Audio.chunks(audio, format: format)
        let clock = Clock()
        let (input, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        let analyzer = SpeechAnalyzer(modules: [module])

        let results = Task { () throws -> Transcript in
            var transcript = Transcript()
            func take(_ text: String, final: Bool) {
                let now = clock.now()
                if final {
                    transcript.finals.append(text)
                    transcript.lastVolatile = ""
                } else {
                    transcript.volatileCount += 1
                    transcript.lastVolatile = text
                    if transcript.firstVolatile == nil, !text.trimmingCharacters(in: .whitespaces).isEmpty {
                        transcript.firstVolatile = now
                    }
                }
                // As SharedAudioCapture composes it for LiveTranscript.
                let shown = (transcript.finals.joined(separator: " ") + " " + transcript.lastVolatile)
                    .trimmingCharacters(in: .whitespaces)
                transcript.timeline.append((now, shown))
            }
            switch module {
            case let speech as SpeechTranscriber:
                for try await r in speech.results { take(String(r.text.characters), final: r.isFinal) }
            case let dictation as DictationTranscriber:
                for try await r in dictation.results { take(String(r.text.characters), final: r.isFinal) }
            default:
                break
            }
            return transcript
        }

        try await analyzer.start(inputSequence: input)
        if !context.isEmpty {
            let analysisContext = AnalysisContext()
            analysisContext.contextualStrings = [.general: context]
            try await analyzer.setContext(analysisContext)
        }
        clock.reset()
        var fedAt: [Double] = []
        for chunk in chunks {
            fedAt.append(clock.now())
            continuation.yield(AnalyzerInput(buffer: chunk))
            if realtime { try await Task.sleep(nanoseconds: 100_000_000) }
        }
        let audioEnd = clock.now()
        continuation.finish()
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        var transcript = try await results.value
        transcript.drain = clock.now() - audioEnd
        transcript.fedAt = fedAt
        return transcript
    }
}

extension Array {
    func asyncMap<T>(_ transform: (Element) async throws -> T) async rethrows -> [T] {
        var out: [T] = []
        for element in self { out.append(try await transform(element)) }
        return out
    }
}

// MARK: - Latency

enum Latency {
    /// When each word of the phrase ends in the audio, in seconds: from a separate pass with
    /// `.audioTimeRange` and no partial results, so the configuration measured stays the app's.
    static func wordEnds(_ audio: AVAudioPCMBuffer, locale: Locale) async throws -> [Double] {
        let transcriber = SpeechTranscriber(locale: locale, preset: SpeechTranscriber.Preset(
            transcriptionOptions: [], reportingOptions: [], attributeOptions: [.audioTimeRange]))
        guard let format = await SpeechAnalyzer.bestAvailableAudioFormat(compatibleWith: [transcriber]) else {
            throw Failure(description: "no audio format for the timing pass")
        }
        let chunks = try Audio.chunks(audio, format: format)
        let (input, continuation) = AsyncStream<AnalyzerInput>.makeStream()
        let analyzer = SpeechAnalyzer(modules: [transcriber])
        let results = Task { () throws -> [Double] in
            var ends: [Double] = []
            for try await result in transcriber.results where result.isFinal {
                for run in result.text.runs {
                    guard let range = run.audioTimeRange else { continue }
                    let words = Score.words(String(result.text[run.range].characters))
                    ends += Array(repeating: range.end.seconds, count: words.count)
                }
            }
            return ends
        }
        try await analyzer.start(inputSequence: input)
        for chunk in chunks { continuation.yield(AnalyzerInput(buffer: chunk)) }
        continuation.finish()
        try await analyzer.finalizeAndFinishThroughEndOfInput()
        return try await results.value
    }

    /// For each word, the seconds from the moment its end was fed to the analyzer to the first
    /// result that shows that many words: how late the bubble writes it.
    static func wordLags(_ t: Transcript, wordEnds: [Double]) -> [Double] {
        guard !t.fedAt.isEmpty else { return [] }
        var lags: [Double] = []
        var next = 0
        for entry in t.timeline {
            let shown = Score.words(entry.text).count
            while next < min(shown, wordEnds.count) {
                let chunk = min(t.fedAt.count - 1, max(0, Int((wordEnds[next] * 10).rounded(.up)) - 1))
                lags.append(max(0, entry.time - t.fedAt[chunk]))
                next += 1
            }
        }
        return lags
    }

    /// The longest wait, while the audio is fed, between one change of the shown text and the
    /// next (from the first audio to the first words included).
    static func longestStill(_ t: Transcript) -> Double {
        guard let audioEnd = t.fedAt.last else { return 0 }
        var last = 0.0
        var shown = ""
        var longest = 0.0
        for entry in t.timeline where entry.text != shown {
            longest = max(longest, min(entry.time, audioEnd) - last)
            last = entry.time
            shown = entry.text
            if entry.time > audioEnd { break }
        }
        return max(longest, audioEnd - last)
    }
}

// MARK: - Report

struct Tally {
    var namesHit = 0
    var namesTotal = 0
    var controlErrors = 0
    var controlWords = 0
    var firstVolatile: [Double] = []
    var volatileCounts: [Int] = []
    var drains: [Double] = []
    var wordLags: [Double] = []
    var longestStill: [Double] = []
    var punctuated = 0
    var finalsArrived = 0
    var phrases = 0
    var namesPercent: Double { namesTotal == 0 ? 0 : 100 * Double(namesHit) / Double(namesTotal) }
    var wer: Double { controlWords == 0 ? 0 : 100 * Double(controlErrors) / Double(controlWords) }
}

func median(_ values: [Double]) -> Double {
    guard !values.isEmpty else { return .nan }
    let sorted = values.sorted()
    return sorted.count % 2 == 1 ? sorted[sorted.count / 2] : (sorted[sorted.count / 2 - 1] + sorted[sorted.count / 2]) / 2
}

func percentile(_ values: [Double], _ p: Double) -> Double {
    guard !values.isEmpty else { return .nan }
    let sorted = values.sorted()
    return sorted[min(sorted.count - 1, Int((p * Double(sorted.count)).rounded(.up)) - 1)]
}

func f1(_ value: Double) -> String { String(format: "%.1f", value) }
func f2(_ value: Double) -> String { String(format: "%.2f", value) }

@main
struct VoiceBench {
    static func main() async {
        do {
            try await run()
        } catch {
            FileHandle.standardError.write("voice-bench: \(error)\n".data(using: .utf8)!)
            exit(1)
        }
    }

    static func run() async throws {
        var args = Array(CommandLine.arguments.dropFirst())
        func option(_ name: String) -> String? {
            guard let i = args.firstIndex(of: name), i + 1 < args.count else { return nil }
            let value = args[i + 1]
            args.removeSubrange(i...(i + 1))
            return value
        }
        let realtime = args.contains("--realtime")
        let verbose = args.contains("--verbose")
        let runs = Int(option("--runs") ?? "1") ?? 1
        let onlyLocale = option("--locale")
        let onlyModule = option("--module").flatMap { name in Module.allCases.first { $0.rawValue == name } }
        let onlyTerms = option("--terms").map { $0 == "on" }
        let long = args.contains("--long")
        let timelineDir = option("--timeline").map { URL(fileURLWithPath: $0, isDirectory: true) }
        if let name = option("--preset") {
            guard let choice = PresetChoice(rawValue: name) else {
                throw Failure(description: "--preset is one of \(PresetChoice.allCases.map(\.rawValue).joined(separator: ", "))")
            }
            Recognizer.preset = choice
        }
        guard let corpusPath = option("--corpus") else { throw Failure(description: "--corpus <corpus.json> is required") }
        let corpusURL = URL(fileURLWithPath: corpusPath)
        let corpus = try JSONDecoder().decode(Corpus.self, from: Data(contentsOf: corpusURL))
        let termsURL = corpusURL.deletingLastPathComponent().appendingPathComponent(corpus.terms)
        let terms = try JSONDecoder().decode(TermsFile.self, from: Data(contentsOf: termsURL)).voice_vocabulary.terms
        // The context of an utterance in normal mode, composed as the app composes it.
        let context = SpeechContextStrings.compose(permissionWords: [], sessionTerms: terms)

        let scratch = FileManager.default.temporaryDirectory.appendingPathComponent("voice-bench-\(UUID().uuidString)")
        try FileManager.default.createDirectory(at: scratch, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: scratch) }

        let process = ProcessInfo.processInfo
        print("voice-bench \(ISO8601DateFormatter().string(from: Date()))")
        print("macOS \(process.operatingSystemVersionString); context: \(context.count) strings from \(corpus.terms) (\(terms.count) terms)")
        print("mode: \(realtime || long ? "real time (audio fed at its own pace)" : "fast (audio fed at once)")\(long ? ", long dictation" : ""); runs: \(runs)")
        print("SpeechTranscriber preset \(Recognizer.preset.summary)")

        if long {
            try await runLong(corpus: corpus, context: context, scratch: scratch, runs: runs, onlyLocale: onlyLocale,
                              onlyTerms: onlyTerms, timelineDir: timelineDir, verbose: verbose)
            return
        }

        let configurations = Module.allCases.filter { onlyModule == nil || $0 == onlyModule }
            .flatMap { [Configuration(module: $0, withTerms: false), Configuration(module: $0, withTerms: true)] }
            .filter { onlyTerms == nil || $0.withTerms == onlyTerms }
        var summary: [String: [Tally]] = [:]

        for language in corpus.languages where onlyLocale == nil || language.locale == onlyLocale {
            let wanted = Locale(identifier: language.locale)
            var locales: [Module: Locale] = [:]
            for module in Set(configurations.map(\.module)) {
                locales[module] = try await Recognizer.prepare(module, locale: wanted)
            }
            // Spoken once; the same samples go to every configuration and run.
            let names = try language.names.map { try Audio.synthesize($0.text, voice: language.voice, scratch: scratch) }
            let control = try language.control.map { try Audio.synthesize($0, voice: language.voice, scratch: scratch) }
            print("\n## \(language.locale), voice «\(language.voice)», \(language.names.count) phrases with names, \(language.control.count) control")
            // When each word ends, for the word lags of the real-time runs.
            var namesEnds: [[Double]] = []
            var controlEnds: [[Double]] = []
            if realtime, let locale = locales[.speech] ?? locales.values.first {
                namesEnds = try await names.asyncMap { try await Latency.wordEnds($0, locale: locale) }
                controlEnds = try await control.asyncMap { try await Latency.wordEnds($0, locale: locale) }
            }

            for run in 1...runs {
                for configuration in configurations {
                    let locale = locales[configuration.module]!
                    let strings = configuration.withTerms ? context : []
                    var tally = Tally()
                    var lines: [String] = []
                    for (index, (phrase, audio)) in zip(language.names, names).enumerated() {
                        let t = try await Recognizer.transcribe(audio, module: configuration.module, locale: locale, context: strings, realtime: realtime)
                        if realtime {
                            tally.wordLags += Latency.wordLags(t, wordEnds: namesEnds[index])
                            tally.longestStill.append(Latency.longestStill(t))
                        }
                        let hit = Score.namesHit(expect: phrase.expect, transcript: t.text)
                        tally.namesHit += hit
                        tally.namesTotal += phrase.expect.count
                        record(t, into: &tally)
                        lines.append("  names \(hit)/\(phrase.expect.count): \(t.text)")
                    }
                    for (index, (text, audio)) in zip(language.control, control).enumerated() {
                        let t = try await Recognizer.transcribe(audio, module: configuration.module, locale: locale, context: strings, realtime: realtime)
                        if realtime {
                            tally.wordLags += Latency.wordLags(t, wordEnds: controlEnds[index])
                            tally.longestStill.append(Latency.longestStill(t))
                        }
                        let reference = Score.words(text)
                        let errors = Score.errors(reference: reference, hypothesis: Score.words(t.text))
                        tally.controlErrors += errors
                        tally.controlWords += reference.count
                        record(t, into: &tally)
                        lines.append("  control \(errors)/\(reference.count) errors: \(t.text)")
                    }
                    summary["\(language.locale)|\(configuration.label)", default: []].append(tally)
                    var line = "run \(run) | \(configuration.label) | names \(tally.namesHit)/\(tally.namesTotal) (\(f1(tally.namesPercent)) %) | control WER \(f1(tally.wer)) % (\(tally.controlErrors)/\(tally.controlWords))"
                    line += " | punctuated \(tally.punctuated)/\(tally.phrases) | final result \(tally.finalsArrived)/\(tally.phrases)"
                    if realtime {
                        line += " | first partial median \(f2(median(tally.firstVolatile))) s | partials per phrase median \(f1(median(tally.volatileCounts.map(Double.init))))"
                        line += " | drain after audio median \(f2(median(tally.drains))) s"
                        line += " | word lag median \(f2(median(tally.wordLags))) s, p90 \(f2(percentile(tally.wordLags, 0.9))) s"
                        line += " | longest still text median \(f2(median(tally.longestStill))) s, max \(f2(tally.longestStill.max() ?? .nan)) s"
                    }
                    print(line)
                    if verbose { lines.forEach { print($0) } }
                }
            }
        }

        print("\n## Summary (mean over runs, [min–max])")
        for key in summary.keys.sorted() {
            let tallies = summary[key]!
            let names = tallies.map(\.namesPercent)
            let wer = tallies.map(\.wer)
            let parts = key.split(separator: "|")
            print("\(parts[0]) | \(parts[1]) | names \(f1(names.reduce(0, +) / Double(names.count))) % [\(f1(names.min()!))–\(f1(names.max()!))] | control WER \(f1(wer.reduce(0, +) / Double(wer.count))) % [\(f1(wer.min()!))–\(f1(wer.max()!))]")
        }
    }

    /// One long dictation per language: every phrase of the corpus, names and control, said in
    /// one go and fed in real time to one SpeechTranscriber analyzer, as the app's single
    /// utterance analyzer gets a user who dictates without stopping. Reports how late the words
    /// show and how long the text stays still, with the names and the word error rate of the
    /// whole passage (names included, so only to compare configurations).
    static func runLong(corpus: Corpus, context: [String], scratch: URL, runs: Int, onlyLocale: String?,
                        onlyTerms: Bool?, timelineDir: URL?, verbose: Bool) async throws {
        for language in corpus.languages where onlyLocale == nil || language.locale == onlyLocale {
            let locale = try await Recognizer.prepare(.speech, locale: Locale(identifier: language.locale))
            let passage = (language.names.map(\.text) + language.control).joined(separator: " ")
            let expect = language.names.flatMap(\.expect)
            let audio = try Audio.synthesize(passage, voice: language.voice, scratch: scratch)
            let seconds = Double(audio.frameLength) / audio.format.sampleRate
            let ends = try await Latency.wordEnds(audio, locale: locale)
            print("\n## \(language.locale), voice «\(language.voice)», long dictation: \(Score.words(passage).count) words, \(f1(seconds)) s of audio")
            for run in 1...runs {
                for withTerms in [false, true] where onlyTerms == nil || onlyTerms == withTerms {
                    let t = try await Recognizer.transcribe(audio, module: .speech, locale: locale,
                                                            context: withTerms ? context : [], realtime: true)
                    let lags = Latency.wordLags(t, wordEnds: ends)
                    let reference = Score.words(passage)
                    let errors = Score.errors(reference: reference, hypothesis: Score.words(t.text))
                    let shown = t.timeline.map(\.text)
                    let changes = zip(shown, [""] + shown).filter { $0 != $1 }.count
                    var line = "run \(run) | \(withTerms ? "with terms" : "no terms") | names \(Score.namesHit(expect: expect, transcript: t.text))/\(expect.count)"
                    line += " | WER \(f1(100 * Double(errors) / Double(reference.count))) % (\(errors)/\(reference.count))"
                    line += " | first partial \(f2(t.firstVolatile ?? .nan)) s | text changes \(changes)"
                    line += " | word lag median \(f2(median(lags))) s, p90 \(f2(percentile(lags, 0.9))) s, max \(f2(lags.max() ?? .nan)) s"
                    line += " | longest still text \(f2(Latency.longestStill(t))) s | drain \(f2(t.drain)) s"
                    print(line)
                    if verbose { print("  \(t.text)") }
                    if let timelineDir, run == 1 {
                        try FileManager.default.createDirectory(at: timelineDir, withIntermediateDirectories: true)
                        let entries = t.timeline.map { ["t": String(format: "%.2f", $0.time), "text": $0.text] }
                        let body: [String: Any] = ["locale": language.locale, "preset": Recognizer.preset.rawValue,
                                                   "terms": withTerms, "audio_seconds": seconds,
                                                   "timeline": entries]
                        let name = "\(language.locale)-\(Recognizer.preset.rawValue)-\(withTerms ? "terms" : "noterms").json"
                        try JSONSerialization.data(withJSONObject: body, options: [.prettyPrinted, .sortedKeys])
                            .write(to: timelineDir.appendingPathComponent(name))
                    }
                }
            }
        }
    }

    static func record(_ t: Transcript, into tally: inout Tally) {
        tally.phrases += 1
        if Score.punctuated(t.text) { tally.punctuated += 1 }
        if t.finalArrived { tally.finalsArrived += 1 }
        if let first = t.firstVolatile { tally.firstVolatile.append(first) }
        tally.volatileCounts.append(t.volatileCount)
        tally.drains.append(t.drain)
    }
}
