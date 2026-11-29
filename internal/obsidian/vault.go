package obsidian

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Note represents a single Markdown note inside the Obsidian vault.
type Note struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Content        string    `json:"content"`
	Summary        string    `json:"summary,omitempty"`
	Status         string    `json:"status"` // "inbox", "processed", or "organized"
	ArchivedTo     string    `json:"archived_to,omitempty"`
	Category       string    `json:"category"`
	Tags           []string  `json:"tags"`
	Related        []string  `json:"related,omitempty"`
	Source         string    `json:"source,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	FeishuRecordID string    `json:"feishu_record_id,omitempty"`
	FeishuWikiNode string    `json:"feishu_wiki_node,omitempty"`
	FeishuDocID    string    `json:"feishu_doc_id,omitempty"`
	RelPath        string    `json:"rel_path"`
	AbsPath        string    `json:"-"`
}

// OrganizeResult describes the AI categorization output applied to an inbox note.
type OrganizeResult struct {
	Title    string   `json:"title"`
	Category string   `json:"category"`
	Tags     []string `json:"tags"`
	Summary  string   `json:"summary"`
	Related  []string `json:"related"`
}

// Vault manages reading, writing, and organizing Markdown notes in a local Obsidian vault.
type Vault struct {
	Root        string
	InboxFolder string
	Categories  []string
	UpdateMOC   bool
	mu          sync.RWMutex
}

// NewVault initializes a Vault and ensures the Inbox directory exists.
func NewVault(root, inboxFolder string, categories []string, updateMOC bool) (*Vault, error) {
	if root == "" {
		return nil, fmt.Errorf("vault root path is empty")
	}
	if inboxFolder == "" {
		inboxFolder = "00-Inbox"
	}
	v := &Vault{
		Root:        root,
		InboxFolder: inboxFolder,
		Categories:  categories,
		UpdateMOC:   updateMOC,
	}
	if err := os.MkdirAll(filepath.Join(v.Root, v.InboxFolder), 0o755); err != nil {
		return nil, fmt.Errorf("create inbox dir: %w", err)
	}
	return v, nil
}

// AddInbox creates a standalone atomic message note inside the Inbox folder.
func (v *Vault) AddInbox(content, source string, extraTags []string) (*Note, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("content cannot be empty")
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	now := time.Now()
	shortID := randomHex(3)
	id := fmt.Sprintf("%s-%s", now.Format("20060102-150405"), shortID)
	title := deriveTitle(content, id)

	tags := uniqueStrings(append([]string{"inbox"}, extraTags...))
	note := &Note{
		ID:        id,
		Title:     title,
		Content:   content,
		Status:    "inbox",
		Category:  v.InboxFolder,
		Tags:      tags,
		Source:    source,
		CreatedAt: now,
		UpdatedAt: now,
	}

	fileName := id + ".md"
	relPath := filepath.ToSlash(filepath.Join(v.InboxFolder, fileName))
	absPath := filepath.Join(v.Root, v.InboxFolder, fileName)
	note.RelPath = relPath
	note.AbsPath = absPath

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(absPath, []byte(renderMarkdown(note, false)), 0o644); err != nil {
		return nil, fmt.Errorf("write inbox note: %w", err)
	}
	return note, nil
}

// ListNotes scans all Markdown files in the vault (excluding hidden .obsidian / .git dirs).
func (v *Vault) ListNotes() ([]*Note, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	var notes []*Note
	err := filepath.WalkDir(v.Root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if strings.HasPrefix(name, ".") || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(name), ".md") || strings.HasPrefix(name, "_") {
			return nil
		}
		note, parseErr := parseMarkdownFile(v.Root, path)
		if parseErr != nil {
			return nil
		}
		notes = append(notes, note)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(notes, func(i, j int) bool {
		return notes[i].CreatedAt.After(notes[j].CreatedAt)
	})
	return notes, nil
}

// ListInbox returns all notes currently in the Inbox folder or marked with status=inbox.
func (v *Vault) ListInbox() ([]*Note, error) {
	all, err := v.ListNotes()
	if err != nil {
		return nil, err
	}
	inboxPrefix := filepath.ToSlash(v.InboxFolder) + "/"
	var inbox []*Note
	for _, n := range all {
		if n.Status == "processed" {
			continue
		}
		if n.Status == "inbox" || strings.HasPrefix(n.RelPath, inboxPrefix) {
			inbox = append(inbox, n)
		}
	}
	return inbox, nil
}


// IsInInbox reports whether a note belongs to the local Inbox folder or still has inbox status.
func (v *Vault) IsInInbox(n *Note) bool {
	if n == nil {
		return true
	}
	inboxPrefix := filepath.ToSlash(v.InboxFolder) + "/"
	return n.Status == "inbox" || strings.HasPrefix(n.RelPath, inboxPrefix)
}

// ListOrganized returns all notes outside the Inbox folder (the exact set uploaded to cloud sync).
func (v *Vault) ListOrganized() ([]*Note, error) {
	all, err := v.ListNotes()
	if err != nil {
		return nil, err
	}
	var out []*Note
	for _, n := range all {
		if !v.IsInInbox(n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// DiscoverCategories dynamically scans existing top-level category folders in the vault (excluding Inbox & hidden dirs).
func (v *Vault) DiscoverCategories() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()

	entries, err := os.ReadDir(v.Root)
	if err != nil {
		return nil
	}
	inboxLower := strings.ToLower(strings.TrimSpace(v.InboxFolder))
	var cats []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || strings.ToLower(name) == inboxLower {
			continue
		}
		cats = append(cats, name)
	}
	sort.Strings(cats)
	return cats
}

// FindByID locates a note by its frontmatter ID.
func (v *Vault) FindByID(id string) (*Note, error) {
	notes, err := v.ListNotes()
	if err != nil {
		return nil, err
	}
	for _, n := range notes {
		if n.ID == id {
			return n, nil
		}
	}
	return nil, os.ErrNotExist
}

// OrganizeNote moves an inbox note into its target category folder with enriched frontmatter and summary.
func (v *Vault) OrganizeNote(note *Note, res OrganizeResult) (*Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	category := sanitizeFolderName(res.Category)
	if category == "" {
		category = "99-Archive"
	}
	title := strings.TrimSpace(res.Title)
	if title == "" {
		title = note.Title
	}

	var filteredTags []string
	for _, t := range res.Tags {
		t = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if t != "" && !strings.EqualFold(t, "inbox") {
			filteredTags = append(filteredTags, t)
		}
	}
	filteredTags = uniqueStrings(filteredTags)

	updated := *note
	updated.Title = title
	updated.Category = category
	updated.Status = "organized"
	updated.Summary = strings.TrimSpace(res.Summary)
	updated.Tags = filteredTags
	updated.Related = uniqueStrings(res.Related)
	updated.UpdatedAt = time.Now()

	targetDir := filepath.Join(v.Root, category)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return nil, fmt.Errorf("create category dir: %w", err)
	}

	baseName := sanitizeFileName(title)
	if baseName == "" {
		baseName = updated.ID
	}
	targetAbs := filepath.Join(targetDir, baseName+".md")
	if targetAbs != note.AbsPath {
		if _, err := os.Stat(targetAbs); err == nil {
			targetAbs = filepath.Join(targetDir, fmt.Sprintf("%s-%s.md", baseName, updated.ID))
		}
	}

	if err := os.WriteFile(targetAbs, []byte(renderMarkdown(&updated, true)), 0o644); err != nil {
		return nil, fmt.Errorf("write organized note: %w", err)
	}

	rel, _ := filepath.Rel(v.Root, targetAbs)
	updated.RelPath = filepath.ToSlash(rel)
	updated.AbsPath = targetAbs

	// Preserve original raw Inbox note verbatim, marking it status=processed + archived_to
	if note.AbsPath != "" && note.AbsPath != targetAbs {
		origCopy := *note
		origCopy.Status = "processed"
		origCopy.ArchivedTo = updated.RelPath
		origCopy.Tags = uniqueStrings(append(origCopy.Tags, "processed"))
		origCopy.UpdatedAt = time.Now()
		_ = os.WriteFile(note.AbsPath, []byte(renderMarkdown(&origCopy, false)), 0o644)
	}

	if v.UpdateMOC {
		_ = v.refreshCategoryMOC(category)
	}
	return &updated, nil
}

// UpdateFeishuRecordID persists the Feishu Bitable record ID in the note's frontmatter.
// UpdateFeishuWikiInfo persists the Feishu Wiki node token and cloud Docx ID in frontmatter.
func (v *Vault) UpdateFeishuWikiInfo(note *Note, nodeToken, docID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	note.FeishuWikiNode = nodeToken
	note.FeishuDocID = docID
	note.UpdatedAt = time.Now()
	return os.WriteFile(note.AbsPath, []byte(renderMarkdown(note, note.Status == "organized")), 0o644)
}

func (v *Vault) UpdateFeishuRecordID(note *Note, recordID string) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	note.FeishuRecordID = recordID
	note.UpdatedAt = time.Now()
	organized := note.Status == "organized"
	return os.WriteFile(note.AbsPath, []byte(renderMarkdown(note, organized)), 0o644)
}

func (v *Vault) refreshCategoryMOC(category string) error {
	dir := filepath.Join(v.Root, category)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var links []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".md") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		stem := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		links = append(links, fmt.Sprintf("- [[%s]]", stem))
	}
	sort.Strings(links)

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s 索引 (MOC)\n\n", category))
	sb.WriteString(fmt.Sprintf("> 自动更新于 %s，共 %d 篇笔记\n\n", time.Now().Format("2006-01-02 15:04"), len(links)))
	for _, l := range links {
		sb.WriteString(l + "\n")
	}
	return os.WriteFile(filepath.Join(dir, "_Index.md"), []byte(sb.String()), 0o644)
}

func renderMarkdown(n *Note, organized bool) string {
	var sb strings.Builder
	sb.WriteString("---\n")
	sb.WriteString(fmt.Sprintf("id: %s\n", yamlEscape(n.ID)))
	sb.WriteString(fmt.Sprintf("title: %s\n", yamlEscape(n.Title)))
	sb.WriteString(fmt.Sprintf("created: %s\n", n.CreatedAt.Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("updated: %s\n", n.UpdatedAt.Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("status: %s\n", n.Status))
	sb.WriteString(fmt.Sprintf("category: %s\n", yamlEscape(n.Category)))
	if n.Source != "" {
		sb.WriteString(fmt.Sprintf("source: %s\n", yamlEscape(n.Source)))
	}
	if n.Summary != "" {
		sb.WriteString(fmt.Sprintf("summary: %s\n", yamlEscape(n.Summary)))
	}
	if n.FeishuRecordID != "" {
		sb.WriteString(fmt.Sprintf("feishu_record_id: %s\n", yamlEscape(n.FeishuRecordID)))
	}
	if n.FeishuWikiNode != "" {
		sb.WriteString(fmt.Sprintf("feishu_wiki_node: %s\n", yamlEscape(n.FeishuWikiNode)))
	}
	if n.FeishuDocID != "" {
		sb.WriteString(fmt.Sprintf("feishu_doc_id: %s\n", yamlEscape(n.FeishuDocID)))
	}
	if n.ArchivedTo != "" {
		sb.WriteString(fmt.Sprintf("archived_to: %s\n", yamlEscape(n.ArchivedTo)))
	}
	if len(n.Tags) > 0 {
		sb.WriteString("tags:\n")
		for _, t := range n.Tags {
			sb.WriteString(fmt.Sprintf("  - %s\n", yamlEscape(t)))
		}
	}
	sb.WriteString("---\n\n")

	if organized {
		sb.WriteString(fmt.Sprintf("# %s\n\n", n.Title))
		if n.Summary != "" {
			sb.WriteString("## AI 摘要\n\n")
			sb.WriteString(n.Summary + "\n\n")
		}
		if len(n.Related) > 0 {
			sb.WriteString("## 关联主题\n\n")
			var wikis []string
			for _, r := range n.Related {
				r = strings.TrimSpace(strings.Trim(r, "[]"))
				if r != "" {
					wikis = append(wikis, fmt.Sprintf("[[%s]]", r))
				}
			}
			sb.WriteString(strings.Join(wikis, " · ") + "\n\n")
		}
		sb.WriteString("## 原文记录\n\n")
		sb.WriteString(n.Content + "\n")
	} else {
		sb.WriteString(n.Content + "\n")
	}
	return sb.String()
}

func parseMarkdownFile(root, absPath string) (*Note, error) {
	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}

	rel, _ := filepath.Rel(root, absPath)
	relSlash := filepath.ToSlash(rel)
	stem := strings.TrimSuffix(filepath.Base(absPath), filepath.Ext(absPath))

	note := &Note{
		ID:        stem,
		Title:     stem,
		Status:    "organized",
		Category:  filepath.ToSlash(filepath.Dir(rel)),
		CreatedAt: info.ModTime(),
		UpdatedAt: info.ModTime(),
		RelPath:   relSlash,
		AbsPath:   absPath,
	}
	if note.Category == "." {
		note.Category = "Root"
	}

	raw := string(data)
	body := raw
	if strings.HasPrefix(raw, "---\n") || strings.HasPrefix(raw, "---\r\n") {
		rawNorm := strings.ReplaceAll(raw, "\r\n", "\n")
		parts := strings.SplitN(rawNorm[4:], "\n---\n", 2)
		if len(parts) == 2 {
			parseFrontmatter(parts[0], note)
			body = strings.TrimSpace(parts[1])
		}
	}

	// Extract raw content section if present so re-organizing doesn't nest headings.
	if idx := strings.Index(body, "## 原文记录"); idx >= 0 {
		note.Content = strings.TrimSpace(body[idx+len("## 原文记录"):])
	} else {
		note.Content = strings.TrimSpace(body)
	}
	if note.Title == "" {
		note.Title = deriveTitle(note.Content, note.ID)
	}
	return note, nil
}

func parseFrontmatter(fm string, note *Note) {
	lines := strings.Split(fm, "\n")
	inTags := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(line, "  - ") || strings.HasPrefix(line, "- ") {
			if inTags {
				tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
				tag = unquoteYAML(tag)
				if tag != "" {
					note.Tags = append(note.Tags, tag)
				}
			}
			continue
		}
		inTags = false
		kv := strings.SplitN(trimmed, ":", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		val := unquoteYAML(strings.TrimSpace(kv[1]))
		switch k {
		case "id":
			if val != "" {
				note.ID = val
			}
		case "title":
			if val != "" {
				note.Title = val
			}
		case "status":
			if val != "" {
				note.Status = val
			}
		case "category":
			if val != "" {
				note.Category = val
			}
		case "source":
			note.Source = val
		case "summary":
			note.Summary = val
		case "feishu_record_id":
			note.FeishuRecordID = val
		case "feishu_wiki_node":
			note.FeishuWikiNode = val
		case "feishu_doc_id":
			note.FeishuDocID = val
		case "archived_to":
			note.ArchivedTo = val
		case "created":
			if t, err := time.Parse(time.RFC3339, val); err == nil {
				note.CreatedAt = t
			}
		case "updated":
			if t, err := time.Parse(time.RFC3339, val); err == nil {
				note.UpdatedAt = t
			}
		case "tags":
			if val == "" {
				inTags = true
			} else {
				val = strings.Trim(val, "[]")
				for _, item := range strings.Split(val, ",") {
					t := unquoteYAML(strings.TrimSpace(item))
					if t != "" {
						note.Tags = append(note.Tags, t)
					}
				}
			}
		}
	}
}

func yamlEscape(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	if strings.ContainsAny(s, ":#[]{}&*!|>'\"%@`") {
		s = strings.ReplaceAll(s, "\\", "\\\\")
		s = strings.ReplaceAll(s, "\"", "\\\"")
		return "\"" + s + "\""
	}
	return s
}

