import CoreGraphics
import Testing
@testable import LuviaDesign

@Suite("LuviaDesign Tokens & Metrics")
struct LuviaDesignTests {
    @Test("Ink on Ground exceeds WCAG 4.5:1 in both themes")
    func contrastChecks() {
        #expect(LuviaPalette.contrastRatio(LuviaPalette.inkPair.light, LuviaPalette.groundPair.light) >= 4.5)
        #expect(LuviaPalette.contrastRatio(LuviaPalette.inkPair.dark, LuviaPalette.groundPair.dark) >= 4.5)
        #expect(LuviaPalette.contrastRatio(LuviaPalette.accentOnPair.light, LuviaPalette.accentPair.light) >= 4.5)
        #expect(LuviaPalette.contrastRatio(LuviaPalette.accentOnPair.dark, LuviaPalette.accentPair.dark) >= 4.5)
    }

    @Test("Page gutter and title size follow DESIGN.md breakpoints")
    func breakpoints() {
        #expect(LuviaMetrics.pageGutter(for: 390) == 20)
        #expect(LuviaMetrics.pageGutter(for: 759) == 20)
        #expect(LuviaMetrics.pageGutter(for: 760) == 40)
        #expect(LuviaMetrics.pageGutter(for: 1179) == 40)
        #expect(LuviaMetrics.pageGutter(for: 1440) == 64)

        #expect(LuviaMetrics.pageTitleSize(for: 390) == 48)
        #expect(LuviaMetrics.pageTitleSize(for: 1024) == 64)
        #expect(LuviaMetrics.pageTitleSize(for: 1440) == 88)
    }

    @Test("Poster column counts keep at least 2 columns and hit 6 at 1440px")
    func posterColumns() {
        #expect(LuviaMetrics.posterColumns(for: 390) == 2)
        #expect(LuviaMetrics.posterColumns(for: 834) >= 4)
        #expect(LuviaMetrics.posterColumns(for: 1440) == 6)
    }

    @Test("CircularRoundedRect and DropShape generate valid non-empty paths")
    func shapesProducePaths() {
        let rect = CGRect(x: 0, y: 0, width: 120, height: 160)
        let cardPath = CircularRoundedRect(radius: LuviaMetrics.cardRadius).path(in: rect)
        #expect(!cardPath.isEmpty)
        #expect(cardPath.boundingRect.width > 119)
        #expect(cardPath.boundingRect.height > 159)

        let dropPath = DropShape(phase: 0.25).path(in: CGRect(x: 0, y: 0, width: 40, height: 32))
        #expect(!dropPath.isEmpty)
        #expect(DropShape.radii(at: 0).count == 8)
        #expect(DropShape.radii(at: 1.0) == DropShape.radii(at: 0.0))
    }

    @Test("Spring configs match DESIGN.md exactly")
    func springConfigs() {
        #expect(LuviaMotion.waterConfig.stiffness == 420)
        #expect(LuviaMotion.waterConfig.damping == 32)
        #expect(LuviaMotion.waterConfig.mass == 0.9)
        #expect(LuviaMotion.slideConfig.stiffness == 260)
        #expect(LuviaMotion.slideConfig.damping == 30)
        #expect(LuviaMotion.driftConfig.stiffness == 60)
        #expect(LuviaMotion.driftConfig.damping == 20)
    }
}
