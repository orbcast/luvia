package media

import (
	"image"
	"image/color"

	"github.com/egoist/mygo/ui"
)

const (
	// blurMaxSide caps the working image for a heavily frosted placeholder.
	// Bilinear upscaling from this size keeps the blurred wash smooth while
	// costing only a few kilobytes of memory per artwork.
	blurMaxSide = 64
	// blurRadius and blurPasses approximate a wide Gaussian blur via repeated
	// separable box blurs (~5.4% of the longest edge), removing pixelated edges
	// and detail while preserving the picture's color mood.
	blurRadius = 3
	blurPasses = 3
	// blurSamplesPerAxis caps samples read per output cell while downsampling
	// large images so decoding stays fast even for full-window backdrops.
	blurSamplesPerAxis = 4
)

// blurImage builds a small, heavily blurred bitmap from img with clamped edges
// so low-resolution artwork can fill a larger frame as a smooth frosted wash
// without edge darkening or pixelation.
func blurImage(img image.Image) *ui.Bitmap {
	small := downsampleForBlur(img, blurMaxSide)
	if small == nil {
		return nil
	}
	blurred := boxBlurRGBA(small, blurRadius, blurPasses)
	return ui.NewBitmap(blurred)
}

func downsampleForBlur(img image.Image, maxSide int) *image.RGBA {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	dw, dh := sw, sh
	if maxSide > 0 && (sw > maxSide || sh > maxSide) {
		if sw >= sh {
			dw = maxSide
			dh = max(int(float64(sh)*float64(maxSide)/float64(sw)+0.5), 1)
		} else {
			dh = maxSide
			dw = max(int(float64(sw)*float64(maxSide)/float64(sh)+0.5), 1)
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0 := b.Min.Y + y*sh/dh
		y1 := b.Min.Y + max((y+1)*sh/dh, y*sh/dh+1)
		yStep := max((y1-y0)/blurSamplesPerAxis, 1)
		for x := range dw {
			x0 := b.Min.X + x*sw/dw
			x1 := b.Min.X + max((x+1)*sw/dw, x*sw/dw+1)
			xStep := max((x1-x0)/blurSamplesPerAxis, 1)
			var sr, sg, sb, sa, n uint64
			for sy := y0; sy < y1; sy += yStep {
				for sx := x0; sx < x1; sx += xStep {
					r, g, bl, a := img.At(sx, sy).RGBA()
					sr += uint64(r >> 8)
					sg += uint64(g >> 8)
					sb += uint64(bl >> 8)
					sa += uint64(a >> 8)
					n++
				}
			}
			out.SetRGBA(x, y, color.RGBA{
				R: uint8((sr + n/2) / n),
				G: uint8((sg + n/2) / n),
				B: uint8((sb + n/2) / n),
				A: uint8((sa + n/2) / n),
			})
		}
	}
	return out
}

// boxBlurRGBA runs passes separable box blurs of radius on premultiplied RGBA
// pixels using clamped edges so borders retain the picture's colors.
func boxBlurRGBA(src *image.RGBA, radius, passes int) *image.RGBA {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if w <= 0 || h <= 0 || radius <= 0 || passes <= 0 {
		return src
	}
	cur := image.NewRGBA(image.Rect(0, 0, w, h))
	copy(cur.Pix, src.Pix)
	tmp := image.NewRGBA(image.Rect(0, 0, w, h))
	for range passes {
		boxBlurH(cur, tmp, w, h, radius)
		boxBlurV(tmp, cur, w, h, radius)
	}
	return cur
}

func boxBlurH(src, dst *image.RGBA, w, h, radius int) {
	window := 2*radius + 1
	for y := range h {
		row := y * src.Stride
		var sr, sg, sb, sa int
		for i := -radius; i <= radius; i++ {
			off := row + clampIndex(i, w)*4
			sr += int(src.Pix[off])
			sg += int(src.Pix[off+1])
			sb += int(src.Pix[off+2])
			sa += int(src.Pix[off+3])
		}
		for x := range w {
			out := row + x*4
			dst.Pix[out] = uint8((sr + window/2) / window)
			dst.Pix[out+1] = uint8((sg + window/2) / window)
			dst.Pix[out+2] = uint8((sb + window/2) / window)
			dst.Pix[out+3] = uint8((sa + window/2) / window)

			left := row + clampIndex(x-radius, w)*4
			right := row + clampIndex(x+radius+1, w)*4
			sr += int(src.Pix[right]) - int(src.Pix[left])
			sg += int(src.Pix[right+1]) - int(src.Pix[left+1])
			sb += int(src.Pix[right+2]) - int(src.Pix[left+2])
			sa += int(src.Pix[right+3]) - int(src.Pix[left+3])
		}
	}
}

func boxBlurV(src, dst *image.RGBA, w, h, radius int) {
	window := 2*radius + 1
	for x := range w {
		col := x * 4
		var sr, sg, sb, sa int
		for i := -radius; i <= radius; i++ {
			off := clampIndex(i, h)*src.Stride + col
			sr += int(src.Pix[off])
			sg += int(src.Pix[off+1])
			sb += int(src.Pix[off+2])
			sa += int(src.Pix[off+3])
		}
		for y := range h {
			out := y*dst.Stride + col
			dst.Pix[out] = uint8((sr + window/2) / window)
			dst.Pix[out+1] = uint8((sg + window/2) / window)
			dst.Pix[out+2] = uint8((sb + window/2) / window)
			dst.Pix[out+3] = uint8((sa + window/2) / window)

			top := clampIndex(y-radius, h)*src.Stride + col
			bot := clampIndex(y+radius+1, h)*src.Stride + col
			sr += int(src.Pix[bot]) - int(src.Pix[top])
			sg += int(src.Pix[bot+1]) - int(src.Pix[top+1])
			sb += int(src.Pix[bot+2]) - int(src.Pix[top+2])
			sa += int(src.Pix[bot+3]) - int(src.Pix[top+3])
		}
	}
}

func clampIndex(i, n int) int {
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}
