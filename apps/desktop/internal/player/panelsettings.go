package player

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// The episode panel reads its shape from the names the source gives its videos,
// and a viewer who wants another shape keeps it: the view and the order are
// remembered per title, beside the comment layer's settings, because both belong
// to the same player and the same person.
//
// The file is shared, so it is written as one document with the comment layer's
// fields at the top and one entry per title under "panels". Writing either
// preference keeps the other: a file that lost the danmaku settings because the
// viewer switched a view would be a bug the viewer has to notice to report.

// PanelView is which list the episode panel shows. PanelAuto is the layout the
// names call for; the rest are the viewer overruling that reading.
type PanelView uint8

const (
	// PanelAuto lets the parsed names choose.
	PanelAuto PanelView = iota
	// PanelFilter is the searchable list with the kind filter (view A).
	PanelFilter
	// PanelGrid is the matrix of episode numbers (view B).
	PanelGrid
	// PanelGrouped is the list grouped by issue (view C).
	PanelGrouped
	// PanelList is the plain list of what each video is about (view D).
	PanelList
)

// PanelSort is the order inside one issue of the grouped list: by the date the
// name carried, or by the kind of video.
type PanelSort uint8

const (
	// PanelByDate keeps the issue's videos in the order they aired.
	PanelByDate PanelSort = iota
	// PanelByKind groups them by what they are: the feature, then the rest.
	PanelByKind
)

// PanelChoice is what a viewer chose for one title.
type PanelChoice struct {
	View PanelView `json:"view,omitempty"`
	Sort PanelSort `json:"sort,omitempty"`
}

// playerPrefs stores playback state that persists across episodes and restarts.
// Pointers distinguish omitted fields (legacy files) from explicit values.
type playerPrefs struct {
	Volume         *float64 `json:"volume,omitempty"`
	Muted          *bool    `json:"muted,omitempty"`
	DanmakuEnabled *bool    `json:"danmakuEnabled,omitempty"`
}

func defaultPlayerPrefs() (volume float64, muted, danmaku bool) {
	return defaultVolume, false, true
}

// playerFile is the document on disk: the comment layer's settings, whose field
// names sit at the top level so an older build still reads them, the panel
// choices per title, and general playback preferences.
type playerFile struct {
	Settings
	Panels map[string]PanelChoice `json:"panels,omitempty"`
	Prefs  *playerPrefs           `json:"prefs,omitempty"`
}

// loadPlayerFile reads the whole document. ok is false when there is nothing to
// read or the file cannot be parsed; the caller keeps the defaults then, since a
// preference is never worth keeping a viewer from playing.
func loadPlayerFile(path string) (s Settings, panels map[string]PanelChoice, ok bool) {
	s, panels, _, ok = loadPlayerState(path)
	return s, panels, ok
}

// loadPlayerState reads settings, panel choices, and playback preferences.
func loadPlayerState(path string) (s Settings, panels map[string]PanelChoice, prefs playerPrefs, ok bool) {
	if path == "" {
		return DefaultSettings(), nil, playerPrefs{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultSettings(), nil, playerPrefs{}, false
	}
	var file playerFile
	if err := json.Unmarshal(data, &file); err != nil {
		return DefaultSettings(), nil, playerPrefs{}, false
	}
	if file.Prefs != nil {
		prefs = *file.Prefs
	}
	return file.Settings.clamped(), file.Panels, prefs, true
}

// savePlayerFile writes the document, preserving any stored playback prefs.
func savePlayerFile(path string, s Settings, panels map[string]PanelChoice) error {
	_, _, prefs, _ := loadPlayerState(path)
	return savePlayerState(path, s, panels, prefs)
}

// savePlayerState writes the full player document atomically.
func savePlayerState(path string, s Settings, panels map[string]PanelChoice, prefs playerPrefs) error {
	if path == "" {
		return errors.New("no settings path")
	}
	file := playerFile{Settings: s.clamped(), Panels: panels}
	if prefs.Volume != nil || prefs.Muted != nil || prefs.DanmakuEnabled != nil {
		p := prefs
		file.Prefs = &p
	}
	if len(file.Panels) == 0 {
		file.Panels = nil
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".player-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// clamp keeps a stored choice inside the values this build knows, so a file
// written by a newer one falls back to the reading rather than to no list.
func (c PanelChoice) clamp() PanelChoice {
	if c.View > PanelList {
		c.View = PanelAuto
	}
	if c.Sort > PanelByKind {
		c.Sort = PanelByDate
	}
	return c
}
