//go:build linux

package player

import (
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/ui"
)

const (
	gstFormatTime       int32   = 3
	gstFormatPercent    int32   = 5
	gstFormatPercentMax float64 = 1_000_000
)

var gstBuf = sync.OnceValue(func() *gstBufferAPI {
	lib, err := purego.Dlopen("libgstreamer-1.0.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil
	}
	var api gstBufferAPI
	purego.RegisterLibFunc(&api.newBuffering, lib, "gst_query_new_buffering")
	purego.RegisterLibFunc(&api.elementQuery, lib, "gst_element_query")
	purego.RegisterLibFunc(&api.rangeCount, lib, "gst_query_get_n_buffering_ranges")
	purego.RegisterLibFunc(&api.parseRange, lib, "gst_query_parse_nth_buffering_range")
	purego.RegisterLibFunc(&api.unref, lib, "gst_mini_object_unref")
	return &api
})

type gstBufferAPI struct {
	newBuffering func(format int32) uintptr
	elementQuery func(elem, query uintptr) bool
	rangeCount   func(query uintptr) uint32
	parseRange   func(query uintptr, index uint32, start, stop *int64) bool
	unref        func(obj uintptr)
}

// limitBuffer leaves buffering to GStreamer.
func limitBuffer(*ui.VideoPlayer, time.Duration) {}

// bufferedSpans queries playbin's buffered ranges via GStreamer. Time ranges
// are preferred when provided; otherwise it falls back to GST_FORMAT_PERCENT
// (0..1,000,000), which is what playbin's downloadbuffer/queue2 populate.
func bufferedSpans(v *ui.VideoPlayer, total time.Duration) []bufferSpan {
	if v == nil || total <= 0 {
		return nil
	}
	elem := v.NativePlayer()
	if elem == 0 {
		return nil
	}
	api := gstBuf()
	if api == nil {
		return nil
	}
	if spans := queryTimeRanges(api, elem, total); len(spans) > 0 {
		return spans
	}
	return queryPercentRanges(api, elem)
}

func queryTimeRanges(api *gstBufferAPI, elem uintptr, total time.Duration) []bufferSpan {
	q := api.newBuffering(gstFormatTime)
	if q == 0 {
		return nil
	}
	defer api.unref(q)
	if !api.elementQuery(elem, q) {
		return nil
	}
	n := api.rangeCount(q)
	if n == 0 {
		return nil
	}
	ranges := make([][2]time.Duration, 0, n)
	for i := range n {
		var start, stop int64
		if !api.parseRange(q, i, &start, &stop) || start < 0 || stop <= start {
			continue
		}
		ranges = append(ranges, [2]time.Duration{time.Duration(start), time.Duration(stop)})
	}
	return spansFromTimes(ranges, total)
}

func queryPercentRanges(api *gstBufferAPI, elem uintptr) []bufferSpan {
	q := api.newBuffering(gstFormatPercent)
	if q == 0 {
		return nil
	}
	defer api.unref(q)
	if !api.elementQuery(elem, q) {
		return nil
	}
	n := api.rangeCount(q)
	if n == 0 {
		return nil
	}
	raw := make([]bufferSpan, 0, n)
	for i := range n {
		var start, stop int64
		if !api.parseRange(q, i, &start, &stop) || start < 0 || stop <= start {
			continue
		}
		raw = append(raw, bufferSpan{
			start: float32(float64(start) / gstFormatPercentMax),
			end:   float32(float64(stop) / gstFormatPercentMax),
		})
	}
	return normalizeBufferSpans(raw)
}
