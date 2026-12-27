// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.
//
// Koe, the pixel fox, drawn from its 16×16 grid and kept alive with the same
// idle beats as the website sprite: blinks (sometimes double) and ear flicks.
// When it appears it perks its ears up for a moment, as if it had been called;
// the home's fox also waves a paw then, and again when the pointer comes over it.

import SwiftUI

public struct KoePixelView: View {
    /// Points per art pixel. Both axes use the same scale.
    let scale: CGFloat
    /// The width to fit, in points, in place of `scale`: the fox at the size of a project's
    /// icon, with as many whole screen pixels per art pixel as fit, so it stays sharp.
    let fittingWidth: CGFloat?
    /// Front paws under the chin, as in the app icon.
    let paws: Bool
    /// Never blinks nor moves its ears: the small mark of Koe's footprint, of which a list
    /// may show many.
    private var isStill = false
    /// Greets with a paw too: the home's fox. Its box is wider, room for the raised paw on both
    /// sides, so the fox stays centred.
    private var waves = false

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @Environment(\.displayScale) private var displayScale
    @State private var eyesClosed = false
    @State private var earsUp = false
    @State private var leftEarFlick = false
    @State private var rightEarFlick = false
    /// The frame of `KoePixelWave.frames` the lifted paw is in while it waves; nil with both paws down.
    @State private var wave: Int?
    /// Each greeting the pointer asks for starts the greeting again.
    @State private var greetings = 0

    public init(scale: CGFloat = 6, paws: Bool = false) {
        self.scale = scale
        self.fittingWidth = nil
        self.paws = paws
    }

    /// Koe where a session shows its project's icon: as wide as `width` at most.
    public init(fitting width: CGFloat, paws: Bool = true) {
        self.scale = 1
        self.fittingWidth = width
        self.paws = paws
    }

    /// Preserve the fox's proportion inside a circular avatar, even when
    /// its cells span a fractional number of screen pixels.
    init(exactWidth width: CGFloat, paws: Bool = true) {
        self.init(scale: width / KoePixelArt.columns, paws: paws)
    }

    /// The same fox, still.
    public func still() -> KoePixelView {
        var fox = self
        fox.isStill = true
        return fox
    }

    /// The same fox, waving a paw as it greets: when it appears and when the pointer comes over it.
    /// Its paws show.
    public func waving() -> KoePixelView {
        var fox = KoePixelView(scale: scale, paws: true)
        fox.isStill = isStill
        fox.waves = true
        return fox
    }

    /// Points per art pixel: `scale`, or the whole screen pixels that fit the width.
    private var pixel: CGFloat {
        guard let fittingWidth else { return scale }
        return KoePixelArt.wholePixels(fittingWidth / KoePixelArt.columns, displayScale: displayScale)
    }

    public var body: some View {
        let scale = pixel
        let margin = waves ? CGFloat(KoePixelWave.margin) : 0
        Canvas { context, _ in
            let grid = KoePixelArt.compose(
                eyesClosed: eyesClosed,
                earsUp: earsUp,
                leftEarFlick: leftEarFlick,
                rightEarFlick: rightEarFlick,
                paws: paws,
                wave: wave
            )
            context.translateBy(x: margin * scale, y: 0)
            for (cell, path) in KoePixelArt.paths(grid, cell: scale) {
                if let color = KoePixelArt.palette[cell] {
                    context.fill(path, with: .color(color))
                }
            }
        }
        .frame(width: (KoePixelArt.columns + 2 * margin) * scale, height: KoePixelArt.rows(paws: paws) * scale)
        // Fitted, it takes the width it fits, as a project's icon does, centred in it.
        .frame(width: fittingWidth)
        .accessibilityHidden(true)
        .onHover { inside in
            // Greets again, once the greeting before has ended.
            if waves, inside, wave == nil, !earsUp { greetings += 1 }
        }
        .task(id: LoopKey(reduceMotion: reduceMotion, greetings: greetings)) {
            guard !reduceMotion, !isStill else { return }
            await liveLoop()
        }
    }

    private struct LoopKey: Equatable {
        let reduceMotion: Bool
        let greetings: Int
    }

