// Package appwindow owns the close and reopen lifecycle of the app's windows.
package appwindow

// Window is the native window behavior needed by the application lifecycle.
// It is implemented by *mygo.Window; tests use a window without native resources.
type Window interface {
	Show()
	Focus()
	Invalidate()
	OnClosed(func()) func()
	SetFullScreen(bool)
	SetTitle(string)
	Close()
}

// Main creates one window at a time. All operations run on the application's UI thread.
type Main struct {
	create  func() Window
	current Window
	closing bool
}

func New(create func() Window) *Main { return &Main{create: create} }

// SetClosing marks the application as quitting so Refresh never recreates a
// closed window during shutdown.
func (m *Main) SetClosing(closing bool) { m.closing = closing }

// Closing reports whether the application is shutting down.
func (m *Main) Closing() bool { return m.closing }

// Current reports the open window, or nil while there is none. Callers reach
// the native window through it rather than keeping a second handle that a
// close would leave pointing at nothing.
func (m *Main) Current() Window { return m.current }

func (m *Main) Open() {
	if m.current == nil {
		m.current = m.create()
		m.current.OnClosed(func() { m.current = nil })
	} else {
		m.current.Show()
	}
}

// Refresh recreates a closed window and updates its selected state.
func (m *Main) Refresh() {
	if m.closing {
		return
	}
	if m.current == nil {
		m.Open()
	}
	m.current.Invalidate()
}
