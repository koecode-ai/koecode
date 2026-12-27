// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Service that prevents the system from going to sleep

import Foundation
import IOKit
import IOKit.pwr_mgt
import os

enum SleepPreventionMode: String, CaseIterable, Identifiable {
    case never
    case idleOnly
    /// Also with the lid closed; needs AC power.
    case always

    var id: String { rawValue }
}

extension SleepPreventionMode {
    private static let hasInternalBattery: Bool = {
        let battery = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("AppleSmartBattery"))
        guard battery != IO_OBJECT_NULL else { return false }
        defer { IOObjectRelease(battery) }
        // Desktop Macs can publish the same service with no battery installed.
        return IORegistryEntryCreateCFProperty(battery, "BatteryInstalled" as CFString,
                                             kCFAllocatorDefault, 0)?.takeRetainedValue() as? Bool == true
    }()

    var localizedName: String {
        switch self {
        case .never: L10n.sleepPreventionNever
        case .idleOnly: L10n.sleepPreventionIdleOnly
        case .always: L10n.sleepPreventionAlways
        }
    }

    var localizedDescription: String {
        switch self {
        case .never: L10n.sleepPreventionNeverDescription
        case .idleOnly: L10n.sleepPreventionIdleOnlyDescription
        case .always: Self.hasInternalBattery ? L10n.sleepPreventionAlwaysDescription : L10n.sleepPreventionDesktopDescription
        }
    }
}

/// Prevents the system from sleeping with a power assertion.
@Observable
class PowerManagementService {

    private(set) var activeMode: SleepPreventionMode = .never

    private var assertionID: IOPMAssertionID = 0

    private(set) var failed = false

    func updateMode(_ mode: SleepPreventionMode) {
        failed = false
        guard mode != activeMode else { return }
        var next: IOPMAssertionID = 0
        if mode != .never {
            let type = mode == .idleOnly ? kIOPMAssertPreventUserIdleSystemSleep : kIOPMAssertionTypePreventSystemSleep
            guard IOPMAssertionCreateWithName(type as CFString, IOPMAssertionLevel(kIOPMAssertionLevelOn),
                                              L10n.sleepPrevention as CFString, &next) == kIOReturnSuccess else {
                failed = true
                return
            }
        }
        if assertionID != 0, IOPMAssertionRelease(assertionID) != kIOReturnSuccess {
            if next != 0 { IOPMAssertionRelease(next) }
            failed = true
            return
        }
        assertionID = next
        activeMode = mode
    }

    deinit {
        if assertionID != 0 { IOPMAssertionRelease(assertionID) }
    }
}