    /// Greeting, then idle beats until the view disappears (the task is cancelled).
    private func liveLoop() async {
        if waves {
            guard await waveGreeting() else { return }
        } else {
            earsUp = true
            guard await pause(1.2) else { return }
            earsUp = false
        }

        var nextFlick = Date().addingTimeInterval(Double.random(in: 2...4))
        while !Task.isCancelled {
            guard await pause(Double.random(in: 2.5...5)) else { return }
            guard await blink() else { return }
            if Bool.random(), Bool.random() {
                guard await pause(0.15), await blink() else { return }
            }
            if Date() >= nextFlick {
                let left = Bool.random()
                if left { leftEarFlick = true } else { rightEarFlick = true }
                guard await pause(0.15) else { return }
                leftEarFlick = false
                rightEarFlick = false
                nextFlick = Date().addingTimeInterval(Double.random(in: 5...9))
            }
        }
    }

    /// The home's greeting (`KoePixelWave`): a moment later, ears up while a paw swings beside its
    /// cheek; then both paws down. False when the task was cancelled.
    private func waveGreeting() async -> Bool {
        defer {
            earsUp = false
            wave = nil
        }
        // Each step at its time from the start, so the frames keep to their grid however late a wake-up comes.
        let start = ContinuousClock.now
        let greeting = KoePixelWave.greeting()
        for step in greeting.steps {
            guard await sleep(until: start + .milliseconds(step.at)) else { return false }
            switch step.change {
            case .earsUp(let up): earsUp = up
            case .frame(let frame): wave = frame
            }
        }
        return await sleep(until: start + .milliseconds(greeting.end))
    }

    private func blink() async -> Bool {
        eyesClosed = true
        let alive = await pause(0.12)
        eyesClosed = false
        return alive
    }

    /// Sleeps; false when the task was cancelled, so the loop can stop.
    private func pause(_ seconds: Double) async -> Bool {
        do {
            try await Task.sleep(for: .seconds(seconds))
            return true
        } catch {
            return false
        }
    }

    /// Sleeps until `instant`; false when the task was cancelled.
    private func sleep(until instant: ContinuousClock.Instant) async -> Bool {
        do {
            try await Task.sleep(until: instant, clock: .continuous)
            return true
        } catch {
            return false
        }
    }
}

/// The fox's pixel grid and its variants (same art and palette as the app icon
/// and the website sprite). One row of headroom on top for the perked ears.
enum KoePixelArt {
    static let columns: CGFloat = 16

    /// The points of `points` rounded down to whole screen pixels, one at least: a cell's side,
    /// so every cell of pixel art covers the same screen pixels and stays sharp.
    static func wholePixels(_ points: CGFloat, displayScale: CGFloat) -> CGFloat {
        // The epsilon keeps a product that should be whole (3 × 1.5) from rounding below it.
        max(1, (points * displayScale + 1e-9).rounded(.down)) / displayScale
    }

    /// Pixel art as paths: one per letter of `grid` (its rows, top to bottom), each of its cells a
    /// square of `cell` points; "." draws nothing. One path per colour: neighbouring cells of a
    /// colour fill as one shape, with no hairline between them where a cell's edge falls between
    /// screen pixels for the animated fox.
    static func paths<Row: Sequence>(_ grid: [Row], cell: CGFloat) -> [Character: Path] where Row.Element == Character {
        var paths: [Character: Path] = [:]
        for (row, line) in grid.enumerated() {
            for (column, letter) in line.enumerated() where letter != "." {
                paths[letter, default: Path()].addRect(CGRect(
                    x: CGFloat(column) * cell,
                    y: CGFloat(row) * cell,
                    width: cell,
                    height: cell
                ))
            }
        }
        return paths
    }

    /// Headroom row + 15 head rows, plus the paws' bottom row when shown.
    static func rows(paws: Bool) -> CGFloat {
        paws ? 17 : 16
    }

    static let palette: [Character: Color] = [
        "O": Color(red: 0xF2 / 255, green: 0x87 / 255, blue: 0x3A / 255),
        "P": Color(red: 0xF7 / 255, green: 0xB9 / 255, blue: 0x8A / 255),
        "W": Color(red: 0xFF / 255, green: 0xF3 / 255, blue: 0xE6 / 255),
        "K": Color(red: 0x2B / 255, green: 0x1D / 255, blue: 0x14 / 255)
    ]

    // Rows are art rows 0...14 shifted down by one (row 0 is headroom).
    private static let head = [
        ".OOPOOOOOOOOPOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        ".OOOOOOOOOOOOOO.",
        "..OOOWWWWWWOOO..",
        "..OWWWWWWWWWWO..",
        "...WWWWKKWWWW...",
        "....WWWKKWWW....",
        ".....WWWWWW.....",
        ".......WW......."
    ]
    private static let headTop = 5

