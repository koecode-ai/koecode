// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// The Bonjour browser for the engines on the local network that the pairing screens list:
// the iPhone/iPad's, and the Mac's «Add engine…», which hides its own advertisement.

import Foundation
import Network
import os

@MainActor
@Observable
public final class MacBrowser {

    /// A Mac found on the local network.
    struct DiscoveredService: Identifiable, Hashable {
        let id: String
        let name: String
        let endpoint: NWEndpoint
    }

    var discoveredServices: [DiscoveredService] = []

    /// A service this device must not list: on the Mac, its own engine's advertisement while
    /// its «Pair device» window is open. Read each time the list is shown.
    @ObservationIgnored var hidesService: @MainActor (String) -> Bool = { _ in false }

    /// What the pairing screen lists: the services found, without the hidden ones.
    var shownServices: [DiscoveredService] {
        guard !browserDenied else { return [] }
        return discoveredServices.filter { !hidesService($0.name) }
    }

    /// Whether the user denied the local network permission.
    var browserDenied = false

    private let serviceType = "_koecode._tcp"
    private let serviceDomain = "local."
    private let queue = DispatchQueue(label: DiagnosticNames.queueLabel("pairing"), qos: .userInitiated)
    private var browser: NWBrowser?

    public init() {}

    #if DEBUG
    /// Screenshots: these Macs instead of the network's.
    private var demoServices: [DiscoveredService]?

    func showForScreenshots(_ services: [DiscoveredService]) {
        demoServices = services
        discoveredServices = services
    }
    #endif

    func startBrowsing() {
        stopBrowsing()
        browserDenied = false
        #if DEBUG
        if let demoServices {
            discoveredServices = demoServices
            return
        }
        #endif

        let parameters = NWParameters()
        parameters.includePeerToPeer = true

        browser = NWBrowser(for: .bonjour(type: serviceType, domain: serviceDomain), using: parameters)

        browser?.stateUpdateHandler = { [weak self, weak browser] state in
            Task { @MainActor [weak self, weak browser] in
                guard let self, let browser, self.browser === browser else { return }
                switch state {
                case .ready:
                    self.browserDenied = false
                case .failed(let error), .waiting(let error):
                    self.discoveredServices = []
                    if case .dns(let dnsError) = error, dnsError == kDNSServiceErr_PolicyDenied {
                        self.browserDenied = true
                    }
                default:
                    break
                }
            }
        }

        browser?.browseResultsChangedHandler = { [weak self, weak browser] results, _ in
            Task { @MainActor [weak self, weak browser] in
                guard let self, let browser, self.browser === browser else { return }
                self.discoveredServices = results.compactMap { result in
                    if case .service(let name, _, _, _) = result.endpoint {
                        return DiscoveredService(
                            id: "\(name)-\(result.endpoint.hashValue)",
                            name: name,
                            endpoint: result.endpoint
                        )
                    }
                    return nil
                }
                Logger.pairing.debug("Services found: \(self.discoveredServices.count)")
            }
        }

        browser?.start(queue: queue)
    }

    func stopBrowsing() {
        #if DEBUG
        if demoServices != nil { return }
        #endif
        browser?.cancel()
        browser = nil
        discoveredServices = []
    }
}
