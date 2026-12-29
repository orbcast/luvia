import CoreText
import Foundation
import SwiftUI

/// Bundled font names and registration helpers for Red Hat Display & Red Hat Text.
/// Font masters live in `assets/fonts/` (SIL OFL 1.1).
public enum LuviaFonts {
    public static let displayFamily = "Red Hat Display"
    public static let textFamily = "Red Hat Text"

    public static let bundledFiles = [
        "red-hat-display.ttf",
        "red-hat-text.ttf",
    ]

    /// Idempotently registers bundled TTF files into the current process.
    /// Useful for SwiftUI previews, tests, or environments where `UIAppFonts` is bypassed.
    public static func registerBundledFonts(in bundle: Bundle = .main) {
        for filename in bundledFiles {
            let parts = filename.split(separator: ".", maxSplits: 1).map(String.init)
            guard parts.count == 2,
                  let url = bundle.url(forResource: parts[0], withExtension: parts[1])
            else {
                continue
            }
            var error: Unmanaged<CFError>?
            _ = CTFontManagerRegisterFontsForURL(url as CFURL, .process, &error)
        }
    }

    public static func display(size: CGFloat, weight: Font.Weight = .semibold) -> Font {
        .custom(displayFamily, size: size).weight(weight)
    }

    public static func body(size: CGFloat, weight: Font.Weight = .regular) -> Font {
        .custom(textFamily, size: size).weight(weight)
    }

    public static func tightTracking(for size: CGFloat) -> CGFloat {
        -0.025 * size
    }
}
