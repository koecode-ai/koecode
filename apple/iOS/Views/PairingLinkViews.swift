// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import AVFoundation
import SwiftUI
import UIKit
import Vision
import VisionKit

/// What every pairing screen does around the flow: counts itself on show (so the app does not
/// open another screen for an offered link), takes a link the app was asked to open, clears the
/// PIN typed when it was wrong, and leaves nothing behind when it goes.
struct PairingScreenModifier: ViewModifier {
    @Binding var pin: String
    var pinFocused: FocusState<Bool>.Binding
    /// Before an offered link is shown: the screen goes back to where a link is confirmed.
    var onOfferedLink: () -> Void

    @Environment(EnginePairingFlow.self) private var pairingFlow

    func body(content: Content) -> some View {
        content
            .onAppear {
                pairingFlow.visibleScreens += 1
            }
            .onDisappear {
                pairingFlow.visibleScreens -= 1
                pairingFlow.cancelPendingLink()
                pairingFlow.cancel()
            }
            .onChange(of: pairingFlow.offeredLinkText, initial: true) { _, offered in
                guard offered != nil, let text = pairingFlow.takeOfferedLink() else { return }
                onOfferedLink()
                pairingFlow.offerLink(text)
            }
            .onChange(of: pairingFlow.pinError) { _, error in
                // A wrong PIN is asked again on the same connection.
                guard error != nil else { return }
                pin = ""
                pinFocused.wrappedValue = true
            }
    }
}

extension View {
    func pairingScreen(pin: Binding<String>, pinFocused: FocusState<Bool>.Binding,
                       onOfferedLink: @escaping () -> Void) -> some View {
        modifier(PairingScreenModifier(pin: pin, pinFocused: pinFocused, onOfferedLink: onOfferedLink))
    }
}

/// The background of the onboarding.
struct PairingBackground: View {
    var body: some View {
        ZStack {
            Color(.systemBackground)
            RadialGradient(
                colors: [Color.blue.opacity(0.12), .clear],
                center: .topLeading,
                startRadius: 0,
                endRadius: 300
            )
            RadialGradient(
                colors: [Color.purple.opacity(0.08), .clear],
                center: .bottomTrailing,
                startRadius: 0,
                endRadius: 250
            )
        }
        .ignoresSafeArea()
    }
}

/// The Mac being paired with: chosen from the list, typed, or named by a link.
struct PairingMacCard: View {
    let name: String

    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: "laptopcomputer").font(.system(size: 24)).foregroundStyle(.blue)
            Text(name)
            Spacer()
        }
        .padding()
        .background(Color.blue.opacity(0.1))
        .cornerRadius(12)
    }
}

/// The six digits the Mac shows, in boxes over a hidden field; the sixth one submits them.
struct PairingPinEntry: View {
    @Binding var pin: String
    var focused: FocusState<Bool>.Binding
    /// Whether the flow takes a PIN now (not while it checks the last one).
    var acceptsPin: Bool
    var isVerifying: Bool
    var error: String?
    var onSubmit: (String) -> Void

    var body: some View {
        VStack(spacing: 16) {
            CodeEntry(value: $pin, length: 6, label: L10n.enginesAddPin,
                      focused: focused, invalid: error != nil, grouped: true, onComplete: onSubmit)
                .disabled(!acceptsPin)

            if isVerifying {
                ProgressView()
            }

            if let error {
                Text(error)
                    .font(.callout)
                    .foregroundColor(.red)
                    .multilineTextAlignment(.center)
            } else {
                Text(L10n.welcomePinAuto).font(.subheadline).foregroundStyle(.secondary)
                    .multilineTextAlignment(.center)
            }
        }
        .onAppear {
            focused.wrappedValue = true
        }
    }

}

/// The two ways to bring a link in; both hand its text over as it is, for the flow's reader.
struct PairingLinkButtons: View {
    @Binding var showScanner: Bool
    var onLink: (String) -> Void

