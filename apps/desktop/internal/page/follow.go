package page

import (
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/locales"
)

// FollowButton follows the title a page is about, or stops.
func FollowButton(m func() locales.Messages, on func() bool, compact bool, toggle func()) ui.Element {
	return controls.PaneButton{
		Icon: func() string {
			if on() {
				return "bookmark-filled"
			}
			return "bookmark"
		},
		Label: func() string {
			if on() {
				return m().FollowingShow()
			}
			return m().Follow()
		},
		On: on, Compact: compact, Click: toggle,
	}.View()
}
