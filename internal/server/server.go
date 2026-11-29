package server

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"clipkb/internal/ai"
	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/notify"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
)

//go:embed ui/index.html
var uiFS embed.FS

// Server exposes the local GUI, REST API, live config hot-reload, and Feishu webhook endpoint.
type Server struct {
	mu        sync.RWMutex
	cfgPath   string
	cfg       *config.Config
	vault     *obsidian.Vault
	organizer *ai.Organizer
	feishuCli *feishu.Client
	bot       *feishu.BotHandler
	onReload  func(*config.Config)
}

// New creates a configured HTTP server.
func New(cfgPath string, cfg *config.Config, vault *obsidian.Vault, organizer *ai.Organizer, feishuCli *feishu.Client) *Server {
	return &Server{
		cfgPath:   cfgPath,
		cfg:       cfg,
		vault:     vault,
		organizer: organizer,
		feishuCli: feishuCli,
		bot:       feishu.NewBotHandler(feishuCli, vault, organizer),
	}
}


// ApplyConfig validates, persists, and hot-reloads configuration for both GUI and HTTP API.
func (s *Server) ApplyConfig(incoming *config.Config) error {
	if strings.TrimSpace(incoming.Obsidian.VaultPath) == "" {
		return fmt.Errorf("Obsidian 仓库目录不能为空")
	}
	if incoming.Server.ListenAddr == "" {
		incoming.Server.ListenAddr = "127.0.0.1:18765"
	}
	if incoming.Obsidian.InboxFolder == "" {
		incoming.Obsidian.InboxFolder = "00-Inbox"
	}
	if incoming.Feishu.Domain == "" {
		incoming.Feishu.Domain = "https://open.feishu.cn"
	}
	newVault, err := obsidian.NewVault(incoming.Obsidian.VaultPath, incoming.Obsidian.InboxFolder, incoming.Obsidian.Categories, incoming.Obsidian.UpdateMOC)
	if err != nil {
		return fmt.Errorf("无法打开 Obsidian 目录: %w", err)
	}
	if s.cfgPath != "" {
		if err := config.Save(s.cfgPath, incoming); err != nil {
			return fmt.Errorf("保存配置文件失败: %w", err)
		}
	}
	newOrg := ai.NewOrganizer(incoming.AI)
	newFS := feishu.NewClient(incoming.Feishu)
	newBot := feishu.NewBotHandler(newFS, newVault, newOrg)

	s.mu.Lock()
	s.cfg = incoming
	s.vault = newVault
	s.organizer = newOrg
	s.feishuCli = newFS
	s.bot = newBot
	hook := s.onReload
	s.mu.Unlock()

	if hook != nil {
		hook(incoming)
	}
	return nil
}

// SetReloadHook registers a callback invoked after configuration is updated via GUI.
func (s *Server) SetReloadHook(fn func(*config.Config)) {
	s.mu.Lock()
	s.onReload = fn
	s.mu.Unlock()
}

// Snapshot returns current active components safely.
func (s *Server) Snapshot() (*config.Config, *obsidian.Vault, *ai.Organizer, *feishu.Client, *feishu.BotHandler) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg, s.vault, s.organizer, s.feishuCli, s.bot
}

// Handler builds the HTTP mux with CORS support for local browser bookmarklets/extensions.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	uiSub, _ := fs.Sub(uiFS, "ui")
	mux.Handle("/", http.FileServer(http.FS(uiSub)))

	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/pick-folder", s.handlePickFolder)
	mux.HandleFunc("/api/test/ai", s.handleTestAI)
	mux.HandleFunc("/api/test/feishu", s.handleTestFeishu)
	mux.HandleFunc("/api/inbox", s.handleInbox)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/organize", s.handleOrganize)
	mux.HandleFunc("/api/feishu/sync", s.handleFeishuSync)
	mux.HandleFunc("/feishu/webhook", func(w http.ResponseWriter, r *http.Request) {
		_, _, _, _, bot := s.Snapshot()
		bot.ServeHTTP(w, r)
	})

	return withCORS(mux)
}

// AddInboxAndNotify saves a note to Obsidian Inbox and triggers optional Feishu Webhook/Bitable sync.
func (s *Server) AddInboxAndNotify(ctx context.Context, content, source string, tags []string) (*obsidian.Note, error) {
	_, vault, _, _, _ := s.Snapshot()
	note, err := vault.AddInbox(content, source, tags)
	if err != nil {
		return nil, err
	}
	notify.Send("📥 已存入知识库 Inbox", note.Title)
	// Inbox stays strictly local; cloud sync only uploads organized category folders.
	return note, nil
}

