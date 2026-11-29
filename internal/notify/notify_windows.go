//go:build windows

package notify

import (
	"strings"
	"sync"
)

var (
	mu      sync.RWMutex
	handler func(title, body string)
)

// RegisterWindowsHandler connects the Windows system tray NIM_MODIFY/NIF_INFO notifier.
func RegisterWindowsHandler(fn func(title, body string)) {
	mu.Lock()
	handler = fn
	mu.Unlock()
}

// Send dispatches a native Windows Action Center / Tray Toast notification.
func Send(title, body string) {
	mu.RLock()
	fn := handler
	mu.RUnlock()
	if fn == nil {
		return
	}
	title = truncate(title, 60)
	body = truncate(body, 220)
	go fn(title, body)
}

func truncate(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