func unquoteYAML(s string) string {
	if len(s) >= 2 && ((s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'')) {
		s = s[1 : len(s)-1]
		s = strings.ReplaceAll(s, "\\\"", "\"")
		s = strings.ReplaceAll(s, "\\\\", "\\")
	}
	return s
}

func deriveTitle(content, fallback string) string {
	firstLine := strings.TrimSpace(strings.Split(content, "\n")[0])
	firstLine = strings.TrimLeft(firstLine, "#-* >")
	firstLine = strings.TrimSpace(firstLine)
	runes := []rune(firstLine)
	if len(runes) == 0 {
		return fallback
	}
	if len(runes) > 36 {
		return string(runes[:36]) + "…"
	}
	return string(runes)
}

var invalidFileChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

func sanitizeFileName(name string) string {
	name = strings.TrimSpace(invalidFileChars.ReplaceAllString(name, "-"))
	name = strings.Trim(name, ". -")
	runes := []rune(name)
	if len(runes) > 64 {
		name = string(runes[:64])
	}
	return name
}

func sanitizeFolderName(name string) string {
	parts := strings.Split(filepath.ToSlash(name), "/")
	var clean []string
	for _, p := range parts {
		p = sanitizeFileName(p)
		if p != "" && p != "." && p != ".." {
			clean = append(clean, p)
		}
	}
	return filepath.Join(clean...)
}

func uniqueStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		k := strings.ToLower(s)
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%06x", time.Now().UnixNano()&0xffffff)
	}
	return hex.EncodeToString(b)
}
