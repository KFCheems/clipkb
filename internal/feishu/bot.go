package feishu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"clipkb/internal/ai"
	"clipkb/internal/notify"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
)

// BotHandler handles Feishu events (both HTTP Webhook callbacks and WebSocket Long Connection frames).
type BotHandler struct {
	client    *Client
	vault     *obsidian.Vault
	organizer *ai.Organizer

	mu       sync.Mutex
	seenMsgs map[string]time.Time
}

// NewBotHandler creates a handler for Feishu Bot events.
func NewBotHandler(client *Client, vault *obsidian.Vault, organizer *ai.Organizer) *BotHandler {
	return &BotHandler{
		client:    client,
		vault:     vault,
		organizer: organizer,
		seenMsgs:  make(map[string]time.Time),
	}
}

type eventEnvelope struct {
	Encrypt   string `json:"encrypt"`
	Challenge string `json:"challenge"`
	Type      string `json:"type"`
	Token     string `json:"token"`
	Schema    string `json:"schema"`
	Header    struct {
		EventID   string `json:"event_id"`
		EventType string `json:"event_type"`
		Token     string `json:"token"`
	} `json:"header"`
	Event struct {
		Sender struct {
			SenderType string `json:"sender_type"`
		} `json:"sender"`
		Message struct {
			MessageID   string `json:"message_id"`
			ChatID      string `json:"chat_id"`
			MessageType string `json:"message_type"`
			Content     string `json:"content"`
		} `json:"message"`
	} `json:"event"`
}

// ServeHTTP handles POST /feishu/webhook from Feishu Open Platform (HTTP callback mode).
func (b *BotHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}

	env, err := b.decodeEnvelope(raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Verify token if configured
	if want := b.client.cfg.VerificationToken; want != "" {
		got := env.Token
		if got == "" {
			got = env.Header.Token
		}
		if got != want {
			http.Error(w, "invalid verification token", http.StatusUnauthorized)
			return
		}
	}

	// Handle Feishu URL verification handshake
	if env.Type == "url_verification" || env.Challenge != "" {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"challenge": env.Challenge})
		return
	}

	// Acknowledge immediately so Feishu doesn't time out and retry.
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"code":0}`))

	b.dispatchEnvelope(env)
}

// HandleRawEvent processes an event JSON payload delivered over Feishu WebSocket Long Connection.
func (b *BotHandler) HandleRawEvent(raw []byte) {
	env, err := b.decodeEnvelope(raw)
	if err != nil {
		log.Printf("[feishu] 解析长连接事件失败: %v", err)
		return
	}
	b.dispatchEnvelope(env)
}

func (b *BotHandler) decodeEnvelope(raw []byte) (*eventEnvelope, error) {
	var env eventEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("invalid json: %w", err)
	}
	if env.Encrypt != "" && b.client.cfg.EncryptKey != "" {
		decrypted, err := DecryptEvent(env.Encrypt, b.client.cfg.EncryptKey)
		if err != nil {
			return nil, fmt.Errorf("decrypt failed: %w", err)
		}
		env = eventEnvelope{}
		if err := json.Unmarshal(decrypted, &env); err != nil {
			return nil, fmt.Errorf("invalid decrypted json: %w", err)
		}
	}
	return &env, nil
}

func (b *BotHandler) dispatchEnvelope(env *eventEnvelope) {
	if env.Header.EventType != "im.message.receive_v1" || env.Event.Message.MessageType != "text" {
		return
	}
	// Ignore messages sent by the bot/app itself to prevent infinite loops.
	if env.Event.Sender.SenderType == "app" {
		return
	}
	msgID := env.Event.Message.MessageID
	if b.isDuplicate(msgID) {
		return
	}
	var textPayload struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(env.Event.Message.Content), &textPayload); err != nil {
		return
	}
	text := stripAtMentions(strings.TrimSpace(textPayload.Text))
	if text == "" {
		return
	}
	go b.handleUserText(msgID, text)
}

func (b *BotHandler) handleUserText(msgID, text string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	// Command 1: Search KB (/s, /search, ?, 搜)
	if query, ok := parseSearchCommand(text); ok {
		notes, err := b.vault.ListNotes()
		if err != nil {
			_ = b.client.ReplyText(ctx, msgID, "检索失败："+err.Error())
			return
		}
		hits := search.Search(notes, query, "", "", 6)
		if err := b.client.ReplySearchCard(ctx, msgID, query, hits); err != nil {
			log.Printf("[feishu] reply search card failed: %v", err)
		}
		return
	}

	// Command 2: Trigger AI Inbox organization (/organize)
	if strings.EqualFold(text, "/organize") || text == "整理" {
		if b.organizer == nil || !b.organizer.Enabled() {
			_ = b.client.ReplyText(ctx, msgID, "AI 整理未启用，请在 config.json 中配置 ai.base_url 和 ai.model。")
			return
		}
		count, errs := b.organizer.OrganizeInbox(ctx, b.vault, func(n *obsidian.Note) {
			if b.client.BitableEnabled() && b.client.cfg.AutoSync {
				if recID, err := b.client.SyncNoteToBitable(ctx, n); err == nil && recID != "" {
					_ = b.vault.UpdateFeishuRecordID(n, recID)
				}
			}
		})
		reply := fmt.Sprintf("✅ AI 整理完成：共归档 %d 条 Inbox 笔记。", count)
		if len(errs) > 0 {
			reply += fmt.Sprintf("（%d 条失败）", len(errs))
		}
		_ = b.client.ReplyText(ctx, msgID, reply)
		return
	}

	// Default: Save message directly to Obsidian Inbox
	note, err := b.vault.AddInbox(text, "Feishu Bot", []string{"feishu"})
	if err != nil {
		_ = b.client.ReplyText(ctx, msgID, "写入知识库失败："+err.Error())
		return
	}
	notify.Send("📥 飞书消息已存入 Inbox", note.Title)

	if b.client.BitableEnabled() && b.client.cfg.AutoSync {
		if recID, err := b.client.SyncNoteToBitable(ctx, note); err == nil && recID != "" {
			_ = b.vault.UpdateFeishuRecordID(note, recID)
		}
	}

	_ = b.client.ReplyText(ctx, msgID, fmt.Sprintf("📥 已存入 Obsidian Inbox\n标题：%s\nID：%s\n\n提示：发送 `/s 关键词` 可随时检索知识库，发送 `/organize` 可触发 AI 分类整理。", note.Title, note.ID))
}

func parseSearchCommand(text string) (string, bool) {
	prefixes := []string{"/search ", "/s ", "? ", "？ ", "搜 ", "搜索 "}
	lower := strings.ToLower(text)
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			q := strings.TrimSpace(text[len(p):])
			if q != "" {
				return q, true
			}
		}
	}
	return "", false
}

func stripAtMentions(s string) string {
	// Feishu group chats insert @_user_1 placeholders before the actual command.
	parts := strings.Fields(s)
	var kept []string
	for _, p := range parts {
		if strings.HasPrefix(p, "@_user_") {
			continue
		}
		kept = append(kept, p)
	}
	return strings.Join(kept, " ")
}

func (b *BotHandler) isDuplicate(msgID string) bool {
	if msgID == "" {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	for k, ts := range b.seenMsgs {
		if now.Sub(ts) > 10*time.Minute {
			delete(b.seenMsgs, k)
		}
	}
	if _, exists := b.seenMsgs[msgID]; exists {
		return true
	}
	b.seenMsgs[msgID] = now
	return false
}