    var body: some View {
        Button {
            showScanner = true
        } label: {
            Label(L10n.pairingScanQr, systemImage: "qrcode.viewfinder")
        }
        .buttonStyle(.borderedProminent)
        .disabled(!QRCodeScannerPage.isSupported)
        if !QRCodeScannerPage.isSupported {
            Text(L10n.pairingScanUnavailable).font(.caption).foregroundStyle(.secondary)
        }
        Button {
            onLink(UIPasteboard.general.string ?? "")
        } label: {
            Label(L10n.pairingPasteLink, systemImage: "doc.on.clipboard")
        }
        .buttonStyle(.bordered)
    }
}

/// The camera, reading QR codes with VisionKit's scanner; the first code it reads is handed
/// over and the scanner closes.
struct QRCodeScannerPage: View {
    var onCode: (String) -> Void

    @State private var access: AVAuthorizationStatus = {
        #if DEBUG
        if ScreenshotDemo.welcomeStep == "camera" { return .denied }
        #endif
        return AVCaptureDevice.authorizationStatus(for: .video)
    }()

    /// False without a camera, or on the simulator.
    static var isSupported: Bool { DataScannerViewController.isSupported }
    @Environment(\.scenePhase) private var scenePhase

    var body: some View {
        Group {
            switch access {
            case .authorized:
                ZStack(alignment: .bottom) {
                    QRCodeScannerView(onCode: onCode)
                        .ignoresSafeArea(edges: .bottom)
                    Text(L10n.pairingScanHint)
                        .font(.callout)
                        .padding(12)
                        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 12))
                        .padding(24)
                }
            case .notDetermined:
                ProgressView()
                    .task {
                        _ = await AVCaptureDevice.requestAccess(for: .video)
                        access = AVCaptureDevice.authorizationStatus(for: .video)
                    }
            default:
                VStack(spacing: 16) {
                    Image(systemName: "camera")
                        .font(.largeTitle)
                        .overlay {
                            Capsule().frame(width: 3, height: 54).rotationEffect(.degrees(-45))
                        }
                        .foregroundStyle(.blue)
                        .frame(width: 88, height: 88).background(.blue.opacity(0.14), in: Circle())
                    Text(L10n.welcomeCamera).font(.title.bold()).multilineTextAlignment(.center)
                    Text(L10n.welcomeCameraSettings).foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                    Button(L10n.openSettings) {
                        if let url = URL(string: UIApplication.openSettingsURLString) {
                            UIApplication.shared.open(url)
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    Button(L10n.welcomeConnectPaste) {
                        onCode(UIPasteboard.general.string ?? "")
                    }.buttonStyle(.bordered)
                }
                .padding(32)
            }
        }
        .onChange(of: scenePhase) { _, phase in
            #if DEBUG
            if ScreenshotDemo.welcomeStep == "camera" { return }
            #endif
            if phase == .active { access = AVCaptureDevice.authorizationStatus(for: .video) }
        }
        .navigationTitle(L10n.welcomeConnectScan)
        .navigationBarTitleDisplayMode(.inline)
    }
}

private struct QRCodeScannerView: UIViewControllerRepresentable {
    var onCode: (String) -> Void

    func makeUIViewController(context: Context) -> DataScannerViewController {
        let scanner = DataScannerViewController(recognizedDataTypes: [.barcode(symbologies: [.qr])],
                                                qualityLevel: .balanced,
                                                recognizesMultipleItems: false,
                                                isHighlightingEnabled: true)
        scanner.delegate = context.coordinator
        try? scanner.startScanning()
        return scanner
    }

    func updateUIViewController(_ scanner: DataScannerViewController, context: Context) {
        context.coordinator.onCode = onCode
    }

    static func dismantleUIViewController(_ scanner: DataScannerViewController, coordinator: Coordinator) {
        scanner.stopScanning()
    }

    func makeCoordinator() -> Coordinator { Coordinator(onCode: onCode) }

    final class Coordinator: NSObject, DataScannerViewControllerDelegate {
        var onCode: (String) -> Void
        private var delivered = false

        init(onCode: @escaping (String) -> Void) {
            self.onCode = onCode
        }

        func dataScanner(_ dataScanner: DataScannerViewController, didAdd addedItems: [RecognizedItem],
                         allItems: [RecognizedItem]) {
            guard !delivered else { return }
            for item in addedItems {
                if case .barcode(let barcode) = item, let text = barcode.payloadStringValue {
                    delivered = true
                    dataScanner.stopScanning()
                    onCode(text)
                    return
                }
            }
        }
    }
}
