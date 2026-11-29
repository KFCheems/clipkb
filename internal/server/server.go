package server

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"time"

	"clipkb/internal/ai"
	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
)

//go:embed ui/index.html
var uiFS embed.FS

// Server exposes the local Web UI, REST API, and Feishu Bot webhook endpoint.
type Server struct {
	cfg       *config.Config
	vault     *obsidian.Vault
	organizer *ai.Organizer
	feishuCli *feishu.Client
	bot       *feishu.BotHandler
}

// New creates a configured HTTP server.
func New(cfg *config.Config, vault *obsidian.Vault, organizer *ai.Organizer, feishuCli *feishu.Client) *Server {
	return &Server{
		cfg:       cfg,
		vault:     vault,
		organizer: organizer,
		feishuCli: feishuCli,
		bot:       feishu.NewBotHandler(feishuCli, vault, organizer),
	}
}

// BotHandler returns the shared Feishu Bot event handler.
func (s *Server) BotHandler() *feishu.BotHandler {
	return s.bot
}

// Handler builds the HTTP mux with CORS support for local browser bookmarklets/extensions.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	uiSub, _ := fs.Sub(uiFS, "ui")
	mux.Handle("/", http.FileServer(http.FS(uiSub)))

	mux.HandleFunc("/api/stats", s.handleStats)
	mux.HandleFunc("/api/inbox", s.handleInbox)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/organize", s.handleOrganize)
	mux.HandleFunc("/api/feishu/sync", s.handleFeishuSync)
	mux.Handle("/feishu/webhook", s.bot)

	return withCORS(mux)
}

// AddInboxAndNotify saves a note to Obsidian Inbox and triggers optional Feishu Webhook/Bitable sync.
func (s *Server) AddInboxAndNotify(ctx context.Context, content, source string, tags []string) (*obsidian.Note, error) {
	note, err := s.vault.AddInbox(content, source, tags)
	if err != nil {
		return nil, err
	}
	go s.syncNewNoteAsync(note)
	return note, nil
}

func (s *Server) syncNewNoteAsync(note *obsidian.Note) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	if s.feishuCli.WebhookEnabled() && s.cfg.Feishu.AutoSync {
		if err := s.feishuCli.PushNoteToWebhook(ctx, note); err != nil {
			log.Printf("[feishu] webhook push error: %v", err)
		}
	}
	if s.feishuCli.BitableEnabled() && s.cfg.Feishu.AutoSync {
		if recID, err := s.feishuCli.SyncNoteToBitable(ctx, note); err != nil {
			log.Printf("[feishu] bitable sync error: %v", err)
		} else if recID != "" {
			_ = s.vault.UpdateFeishuRecordID(note, recID)
		}
	}
}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	all, err := s.vault.ListNotes()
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
		"total":          len(all),
		"inbox":          inboxCount,
		"vault_path":     s.vault.Root,
		"ai_enabled":     s.organizer != nil && s.organizer.Enabled(),
		"feishu_enabled": s.feishuCli != nil && (s.feishuCli.WebhookEnabled() || s.feishuCli.AppEnabled()),
	})
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		notes, err := s.vault.ListInbox()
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

	notes, err := s.vault.ListNotes()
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
	if s.organizer == nil || !s.organizer.Enabled() {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "AI 整理未启用，请先在 config.json 配置 ai.base_url 与 ai.model"})
		return
	}

	count, errs := s.organizer.OrganizeInbox(r.Context(), s.vault, func(n *obsidian.Note) {
		if s.feishuCli != nil && s.feishuCli.BitableEnabled() && s.cfg.Feishu.AutoSync {
			if recID, err := s.feishuCli.SyncNoteToBitable(r.Context(), n); err == nil && recID != "" {
				_ = s.vault.UpdateFeishuRecordID(n, recID)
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
	if s.feishuCli == nil || (!s.feishuCli.BitableEnabled() && !s.feishuCli.WebhookEnabled()) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "飞书同步未配置，请在 config.json 填写飞书多维表格或 Webhook 参数"})
		return
	}
	notes, err := s.vault.ListNotes()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	synced := 0
	var errMsgs []string
	for _, n := range notes {
		if s.feishuCli.BitableEnabled() {
			recID, err := s.feishuCli.SyncNoteToBitable(r.Context(), n)
			if err != nil {
				errMsgs = append(errMsgs, n.ID+": "+err.Error())
				continue
			}
			if recID != "" && recID != n.FeishuRecordID {
				_ = s.vault.UpdateFeishuRecordID(n, recID)
			}
			synced++
		} else if s.feishuCli.WebhookEnabled() && n.Status == "inbox" {
			if err := s.feishuCli.PushNoteToWebhook(r.Context(), n); err != nil {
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
