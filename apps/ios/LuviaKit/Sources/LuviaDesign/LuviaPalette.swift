import SwiftUI

#if canImport(UIKit)
import UIKit
#elseif canImport(AppKit)
import AppKit
#endif

/// Semantic color tokens matching root `DESIGN.md` and desktop `design.go`.
/// Every dynamic token resolves for the current light or dark appearance.
public enum LuviaPalette {
    public struct RGBA: Sendable, Hashable {
        public let red: Double
        public let green: Double
        public let blue: Double
        public let alpha: Double

        public init(red: Double, green: Double, blue: Double, alpha: Double = 1) {
            self.red = red
            self.green = green
            self.blue = blue
            self.alpha = alpha
        }

        public init(hex: UInt32, alpha: Double = 1) {
            self.init(
                red: Double((hex >> 16) & 0xFF) / 255.0,
                green: Double((hex >> 8) & 0xFF) / 255.0,
                blue: Double(hex & 0xFF) / 255.0,
                alpha: alpha
            )
        }
    }

    public struct ColorPair: Sendable, Hashable {
        public let light: RGBA
        public let dark: RGBA

        public init(light: RGBA, dark: RGBA) {
            self.light = light
            self.dark = dark
        }
    }

    // Raw token pairs exposed for unit testing and contrast verification.
    public static let groundPair = ColorPair(light: RGBA(hex: 0xF2F4F7), dark: RGBA(hex: 0x08090B))
    public static let panelPair = ColorPair(light: RGBA(hex: 0xDFE3E9), dark: RGBA(hex: 0x17191D))
    public static let inkPair = ColorPair(light: RGBA(hex: 0x111418), dark: RGBA(hex: 0xF5F7F8))
    public static let inkOnPair = ColorPair(light: RGBA(hex: 0xF5F7F8), dark: RGBA(hex: 0x08090B))
    public static let accentPair = ColorPair(light: RGBA(hex: 0x1766B8), dark: RGBA(hex: 0x7CC4FF))
    public static let accentOnPair = ColorPair(light: RGBA(hex: 0xF5F9FF), dark: RGBA(hex: 0x06131F))
    public static let markPair = ColorPair(light: RGBA(hex: 0x7CC4FF), dark: RGBA(hex: 0x2F7DE0))
    public static let dangerPair = ColorPair(light: RGBA(hex: 0xE5484D), dark: RGBA(hex: 0xE5484D))
    public static let veilPair = ColorPair(
        light: RGBA(hex: 0x111418, alpha: 0.07),
        dark: RGBA(hex: 0xFFFFFF, alpha: 0.08)
    )
    public static let veilStrongPair = ColorPair(
        light: RGBA(hex: 0x111418, alpha: 0.13),
        dark: RGBA(hex: 0xFFFFFF, alpha: 0.16)
    )
    public static let focusVeilPair = ColorPair(
        light: RGBA(hex: 0x111418, alpha: 0.18),
        dark: RGBA(hex: 0xFFFFFF, alpha: 0.18)
    )
    public static let glassPair = ColorPair(
        light: RGBA(hex: 0xF8FAFC, alpha: 0.72),
        dark: RGBA(hex: 0x0C0E11, alpha: 0.62)
    )
    public static let sheetPair = ColorPair(
        light: RGBA(hex: 0xF8FAFC, alpha: 0.82),
        dark: RGBA(hex: 0x08090B, alpha: 0.75)
    )
    public static let tipPair = ColorPair(light: RGBA(hex: 0xFFFFFF), dark: RGBA(hex: 0x23262B))
    public static let washPair = ColorPair(light: RGBA(hex: 0xF2F4F7), dark: RGBA(hex: 0x000000))
    public static let liftPair = ColorPair(
        light: RGBA(hex: 0x111418, alpha: 0.28),
        dark: RGBA(hex: 0x000000, alpha: 0.75)
    )

    // Dynamic SwiftUI colors.
    public static let ground = dynamic(groundPair)
    public static let panel = dynamic(panelPair)
    public static let ink = dynamic(inkPair)
    public static let inkOn = dynamic(inkOnPair)
    public static let accent = dynamic(accentPair)
    public static let accentOn = dynamic(accentOnPair)
    public static let mark = dynamic(markPair)
    public static let danger = dynamic(dangerPair)
    public static let veil = dynamic(veilPair)
    public static let veilStrong = dynamic(veilStrongPair)
    public static let focusVeil = dynamic(focusVeilPair)
    public static let glass = dynamic(glassPair)
    public static let sheet = dynamic(sheetPair)
    public static let tip = dynamic(tipPair)
    public static let wash = dynamic(washPair)
    public static let lift = dynamic(liftPair)

    // Colors directly on dark artwork; constant across both themes.
    public static let onPicture = fixed(RGBA(hex: 0xF5F7F8))
    public static let pictureGlass = fixed(RGBA(hex: 0x0C0E11, alpha: 0.62))
    public static let pictureInk = fixed(RGBA(hex: 0x08090B))
    public static let pictureMark = fixed(RGBA(hex: 0x7CC4FF))
    public static let pictureMarkOn = fixed(RGBA(hex: 0x06131F))
    public static let pictureTextShadow = fixed(RGBA(hex: 0x000000, alpha: 0.55))
    public static let intro = fixed(RGBA(hex: 0x0B0A0F))

    public static func dynamic(light: RGBA, dark: RGBA) -> Color {
        dynamic(ColorPair(light: light, dark: dark))
    }

    public static func dynamic(_ pair: ColorPair) -> Color {
        #if canImport(UIKit)
        Color(uiColor: UIColor { traits in
            let rgba = traits.userInterfaceStyle == .dark ? pair.dark : pair.light
            return UIColor(red: rgba.red, green: rgba.green, blue: rgba.blue, alpha: rgba.alpha)
        })
        #elseif canImport(AppKit)
        Color(nsColor: NSColor(name: nil) { appearance in
            let match = appearance.bestMatch(from: [.darkAqua, .aqua])
            let rgba = match == .darkAqua ? pair.dark : pair.light
            return NSColor(srgbRed: rgba.red, green: rgba.green, blue: rgba.blue, alpha: rgba.alpha)
        })
        #else
        fixed(pair.dark)
        #endif
    }

    public static func fixed(_ rgba: RGBA) -> Color {
        Color(.sRGB, red: rgba.red, green: rgba.green, blue: rgba.blue, opacity: rgba.alpha)
    }

    /// Relative luminance for WCAG contrast checks.
    public static func relativeLuminance(_ rgba: RGBA) -> Double {
        func linear(_ channel: Double) -> Double {
            channel <= 0.04045 ? channel / 12.92 : pow((channel + 0.055) / 1.055, 2.4)
        }
        return 0.2126 * linear(rgba.red) + 0.7152 * linear(rgba.green) + 0.0722 * linear(rgba.blue)
    }

    public static func contrastRatio(_ a: RGBA, _ b: RGBA) -> Double {
        let la = relativeLuminance(a)
        let lb = relativeLuminance(b)
        return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
    }
}
