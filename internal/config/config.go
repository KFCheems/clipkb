package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config holds all application settings for clipkb.
type Config struct {
	Server   ServerConfig   `json:"server"`
	Obsidian ObsidianConfig `json:"obsidian"`
	Capture  CaptureConfig  `json:"capture"`
	AI       AIConfig       `json:"ai"`
	Feishu   FeishuConfig   `json:"feishu"`
	WebDAV   WebDAVConfig   `json:"webdav"`
}

type ServerConfig struct {
	ListenAddr string `json:"listen_addr"`
}

type ObsidianConfig struct {
	VaultPath   string   `json:"vault_path"`
	InboxFolder string   `json:"inbox_folder"`
	Categories  []string `json:"categories"`
	UpdateMOC   bool     `json:"update_moc"`
}

type CaptureConfig struct {
	Enabled         bool   `json:"enabled"`
	Mode            string `json:"mode"`             // "popup" (mouse select popup), "hotkey" (hotkey only), "both"
	PollIntervalMs  int    `json:"poll_interval_ms"` // selection check interval in ms
	PopupTimeoutSec int    `json:"popup_timeout_sec"`
	MinTextLen      int    `json:"min_text_len"`
	Hotkey          string `json:"hotkey"` // e.g. "Alt+Shift+K" on Windows
}

type AIConfig struct {
	Enabled              bool   `json:"enabled"`
	BaseURL              string `json:"base_url"` // OpenAI-compatible base URL, e.g. http://127.0.0.1:11434/v1
	APIKey               string `json:"api_key"`
	Model                string `json:"model"`
	AutoOrganize         bool   `json:"auto_organize"`
	OrganizeIntervalMins int    `json:"organize_interval_mins"`
	TimeoutSec           int    `json:"timeout_sec"`
}

type FeishuConfig struct {
	// API Domain: https://open.feishu.cn (China) or https://open.larksuite.com (International)
	Domain string `json:"domain"`

	// Mode 1: Custom Group Bot Webhook (easiest one-way push)
	WebhookURL    string `json:"webhook_url"`
	WebhookSecret string `json:"webhook_secret"`

	// Mode 2 & 3: Feishu Self-Built App (Bot Search/Inbox + Bitable Sync)
	AppID             string `json:"app_id"`
	AppSecret         string `json:"app_secret"`
	UseCLI            bool   `json:"use_cli"`
	LongConnection    bool   `json:"long_connection"`
	WikiEnabled       bool   `json:"wiki_enabled"`
	WikiSpaceID       string `json:"wiki_space_id"` // true = official WebSocket long connection (no public IP/URL needed!)
	VerificationToken string `json:"verification_token"`
	EncryptKey        string `json:"encrypt_key"`

	// Bitable Sync (optional: sync notes to a Feishu Multi-dimensional Table)
	BitableAppToken string `json:"bitable_app_token"`
	BitableTableID  string `json:"bitable_table_id"`
	AutoSync        bool   `json:"auto_sync"`
}


type WebDAVConfig struct {
	Enabled  bool   `json:"enabled"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
	AutoSync bool   `json:"auto_sync"`
}

// DefaultConfig returns a ready-to-customize default configuration.
func defaultDocumentsDir(home string) string {
	if home == "" {
		return "Documents"
	}
	docs := filepath.Join(home, "Documents")
	if fi, err := os.Stat(docs); err == nil && fi.IsDir() {
		return docs
	}
	zhDocs := filepath.Join(home, "文档")
	if fi, err := os.Stat(zhDocs); err == nil && fi.IsDir() {
		return zhDocs
	}
	return docs
}

func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	defaultVault := filepath.Join(defaultDocumentsDir(home), "ObsidianVault")

	return &Config{
		Server: ServerConfig{
			ListenAddr: "127.0.0.1:18765",
		},
		Obsidian: ObsidianConfig{
			VaultPath:   defaultVault,
			InboxFolder: "00-Inbox",
			Categories: []string{
				"01-Tech",
				"02-Work",
				"03-Reading",
				"04-Life",
				"05-Ideas",
				"99-Archive",
			},
			UpdateMOC: true,
		},
		Capture: CaptureConfig{
			Enabled:         true,
			Mode:            "both",
			PollIntervalMs:  350,
			PopupTimeoutSec: 5,
			MinTextLen:      2,
			Hotkey:          "Alt+Shift+K",
		},
		AI: AIConfig{
			Enabled:              true,
			BaseURL:              "http://127.0.0.1:11434/v1",
			APIKey:               "ollama",
			Model:                "qwen2.5:7b",
			AutoOrganize:         false,
			OrganizeIntervalMins: 10,
			TimeoutSec:           60,
		},
		Feishu: FeishuConfig{
			Domain:         "https://open.feishu.cn",
			LongConnection: true,
			WikiEnabled:    true,
			AutoSync:       false,
		},
	}
}

// Load reads configuration from path, creating a default file if it does not exist.
func Load(path string) (*Config, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		cfg := DefaultConfig()
		if err := Save(path, cfg); err != nil {
			return nil, fmt.Errorf("create default config: %w", err)
		}
		return cfg, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	if cfg.Server.ListenAddr == "" {
		cfg.Server.ListenAddr = "127.0.0.1:18765"
	}
	if cfg.Obsidian.InboxFolder == "" {
		cfg.Obsidian.InboxFolder = "00-Inbox"
	}
	if cfg.Capture.PollIntervalMs <= 0 {
		cfg.Capture.PollIntervalMs = 350
	}
	if cfg.Capture.PopupTimeoutSec <= 0 {
		cfg.Capture.PopupTimeoutSec = 5
	}
	if cfg.Capture.MinTextLen <= 0 {
		cfg.Capture.MinTextLen = 2
	}
	if cfg.AI.TimeoutSec <= 0 {
		cfg.AI.TimeoutSec = 60
	}
	if cfg.Feishu.Domain == "" {
		cfg.Feishu.Domain = "https://open.feishu.cn"
	}
	return cfg, nil
}

// Save writes cfg to path in pretty JSON format.
func Save(path string, cfg *Config) error {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
