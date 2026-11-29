package server

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// PickFolderDialog opens the native OS directory picker dialog so users never need to type paths manually.
func PickFolderDialog(initial string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("kdialog"); err == nil {
			args := []string{"--getexistingdirectory"}
			if initial != "" {
				args = append(args, initial)
			} else {
				args = append(args, ".")
			}
			args = append(args, "--title", "选择 Obsidian 知识库目录")
			return runPicker(ctx, "kdialog", args...)
		}
		if _, err := exec.LookPath("zenity"); err == nil {
			args := []string{"--file-selection", "--directory", "--title=选择 Obsidian 知识库目录"}
			if initial != "" {
				args = append(args, "--filename="+strings.TrimRight(initial, "/")+"/")
			}
			return runPicker(ctx, "zenity", args...)
		}
		return "", fmt.Errorf("未找到 kdialog 或 zenity，请手动输入目录路径")

	case "windows":
		ps := `Add-Type -AssemblyName System.Windows.Forms; ` +
			`$f = New-Object System.Windows.Forms.FolderBrowserDialog; ` +
			`$f.Description = '选择 Obsidian 知识库目录'; ` +
			`$f.ShowNewFolderButton = $true; ` +
			`if ($f.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { Write-Output $f.SelectedPath }`
		return runPicker(ctx, "powershell", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ps)

	default:
		return "", fmt.Errorf("当前系统暂不支持原生目录选择对话框")
	}
}

func runPicker(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("已取消选择")
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		return "", fmt.Errorf("已取消选择")
	}
	return res, nil
}
