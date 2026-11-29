package feishu

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"clipkb/internal/obsidian"
)

type wikiNode struct {
	NodeToken string `json:"node_token"`
	ObjToken  string `json:"obj_token"`
	ObjType   string `json:"obj_type"`
	Title     string `json:"title"`
}

var (
	wikiCacheMu   sync.Mutex
	wikiSpaceByID = make(map[string]string)            // appID -> resolved spaceID
	wikiCatNodes  = make(map[string]map[string]string) // spaceID -> (categoryTitle -> nodeToken)
)

// WikiEnabled reports whether Feishu Wiki auto-folder & Docx sync is enabled.
func (c *Client) WikiEnabled() bool {
	return c.AppEnabled() && c.cfg.WikiEnabled
}

// ResolveWikiSpaceID returns the configured wiki_space_id, or auto-discovers the first accessible Wiki space.
func (c *Client) ResolveWikiSpaceID(ctx context.Context) (string, error) {
	if id := strings.TrimSpace(c.cfg.WikiSpaceID); id != "" {
		return id, nil
	}

	wikiCacheMu.Lock()
	if cached, ok := wikiSpaceByID[c.cfg.AppID]; ok && cached != "" {
		wikiCacheMu.Unlock()
		return cached, nil
	}
	wikiCacheMu.Unlock()

	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return "", err
	}
	endpoint := c.apiBase + "/open-apis/wiki/v2/spaces?page_size=20"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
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
			Items []struct {
				SpaceID string `json:"space_id"`
				Name    string `json:"name"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("查询飞书知识空间失败 (%d): %s", out.Code, out.Msg)
	}
	if len(out.Data.Items) == 0 {
		return "", fmt.Errorf("未找到有权限的飞书知识空间，请先在飞书知识库中将本机器人添加为知识空间管理员")
	}

	spaceID := out.Data.Items[0].SpaceID
	wikiCacheMu.Lock()
	wikiSpaceByID[c.cfg.AppID] = spaceID
	wikiCacheMu.Unlock()
	return spaceID, nil
}

// SyncNoteToWiki automatically ensures the category folder node exists in Feishu Wiki,
// creates a cloud Docx under that category, and writes the note's summary/tags/content into it.
// Returns (nodeToken, docID, createdNew, error).
func (c *Client) SyncNoteToWiki(ctx context.Context, note *obsidian.Note) (string, string, bool, error) {
	if !c.WikiEnabled() {
		return "", "", false, fmt.Errorf("飞书知识库同步未启用")
	}
	// Already synced previously -> skip duplicate creation
	if note.FeishuWikiNode != "" && note.FeishuDocID != "" {
		return note.FeishuWikiNode, note.FeishuDocID, false, nil
	}

	spaceID, err := c.ResolveWikiSpaceID(ctx)
	if err != nil {
		return "", "", false, err
	}

	catName := strings.TrimSpace(note.Category)
	if catName == "" || catName == "." || catName == "Root" {
		catName = "未分类"
	}

	// 1. Ensure top-level category node exists in Feishu Wiki (auto-created if missing!)
	catToken, err := c.ensureWikiCategoryNode(ctx, spaceID, catName)
	if err != nil {
		return "", "", false, fmt.Errorf("创建/查找知识库分类目录 [%s] 失败: %w", catName, err)
	}

	// 2. Check if a document with the exact same title already exists under this category
	children, err := c.listWikiNodes(ctx, spaceID, catToken)
	if err == nil {
		for _, ch := range children {
			if strings.EqualFold(strings.TrimSpace(ch.Title), strings.TrimSpace(note.Title)) && ch.ObjToken != "" {
				return ch.NodeToken, ch.ObjToken, false, nil
			}
		}
	}

	// 3. Create new Docx node under the category folder
	docNode, err := c.createWikiDocxNode(ctx, spaceID, catToken, note.Title)
	if err != nil {
		return "", "", false, fmt.Errorf("创建飞书云文档 [%s] 失败: %w", note.Title, err)
	}

	// 4. Write note summary, metadata, and body blocks into the newly created Docx
	blocks := buildDocxBlocks(note)
	if err := c.appendDocxBlocks(ctx, docNode.ObjToken, blocks); err != nil {
		return docNode.NodeToken, docNode.ObjToken, true, fmt.Errorf("写入云文档正文失败: %w", err)
	}

	return docNode.NodeToken, docNode.ObjToken, true, nil
}

func (c *Client) ensureWikiCategoryNode(ctx context.Context, spaceID, category string) (string, error) {
	wikiCacheMu.Lock()
	if m, ok := wikiCatNodes[spaceID]; ok {
		if tok, exists := m[category]; exists && tok != "" {
			wikiCacheMu.Unlock()
			return tok, nil
		}
	}
	wikiCacheMu.Unlock()

	// Refresh top-level nodes from Feishu Wiki
	nodes, err := c.listWikiNodes(ctx, spaceID, "")
	if err != nil {
		return "", err
	}

	wikiCacheMu.Lock()
	if wikiCatNodes[spaceID] == nil {
		wikiCatNodes[spaceID] = make(map[string]string)
	}
	for _, n := range nodes {
		wikiCatNodes[spaceID][strings.TrimSpace(n.Title)] = n.NodeToken
	}
	if tok, ok := wikiCatNodes[spaceID][category]; ok && tok != "" {
		wikiCacheMu.Unlock()
		return tok, nil
	}
	wikiCacheMu.Unlock()

	// Category doesn't exist in Feishu Wiki yet -> auto-create it!
	created, err := c.createWikiDocxNode(ctx, spaceID, "", category)
	if err != nil {
		return "", err
	}
	wikiCacheMu.Lock()
	wikiCatNodes[spaceID][category] = created.NodeToken
	wikiCacheMu.Unlock()
	return created.NodeToken, nil
}

func (c *Client) listWikiNodes(ctx context.Context, spaceID, parentNodeToken string) ([]wikiNode, error) {
	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("page_size", "50")
	if parentNodeToken != "" {
		q.Set("parent_node_token", parentNodeToken)
	}
	endpoint := fmt.Sprintf("%s/open-apis/wiki/v2/spaces/%s/nodes?%s", c.apiBase, spaceID, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Items []wikiNode `json:"items"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("wiki list nodes error %d: %s", out.Code, out.Msg)
	}
	return out.Data.Items, nil
}

