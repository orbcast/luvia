package media

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	// barChannelMax is the highest RGB byte value treated as black (allows
	// JPEG compression noise around #000000).
	barChannelMax = 24
	// barAlphaMin requires pixels in a bar to be opaque.
	barAlphaMin = 240
	// barMatchPercent requires almost the entire row/column to be black before
	// it is considered a baked-in letterbox or pillarbox band, while allowing
	// tiny footer marks or JPEG edge noise inside the bar.
	barMatchPercent = 90
	// barSampleLimit bounds the number of pixels inspected per row/column.
	barSampleLimit = 128
	// minBarPercent ignores hairline dark borders and only triggers on genuine
	// pillarbox/letterbox bars.
	minBarPercent = 3
	// maxBarPercent caps how much may be trimmed from any single edge so a
	// moody or all-black image is never destroyed.
	maxBarPercent = 25
)

// decoded is an artwork ready to draw, with a heavily blurred copy for
// low-resolution frames and the page color it asks for.
type decoded struct {
	bitmap     *ui.Bitmap
	blurred    *ui.Bitmap
	room       Room
	restorable bool
}

// decode decodes artwork bytes once, applies JPEG EXIF orientation, trims
// symmetric baked-in black pillarbox/letterbox bars when present, scales down
// to maxSide, prepares a blurred copy, and reads the page color. A format only
// MyGo decodes (such as AVIF) falls back to MyGo's decoder without bars,
// blurred copy, color, or disk-restore support.
func decode(data []byte, maxSide int) (decoded, error) {
	img, err := decodeToImage(data, maxSide)
	if err != nil {
		if maxSide > 0 {
			b, err := ui.DecodeBitmapScaled(data, maxSide)
			return decoded{bitmap: b}, err
		}
		b, err := ui.DecodeBitmap(data)
		return decoded{bitmap: b}, err
	}
	return decoded{bitmap: ui.NewBitmap(img), blurred: blurImage(img), room: RoomOf(img), restorable: true}, nil
}

// decodeToImage decodes data once, turns it upright by JPEG EXIF orientation,
// trims symmetric black bars, and shrinks it so neither side exceeds maxSide.
func decodeToImage(data []byte, maxSide int) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if o := exifOrientationJPEG(data); o > 1 {
		img = orientImage(img, o)
	}
	if cropped, ok := cropSolidBlackBars(img); ok {
		img = cropped
	}
	return shrinkImage(img, maxSide), nil
}

// exifOrientationJPEG reads a JPEG's EXIF Orientation tag (1..8), or 0 when
// absent or not a JPEG.
func exifOrientationJPEG(jpg []byte) int {
	if len(jpg) < 4 || jpg[0] != 0xff || jpg[1] != 0xd8 {
		return 0
	}
	for i := 2; i+4 <= len(jpg); {
		if jpg[i] != 0xff {
			return 0
		}
		marker, size := jpg[i+1], int(binary.BigEndian.Uint16(jpg[i+2:]))
		if marker == 0xda || size < 2 || i+2+size > len(jpg) {
			return 0
		}
		seg := jpg[i+4 : i+2+size]
		if marker == 0xe1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 0
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 0
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[ifd:]))
	for e := ifd + 2; e+12 <= len(t) && n > 0; e, n = e+12, n-1 {
		if bo.Uint16(t[e:]) == 0x0112 && bo.Uint16(t[e+2:]) == 3 {
			if o := int(bo.Uint16(t[e+8:])); o >= 1 && o <= 8 {
				return o
			}
			return 0
		}
	}
	return 0
}

func orientImage(img image.Image, o int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		for x := range dw {
			var sx, sy int
			switch o {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			default:
				sx, sy = x, y
			}
			out.Set(x, y, img.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return out
}

// cropSolidBlackBars trims matching near-black outer bars on opposite edges
// (both left & right, or both top & bottom). It returns (img, false) when the
// image has no qualifying bars.
func cropSolidBlackBars(img image.Image) (image.Image, bool) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w < 32 || h < 32 {
		return img, false
	}

	minX := max(3, w*minBarPercent/100)
	maxX := w * maxBarPercent / 100
	left, right := 0, 0
	for left < maxX && isBlackColumn(img, b.Min.X+left, b.Min.Y, b.Max.Y) {
		left++
	}
	for right < maxX && isBlackColumn(img, b.Max.X-1-right, b.Min.Y, b.Max.Y) {
		right++
	}
	if left < minX || right < minX {
		left, right = 0, 0
	}

	minY := max(3, h*minBarPercent/100)
	maxY := h * maxBarPercent / 100
	top, bottom := 0, 0
	for top < maxY && isBlackRow(img, b.Min.Y+top, b.Min.X, b.Max.X) {
		top++
	}
	for bottom < maxY && isBlackRow(img, b.Max.Y-1-bottom, b.Min.X, b.Max.X) {
		bottom++
	}
	if top < minY || bottom < minY {
		top, bottom = 0, 0
	}

	if left == 0 && right == 0 && top == 0 && bottom == 0 {
		return img, false
	}
	// Never trim away half or more of either dimension (e.g. an all-black frame).
	newW, newH := w-left-right, h-top-bottom
	if newW <= w/2 || newH <= h/2 {
		return img, false
	}

	rect := image.Rect(b.Min.X+left, b.Min.Y+top, b.Max.X-right, b.Max.Y-bottom)
	out := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			out.Set(x-rect.Min.X, y-rect.Min.Y, img.At(x, y))
		}
	}
	return out, true
}

func isBlackColumn(img image.Image, x, y0, y1 int) bool {
	span := y1 - y0
	if span <= 0 {
		return false
	}
	step := max(1, span/barSampleLimit)
	total, black := 0, 0
	for y := y0; y < y1; y += step {
		total++
		if isBlackPixel(img.At(x, y)) {
			black++
		}
	}
	return total > 0 && black*100 >= total*barMatchPercent
}

func isBlackRow(img image.Image, y, x0, x1 int) bool {
	span := x1 - x0
	if span <= 0 {
		return false
	}
	step := max(1, span/barSampleLimit)
	total, black := 0, 0
	for x := x0; x < x1; x += step {
		total++
		if isBlackPixel(img.At(x, y)) {
			black++
		}
	}
	return total > 0 && black*100 >= total*barMatchPercent
}

func isBlackPixel(c color.Color) bool {
	r, g, b, a := c.RGBA()
	return (a>>8) >= barAlphaMin &&
		(r>>8) <= barChannelMax &&
		(g>>8) <= barChannelMax &&
		(b>>8) <= barChannelMax
}

// ShrinkImage box-averages img down so neither edge exceeds maxSide pixels.
func ShrinkImage(img image.Image, maxSide int) image.Image { return shrinkImage(img, maxSide) }

// shrinkImage box-averages img down so neither edge exceeds maxSide pixels.
func shrinkImage(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if maxSide <= 0 || (sw <= maxSide && sh <= maxSide) {
		return img
	}
	dw, dh := maxSide, maxSide
	if sw > sh {
		dh = max(sh*maxSide/sw, 1)
	} else {
		dw = max(sw*maxSide/sh, 1)
	}
	out := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		y0, y1 := b.Min.Y+y*sh/dh, b.Min.Y+max((y+1)*sh/dh, y*sh/dh+1)
		for x := range dw {
			x0, x1 := b.Min.X+x*sw/dw, b.Min.X+max((x+1)*sw/dw, x*sw/dw+1)
			var sr, sg, sb, sa, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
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
