package player

import (
	"strconv"
	"strings"
	"time"

	"luvia/apps/desktop/internal/titles"
)

// LengthLabel is the length of the video, or a dash while the engine has not
// learned it: a zero would read as a film that cannot start.
func LengthLabel(total time.Duration) string {
	if total <= 0 {
		return "--:--"
	}
	return titles.Clock(total)
}

// WaitLabel is how long a wait has run, as m:ss.
func WaitLabel(wait time.Duration) string {
	seconds := int(max(wait, 0) / time.Second)
	pad := ""
	if seconds%60 < 10 {
		pad = "0"
	}
	return strconv.Itoa(seconds/60) + ":" + pad + strconv.Itoa(seconds%60)
}

// The units of a transfer's speed.
const (
	kilobytes = "KB"
	megabytes = "MB"
)

// SpeedLabel writes bytes a second in the unit read at a glance, rounded so that
// a slow line never reads as a still one.
func SpeedLabel(rate float64) (value, unit string) {
	unit, digits := megabytes, 1
	rate /= 1000 * 1000
	if rate < 1 {
		rate, unit, digits = rate*1000, kilobytes, 0
	}
	if rate < 10 {
		digits++
	}
	return strconv.FormatFloat(rate, 'f', digits, 64), unit
}

func formatBytes(n int64) string {
	if n < 1000*1000 {
		return strconv.FormatFloat(float64(n)/1000, 'f', 0, 64) + " KB"
	}
	return strconv.FormatFloat(float64(n)/(1000*1000), 'f', 1, 64) + " MB"
}

func rateLabel(rate float64) string { return strconv.FormatFloat(rate, 'g', -1, 64) + "x" }

// dotted joins what is not empty, as the panel lists facts.
func dotted(parts ...string) string {
	var out []string
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return strings.Join(out, " · ")
}
