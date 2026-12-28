package player

import (
	"math"
	"slices"
	"time"
)

// bufferSpan is a buffered interval as shares of a video's duration in [0, 1].
type bufferSpan struct {
	start, end float32
}

// normalizeBufferSpans clamps raw spans to [0, 1], drops empty or invalid ones,
// sorts by start, and merges overlapping or nearly touching intervals.
func normalizeBufferSpans(raw []bufferSpan) []bufferSpan {
	if len(raw) == 0 {
		return nil
	}
	out := make([]bufferSpan, 0, len(raw))
	for _, sp := range raw {
		if math.IsNaN(float64(sp.start)) || math.IsNaN(float64(sp.end)) ||
			math.IsInf(float64(sp.start), 0) || math.IsInf(float64(sp.end), 0) {
			continue
		}
		a := max(min(sp.start, 1), 0)
		b := max(min(sp.end, 1), 0)
		if b <= a {
			continue
		}
		out = append(out, bufferSpan{start: a, end: b})
	}
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(x, y bufferSpan) int {
		if x.start < y.start {
			return -1
		}
		if x.start > y.start {
			return 1
		}
		if x.end < y.end {
			return -1
		}
		if x.end > y.end {
			return 1
		}
		return 0
	})
	merged := out[:1]
	for _, sp := range out[1:] {
		last := &merged[len(merged)-1]
		if sp.start <= last.end+1e-4 {
			if sp.end > last.end {
				last.end = sp.end
			}
			continue
		}
		merged = append(merged, sp)
	}
	return merged
}

// spansFromTimes converts buffered time ranges into normalized [0, 1] spans
// against total duration.
func spansFromTimes(ranges [][2]time.Duration, total time.Duration) []bufferSpan {
	if total <= 0 || len(ranges) == 0 {
		return nil
	}
	d := float64(total)
	raw := make([]bufferSpan, 0, len(ranges))
	for _, r := range ranges {
		if r[1] <= r[0] {
			continue
		}
		raw = append(raw, bufferSpan{
			start: float32(float64(r[0]) / d),
			end:   float32(float64(r[1]) / d),
		})
	}
	return normalizeBufferSpans(raw)
}
