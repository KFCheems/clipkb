//go:build linux

package notify

import (
	"os/exec"
	"strings"

	"clipkb/internal/assets"
)

// Send dispatches a native Linux desktop notification (KDE Plasma / GNOME / Dunst via libnotify).
func Send(title, body string) {
	title = strings.TrimSpace(title)
	body = truncate(body, 110)
	go func() {
		if _, err := exec.LookPath("notify-send"); err != nil {
			return
		}
		_ = exec.Command("notify-send",
			"--app-name=ClipKB",
			"--expire-time=2800",
			"--icon="+assets.EnsureIconPNGFile(),
			title,
			body,
		).Run()
	}()
}

func truncate(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
