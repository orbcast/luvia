package titles

import (
	"fmt"
	"time"

	"luvia/apps/desktop/internal/episodes"
	"luvia/apps/desktop/locales"
)

// CutName names the version of an episode a video is.
func CutName(m locales.Messages, kind episodes.Kind) string {
	switch kind {
	case episodes.KindPure:
		return m.PanelKindPure()
	case episodes.KindExtra:
		return m.PanelKindExtra()
	case episodes.KindTrailer:
		return m.PanelKindTrailer()
	case episodes.KindBehind:
		return m.PanelKindBehind()
	default:
		return m.PanelKindMain()
	}
}

// PartName is the word for the part of an issue a video covers, empty for all
// of it.
func PartName(m locales.Messages, part episodes.Part) string {
	switch part {
	case episodes.PartTop:
		return m.PanelPartTop()
	case episodes.PartMiddle:
		return m.PanelPartMiddle()
	case episodes.PartBottom:
		return m.PanelPartBottom()
	}
	return ""
}

// Clock writes a running time as mm:ss, or h:mm:ss past an hour.
func Clock(d time.Duration) string {
	total := int(max(d, 0) / time.Second)
	if h := total / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, total/60%60, total%60)
	}
	return fmt.Sprintf("%02d:%02d", total/60, total%60)
}
