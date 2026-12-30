//go:build linux

package player

import (
	"image"
	"log"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

type gError struct {
	domain  uint32
	code    int32
	message *byte
}

const (
	gstMapRead         int32  = 1
	gstSnapshotTimeout uint64 = uint64(500 * time.Millisecond)
)

type gstValue struct {
	typ  uintptr
	data [2]uint64
}

type gstMapInfo struct {
	memory   uintptr
	flags    int32
	_        int32
	data     unsafe.Pointer
	size     uintptr
	maxsize  uintptr
	user     [4]uintptr
	reserved [4]uintptr
}

type gstSnapshotAPI struct {
	elementType     func() uintptr
	sampleType      func() uintptr
	typeFromName    func(name string) uintptr
	isInstanceOf    func(obj, gtype uintptr) bool
	valueInit       func(v *gstValue, gtype uintptr)
	valueDupObject  func(v *gstValue) uintptr
	valueDupBoxed   func(v *gstValue) uintptr
	valueUnset      func(v *gstValue)
	getProperty     func(obj uintptr, name string, v *gstValue)
	objectUnref     func(obj uintptr)
	miniObjectUnref func(obj uintptr)
	capsFromString  func(s string) uintptr
	capsUnref       func(caps uintptr)
	convertSample   func(sample, toCaps uintptr, timeout uint64, err **gError) uintptr
	errorFree       func(err *gError)
	sampleGetBuffer func(sample uintptr) uintptr
	sampleGetCaps   func(sample uintptr) uintptr
	capsGetStruct   func(caps uintptr, idx uint32) uintptr
	structGetInt    func(st uintptr, name string, out *int32) bool
	bufferMap       func(buf uintptr, info *gstMapInfo, flags int32) bool
	bufferUnmap     func(buf uintptr, info *gstMapInfo)
}

var gstSnap = sync.OnceValue(func() *gstSnapshotAPI {
	gst, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	video, err := purego.Dlopen("libgstvideo-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	glib, err := purego.Dlopen("libglib-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var api gstSnapshotAPI
	purego.RegisterLibFunc(&api.elementType, gst, "gst_element_get_type")
	purego.RegisterLibFunc(&api.sampleType, gst, "gst_sample_get_type")
	purego.RegisterLibFunc(&api.typeFromName, gobj, "g_type_from_name")
	purego.RegisterLibFunc(&api.isInstanceOf, gobj, "g_type_check_instance_is_a")
	purego.RegisterLibFunc(&api.valueInit, gobj, "g_value_init")
	purego.RegisterLibFunc(&api.valueDupObject, gobj, "g_value_dup_object")
	purego.RegisterLibFunc(&api.valueDupBoxed, gobj, "g_value_dup_boxed")
	purego.RegisterLibFunc(&api.valueUnset, gobj, "g_value_unset")
	purego.RegisterLibFunc(&api.getProperty, gobj, "g_object_get_property")
	purego.RegisterLibFunc(&api.objectUnref, gst, "gst_object_unref")
	purego.RegisterLibFunc(&api.miniObjectUnref, gst, "gst_mini_object_unref")
	purego.RegisterLibFunc(&api.capsFromString, gst, "gst_caps_from_string")
	purego.RegisterLibFunc(&api.capsUnref, gst, "gst_caps_unref")
	purego.RegisterLibFunc(&api.convertSample, video, "gst_video_convert_sample")
	purego.RegisterLibFunc(&api.errorFree, glib, "g_error_free")
	purego.RegisterLibFunc(&api.sampleGetBuffer, gst, "gst_sample_get_buffer")
	purego.RegisterLibFunc(&api.sampleGetCaps, gst, "gst_sample_get_caps")
	purego.RegisterLibFunc(&api.capsGetStruct, gst, "gst_caps_get_structure")
	purego.RegisterLibFunc(&api.structGetInt, gst, "gst_structure_get_int")
	purego.RegisterLibFunc(&api.bufferMap, gst, "gst_buffer_map")
	purego.RegisterLibFunc(&api.bufferUnmap, gst, "gst_buffer_unmap")
	return &api
})

// captureFrame reads the last displayed frame from playbin's video-sink and
// converts it to an owned RGBA image.
func captureFrame(v *ui.VideoPlayer, _ time.Duration) image.Image {
	if v == nil {
		return nil
	}
	pipe := v.NativePlayer()
	if pipe == 0 {
		return nil
	}
	api := gstSnap()
	if api == nil {
		return nil
	}
	sink := gstGetElementProperty(api, pipe, "video-sink")
	if sink == 0 {
		return nil
	}
	defer api.objectUnref(sink)

	sample := gstGetSampleProperty(api, sink, "last-sample")
	if sample == 0 {
		return nil
	}
	defer api.miniObjectUnref(sample)

	return gstConvertSampleToRGBA(api, sample)
}

func gstGetElementProperty(api *gstSnapshotAPI, obj uintptr, name string) uintptr {
	playbinType := api.typeFromName("GstPlayBin")
	if playbinType == 0 || !api.isInstanceOf(obj, playbinType) {
		return 0
	}
	var val gstValue
	api.valueInit(&val, api.elementType())
	api.getProperty(obj, name, &val)
	elem := api.valueDupObject(&val)
	api.valueUnset(&val)
	return elem
}

func gstGetSampleProperty(api *gstSnapshotAPI, obj uintptr, name string) uintptr {
	appSinkType := api.typeFromName("GstAppSink")
	if appSinkType == 0 || !api.isInstanceOf(obj, appSinkType) {
		return 0
	}
	var val gstValue
	api.valueInit(&val, api.sampleType())
	api.getProperty(obj, name, &val)
	sample := api.valueDupBoxed(&val)
	api.valueUnset(&val)
	return sample
}

func gstConvertSampleToRGBA(api *gstSnapshotAPI, sample uintptr) *image.RGBA {
	caps := api.capsFromString("video/x-raw,format=RGBA")
	if caps == 0 {
		return nil
	}
	defer api.capsUnref(caps)

	var gerr *gError
	conv := api.convertSample(sample, caps, gstSnapshotTimeout, &gerr)
	if gerr != nil {
		msg := ""
		if gerr.message != nil {
			msg = goCString(gerr.message)
		}
		log.Printf("player_exit_frame_convert_failed err=%q", msg)
		api.errorFree(gerr)
	}
	if conv == 0 {
		return nil
	}
	defer api.miniObjectUnref(conv)

	outCaps := api.sampleGetCaps(conv)
	if outCaps == 0 {
		return nil
	}
	st := api.capsGetStruct(outCaps, 0)
	if st == 0 {
		return nil
	}
	var w32, h32 int32
	if !api.structGetInt(st, "width", &w32) || !api.structGetInt(st, "height", &h32) || w32 <= 0 || h32 <= 0 {
		return nil
	}
	w, h := int(w32), int(h32)

	buf := api.sampleGetBuffer(conv)
	if buf == 0 {
		return nil
	}
	var info gstMapInfo
	if !api.bufferMap(buf, &info, gstMapRead) {
		return nil
	}
	defer api.bufferUnmap(buf, &info)

	rowBytes := w * 4
	if info.data == nil || int(info.size) < rowBytes*h {
		return nil
	}
	srcStride := int(info.size) / h
	if srcStride < rowBytes {
		return nil
	}
	src := unsafe.Slice((*byte)(info.data), int(info.size))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		copy(img.Pix[y*img.Stride:y*img.Stride+rowBytes], src[y*srcStride:y*srcStride+rowBytes])
	}
	return img
}

func goCString(p *byte) string {
	const maxLen = 512
	var out []byte
	for i := range maxLen {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out)
}
