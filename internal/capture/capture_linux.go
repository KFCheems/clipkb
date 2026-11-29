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

// StartWatcher monitors Linux X11/Wayland PRIMARY mouse selection.
// Shows a tiny "+ 知识库" floating pill beside the cursor and hides it immediately when selection is cleared.
func StartWatcher(ctx context.Context, opts Options, onSave SaveFunc) error {
	if opts.Mode == "hotkey" {
		log.Printf("[capture/linux] 当前为 hotkey 模式：请在 KDE/GNOME 系统快捷键中绑定 `clipkb capture`")
		<-ctx.Done()
		return nil
	}

	minLen := opts.MinTextLen
	if minLen <= 0 {
		minLen = 2
	}

	// Ignore any pre-existing selection at startup.
	lastText, _ := readSelection(true)
	lastText = strings.TrimSpace(lastText)
	pillVisible := false

	log.Printf("[capture/linux] 划词悬浮胶囊已启动（取消选中立即消失）")

	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if activeHooks.Hide != nil {
				activeHooks.Hide()
			}
			return nil
		case <-ticker.C:
			cur, err := readSelection(true)
			if err != nil {
				cur = ""
			}
			cur = strings.TrimSpace(cur)

			// Selection cleared / cancelled -> hide pill IMMEDIATELY!
			if cur == "" {
				if pillVisible {
					pillVisible = false
					if activeHooks.Hide != nil {
						activeHooks.Hide()
					}
				}
				lastText = ""
				continue
			}

			if cur == lastText || len([]rune(cur)) < minLen {
				continue
			}

			lastText = cur
			source := activeWindowTitle()
			capturedText := cur

			if activeHooks.Show != nil {
				pillVisible = true
				activeHooks.Show(func() {
					pillVisible = false
					if err := onSave(capturedText, source); err != nil {
						log.Printf("[capture/linux] 保存失败: %v", err)
					}
				})
			}
		}
	}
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
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}
