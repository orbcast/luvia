//go:build darwin

package player

import (
	"image"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

const (
	cvLockReadOnly    uint64 = 1
	cvPixelFormat420v uint32 = 0x34323076 // kCVPixelFormatType_420YpCbCr8BiPlanarVideoRange
	cvPixelFormat420f uint32 = 0x34323066 // kCVPixelFormatType_420YpCbCr8BiPlanarFullRange
	cvPixelFormatBGRA uint32 = 0x42475241 // kCVPixelFormatType_32BGRA
)

type cvSnapshotAPI struct {
	copyPixelBuffer func(objc.ID, objc.SEL, cmTime, *cmTime) uintptr
	release         func(buf uintptr)
	width           func(buf uintptr) uint
	height          func(buf uintptr) uint
	pixelFormat     func(buf uintptr) uint32
	lock            func(buf uintptr, flags uint64) int32
	unlock          func(buf uintptr, flags uint64) int32
	base            func(buf uintptr) unsafe.Pointer
	stride          func(buf uintptr) uint
	planeBase       func(buf uintptr, plane uint) unsafe.Pointer
	planeStride     func(buf uintptr, plane uint) uint
}

var cvSnap = sync.OnceValue(func() *cvSnapshotAPI {
	objcLib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil
	}
	cv, err := purego.Dlopen("/System/Library/Frameworks/CoreVideo.framework/CoreVideo", purego.RTLD_GLOBAL|purego.RTLD_NOW)
	if err != nil {
		return nil
	}
	addr, err := purego.Dlsym(objcLib, "objc_msgSend")
	if err != nil {
		return nil
	}
	var api cvSnapshotAPI
	purego.RegisterFunc(&api.copyPixelBuffer, addr)
	purego.RegisterLibFunc(&api.release, cv, "CVBufferRelease")
	purego.RegisterLibFunc(&api.width, cv, "CVPixelBufferGetWidth")
	purego.RegisterLibFunc(&api.height, cv, "CVPixelBufferGetHeight")
	purego.RegisterLibFunc(&api.pixelFormat, cv, "CVPixelBufferGetPixelFormatType")
	purego.RegisterLibFunc(&api.lock, cv, "CVPixelBufferLockBaseAddress")
	purego.RegisterLibFunc(&api.unlock, cv, "CVPixelBufferUnlockBaseAddress")
	purego.RegisterLibFunc(&api.base, cv, "CVPixelBufferGetBaseAddress")
	purego.RegisterLibFunc(&api.stride, cv, "CVPixelBufferGetBytesPerRow")
	purego.RegisterLibFunc(&api.planeBase, cv, "CVPixelBufferGetBaseAddressOfPlane")
	purego.RegisterLibFunc(&api.planeStride, cv, "CVPixelBufferGetBytesPerRowOfPlane")
	return &api
})

// captureFrame copies the currently shown frame from AVPlayerItemVideoOutput
// attached to v's AVPlayerItem into an owned RGBA image.
func captureFrame(v *ui.VideoPlayer, at time.Duration) image.Image {
	if v == nil {
		return nil
	}
	item := playerItem(v)
	if item == 0 {
		return nil
	}
	outputClass := objc.ID(objc.GetClass("AVPlayerItemVideoOutput"))
	if outputClass == 0 {
		return nil
	}
	outputs := item.Send(objc.RegisterName("outputs"))
	if outputs == 0 {
		return nil
	}
	api := cvSnap()
	if api == nil {
		return nil
	}
	count := objc.Send[uint](outputs, objc.RegisterName("count"))
	atSel := objc.RegisterName("objectAtIndex:")
	kindSel := objc.RegisterName("isKindOfClass:")
	copySel := objc.RegisterName("copyPixelBufferForItemTime:itemTimeForDisplay:")
	target := cmTimeOf(at)
	for i := range count {
		out := outputs.Send(atSel, i)
		if out == 0 || !objc.Send[bool](out, kindSel, outputClass) {
			continue
		}
		var shown cmTime
		buf := api.copyPixelBuffer(out, copySel, target, &shown)
		if buf == 0 {
			continue
		}
		img := cvBufferToRGBA(api, buf)
		api.release(buf)
		if img != nil {
			return img
		}
	}
	return nil
}

func cvBufferToRGBA(api *cvSnapshotAPI, buf uintptr) *image.RGBA {
	w, h := int(api.width(buf)), int(api.height(buf))
	if w <= 0 || h <= 0 {
		return nil
	}
	if api.lock(buf, cvLockReadOnly) != 0 {
		return nil
	}
	defer api.unlock(buf, cvLockReadOnly)

	switch api.pixelFormat(buf) {
	case cvPixelFormatBGRA:
		return bgraToRGBA(api.base(buf), int(api.stride(buf)), w, h)
	case cvPixelFormat420v:
		return nv12ToRGBA(api.planeBase(buf, 0), int(api.planeStride(buf, 0)),
			api.planeBase(buf, 1), int(api.planeStride(buf, 1)), w, h, false)
	case cvPixelFormat420f:
		return nv12ToRGBA(api.planeBase(buf, 0), int(api.planeStride(buf, 0)),
			api.planeBase(buf, 1), int(api.planeStride(buf, 1)), w, h, true)
	default:
		return nil
	}
}

func bgraToRGBA(base unsafe.Pointer, stride, w, h int) *image.RGBA {
	if base == nil || stride < w*4 {
		return nil
	}
	src := unsafe.Slice((*byte)(base), stride*h)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := src[y*stride:]
		dst := img.Pix[y*img.Stride:]
		for x := range w {
			si, di := x*4, x*4
			dst[di] = row[si+2]
			dst[di+1] = row[si+1]
			dst[di+2] = row[si]
			dst[di+3] = 255
		}
	}
	return img
}

func nv12ToRGBA(yPtr unsafe.Pointer, yStride int, uvPtr unsafe.Pointer, uvStride, w, h int, fullRange bool) *image.RGBA {
	if yPtr == nil || uvPtr == nil || yStride < w || uvStride < ((w+1)/2)*2 {
		return nil
	}
	uvH := (h + 1) / 2
	yData := unsafe.Slice((*byte)(yPtr), yStride*h)
	uvData := unsafe.Slice((*byte)(uvPtr), uvStride*uvH)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		yRow := yData[y*yStride:]
		uvRow := uvData[(y/2)*uvStride:]
		dst := img.Pix[y*img.Stride:]
		for x := range w {
			yv := int32(yRow[x])
			ui := (x / 2) * 2
			cb := int32(uvRow[ui]) - 128
			cr := int32(uvRow[ui+1]) - 128
			var r, g, b int32
			if fullRange {
				r = yv + ((1436 * cr) >> 10)
				g = yv - ((352*cb + 731*cr) >> 10)
				b = yv + ((1815 * cb) >> 10)
			} else {
				c := yv - 16
				if c < 0 {
					c = 0
				}
				r = (1192*c + 1634*cr) >> 10
				g = (1192*c - 400*cb - 833*cr) >> 10
				b = (1192*c + 2066*cb) >> 10
			}
			di := x * 4
			dst[di] = clampByte(r)
			dst[di+1] = clampByte(g)
			dst[di+2] = clampByte(b)
			dst[di+3] = 255
		}
	}
	return img
}

func clampByte(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}
