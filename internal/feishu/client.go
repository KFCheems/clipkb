package feishu

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"clipkb/internal/config"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
)

const defaultAPIBase = "https://open.feishu.cn"

// Client communicates with Feishu Open Platform APIs (Webhook, Bitable, IM Bot).
type Client struct {
	cfg     config.FeishuConfig
	apiBase string
	http    *http.Client

	mu          sync.Mutex
	tenantToken string
	tokenExpiry time.Time
}

// NewClient initializes a Feishu API client.
func NewClient(cfg config.FeishuConfig) *Client {
	base := strings.TrimRight(strings.TrimSpace(cfg.Domain), "/")
	if base == "" {
		base = defaultAPIBase
	}
	return &Client{
		cfg:     cfg,
		apiBase: base,
		http: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

// SetAPIBase overrides the Feishu Open API base URL (useful for testing or Lark international).
func (c *Client) SetAPIBase(base string) {
	c.apiBase = strings.TrimRight(base, "/")
}

// WebhookEnabled reports whether a custom group bot webhook is configured.
func (c *Client) WebhookEnabled() bool {
	return strings.TrimSpace(c.cfg.WebhookURL) != ""
}

// AppEnabled reports whether Feishu self-built app credentials are configured.
func (c *Client) AppEnabled() bool {
	return strings.TrimSpace(c.cfg.AppID) != "" && strings.TrimSpace(c.cfg.AppSecret) != ""
}

// BitableEnabled reports whether Feishu Bitable sync is fully configured.
func (c *Client) BitableEnabled() bool {
	return c.AppEnabled() && strings.TrimSpace(c.cfg.BitableAppToken) != "" && strings.TrimSpace(c.cfg.BitableTableID) != ""
}

// PushNoteToWebhook sends a formatted interactive card to a Feishu custom group bot webhook.
func (c *Client) PushNoteToWebhook(ctx context.Context, note *obsidian.Note) error {
	if !c.WebhookEnabled() {
		return nil
	}

	tagLine := "无"
	if len(note.Tags) > 0 {
		tagLine = "#" + strings.Join(note.Tags, " #")
	}

	bodyText := note.Content
	if r := []rune(bodyText); len(r) > 600 {
		bodyText = string(r[:600]) + "\n...(已截断，完整内容见本地 Obsidian)"
	}

	md := fmt.Sprintf("**分类**: %s | **状态**: %s\n**标签**: %s\n**来源**: %s\n\n%s",
		note.Category, note.Status, tagLine, fallbackStr(note.Source, "本地录入"), bodyText)
	if note.Summary != "" {
		md = fmt.Sprintf("**AI 摘要**: %s\n\n%s", note.Summary, md)
	}

	payload := map[string]any{
		"msg_type": "interactive",
		"card": map[string]any{
			"header": map[string]any{
				"title": map[string]any{
					"tag":     "plain_text",
					"content": "📝 知识库收录：" + note.Title,
				},
				"template": "blue",
			},
			"elements": []any{
				map[string]any{
					"tag":     "markdown",
					"content": md,
				},
			},
		},
	}

	if c.cfg.WebhookSecret != "" {
		ts := fmt.Sprintf("%d", time.Now().Unix())
		sign, err := genWebhookSign(c.cfg.WebhookSecret, ts)
		if err != nil {
			return err
		}
		payload["timestamp"] = ts
		payload["sign"] = sign
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.WebhookURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("feishu webhook HTTP %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// GetTenantAccessToken fetches and caches the Feishu tenant_access_token.
func (c *Client) GetTenantAccessToken(ctx context.Context) (string, error) {
	if !c.AppEnabled() {
		return "", fmt.Errorf("feishu app_id/app_secret not configured")
	}

	c.mu.Lock()
	if c.tenantToken != "" && time.Now().Before(c.tokenExpiry) {
		tok := c.tenantToken
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()

	body, _ := json.Marshal(map[string]string{
		"app_id":     c.cfg.AppID,
		"app_secret": c.cfg.AppSecret,
	})
	url := c.apiBase + "/open-apis/auth/v3/tenant_access_token/internal"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out struct {
		Code              int    `json:"code"`
		Msg               string `json:"msg"`
		TenantAccessToken string `json:"tenant_access_token"`
		Expire            int    `json:"expire"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("feishu auth error %d: %s", out.Code, out.Msg)
	}

	ttl := time.Duration(out.Expire-120) * time.Second
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	c.mu.Lock()
	c.tenantToken = out.TenantAccessToken
	c.tokenExpiry = time.Now().Add(ttl)
	c.mu.Unlock()
	return out.TenantAccessToken, nil
}

// SyncNoteToBitable creates or updates a record in the configured Feishu Bitable.
func (c *Client) SyncNoteToBitable(ctx context.Context, note *obsidian.Note) (string, error) {
	if !c.BitableEnabled() {
		return "", fmt.Errorf("feishu bitable not configured")
	}
	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return "", err
	}

	fields := map[string]any{
		"标题":   note.Title,
		"内容":   note.Content,
		"摘要":   note.Summary,
		"分类":   note.Category,
		"标签":   strings.Join(note.Tags, ", "),
		"状态":   note.Status,
		"来源":   note.Source,
		"本地ID": note.ID,
		"创建时间": note.CreatedAt.Format("2006-01-02 15:04:05"),
	}
	payload, _ := json.Marshal(map[string]any{"fields": fields})

	method := http.MethodPost
	endpoint := fmt.Sprintf("%s/open-apis/bitable/v1/apps/%s/tables/%s/records",
		c.apiBase, c.cfg.BitableAppToken, c.cfg.BitableTableID)
	if note.FeishuRecordID != "" {
		method = http.MethodPut
		endpoint = fmt.Sprintf("%s/%s", endpoint, note.FeishuRecordID)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Record struct {
				RecordID string `json:"record_id"`
			} `json:"record"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("feishu bitable error %d: %s", out.Code, out.Msg)
	}
	if out.Data.Record.RecordID != "" {
		return out.Data.Record.RecordID, nil
	}
	return note.FeishuRecordID, nil
}

// ReplyText sends a plain text reply to a Feishu message ID.
func (c *Client) ReplyText(ctx context.Context, messageID, text string) error {
	contentJSON, _ := json.Marshal(map[string]string{"text": text})
	return c.replyMessage(ctx, messageID, "text", string(contentJSON))
}

// ReplySearchCard sends a Feishu Interactive Card displaying knowledge base search results.
func (c *Client) ReplySearchCard(ctx context.Context, messageID, query string, hits []search.Hit) error {
	var elements []any
	if len(hits) == 0 {
		elements = append(elements, map[string]any{
			"tag":     "markdown",
			"content": fmt.Sprintf("未在个人知识库中找到与 **%s** 相关的内容。", query),
		})
	} else {
		for i, h := range hits {
			tags := ""
			if len(h.Note.Tags) > 0 {
				tags = " · `" + strings.Join(h.Note.Tags, "` `") + "`"
			}
			block := fmt.Sprintf("**%d. %s** (%s)%s\n%s",
				i+1, h.Note.Title, h.Note.Category, tags, h.Snippet)
			elements = append(elements, map[string]any{
				"tag":     "markdown",
				"content": block,
			})
			if i < len(hits)-1 {
				elements = append(elements, map[string]any{"tag": "hr"})
			}
		}
	}

	card := map[string]any{
		"header": map[string]any{
			"title": map[string]any{
				"tag":     "plain_text",
				"content": fmt.Sprintf("🔍 知识库检索：%s（%d 条）", query, len(hits)),
			},
			"template": "indigo",
		},
		"elements": elements,
	}
	cardJSON, _ := json.Marshal(card)
	return c.replyMessage(ctx, messageID, "interactive", string(cardJSON))
}

func (c *Client) replyMessage(ctx context.Context, messageID, msgType, content string) error {
	if !c.AppEnabled() {
		return fmt.Errorf("feishu app credentials not configured")
	}
	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return err
	}

	payload, _ := json.Marshal(map[string]string{
		"msg_type": msgType,
		"content":  content,
	})
	url := fmt.Sprintf("%s/open-apis/im/v1/messages/%s/reply", c.apiBase, messageID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("feishu reply error %d: %s", out.Code, out.Msg)
	}
	return nil
}

func genWebhookSign(secret, timestamp string) (string, error) {
	stringToSign := timestamp + "\n" + secret
	h := hmac.New(sha256.New, []byte(stringToSign))
	if _, err := h.Write(nil); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// DecryptEvent decrypts a Feishu AES-256-CBC encrypted event payload when encrypt_key is set.
func DecryptEvent(encryptB64, encryptKey string) ([]byte, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(encryptB64)
	if err != nil {
		return nil, err
	}
	keyHash := sha256.Sum256([]byte(encryptKey))
	block, err := aes.NewCipher(keyHash[:])
	if err != nil {
		return nil, err
	}
	if len(ciphertext) < aes.BlockSize {
		return nil, fmt.Errorf("ciphertext too short")
	}
	iv := ciphertext[:aes.BlockSize]
	ciphertext = ciphertext[aes.BlockSize:]
	if len(ciphertext)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("ciphertext is not a multiple of block size")
	}
	mode := cipher.NewCBCDecrypter(block, iv)
	plain := make([]byte, len(ciphertext))
	mode.CryptBlocks(plain, ciphertext)

	// PKCS7 unpad
	if len(plain) == 0 {
		return nil, fmt.Errorf("empty plaintext")
	}
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(plain) {
		return nil, fmt.Errorf("invalid PKCS7 padding")
	}
	return plain[:len(plain)-pad], nil
}

func fallbackStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
