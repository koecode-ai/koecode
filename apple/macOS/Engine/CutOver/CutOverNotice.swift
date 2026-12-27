// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AppKit

/// A notice the app shows after a cut-over: the step that failed and that it
/// runs again at the next launch, that the paired iPhones and iPads need this same
/// version, or that they must pair again because the keychain key could
/// not go to the engine.
struct CutOverNotice: Equatable, Sendable {
    enum Kind: Equatable, Sendable {
        case failed(CutOverStep)
        case updateDevices
        case pairAgain
    }

    let kind: Kind
    let title: String
    let message: String

    /// What to tell after this run: after a success, to update the paired devices and, when
    /// the key stayed behind, to pair them again, in that order (update first, then pair);
    /// nothing after a success without paired devices nor for a run the tests cut short.
    static func notices(for result: CutOverResult) -> [CutOverNotice] {
        if let failure = result.failure {
            return [CutOverNotice(kind: .failed(failure.step),
                                  title: L10n.cutOverFailedTitle,
                                  message: L10n.cutOverFailedMessage(step: failure.step.rawValue, what: failure.step.localizedName))]
        }
        guard result.succeeded else { return [] }
        var notices: [CutOverNotice] = []
        if result.hadPairedDevices {
            notices.append(CutOverNotice(kind: .updateDevices, title: L10n.cutOverUpdateDevicesTitle,
                                         message: L10n.cutOverUpdateDevicesMessage))
        }
        if result.needsRepairing {
            notices.append(CutOverNotice(kind: .pairAgain, title: L10n.cutOverRepairTitle,
                                         message: L10n.cutOverRepairMessage))
        }
        return notices
    }
}

extension CutOverStep {
    /// The step as the notices name it.
    var localizedName: String {
        switch self {
        case .legacyImport: return L10n.cutOverStepImport
        case .identity: return L10n.cutOverStepIdentity
        case .koe: return L10n.cutOverStepKoe
        case .handOver: return L10n.cutOverStepHandOver
        case .marker: return L10n.cutOverStepMarker
        }
    }
}

/// Shows the cut-over's notices once the launch has finished, one alert each, so that the app
/// can be used as soon as they are read.
@MainActor
enum CutOverNoticePresenter {
    static func present(_ notices: [CutOverNotice]) {
        guard !notices.isEmpty else { return }
        DispatchQueue.main.async {
            for notice in notices {
                let alert = NSAlert()
                alert.messageText = notice.title
                alert.informativeText = notice.message
                alert.alertStyle = .warning
                // No button added: AppKit's own «OK», already localized.
                alert.runModal()
            }
        }
    }
}