func (c *Client) createWikiDocxNode(ctx context.Context, spaceID, parentNodeToken, title string) (*wikiNode, error) {
	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"obj_type":  "docx",
		"node_type": "origin",
		"title":     title,
	}
	if parentNodeToken != "" {
		body["parent_node_token"] = parentNodeToken
	}
	payload, _ := json.Marshal(body)
	endpoint := fmt.Sprintf("%s/open-apis/wiki/v2/spaces/%s/nodes", c.apiBase, spaceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Node wikiNode `json:"node"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("wiki create node error %d: %s", out.Code, out.Msg)
	}
	return &out.Data.Node, nil
}

func (c *Client) appendDocxBlocks(ctx context.Context, docID string, blocks []map[string]any) error {
	if docID == "" || len(blocks) == 0 {
		return nil
	}
	token, err := c.GetTenantAccessToken(ctx)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/open-apis/docx/v1/documents/%s/blocks/%s/children", c.apiBase, docID, docID)

	// Feishu Docx API accepts up to 50 children per request; batch in chunks of 30.
	const batchSize = 30
	for i := 0; i < len(blocks); i += batchSize {
		end := i + batchSize
		if end > len(blocks) {
			end = len(blocks)
		}
		payload, _ := json.Marshal(map[string]any{
			"children": blocks[i:end],
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := c.http.Do(req)
		if err != nil {
			return err
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := json.Unmarshal(raw, &out); err != nil {
			return fmt.Errorf("docx append decode: %w", err)
		}
		if out.Code != 0 {
			return fmt.Errorf("docx append error %d: %s", out.Code, out.Msg)
		}
	}
	return nil
}

func buildDocxBlocks(note *obsidian.Note) []map[string]any {
	var blocks []map[string]any

	metaParts := []string{
		"分类：" + note.Category,
		"时间：" + note.CreatedAt.Format("2006-01-02 15:04"),
	}
	if len(note.Tags) > 0 {
		metaParts = append(metaParts, "标签：#"+strings.Join(note.Tags, " #"))
	}
	if note.Source != "" {
		metaParts = append(metaParts, "来源："+note.Source)
	}
	blocks = append(blocks, docxTextBlock(strings.Join(metaParts, "  |  ")))

	if strings.TrimSpace(note.Summary) != "" {
		blocks = append(blocks, docxHeading2Block("AI 摘要"))
		blocks = append(blocks, docxTextBlock(note.Summary))
	}

	blocks = append(blocks, docxHeading2Block("正文记录"))
	for _, para := range strings.Split(strings.ReplaceAll(note.Content, "\r\n", "\n"), "\n") {
		p := strings.TrimSpace(para)
		if p == "" {
			continue
		}
		// Chunk very long paragraphs to stay safely within Feishu text_run limits
		for _, chunk := range splitRunes(p, 1500) {
			blocks = append(blocks, docxTextBlock(chunk))
		}
	}
	return blocks
}

func docxHeading2Block(text string) map[string]any {
	return map[string]any{
		"block_type": 4,
		"heading2": map[string]any{
			"elements": []map[string]any{
				{"text_run": map[string]any{"content": text}},
			},
		},
	}
}

func docxTextBlock(text string) map[string]any {
	return map[string]any{
		"block_type": 2,
		"text": map[string]any{
			"elements": []map[string]any{
				{"text_run": map[string]any{"content": text}},
			},
		},
	}
}

func splitRunes(s string, max int) []string {
	r := []rune(s)
	if len(r) <= max {
		return []string{s}
	}
	var out []string
	for i := 0; i < len(r); i += max {
		end := i + max
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[i:end]))
	}
	return out
}
