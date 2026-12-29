import CoreGraphics
import Foundation

public enum ArtworkBlur {
    /// Highest allowed logical-pixel magnification before a backdrop is drawn heavily blurred.
    public static let defaultMaxUpscale: CGFloat = 1.5
    public static let defaultMaxSide: Int = 64
    public static let defaultRadius: Int = 3
    public static let defaultPasses: Int = 3

    /// Reports whether filling `boxSize` with `imageSize` exceeds `maxUpscale`.
    public static func isLowResolution(
        imageSize: CGSize,
        boxSize: CGSize,
        maxUpscale: CGFloat = defaultMaxUpscale
    ) -> Bool {
        guard imageSize.width > 0, imageSize.height > 0, boxSize.width > 0, boxSize.height > 0 else {
            return false
        }
        let scaleX = boxSize.width / imageSize.width
        let scaleY = boxSize.height / imageSize.height
        return max(scaleX, scaleY) > maxUpscale
    }

    /// Generates a small heavily frosted bitmap with clamped edges to avoid dark borders
    /// when scaled smoothly to fill a viewport. Mirrors `apps/desktop/internal/media/blur.go`.
    public static func blurredWash(
        from image: CGImage,
        maxSide: Int = defaultMaxSide,
        radius: Int = defaultRadius,
        passes: Int = defaultPasses
    ) -> CGImage? {
        let srcW = image.width
        let srcH = image.height
        guard srcW > 0, srcH > 0, maxSide > 0 else { return nil }

        let dstW: Int
        let dstH: Int
        if srcW > maxSide || srcH > maxSide {
            if srcW >= srcH {
                dstW = maxSide
                dstH = max(Int((Double(srcH) * Double(maxSide) / Double(srcW)).rounded()), 1)
            } else {
                dstH = maxSide
                dstW = max(Int((Double(srcW) * Double(maxSide) / Double(srcH)).rounded()), 1)
            }
        } else {
            dstW = srcW
            dstH = srcH
        }

        let bytesPerRow = dstW * 4
        var current = [UInt8](repeating: 0, count: dstH * bytesPerRow)
        guard let colorSpace = CGColorSpace(name: CGColorSpace.sRGB),
              let context = CGContext(
                  data: &current,
                  width: dstW,
                  height: dstH,
                  bitsPerComponent: 8,
                  bytesPerRow: bytesPerRow,
                  space: colorSpace,
                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
              )
        else {
            return nil
        }
        context.interpolationQuality = .medium
        context.draw(image, in: CGRect(x: 0, y: 0, width: dstW, height: dstH))

        if radius > 0 && passes > 0 {
            var temp = [UInt8](repeating: 0, count: current.count)
            for _ in 0..<passes {
                boxBlurHorizontal(src: current, dst: &temp, width: dstW, height: dstH, radius: radius)
                boxBlurVertical(src: temp, dst: &current, width: dstW, height: dstH, radius: radius)
            }
        }

        guard let outContext = CGContext(
            data: &current,
            width: dstW,
            height: dstH,
            bitsPerComponent: 8,
            bytesPerRow: bytesPerRow,
            space: colorSpace,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ) else {
            return nil
        }
        return outContext.makeImage()
    }

    private static func boxBlurHorizontal(src: [UInt8], dst: inout [UInt8], width: Int, height: Int, radius: Int) {
        let window = 2 * radius + 1
        let strideBytes = width * 4
        for y in 0..<height {
            let row = y * strideBytes
            var sr = 0, sg = 0, sb = 0, sa = 0
            for i in (-radius)...radius {
                let off = row + clampIndex(i, limit: width) * 4
                sr += Int(src[off])
                sg += Int(src[off + 1])
                sb += Int(src[off + 2])
                sa += Int(src[off + 3])
            }
            for x in 0..<width {
                let out = row + x * 4
                dst[out] = UInt8((sr + window / 2) / window)
                dst[out + 1] = UInt8((sg + window / 2) / window)
                dst[out + 2] = UInt8((sb + window / 2) / window)
                dst[out + 3] = UInt8((sa + window / 2) / window)

                let left = row + clampIndex(x - radius, limit: width) * 4
                let right = row + clampIndex(x + radius + 1, limit: width) * 4
                sr += Int(src[right]) - Int(src[left])
                sg += Int(src[right + 1]) - Int(src[left + 1])
                sb += Int(src[right + 2]) - Int(src[left + 2])
                sa += Int(src[right + 3]) - Int(src[left + 3])
            }
        }
    }

    private static func boxBlurVertical(src: [UInt8], dst: inout [UInt8], width: Int, height: Int, radius: Int) {
        let window = 2 * radius + 1
        let strideBytes = width * 4
        for x in 0..<width {
            let col = x * 4
            var sr = 0, sg = 0, sb = 0, sa = 0
            for i in (-radius)...radius {
                let off = clampIndex(i, limit: height) * strideBytes + col
                sr += Int(src[off])
                sg += Int(src[off + 1])
                sb += Int(src[off + 2])
                sa += Int(src[off + 3])
            }
            for y in 0..<height {
                let out = y * strideBytes + col
                dst[out] = UInt8((sr + window / 2) / window)
                dst[out + 1] = UInt8((sg + window / 2) / window)
                dst[out + 2] = UInt8((sb + window / 2) / window)
                dst[out + 3] = UInt8((sa + window / 2) / window)

                let top = clampIndex(y - radius, limit: height) * strideBytes + col
                let bot = clampIndex(y + radius + 1, limit: height) * strideBytes + col
                sr += Int(src[bot]) - Int(src[top])
                sg += Int(src[bot + 1]) - Int(src[top + 1])
                sb += Int(src[bot + 2]) - Int(src[top + 2])
                sa += Int(src[bot + 3]) - Int(src[top + 3])
            }
        }
    }

    private static func clampIndex(_ index: Int, limit: Int) -> Int {
        if index < 0 { return 0 }
        if index >= limit { return limit - 1 }
        return index
    }
}
