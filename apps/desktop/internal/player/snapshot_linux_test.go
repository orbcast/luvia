//go:build linux

package player

import (
	"testing"
	"time"

	"github.com/ebitengine/purego"
)

func TestGstConvertSampleToRGBA(t *testing.T) {
	api := gstSnap()
	if api == nil {
		t.Skip("GStreamer libraries not available")
	}
	gst, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip(err)
	}
	app, err := purego.Dlopen("libgstapp-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip(err)
	}
	var (
		gstInit     func(argc, argv uintptr)
		parseLaunch func(desc string, err **gError) uintptr
		setState    func(el uintptr, state int32) int32
		getByName   func(bin uintptr, name string) uintptr
		pullSample  func(sink uintptr, timeout uint64) uintptr
	)
	purego.RegisterLibFunc(&gstInit, gst, "gst_init")
	purego.RegisterLibFunc(&parseLaunch, gst, "gst_parse_launch")
	purego.RegisterLibFunc(&setState, gst, "gst_element_set_state")
	purego.RegisterLibFunc(&getByName, gst, "gst_bin_get_by_name")
	purego.RegisterLibFunc(&pullSample, app, "gst_app_sink_try_pull_sample")

	gstInit(0, 0)
	var gerr *gError
	pipe := parseLaunch("videotestsrc num-buffers=1 pattern=solid-color foreground-color=0xFF10E020 ! video/x-raw,format=NV12,width=64,height=36 ! appsink name=sink", &gerr)
	if gerr != nil {
		api.errorFree(gerr)
	}
	if pipe == 0 {
		t.Skip("could not build GStreamer videotestsrc pipeline")
	}
	defer func() {
		setState(pipe, 1) // GST_STATE_NULL
		api.objectUnref(pipe)
	}()

	sink := getByName(pipe, "sink")
	if sink == 0 {
		t.Fatal("appsink not found")
	}
	defer api.objectUnref(sink)

	setState(pipe, 4) // GST_STATE_PLAYING
	sample := pullSample(sink, uint64(3*time.Second))
	if sample == 0 {
		t.Fatal("no sample pulled from videotestsrc")
	}
	api.miniObjectUnref(sample)

	last := gstGetSampleProperty(api, sink, "last-sample")
	if last == 0 {
		t.Fatal("gstGetSampleProperty returned 0 for appsink last-sample")
	}
	defer api.miniObjectUnref(last)

	img := gstConvertSampleToRGBA(api, last)
	if img == nil {
		t.Fatal("gstConvertSampleToRGBA returned nil")
	}
	if w, h := img.Bounds().Dx(), img.Bounds().Dy(); w != 64 || h != 36 {
		t.Fatalf("converted size = %dx%d, want 64x36", w, h)
	}
	px := img.RGBAAt(32, 18)
	if px.G < 180 || px.R > 60 || px.B > 60 {
		t.Fatalf("unexpected green pixel from NV12 conversion: %+v", px)
	}
}

func TestGstPlaybinVideoSinkProperty(t *testing.T) {
	api := gstSnap()
	if api == nil {
		t.Skip("GStreamer libraries not available")
	}
	gst, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip(err)
	}
	var (
		gstInit     func(argc, argv uintptr)
		factoryMake func(factory, name string) uintptr
		setPropObj  func(obj uintptr, name string, val uintptr, term uintptr)
	)
	purego.RegisterLibFunc(&gstInit, gst, "gst_init")
	purego.RegisterLibFunc(&factoryMake, gst, "gst_element_factory_make")
	gobj, err := purego.Dlopen("libgobject-2.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip(err)
	}
	purego.RegisterLibFunc(&setPropObj, gobj, "g_object_set")

	gstInit(0, 0)
	playbin := factoryMake("playbin", "")
	if playbin == 0 {
		t.Skip("playbin not available")
	}
	defer api.objectUnref(playbin)
	sink := factoryMake("appsink", "")
	if sink == 0 {
		t.Skip("appsink not available")
	}
	setPropObj(playbin, "video-sink", sink, 0)

	got := gstGetElementProperty(api, playbin, "video-sink")
	if got == 0 {
		t.Fatal("gstGetElementProperty returned 0 for playbin video-sink")
	}
	defer api.objectUnref(got)
	if got != sink {
		t.Fatalf("got sink %x, want %x", got, sink)
	}
}
