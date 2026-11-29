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