func (s *Server) syncNewNoteAsync(note *obsidian.Note) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	cfg, vault, _, fsCli, _ := s.Snapshot()
	if fsCli.WebhookEnabled() && cfg.Feishu.AutoSync {
		if err := fsCli.PushNoteToWebhook(ctx, note); err != nil {
			log.Printf("[feishu] webhook push error: %v", err)
		}
	}
	if fsCli.BitableEnabled() && cfg.Feishu.AutoSync {
		if recID, err := fsCli.SyncNoteToBitable(ctx, note); err != nil {
			log.Printf("[feishu] bitable sync error: %v", err)
		} else if recID != "" {
			_ = vault.UpdateFeishuRecordID(note, recID)
		}
	}
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	cfg, vault, org, fsCli, _ := s.Snapshot()
	all, err := vault.ListNotes()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	inboxCount := 0
	for _, n := range all {
		if n.Status == "inbox" {
			inboxCount++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":                  len(all),
		"inbox":                  inboxCount,
		"vault_path":             vault.Root,
		"ai_enabled":             org != nil && org.Enabled(),
		"feishu_enabled":         fsCli != nil && (fsCli.WebhookEnabled() || fsCli.AppEnabled()),
		"feishu_long_connection": cfg.Feishu.LongConnection && fsCli != nil && fsCli.AppEnabled(),
		"capture_enabled":        cfg.Capture.Enabled,
	})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg, _, _, _, _ := s.Snapshot()
		writeJSON(w, http.StatusOK, cfg)

	case http.MethodPost:
		var incoming config.Config
		if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "配置格式无效: " + err.Error()})
			return
		}
		if strings.TrimSpace(incoming.Obsidian.VaultPath) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "Obsidian 仓库目录不能为空"})
			return
		}
		if incoming.Server.ListenAddr == "" {
			incoming.Server.ListenAddr = "127.0.0.1:18765"
		}
		if incoming.Obsidian.InboxFolder == "" {
			incoming.Obsidian.InboxFolder = "00-Inbox"
		}
		if incoming.Feishu.Domain == "" {
			incoming.Feishu.Domain = "https://open.feishu.cn"
		}

		newVault, err := obsidian.NewVault(incoming.Obsidian.VaultPath, incoming.Obsidian.InboxFolder, incoming.Obsidian.Categories, incoming.Obsidian.UpdateMOC)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无法打开 Obsidian 目录: " + err.Error()})
			return
		}

		if s.cfgPath != "" {
			if err := config.Save(s.cfgPath, &incoming); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存配置文件失败: " + err.Error()})
				return
			}
		}

		newOrg := ai.NewOrganizer(incoming.AI)
		newFS := feishu.NewClient(incoming.Feishu)
		newBot := feishu.NewBotHandler(newFS, newVault, newOrg)

		s.mu.Lock()
		s.cfg = &incoming
		s.vault = newVault
		s.organizer = newOrg
		s.feishuCli = newFS
		s.bot = newBot
		hook := s.onReload
		s.mu.Unlock()

		if hook != nil {
			hook(&incoming)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "配置已保存并实时生效",
		})

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handlePickFolder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg, _, _, _, _ := s.Snapshot()
	path, err := PickFolderDialog(cfg.Obsidian.VaultPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"cancelled": true, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path})
}

func (s *Server) handleTestAI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var aiCfg config.AIConfig
	if err := json.NewDecoder(r.Body).Decode(&aiCfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "参数解析失败"})
		return
	}
	if strings.TrimSpace(aiCfg.BaseURL) == "" || strings.TrimSpace(aiCfg.Model) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请先填写 Base URL 和 Model"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{
		"model":      aiCfg.Model,
		"max_tokens": 16,
		"messages": []map[string]string{
			{"role": "user", "content": "回复OK"},
		},
	})
	endpoint := strings.TrimRight(aiCfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if aiCfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+aiCfg.APIKey)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": "连接失败: " + err.Error()})
		return
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": fmt.Sprintf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "AI 接口连接成功 (" + aiCfg.Model + ")"})
}

