package assets

import (
	_ "embed"
	"os"
	"path/filepath"
	"sync"
)

//go:embed icon.png
var IconPNG []byte

//go:embed icon.ico
var IconICO []byte

var (
	oncePNG sync.Once
	pathPNG string
	onceICO sync.Once
	pathICO string
)

// EnsureIconPNGFile writes the embedded PNG icon to the user cache dir once and returns its path.
func EnsureIconPNGFile() string {
	oncePNG.Do(func() {
		dir, err := os.UserCacheDir()
		if err != nil {
			dir = os.TempDir()
		}
		targetDir := filepath.Join(dir, "clipkb")
		_ = os.MkdirAll(targetDir, 0o755)
		p := filepath.Join(targetDir, "icon.png")
		if err := os.WriteFile(p, IconPNG, 0o644); err == nil {
			pathPNG = p
		}
	})
	return pathPNG
}

// EnsureIconICOFile writes the embedded ICO icon to the temp/cache dir once and returns its path.
func EnsureIconICOFile() string {
	onceICO.Do(func() {
		dir, err := os.UserCacheDir()
		if err != nil {
			dir = os.TempDir()
		}
		targetDir := filepath.Join(dir, "clipkb")
		_ = os.MkdirAll(targetDir, 0o755)
		p := filepath.Join(targetDir, "icon.ico")
		if err := os.WriteFile(p, IconICO, 0o644); err == nil {
			pathICO = p
		}
	})
	return pathICO
}