    private static let leftEar = [".O......", ".OO.....", ".OPO....", ".OPPO..."]
    private static let leftEarFlicked = ["........", ".O......", ".OOO....", ".OPPO..."]
    private static let rightEar = ["..............O.", ".............OO.", "............OPO.", "...........OPPO."]
    private static let rightEarFlicked = ["................", "..............O.", "............OOO.", "...........OPPO."]
    private static let earsPerked = [
        ".O............O.", ".OO..........OO.", ".OPO........OPO.", ".OPPO......OPPO.", ".OPPO......OPPO."
    ]
    private static let earsTop = 1

    // Art rows 14-15 of the icon: paws beside the chin, cream toes below.
    private static let pawsRows = ["...OOO....OOO...", "...WWW....WWW..."]
    private static let pawsTop = 15

    private static let eyesOpen = ["...KK......KK...", "...KK......KK..."]
    private static let eyesShut = ["...KK......KK..."]
    private static let eyesTop = 8

    static func compose(
        eyesClosed: Bool,
        earsUp: Bool,
        leftEarFlick: Bool,
        rightEarFlick: Bool,
        paws: Bool = false,
        wave: Int? = nil
    ) -> [[Character]] {
        let height = Int(rows(paws: paws))
        // Waving, the grid has room for the lifted paw on the right.
        let lifted = paws ? wave.map { KoePixelWave.frames[$0] } : nil
        let width = lifted == nil ? Int(columns) : KoePixelWave.reach
        var grid = Array(repeating: Array(repeating: Character("."), count: width), count: height)
        stamp(head, at: headTop, into: &grid)
        if paws {
            stamp(pawsRows, at: pawsTop, into: &grid)
        }
        if let lifted {
            // The paw that waves is lifted from under the chin.
            for row in pawsTop..<(pawsTop + pawsRows.count) {
                for column in KoePixelWave.restingPaw { grid[row][column] = "." }
            }
            let rows = lifted.rows.map { String(repeating: ".", count: lifted.left) + $0 }
            stamp(rows, at: lifted.top, into: &grid)
        }
        if earsUp {
            stamp(earsPerked, at: earsTop - 1, into: &grid)
        } else {
            stamp(leftEarFlick ? leftEarFlicked : leftEar, at: earsTop, into: &grid)
            stamp(rightEarFlick ? rightEarFlicked : rightEar, at: earsTop, into: &grid)
        }
        if eyesClosed {
            stamp(eyesShut, at: eyesTop + 1, into: &grid)
        } else {
            stamp(eyesOpen, at: eyesTop, into: &grid)
        }
        return grid
    }

    /// Draws a layer over the grid; "." cells are transparent.
    private static func stamp(_ layer: [String], at top: Int, into grid: inout [[Character]]) {
        for (offset, line) in layer.enumerated() {
            let row = top + offset
            guard grid.indices.contains(row) else { continue }
            for (column, cell) in line.enumerated() where cell != "." && column < grid[row].count {
                grid[row][column] = cell
            }
        }
    }
}

/// The wave of the home's greeting: the paw on the viewer's right lifted beside the cheek and swung
/// between two frames, the paw it rests on gone from under the chin meanwhile. The swing reaches past
/// the art's 16 columns, so a fox that waves is drawn in a box `margin` columns wider on each side,
/// the fox still in its middle. The desktop's `KOE_FOX_WAVE` (desktop/packages/shell/src/ui/KoeFox.tsx)
/// is this, which its parity test reads from here.
enum KoePixelWave {
    /// The lifted paw in one frame: its rows, from the column and the row of its top-left cell (art
    /// columns and rows).
    struct Frame: Equatable {
        let top: Int
        let left: Int
        let rows: [String]
    }

