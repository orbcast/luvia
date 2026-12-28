package player

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"luvia/apps/desktop/internal/controls"
	"luvia/apps/desktop/internal/design"
)

// videoSettingsPane holds playback settings that do not belong to the danmaku
// layer, over the controls that open it.
func (v *view) videoSettingsPane() {
	pane := v.popover(func() string { return v.m().VideoSettings() }, 300)
	pane.Children(func() {
		ui.Text(func() string { return v.m().VideoSettings() }).Role(ui.RoleHeading).Level(2).
			Style(design.Body(16, 24, design.Semibold))
		ui.Row().Style(s.MarginTop(8), s.Height(40), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(16)).Children(func() {
			ui.Text(func() string { return v.m().SharpenLabel() }).
				Style(design.Body(14, 21, design.Regular), s.TextColor(design.OnPicture.Alpha(0.85)))
			controls.Switch(v.sharpen, func() string { return v.m().SharpenLabel() }, func(on bool) { v.SetSharpen(on) })
		})
	})
}
