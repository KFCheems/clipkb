package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"clipkb/internal/cloud"
	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
	"clipkb/internal/server"
)

// AppController bridges native OS UI controls with ClipKB's core services.
type AppController struct {
	Server   *server.Server
	OnReload func(*config.Config)
	OnQuit   func()
}

// StatsText returns a concise single-line status summary for the native status bar.
func (c *AppController) StatsText() string {
	cfg, vault, org, fsCli, _ := c.Server.Snapshot()
	notes, err := vault.ListNotes()
	total, inbox := 0, 0
	if err == nil {
		total = len(notes)
		for _, n := range notes {
			if n.Status == "inbox" {
				inbox++
			}
		}
	}
	aiState := "未配置"
	if org != nil && org.Enabled() {
		aiState = "已就绪"
	}
	fsState := "未启用"
	if cfg.Feishu.UseCLI {
		fsState = "CLI已授权"
	} else if cfg.Feishu.LongConnection && fsCli != nil && fsCli.AppEnabled() {
		fsState = "长连接中"
	} else if fsCli != nil && (fsCli.AppEnabled() || fsCli.WebhookEnabled()) {
		fsState = "已配置"
	}
	capState := "已暂停"
	if cfg.Capture.Enabled {
		capState = "运行中"
	}
	davState := "未启用"
	if cfg.WebDAV.Enabled && strings.TrimSpace(cfg.WebDAV.URL) != "" {
		davState = "已启用"
	}
	return fmt.Sprintf("总笔记: %d  |  待整理 Inbox: %d  |  划词: %s  |  AI: %s  |  飞书: %s  |  WebDAV: %s",
		total, inbox, capState, aiState, fsState, davState)
}

// Search performs full-text / tag / category search across the Obsidian vault.
func (c *AppController) Search(query, category, tag string) ([]search.Hit, error) {
	_, vault, _, _, _ := c.Server.Snapshot()
	notes, err := vault.ListNotes()
	if err != nil {
		return nil, err
	}
	return search.Search(notes, query, category, tag, 40), nil
}

// FormatHits renders search hits into a clean, readable plain-text listing for native text controls.
func FormatHits(hits []search.Hit) string {
	if len(hits) == 0 {
		return "暂无匹配的笔记。\r\n\r\n提示：可以在上方输入框直接录入，或在任意窗口鼠标划词后点击“加入个人知识库”。"
	}
	var sb strings.Builder
	for i, h := range hits {
		n := h.Note
		tags := ""
		if len(n.Tags) > 0 {
			tags = "  #" + strings.Join(n.Tags, " #")
		}
		sb.WriteString(fmt.Sprintf("[%d] %s  (%s | %s)%s\r\n", i+1, n.Title, n.Category, n.Status, tags))
		if n.Summary != "" {
			sb.WriteString(fmt.Sprintf("    摘要: %s\r\n", n.Summary))
		}
		snippet := h.Snippet
		if snippet == "" {
			snippet = n.Content
		}
		sb.WriteString(fmt.Sprintf("    内容: %s\r\n", snippet))
		sb.WriteString(fmt.Sprintf("    路径: %s   时间: %s\r\n\r\n", n.RelPath, n.CreatedAt.Format("2006-01-02 15:04")))
	}
	return sb.String()
}

// AddInbox saves a new standalone message into Obsidian Inbox.
func (c *AppController) AddInbox(content, source string) (*obsidian.Note, error) {
	if strings.TrimSpace(source) == "" {
		source = "Native GUI"
	}
	return c.Server.AddInboxAndNotify(context.Background(), content, source, nil)
}