    /// The columns a waving fox's box adds on each side.
    static let margin = 6
    /// The lifted paw in each frame: beside the cheek, then higher and further out. No arm: at 16
    /// cells a strip of orange reads as the tail.
    static let frames = [
        Frame(top: 10, left: 15, rows: ["OOO", "WWW"]),
        Frame(top: 7, left: 16, rows: ["OOO", "WWW"])
    ]
    /// The columns of the paws' rows the lifted paw leaves empty.
    static let restingPaw = 10..<13
    /// The greeting's times, in seconds: it starts `delay` after the fox appears, so the screen shows first.
    static let delay = 0.35
    /// From the greeting's start, when the ears go up and when they come down.
    static let earsUp = 0.05...1.61
    /// From the greeting's start, when the paw lifts and when it rests again, the ears down a little before.
    static let waving = 0.21...2.34
    /// How long a frame of the swing lasts: the frames change every `swing` from the greeting's start.
    static let swing = 0.32

    /// The columns a waving fox's grid needs: the art's and the lifted paw's furthest out.
    static var reach: Int {
        frames.map { frame in frame.left + (frame.rows.map(\.count).max() ?? 0) }.max() ?? Int(KoePixelArt.columns)
    }

    enum Change: Equatable {
        case earsUp(Bool)
        /// The lifted paw to this frame of `frames`.
        case frame(Int)
    }

    /// A change of pose, `at` milliseconds after the fox appears.
    struct Step: Equatable {
        let at: Int
        let change: Change
    }

    /// The greeting's changes of pose in their order, and when it ends, both paws down again: the
    /// frames change on the grid of `swing` from the greeting's start, the first and the last cut by
    /// `waving`.
    static func greeting() -> (steps: [Step], end: Int) {
        func milliseconds(_ seconds: Double) -> Int { Int(((delay + seconds) * 1000).rounded()) }
        let first = Int((waving.lowerBound / swing).rounded(.down))
        var steps = [
            Step(at: milliseconds(earsUp.lowerBound), change: .earsUp(true)),
            Step(at: milliseconds(earsUp.upperBound), change: .earsUp(false)),
            Step(at: milliseconds(waving.lowerBound), change: .frame(first % frames.count))
        ]
        var frame = first + 1
        while Double(frame) * swing < waving.upperBound {
            steps.append(Step(at: milliseconds(Double(frame) * swing), change: .frame(frame % frames.count)))
            frame += 1
        }
        return (steps.sorted { $0.at < $1.at }, milliseconds(waving.upperBound))
    }
}

/// The app icon with Koe, the mascot, peeking over it with its paws on the top
/// edge (as on the website's terminal), for places that show it big (onboarding).
public struct KoeAppTileView: View {
    private let tile: CGFloat = 96
    private let scale: CGFloat = 4

    public init() {}

    public var body: some View {
        // Paws two art pixels inside the icon's top edge.
        let foxHeight = KoePixelArt.rows(paws: true) * scale
        ZStack(alignment: .top) {
            Image("koecode-icon")
                .resizable()
                .interpolation(.high)
                .frame(width: tile, height: tile)
                .clipShape(RoundedRectangle(cornerRadius: tile * 0.225, style: .continuous))
                .padding(.top, foxHeight - 2 * scale)
            KoePixelView(scale: scale, paws: true)
        }
        .accessibilityHidden(true)
    }
}

/// Koe's footprint on a session that Koe looks after: a paw print in Koe's orange at the top of
/// its row's right column, over the status dot, and after the name on its chat's title, «La lleva
/// Koe» as its tooltip and its accessibility label. The same mark as Android's `Icons.Filled.Pets` and the desktop's `pawprint.fill`.
/// Koe's own messages keep the fox: there it names who speaks, not who looks after the session.
public struct KoeFootprintMark: View {
    let width: CGFloat

    public init(width: CGFloat = 20) {
        self.width = width
    }

    public var body: some View {
        Image(systemName: "pawprint.fill")
            .font(.system(size: width * 0.8))
            .foregroundStyle(KoePixelArt.palette["O"] ?? .orange)
            .frame(width: width, height: width)
            .accessibilityElement()
            .accessibilityLabel(Text(L10n.koeFootprintMark))
            .help(L10n.koeFootprintMark)
    }
}

/// «Koe, look after it» or «I'll look after it» in a session's menu (its row's and its chat's,
/// on every platform). `perform` sends `session.set_koe_footprint`; the fox changes when the
/// engine confirms it.
public struct KoeFootprintMenuButton: View {
    let action: KoeFootprintAction
    let perform: () -> Void

    init(action: KoeFootprintAction, perform: @escaping () -> Void) {
        self.action = action
        self.perform = perform
    }

    public var body: some View {
        Button(action: perform) {
            Label(action.title, systemImage: action.systemImage)
        }
    }
}
