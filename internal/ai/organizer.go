package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"clipkb/internal/config"
	"clipkb/internal/obsidian"
)

// Organizer calls an OpenAI-compatible Chat Completions endpoint to classify and summarize inbox notes.
type Organizer struct {
	cfg    config.AIConfig
	client *http.Client
}

// NewOrganizer creates an AI Organizer from AIConfig.
func NewOrganizer(cfg config.AIConfig) *Organizer {
	timeout := time.Duration(cfg.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	return &Organizer{
		cfg: cfg,
		client: &http.Client{
			Timeout: timeout,
		},
	}
}

// Enabled reports whether AI categorization is configured and turned on.
func (o *Organizer) Enabled() bool {
	return o.cfg.Enabled && strings.TrimSpace(o.cfg.BaseURL) != "" && strings.TrimSpace(o.cfg.Model) != ""
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Classify sends a single note's content to the configured LLM and returns structured categorization metadata.
func (o *Organizer) Classify(ctx context.Context, note *obsidian.Note, categories []string) (obsidian.OrganizeResult, error) {
	if !o.Enabled() {
		return obsidian.OrganizeResult{}, fmt.Errorf("AI organizer is not enabled or missing base_url/model")
	}

	catList := strings.Join(categories, ", ")
	if catList == "" {
		catList = "（当前本地暂无已有分类，请根据内容主题自行创建简洁清晰的分类文件夹名，如 技术笔记、工作项目、阅读摘录、生活灵感 等）"
	}

	sysPrompt := fmt.Sprintf(`你是一个专业的个人知识库(Obsidian)整理助手。
请阅读用户收集到 Inbox 的原始片段，并严格返回一段合法的 JSON（不要输出多余解释），包含以下字段：
- "title": 简洁明确的中文或英文标题（不超过28字，不含特殊文件名符号）
- "category": 优先从以下已有分类目录中选择最合适的一个：[%s]；如果都不合适，可以新建一个简洁分类名
- "tags": 2到5个关键词标签数组（不含#号）
- "summary": 1到3句话的核心摘要
- "related": 1到3个适合在 Obsidian 建立双向链接的相关概念词数组`, catList)

	userPrompt := fmt.Sprintf("来源：%s\n创建时间：%s\n\n原始记录内容：\n%s",
		note.Source, note.CreatedAt.Format("2006-01-02 15:04"), note.Content)

	reqBody := chatRequest{
		Model: o.cfg.Model,
		Messages: []chatMessage{
			{Role: "system", Content: sysPrompt},
			{Role: "user", Content: userPrompt},
		},
		Temperature: 0.2,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return obsidian.OrganizeResult{}, err
	}

	endpoint := strings.TrimRight(o.cfg.BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return obsidian.OrganizeResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if o.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+o.cfg.APIKey)
	}

	resp, err := o.client.Do(req)
	if err != nil {
		return obsidian.OrganizeResult{}, fmt.Errorf("request LLM %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return obsidian.OrganizeResult{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return obsidian.OrganizeResult{}, fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return obsidian.OrganizeResult{}, fmt.Errorf("decode LLM response: %w", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return obsidian.OrganizeResult{}, fmt.Errorf("LLM error: %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return obsidian.OrganizeResult{}, fmt.Errorf("LLM returned no choices")
	}

	jsonStr := extractJSONObject(parsed.Choices[0].Message.Content)
	var result obsidian.OrganizeResult
	if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
		return obsidian.OrganizeResult{}, fmt.Errorf("parse LLM JSON (%s): %w", jsonStr, err)
	}
	return result, nil
}

// OrganizeInbox processes all pending inbox notes in the vault.
func (o *Organizer) OrganizeInbox(ctx context.Context, vault *obsidian.Vault, onOrganized func(*obsidian.Note)) (int, []error) {
	inboxNotes, err := vault.ListInbox()
	if err != nil {
		return 0, []error{err}
	}
	var (
		count int
		errs  []error
	)
	for _, note := range inboxNotes {
		res, err := o.Classify(ctx, note, vault.DiscoverCategories())
		if err != nil {
			errs = append(errs, fmt.Errorf("note %s: %w", note.ID, err))
			continue
		}
		updated, err := vault.OrganizeNote(note, res)
		if err != nil {
			errs = append(errs, fmt.Errorf("save note %s: %w", note.ID, err))
			continue
		}
		count++
		if onOrganized != nil {
			onOrganized(updated)
		}
	}
	return count, errs
}

func extractJSONObject(s string) string {
	s = strings.TrimSpace(s)
	// Strip markdown ```json ... ``` fences if present.
	if strings.HasPrefix(s, "```") {
		if idx := strings.Index(s, "\n"); idx >= 0 {
			s = s[idx+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return strings.TrimSpace(s)
}
