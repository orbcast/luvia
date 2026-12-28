package player

import (
	"log"
	"maps"
	"slices"
	"sync"

	"luvia/apps/desktop/internal/source"
)

// Prefs are the viewer's own settings of the player: sound, the comment layer
// and how each title's episodes are read. They outlive a title and a source.
// Everything but the writing runs on the main thread.
type Prefs struct {
	path string

	settings Settings
	panels   map[string]PanelChoice
	volume   float64
	muted    bool
	danmaku  bool
	sharpen  bool

	// saves holds the newest state not yet on disk, one at most.
	mu     sync.Mutex
	next   *playerState
	saving bool
	idle   *sync.Cond
}

// playerState is the file's content at one moment.
type playerState struct {
	settings Settings
	panels   map[string]PanelChoice
	prefs    playerPrefs
}

// OpenPrefs reads the settings at path. A file that is missing or cannot be read
// gives the defaults, and an empty path keeps changes for the session only.
func OpenPrefs(path string) *Prefs {
	p := &Prefs{path: path, volume: defaultVolume, danmaku: true, panels: map[string]PanelChoice{}}
	p.idle = sync.NewCond(&p.mu)
	settings, panels, prefs, ok := loadPlayerState(path)
	p.settings = settings
	if !ok {
		return p
	}
	if panels != nil {
		p.panels = panels
	}
	if prefs.Volume != nil {
		p.volume = clampF(*prefs.Volume, 0, 1)
	}
	if prefs.Muted != nil {
		p.muted = *prefs.Muted
	}
	if prefs.DanmakuEnabled != nil {
		p.danmaku = *prefs.DanmakuEnabled
	}
	if prefs.Sharpen != nil {
		p.sharpen = *prefs.Sharpen
	}
	return p
}

// save writes the settings in the background. Changes made while a write runs
// become one more write, so a dragged slider costs few of them.
func (p *Prefs) save() {
	if p.path == "" {
		return
	}
	volume, muted, danmaku, sharpen := p.volume, p.muted, p.danmaku, p.sharpen
	next := &playerState{p.settings, maps.Clone(p.panels), playerPrefs{Volume: &volume, Muted: &muted, DanmakuEnabled: &danmaku, Sharpen: &sharpen}}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next = next
	if !p.saving {
		p.saving = true
		go p.write()
	}
}

func (p *Prefs) write() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.next != nil {
		now := p.next
		p.next = nil
		p.mu.Unlock()
		if err := savePlayerState(p.path, now.settings, now.panels, now.prefs); err != nil {
			log.Printf("player_settings_save_failed: %v", err)
		}
		p.mu.Lock()
	}
	p.saving = false
	p.idle.Broadcast()
}

// Flush waits until every change is on disk.
func (p *Prefs) Flush() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.saving {
		p.idle.Wait()
	}
}

func (p *Prefs) panel(ref source.Ref) PanelChoice { return p.panels[ref.String()].clamp() }

func (p *Prefs) setPanel(ref source.Ref, c PanelChoice) {
	if ref.IsZero() || p.panel(ref) == c.clamp() {
		return
	}
	p.panels[ref.String()] = c.clamp()
	p.save()
}

// rates are the speeds the button steps through, and orderedRates the same from
// the slowest, which the keys step along.
var (
	rates        = []float64{1, 1.25, 1.5, 2, 0.75, 0.5}
	orderedRates = slices.Sorted(slices.Values(rates))
)

// defaultVolume is the level of a viewer who never chose one.
const defaultVolume = 0.7
