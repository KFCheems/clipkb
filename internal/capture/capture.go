package capture

// Options configures the desktop selection watcher and popup trigger.
type Options struct {
	Mode            string // "popup", "hotkey", "both"
	PollIntervalMs  int
	PopupTimeoutSec int
	MinTextLen      int
	Hotkey          string
}

// SaveFunc is invoked when the user confirms adding selected text to the knowledge base.
type SaveFunc func(text, source string) error

// PopupHooks allows the native GUI layer to render a tiny cursor-adjacent floating pill
// and hide it immediately when the selection is cleared or cancelled.
type PopupHooks struct {
	Show func(onConfirm func())
	Hide func()
}

var activeHooks PopupHooks

// RegisterPopupHooks binds native floating-pill callbacks from the GUI package.
func RegisterPopupHooks(h PopupHooks) {
	activeHooks = h
}