func (s *Server) handleTestFeishu(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var fsCfg config.FeishuConfig
	if err := json.NewDecoder(r.Body).Decode(&fsCfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "参数解析失败"})
		return
	}
	cli := feishu.NewClient(fsCfg)
	if !cli.AppEnabled() && !cli.WebhookEnabled() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请先填写飞书 App ID / App Secret 或群机器人 Webhook URL"})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	if cli.AppEnabled() {
		if _, err := cli.GetTenantAccessToken(ctx); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "飞书应用鉴权失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "飞书自建应用鉴权成功！保存后将自动建立长连接。"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "已检测到群机器人 Webhook 地址，保存后即可推送。"})
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	_, vault, _, _, _ := s.Snapshot()
	switch r.Method {
	case http.MethodGet:
		notes, err := vault.ListInbox()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"notes": notes})
	case http.MethodPost:
		var req struct {
			Content string   `json:"content"`
			Source  string   `json:"source"`
			Tags    []string `json:"tags"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid JSON body"})
			return
		}
		note, err := s.AddInboxAndNotify(r.Context(), req.Content, req.Source, req.Tags)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"note": note})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	q := r.URL.Query().Get("q")
	cat := r.URL.Query().Get("category")
	tag := r.URL.Query().Get("tag")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20
	}

	_, vault, _, _, _ := s.Snapshot()
	notes, err := vault.ListNotes()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	hits := search.Search(notes, q, cat, tag, limit)
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

func (s *Server) handleOrganize(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg, vault, org, fsCli, _ := s.Snapshot()
	if org == nil || !org.Enabled() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "AI 整理未启用，请先在「设置」页面配置 AI 接口"})
		return
	}

	count, errs := org.OrganizeInbox(r.Context(), vault, func(n *obsidian.Note) {
		if fsCli != nil && cfg.Feishu.AutoSync {
			if fsCli.CLIEnabled() && !fsCli.WikiEnabled() {
				if nt, docID, _, err := fsCli.SyncNoteViaCLI(r.Context(), n); err == nil && docID != "" {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
			}
			if fsCli.WikiEnabled() {
				if nt, docID, _, err := fsCli.SyncNoteToWiki(r.Context(), n); err == nil && nt != "" {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
			}
			if fsCli.BitableEnabled() {
				if recID, err := fsCli.SyncNoteToBitable(r.Context(), n); err == nil && recID != "" {
					_ = vault.UpdateFeishuRecordID(n, recID)
				}
			}
			if fsCli.WebhookEnabled() {
				_ = fsCli.PushNoteToWebhook(r.Context(), n)
			}
		}
	})
	var errMsgs []string
	for _, e := range errs {
		errMsgs = append(errMsgs, e.Error())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"organized": count,
		"errors":    errMsgs,
	})
}

func (s *Server) handleFeishuSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	_, vault, _, fsCli, _ := s.Snapshot()
	if fsCli == nil || (!fsCli.CLIEnabled() && !fsCli.WikiEnabled() && !fsCli.BitableEnabled() && !fsCli.WebhookEnabled()) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "飞书同步未配置，请先在「设置」页面填写飞书参数或完成一键授权"})
		return
	}
	notes, err := vault.ListOrganized()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	synced := 0
	var errMsgs []string
	for _, n := range notes {
		if fsCli.CLIEnabled() && !fsCli.WikiEnabled() {
			nt, docID, created, err := fsCli.SyncNoteViaCLI(r.Context(), n)
			if err != nil {
				errMsgs = append(errMsgs, n.ID+": "+err.Error())
				continue
			}
			if docID != "" && (nt != n.FeishuWikiNode || docID != n.FeishuDocID) {
				_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
			}
			if created {
				synced++
			}
		}
		if fsCli.WikiEnabled() {
			nt, docID, created, err := fsCli.SyncNoteToWiki(r.Context(), n)
			if err != nil {
				errMsgs = append(errMsgs, n.ID+": "+err.Error())
				continue
			}
			if nt != "" && (nt != n.FeishuWikiNode || docID != n.FeishuDocID) {
				_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
			}
			if created {
				synced++
			}
		}
		if fsCli.BitableEnabled() {
			recID, err := fsCli.SyncNoteToBitable(r.Context(), n)
			if err != nil {
				errMsgs = append(errMsgs, n.ID+": "+err.Error())
				continue
			}
			if recID != "" && recID != n.FeishuRecordID {
				_ = vault.UpdateFeishuRecordID(n, recID)
			}
			synced++
		} else if fsCli.WebhookEnabled() {
			if err := fsCli.PushNoteToWebhook(r.Context(), n); err != nil {
				errMsgs = append(errMsgs, n.ID+": "+err.Error())
				continue
			}
			synced++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"synced": synced,
		"errors": errMsgs,
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
