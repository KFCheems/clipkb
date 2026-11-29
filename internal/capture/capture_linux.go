//go:build linux

package capture

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// CaptureOnce reads the current mouse PRIMARY selection (falling back to CLIPBOARD) and active window title.
func CaptureOnce() (string, string, error) {
	text, err := readSelection(true)
	if err != nil || strings.TrimSpace(text) == "" {
		text, err = readSelection(false)
	}
	if err != nil {
		return "", "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", fmt.Errorf("未检测到选中的文本或剪贴板内容")
	}
	return text, activeWindowTitle(), nil
}

// StartWatcher monitors Linux X11/Wayland PRIMARY mouse selection and shows an action popup ("加入个人知识库").
func StartWatcher(ctx context.Context, opts Options, onSave SaveFunc) error {
	if opts.Mode == "hotkey" {
		log.Printf("[capture/linux] 当前为 hotkey 模式：请在 KDE/GNOME 系统快捷键中绑定 `clipkb capture`")
		<-ctx.Done()
		return nil
	}

	interval := time.Duration(opts.PollIntervalMs) * time.Millisecond
	if interval < 150*time.Millisecond {
		interval = 350 * time.Millisecond
	}
	timeout := time.Duration(opts.PopupTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	minLen := opts.MinTextLen
	if minLen <= 0 {
		minLen = 2
	}

	// Initialize with existing selection so startup doesn't pop up stale text.
	lastText, _ := readSelection(true)
	lastText = strings.TrimSpace(lastText)

	log.Printf("[capture/linux] 划词监听已启动（X11/Wayland PRIMARY 选区 -> 桌面操作弹窗“加入个人知识库”）")

	var (
		popupMu     sync.Mutex
		popupCancel context.CancelFunc
	)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			popupMu.Lock()
			if popupCancel != nil {
				popupCancel()
			}
			popupMu.Unlock()
			return nil
		case <-ticker.C:
			cur, err := readSelection(true)
			if err != nil {
				continue
			}
			cur = strings.TrimSpace(cur)
			if cur == "" || cur == lastText || len([]rune(cur)) < minLen {
				continue
			}
			lastText = cur
			source := activeWindowTitle()

			// Cancel any previous pending popup before showing the new one.
			popupMu.Lock()
			if popupCancel != nil {
				popupCancel()
			}
			pCtx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
			popupCancel = cancel
			popupMu.Unlock()

			go func(capturedText, capturedSource string, pCtx context.Context, cancel context.CancelFunc) {
				defer cancel()
				accepted := promptAddPopup(pCtx, capturedText, timeout)
				if !accepted {
					return
				}
				if err := onSave(capturedText, capturedSource); err != nil {
					log.Printf("[capture/linux] 保存失败: %v", err)
					sendSimpleNotification("ClipKB 保存失败", err.Error())
					return
				}
				preview := truncatePreview(capturedText, 48)
				sendSimpleNotification("✓ 已加入个人知识库 Inbox", preview)
			}(cur, source, pCtx, cancel)
		}
	}
}

// promptAddPopup shows a desktop notification with a clickable "加入个人知识库" button via notify-send.
func promptAddPopup(ctx context.Context, text string, timeout time.Duration) bool {
	if _, err := exec.LookPath("notify-send"); err != nil {
		log.Printf("[capture/linux] 未找到 notify-send，请安装 libnotify（Fedora: sudo dnf install libnotify）或使用快捷键绑定 `clipkb capture`")
		return false
	}

	preview := truncatePreview(text, 80)
	expireMs := fmt.Sprintf("%d", timeout.Milliseconds())
	cmd := exec.CommandContext(ctx, "notify-send",
		"--app-name=ClipKB",
		"--expire-time="+expireMs,
		"--urgency=normal",
		"--action=save=📥 加入个人知识库",
		"选中内容 · 加入知识库？",
		preview,
	)
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "save"
}

func sendSimpleNotification(title, body string) {
	if _, err := exec.LookPath("notify-send"); err != nil {
		return
	}
	_ = exec.Command("notify-send", "--app-name=ClipKB", "--expire-time=2500", title, body).Run()
}

func readSelection(primary bool) (string, error) {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		if _, err := exec.LookPath("wl-paste"); err == nil {
			args := []string{"--no-newline"}
			if primary {
				args = append([]string{"--primary"}, args...)
			}
			return runQuickCmd("wl-paste", args...)
		}
	}

	if _, err := exec.LookPath("xclip"); err == nil {
		sel := "clipboard"
		if primary {
			sel = "primary"
		}
		return runQuickCmd("xclip", "-o", "-selection", sel)
	}

	if _, err := exec.LookPath("xsel"); err == nil {
		flag := "-b"
		if primary {
			flag = "-p"
		}
		return runQuickCmd("xsel", "-o", flag)
	}

	return "", fmt.Errorf("未找到剪贴板工具（请安装 xclip / xsel 或 wl-clipboard）")
}

func activeWindowTitle() string {
	if _, err := exec.LookPath("xdotool"); err == nil {
		if out, err := runQuickCmd("xdotool", "getactivewindow", "getwindowname"); err == nil && strings.TrimSpace(out) != "" {
			return "Linux - " + strings.TrimSpace(out)
		}
	}
	return "Linux Desktop"
}

func runQuickCmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

func truncatePreview(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}