// OrganizeInbox runs AI categorization on all pending inbox notes.
func (c *AppController) OrganizeInbox() (int, []error) {
	cfg, vault, org, fsCli, _ := c.Server.Snapshot()
	if org == nil || !org.Enabled() {
		return 0, []error{fmt.Errorf("AI 未启用，请先在「设置」标签页配置 AI 接口")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return org.OrganizeInbox(ctx, vault, func(n *obsidian.Note) {
		if cfg.WebDAV.Enabled && cfg.WebDAV.AutoSync {
			_ = cloud.NewWebDAVClient(cfg.WebDAV).UploadNote(ctx, vault, n)
		}
		if fsCli != nil && cfg.Feishu.AutoSync {
			if fsCli.CLIEnabled() && !fsCli.WikiEnabled() {
				if nt, docID, _, err := fsCli.SyncNoteViaCLI(ctx, n); err == nil && docID != "" {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
			}
			if fsCli.WikiEnabled() {
				if nt, docID, _, err := fsCli.SyncNoteToWiki(ctx, n); err == nil && nt != "" {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
			}
			if fsCli.BitableEnabled() {
				if recID, err := fsCli.SyncNoteToBitable(ctx, n); err == nil && recID != "" {
					_ = vault.UpdateFeishuRecordID(n, recID)
				}
			}
			if fsCli.WebhookEnabled() {
				_ = fsCli.PushNoteToWebhook(ctx, n)
			}
		}
	})
}

// SyncFeishu syncs organized category folders (strictly ignoring Inbox) to Feishu and/or WebDAV.
func (c *AppController) SyncFeishu() (int, error) {
	cfg, vault, _, fsCli, _ := c.Server.Snapshot()
	hasFeishu := fsCli != nil && (fsCli.CLIEnabled() || fsCli.WikiEnabled() || fsCli.BitableEnabled() || fsCli.WebhookEnabled())
	davCli := cloud.NewWebDAVClient(cfg.WebDAV)
	hasWebDAV := davCli.Enabled()
	if !hasFeishu && !hasWebDAV {
		return 0, fmt.Errorf("未配置云同步，请在「设置」中填写飞书或 WebDAV 参数")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	synced := 0

	if hasWebDAV {
		up, _, errs := davCli.SyncVaultOrganized(ctx, vault)
		synced += up
		if len(errs) > 0 && up == 0 && !hasFeishu {
			return 0, errs[0]
		}
	}

	if hasFeishu {
		notes, err := vault.ListOrganized()
		if err != nil {
			return synced, err
		}
		for _, n := range notes {
			if fsCli.CLIEnabled() && !fsCli.WikiEnabled() {
				nt, docID, created, err := fsCli.SyncNoteViaCLI(ctx, n)
				if err != nil {
					return synced, err
				}
				if docID != "" && (nt != n.FeishuWikiNode || docID != n.FeishuDocID) {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
				if created {
					synced++
				}
			}
			if fsCli.WikiEnabled() {
				nt, docID, created, err := fsCli.SyncNoteToWiki(ctx, n)
				if err != nil {
					return synced, err
				}
				if nt != "" && (nt != n.FeishuWikiNode || docID != n.FeishuDocID) {
					_ = vault.UpdateFeishuWikiInfo(n, nt, docID)
				}
				if created {
					synced++
				}
			}
			if fsCli.BitableEnabled() {
				recID, err := fsCli.SyncNoteToBitable(ctx, n)
				if err != nil {
					continue
				}
				if recID != "" && recID != n.FeishuRecordID {
					_ = vault.UpdateFeishuRecordID(n, recID)
				}
				synced++
			} else if fsCli.WebhookEnabled() {
				if err := fsCli.PushNoteToWebhook(ctx, n); err == nil {
					synced++
				}
			}
		}
	}
	return synced, nil
}

// TestWebDAV verifies WebDAV URL & credentials.
func (c *AppController) TestWebDAV(davCfg config.WebDAVConfig) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cli := cloud.NewWebDAVClient(davCfg)
	if err := cli.TestConnection(ctx); err != nil {
		return "", err
	}
	return "WebDAV 连接成功！（同步时会自动忽略 Inbox，仅上传正式分类目录）", nil
}

// GetConfig returns a copy of the active configuration.
func (c *AppController) GetConfig() *config.Config {
	cfg, _, _, _, _ := c.Server.Snapshot()
	cp := *cfg
	return &cp
}

// SaveConfig validates, persists, and hot-reloads configuration immediately.
func (c *AppController) SaveConfig(newCfg *config.Config) error {
	return c.Server.ApplyConfig(newCfg)
}

// TestAI checks connectivity to an OpenAI-compatible Chat Completions endpoint.
func (c *AppController) TestAI(aiCfg config.AIConfig) (string, error) {
	if strings.TrimSpace(aiCfg.BaseURL) == "" || strings.TrimSpace(aiCfg.Model) == "" {
		return "", fmt.Errorf("请先填写 Base URL 和 Model")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	payload, _ := json.Marshal(map[string]any{
		"model":      aiCfg.Model,
		"max_tokens": 16,
		"messages":   []map[string]string{{"role": "user", "content": "回复OK"}},
	})
	endpoint := strings.TrimRight(aiCfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if aiCfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+aiCfg.APIKey)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", fmt.Errorf("连接失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return "AI 接口连接成功 (" + aiCfg.Model + ")", nil
}

// TestFeishu verifies Feishu self-built app credentials or webhook presence.
func (c *AppController) TestFeishu(fsCfg config.FeishuConfig) (string, error) {
	cli := feishu.NewClient(fsCfg)
	// Support CLI-authorized mode cleanly without requiring manual App Secret entry!
	if fsCfg.UseCLI || (!cli.AppEnabled() && !cli.WebhookEnabled()) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if st, err := feishu.GetCLIAuthStatus(ctx); err == nil && (st.BotReady || st.UserReady) {
			if st.UserReady {
				return fmt.Sprintf("飞书 CLI 已完全就绪（AppID: %s，机器人与个人账号均已授权），可直接同步云文档/知识库！", st.AppID), nil
			}
			return fmt.Sprintf("飞书 CLI 应用已就绪（AppID: %s，机器人已授权；个人账号尚未登录，可再点一次「🚀 一键授权」补全个人知识库权限）。", st.AppID), nil
		}
	}
	if !cli.AppEnabled() && !cli.WebhookEnabled() {
		return "", fmt.Errorf("请先点击「🚀 一键授权」完成飞书接入，或手动填写 App ID / App Secret")
	}
	if cli.AppEnabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if _, err := cli.GetTenantAccessToken(ctx); err != nil {
			return "", fmt.Errorf("飞书应用鉴权失败: %w", err)
		}
		if cli.WikiEnabled() {
			if spc, err := cli.ResolveWikiSpaceID(ctx); err == nil {
				return "飞书鉴权成功！已识别知识空间 (" + spc + ")，将自动建目录并写入云文档。", nil
			} else {
				return "飞书鉴权成功（长连接可用），但知识空间未就绪：" + err.Error(), nil
			}
		}
		return "飞书自建应用鉴权成功！保存后将自动建立长连接。", nil
	}
	return "已检测到群机器人 Webhook 地址，保存后即可推送。", nil
}

// ConnectFeishuCLI runs automated lark-cli onboarding (opening browser only for user consent),
// imports any discovered credentials, and saves + hot-reloads ClipKB config.
func (c *AppController) ConnectFeishuCLI(onStatus func(string)) (*feishu.CLIAuthResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := feishu.RunCLIAutoConnect(ctx, onStatus)
	if err != nil {
		return nil, err
	}
	cfg := c.GetConfig()
	cfg.Feishu.UseCLI = true
	cfg.Feishu.AutoSync = true
	if res.AppID != "" {
		cfg.Feishu.AppID = res.AppID
	}
	if res.AppSecret != "" {
		cfg.Feishu.AppSecret = res.AppSecret
		cfg.Feishu.WikiEnabled = true
	}
	if err := c.SaveConfig(cfg); err != nil {
		return res, err
	}
	return res, nil
}
