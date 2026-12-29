import CoreGraphics
import Foundation

/// sRGB color in [0, 1] component space, kept UI-framework-independent so
/// `LuviaMedia` stays pure and testable without SwiftUI or UIKit.
public struct SRGBColor: Sendable, Hashable {
    public var red: Double
    public var green: Double
    public var blue: Double
    public var alpha: Double

    public init(red: Double, green: Double, blue: Double, alpha: Double = 1) {
        self.red = min(max(red, 0), 1)
        self.green = min(max(green, 0), 1)
        self.blue = min(max(blue, 0), 1)
        self.alpha = min(max(alpha, 0), 1)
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

/// Page background hue extracted from an artwork, fixed in OKLCH lightness per theme.
/// Mirrors `apps/desktop/internal/media/room.go` exactly.
public struct RoomTone: Sendable, Hashable {
    public var light: SRGBColor
    public var dark: SRGBColor

    public init(light: SRGBColor, dark: SRGBColor) {
        self.light = light
        self.dark = dark
    }

    /// Fallback Ground colors from `DESIGN.md` when no artwork is present.
    public static let `default` = RoomTone(
        light: SRGBColor(hex: 0xF2F4F7),
        dark: SRGBColor(hex: 0x08090B)
    )
}

public enum OKLCHExtractor {
    public static let darkLightness: Double = 0.195
    public static let lightLightness: Double = 0.945
    public static let roomStrength: Double = 0.6
    public static let minChroma: Double = 0.008
    public static let maxChroma: Double = 0.056
    public static let lightChromaShare: Double = 0.45
    public static let sampleGrid: Int = 48

    /// Computes the OKLCH room tone from a `CGImage` by averaging Oklab `(a, b)`.
    public static func roomTone(from image: CGImage) -> RoomTone {
        let width = image.width
        let height = image.height
        guard width > 0, height > 0 else { return .default }

        let grid = sampleGrid
        let bytesPerRow = grid * 4
        var pixels = [UInt8](repeating: 0, count: grid * bytesPerRow)
        guard let colorSpace = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(
                  data: &pixels,
                  width: grid,
                  height: grid,
                  bitsPerComponent: 8,
                  bytesPerRow: bytesPerRow,
                  space: colorSpace,
                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
              )
        else {
            return .default
        }
        context.interpolationQuality = .medium
        context.draw(image, in: CGRect(x: 0, y: 0, width: grid, height: grid))

        var sumA: Double = 0
        var sumB: Double = 0
        let count = Double(grid * grid)

        for i in stride(from: 0, to: pixels.count, by: 4) {
            let alpha = Double(pixels[i + 3]) / 255.0
            let r: Double
            let g: Double
            let b: Double
            if alpha > 0.001 && alpha < 0.999 {
                r = min(max(Double(pixels[i]) / 255.0 / alpha, 0), 1)
                g = min(max(Double(pixels[i + 1]) / 255.0 / alpha, 0), 1)
                b = min(max(Double(pixels[i + 2]) / 255.0 / alpha, 0), 1)
            } else {
                r = Double(pixels[i]) / 255.0
                g = Double(pixels[i + 1]) / 255.0
                b = Double(pixels[i + 2]) / 255.0
            }
            let lab = sRGBToOklab(r: r, g: g, b: b)
            sumA += lab.a
            sumB += lab.b
        }

        let avgA = sumA / count
        let avgB = sumB / count
        let hueDeg = (atan2(avgB, avgA) * 180.0 / .pi + 360.0).truncatingRemainder(dividingBy: 360.0)
        let chroma = min(max(hypot(avgA, avgB) * roomStrength, minChroma), maxChroma)

        return RoomTone(
            light: oklchToSRGB(lightness: lightLightness, chroma: chroma * lightChromaShare, hueDegrees: hueDeg),
            dark: oklchToSRGB(lightness: darkLightness, chroma: chroma, hueDegrees: hueDeg)
        )
    }

    /// Converts an sRGB color in [0, 1] to Oklab `(l, a, b)`.
    public static func sRGBToOklab(r: Double, g: Double, b: Double) -> (l: Double, a: Double, b: Double) {
        let lr = sRGBToLinear(r)
        let lg = sRGBToLinear(g)
        let lb = sRGBToLinear(b)

        let l = cbrt(0.4122214708 * lr + 0.5363325363 * lg + 0.0514459929 * lb)
        let m = cbrt(0.2119034982 * lr + 0.6806995451 * lg + 0.1073969566 * lb)
        let s = cbrt(0.0883024619 * lr + 0.2817188376 * lg + 0.6299787005 * lb)

        let outL = 0.2104542553 * l + 0.7936177850 * m - 0.0040720468 * s
        let outA = 1.9779984951 * l - 2.4285922050 * m + 0.4505937099 * s
        let outB = 0.0259040371 * l + 0.7827717662 * m - 0.8086757660 * s
        return (outL, outA, outB)
    }

    /// Converts OKLCH `(lightness 0...1, chroma >= 0, hueDegrees 0...360)` to clamped sRGB.
    public static func oklchToSRGB(lightness: Double, chroma: Double, hueDegrees: Double) -> SRGBColor {
        let radians = hueDegrees * .pi / 180.0
        let a = chroma * cos(radians)
        let b = chroma * sin(radians)

        let l_ = lightness + 0.3963377774 * a + 0.2158037573 * b
        let m_ = lightness - 0.1055613458 * a - 0.0638541728 * b
        let s_ = lightness - 0.0894841775 * a - 1.2914855480 * b

        let l = l_ * l_ * l_
        let m = m_ * m_ * m_
        let s = s_ * s_ * s_

        let lr = +4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s
        let lg = -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s
        let lb = -0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s

        return SRGBColor(
            red: linearToSRGB(lr),
            green: linearToSRGB(lg),
            blue: linearToSRGB(lb)
        )
    }

    private static func sRGBToLinear(_ value: Double) -> Double {
        if value <= 0.04045 {
            return value / 12.92
        }
        return pow((value + 0.055) / 1.055, 2.4)
    }

    private static func linearToSRGB(_ value: Double) -> Double {
        let clamped = min(max(value, 0), 1)
        if clamped <= 0.0031308 {
            return clamped * 12.92
        }
        return 1.055 * pow(clamped, 1.0 / 2.4) - 0.055
    }
}
