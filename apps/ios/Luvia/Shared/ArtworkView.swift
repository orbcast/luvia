import CoreGraphics
import LuviaDesign
import LuviaMedia
import SwiftUI

/// Asynchronously loads and displays cached artwork with optional heavy frosted
/// wash fallback when the image would upscale past `LuviaMetrics.maxImageUpscale`.
struct ArtworkView: View {
    let urlString: String
    let cache: ArtworkCache
    var role: ArtworkRole = .poster
    var cornerRadius: CGFloat = LuviaMetrics.cardRadius
    var targetSize: CGSize? = nil
    var onLoaded: ((CachedArtwork) -> Void)? = nil

    @State private var loaded: CachedArtwork?
    @State private var didFail = false

    var body: some View {
        GeometryReader { proxy in
            let boxSize = targetSize ?? proxy.size
            ZStack {
                if let loaded {
                    let chosen = selectImage(loaded: loaded, boxSize: boxSize)
                    Image(decorative: chosen, scale: 1.0)
                        .resizable()
                        .aspectRatio(contentMode: .fill)
                        .frame(width: proxy.size.width, height: proxy.size.height)
                        .clipped()
                        .transition(.opacity.animation(LuviaMotion.fade(duration: LuviaMotion.tone)))
                } else if didFail {
                    LuviaPalette.panel
                } else {
                    GhostBlock(cornerRadius: cornerRadius)
                }
            }
            .frame(width: proxy.size.width, height: proxy.size.height)
            .clipShape(CircularRoundedRect(radius: cornerRadius))
        }
        .task(id: "\(role)|\(urlString)") {
            await fetch()
        }
    }

    private func selectImage(loaded: CachedArtwork, boxSize: CGSize) -> CGImage {
        if role == .backdrop,
           let blurred = loaded.blurred,
           ArtworkBlur.isLowResolution(imageSize: loaded.pixelSize, boxSize: boxSize, maxUpscale: LuviaMetrics.maxImageUpscale)
        {
            return blurred
        }
        return loaded.image
    }

    private func fetch() async {
        loaded = nil
        didFail = false
        let trimmed = urlString.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else {
            didFail = true
            return
        }
        do {
            let result = try await cache.artwork(for: trimmed, role: role)
            guard !Task.isCancelled else { return }
            withAnimation(LuviaMotion.fade(duration: LuviaMotion.tone)) {
                loaded = result
            }
            onLoaded?(result)
        } catch {
            guard !Task.isCancelled else { return }
            didFail = true
        }
    }
}

/// Converts a `RoomTone` from `LuviaMedia` into a theme-adaptive SwiftUI `Color`.
extension RoomTone {
    var swiftUIColor: Color {
        LuviaPalette.dynamic(
            light: LuviaPalette.RGBA(red: light.red, green: light.green, blue: light.blue, alpha: 1),
            dark: LuviaPalette.RGBA(red: dark.red, green: dark.green, blue: dark.blue, alpha: 1)
        )
    }
}
