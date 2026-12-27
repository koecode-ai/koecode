// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

import SwiftUI

enum CodeDigits {
    static func normalize(_ input: String, length: Int) -> String {
        String(input.filter { $0.isASCII && $0.isNumber }.prefix(length))
    }
}

/// One native editor owns selection, paste, keyboard navigation and VoiceOver.
struct CodeEntry: View {
    @Binding var value: String
    let length: Int
    let label: String
    let focused: FocusState<Bool>.Binding
    var invalid = false
    var grouped = false
    var emailCode = false
    var onComplete: (String) -> Void
    @State private var selection: TextSelection?

    private var cursor: Int {
        guard let selection, case .selection(let range) = selection.indices,
              range.lowerBound <= value.endIndex else { return value.count }
        return value.distance(from: value.startIndex, to: range.lowerBound)
    }

    var body: some View {
        let digits = Array(value)
        HStack(spacing: 6) {
            ForEach(0..<length, id: \.self) { index in
                if grouped && index == 3 { Spacer().frame(width: 6) }
                Text(index < digits.count ? String(digits[index]) : " ")
                    .font(.title2.monospacedDigit())
                    .frame(maxWidth: 44, minHeight: 48)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 9))
                    .overlay {
                        RoundedRectangle(cornerRadius: 9)
                            .stroke(invalid ? Color.red : (focused.wrappedValue && index == cursor ? Color.accentColor : Color.clear), lineWidth: 2)
                    }
            }
        }
        .accessibilityHidden(true)
        .overlay {
            TextField("", text: Binding(get: { value }, set: { input in
                let next = CodeDigits.normalize(input, length: emailCode ? length + 1 : length)
                guard next.count <= length, next != value else { return }
                value = next
                if next.count == length {
                    focused.wrappedValue = false
                    onComplete(next)
                }
            }), selection: $selection)
            .textFieldStyle(.plain)
            .focused(focused)
            #if os(iOS)
            .keyboardType(.numberPad)
            .textContentType(.oneTimeCode)
            #elseif os(macOS)
            .textContentType(emailCode ? .oneTimeCode : nil)
            #endif
            .foregroundStyle(.clear)
            .tint(.clear)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .contentShape(Rectangle())
            .accessibilityLabel(label)
            .accessibilityValue(digits.map { String($0) }.joined(separator: " "))
        }
    }
}
