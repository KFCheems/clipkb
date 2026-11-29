package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"clipkb/internal/config"
	"clipkb/internal/obsidian"
)

// WebDAVClient uploads organized Obsidian folders to any WebDAV server (Nutstore/坚果云, Alist, Nextcloud, NAS),
// strictly excluding the local Inbox folder and hidden directories.
type WebDAVClient struct {
	cfg  config.WebDAVConfig
	http *http.Client

	mu        sync.Mutex
	created   map[string]bool
	statePath string
}

type fileStamp struct {
	ModTime int64 `json:"mod_time"`
	Size    int64 `json:"size"`
}

// NewWebDAVClient creates a WebDAV sync client.
func NewWebDAVClient(cfg config.WebDAVConfig) *WebDAVClient {
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		cacheDir = os.TempDir()
	}
	return &WebDAVClient{
		cfg:       cfg,
		http:      &http.Client{Timeout: 30 * time.Second},
		created:   make(map[string]bool),
		statePath: filepath.Join(cacheDir, "clipkb", "webdav_state.json"),
	}
}

// Enabled reports whether WebDAV sync is enabled and configured.
func (c *WebDAVClient) Enabled() bool {
	return c.cfg.Enabled && strings.TrimSpace(c.cfg.URL) != ""
}

// TestConnection verifies WebDAV URL and credentials via PROPFIND (Depth: 0).
func (c *WebDAVClient) TestConnection(ctx context.Context) error {
	if strings.TrimSpace(c.cfg.URL) == "" {
		return fmt.Errorf("请先填写 WebDAV 地址")
	}
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", strings.TrimRight(c.cfg.URL, "/")+"/", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Depth", "0")
	c.applyAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("连接 WebDAV 失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("WebDAV 账号或应用密码错误 (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	if resp.StatusCode == http.StatusNotFound {
		// Base directory doesn't exist yet -> try creating it via MKCOL
		return c.mkcolRaw(ctx, strings.TrimRight(c.cfg.URL, "/")+"/")
	}
	return fmt.Errorf("WebDAV 返回异常状态码 HTTP %d", resp.StatusCode)
}

// UploadNote uploads a single organized note (skipping Inbox) to WebDAV.
func (c *WebDAVClient) UploadNote(ctx context.Context, vault *obsidian.Vault, note *obsidian.Note) error {
	if !c.Enabled() || vault.IsInInbox(note) {
		return nil
	}
	data, err := os.ReadFile(note.AbsPath)
	if err != nil {
		return err
	}
	if err := c.putRelFile(ctx, note.RelPath, data); err != nil {
		return err
	}
	// Also upload category _Index.md if present
	mocRel := path.Join(path.Dir(filepath.ToSlash(note.RelPath)), "_Index.md")
	mocAbs := filepath.Join(vault.Root, filepath.FromSlash(mocRel))
	if mocBytes, err := os.ReadFile(mocAbs); err == nil {
		_ = c.putRelFile(ctx, mocRel, mocBytes)
	}
	return nil
}

// SyncVaultOrganized incrementally uploads all files outside Inbox and hidden folders to WebDAV.
func (c *WebDAVClient) SyncVaultOrganized(ctx context.Context, vault *obsidian.Vault) (uploaded int, skipped int, errs []error) {
	if !c.Enabled() {
		return 0, 0, []error{fmt.Errorf("WebDAV 云同步未启用")}
	}
	stamps := c.loadState()
	inboxLower := strings.ToLower(strings.TrimSpace(vault.InboxFolder))

	_ = filepath.WalkDir(vault.Root, func(absPath string, d os.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		rel, relErr := filepath.Rel(vault.Root, absPath)
		if relErr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		topDir := strings.SplitN(relSlash, "/", 2)[0]

		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || strings.ToLower(topDir) == inboxLower || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || strings.ToLower(topDir) == inboxLower {
			return nil
		}

		info, statErr := d.Info()
		if statErr != nil {
			return nil
		}
		cur := fileStamp{ModTime: info.ModTime().Unix(), Size: info.Size()}
		if prev, ok := stamps[relSlash]; ok && prev == cur {
			skipped++
			return nil
		}

		data, readErr := os.ReadFile(absPath)
		if readErr != nil {
			errs = append(errs, fmt.Errorf("%s: %w", relSlash, readErr))
			return nil
		}
		if putErr := c.putRelFile(ctx, relSlash, data); putErr != nil {
			errs = append(errs, fmt.Errorf("%s: %w", relSlash, putErr))
			return nil
		}
		stamps[relSlash] = cur
		uploaded++
		return nil
	})

	c.saveState(stamps)
	return uploaded, skipped, errs
}

func (c *WebDAVClient) putRelFile(ctx context.Context, relSlash string, data []byte) error {
	relSlash = strings.TrimLeft(filepath.ToSlash(relSlash), "/")
	if dir := path.Dir(relSlash); dir != "" && dir != "." {
		if err := c.ensureRelDir(ctx, dir); err != nil {
			return err
		}
	}
	targetURL := c.buildURL(relSlash)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, targetURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/markdown; charset=utf-8")
	c.applyAuth(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("PUT %s HTTP %d: %s", relSlash, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func (c *WebDAVClient) ensureRelDir(ctx context.Context, relDir string) error {
	parts := strings.Split(strings.Trim(relDir, "/"), "/")
	cur := ""
	for _, p := range parts {
		if p == "" || p == "." {
			continue
		}
		if cur == "" {
			cur = p
		} else {
			cur = cur + "/" + p
		}
		c.mu.Lock()
		done := c.created[cur]
		c.mu.Unlock()
		if done {
			continue
		}
		if err := c.mkcolRaw(ctx, c.buildURL(cur)+"/"); err != nil {
			return err
		}
		c.mu.Lock()
		c.created[cur] = true
		c.mu.Unlock()
	}
	return nil
}

func (c *WebDAVClient) mkcolRaw(ctx context.Context, rawURL string) error {
	req, err := http.NewRequestWithContext(ctx, "MKCOL", rawURL, nil)
	if err != nil {
		return err
	}
	c.applyAuth(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	// 201 Created, 405 Method Not Allowed (already exists), 301/200 are all fine
	if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusMethodNotAllowed ||
		resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusMovedPermanently {
		return nil
	}
	return fmt.Errorf("MKCOL %s HTTP %d", rawURL, resp.StatusCode)
}

func (c *WebDAVClient) buildURL(relSlash string) string {
	base := strings.TrimRight(strings.TrimSpace(c.cfg.URL), "/")
	segs := strings.Split(strings.TrimLeft(relSlash, "/"), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return base + "/" + strings.Join(segs, "/")
}

func (c *WebDAVClient) applyAuth(req *http.Request) {
	if c.cfg.Username != "" || c.cfg.Password != "" {
		req.SetBasicAuth(c.cfg.Username, c.cfg.Password)
	}
}

func (c *WebDAVClient) loadState() map[string]fileStamp {
	out := make(map[string]fileStamp)
	data, err := os.ReadFile(c.statePath)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(data, &out)
	return out
}

func (c *WebDAVClient) saveState(stamps map[string]fileStamp) {
	if dir := filepath.Dir(c.statePath); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
	}
	if data, err := json.MarshalIndent(stamps, "", "  "); err == nil {
		_ = os.WriteFile(c.statePath, data, 0o600)
	}
}
