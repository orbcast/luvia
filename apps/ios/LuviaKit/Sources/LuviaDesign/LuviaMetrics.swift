import CoreGraphics
import Foundation

/// Layout geometry and responsive breakpoints matching root `DESIGN.md`.
public enum LuviaMetrics {
    public static let gutter: CGFloat = 64
    public static let compactGutter: CGFloat = 40
    public static let narrowGutter: CGFloat = 20

    public static let compactWidth: CGFloat = 1180
    public static let narrowWidth: CGFloat = 760

    public static let cardRadius: CGFloat = 14
    public static let badgeRadius: CGFloat = 6
    public static let textBarRadius: CGFloat = 7

    public static let posterSpacing: CGFloat = 20
    public static let posterRowSpacing: CGFloat = 36
    public static let posterMinWidth: CGFloat = 150
    public static let posterMaxWidth: CGFloat = 230
    public static let posterAspectRatio: CGFloat = 3.0 / 4.0

    public static let listRowHeight: CGFloat = 112
    public static let episodePaneWidth: CGFloat = 416
    public static let episodePaneMinWidth: CGFloat = 320
    public static let episodePaneSplitThreshold: CGFloat = 832

    public static let maxImageUpscale: CGFloat = 1.5
    public static let blurSheet: CGFloat = 64
    public static let blurPane: CGFloat = 40
    public static let blurBar: CGFloat = 24

    public static let navScrolledThreshold: CGFloat = 60

    public static func pageGutter(for width: CGFloat) -> CGFloat {
        if width < narrowWidth {
            return narrowGutter
        }
        if width < compactWidth {
            return compactGutter
        }
        return gutter
    }

    public static func contentWidth(for viewportWidth: CGFloat) -> CGFloat {
        max(viewportWidth - 2 * pageGutter(for: viewportWidth), 1)
    }

    /// Computes how many 3:4 poster columns fit within `viewportWidth`,
    /// targeting card widths between `posterMinWidth` and `posterMaxWidth`
    /// while always keeping at least two columns.
    public static func posterColumns(for viewportWidth: CGFloat) -> Int {
        let available = contentWidth(for: viewportWidth)
        let spacing = posterSpacing
        let byMax = Int(((available + spacing) / (posterMaxWidth + spacing)).rounded(.up))
        let count = max(2, min(byMax, 8))
        return count
    }

    public static func pageTitleSize(for viewportWidth: CGFloat) -> CGFloat {
        if viewportWidth < narrowWidth {
            return 48
        }
        if viewportWidth < compactWidth {
            return 64
        }
        return 88
    }

    public static func detailTitleSize(for viewportWidth: CGFloat) -> CGFloat {
        if viewportWidth < narrowWidth {
            return 40
        }
        if viewportWidth < compactWidth {
            return 64
        }
        return 88
    }
}
