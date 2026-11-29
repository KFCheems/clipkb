package feishu

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"clipkb/internal/obsidian"
)

var urlRe = regexp.MustCompile(`https?://[^\s"'<>]+`)

// CLIAuthResult holds credentials or status discovered after running lark-cli onboarding.
type CLIAuthResult struct {
	AppID     string
	AppSecret string
	Summary   string
}

// CLIEnabled reports whether lark-cli user-OAuth mode is enabled.
func (c *Client) CLIEnabled() bool {
	return c.cfg.UseCLI
}

// larkCLICommand builds an exec.Cmd for lark-cli; on Windows, if bin is an npm .cmd wrapper
// and node_modules/@larksuite/cli/scripts/run.js exists, it invokes node directly to bypass
// cmd.exe metacharacter (<, >, |) and GBK code-page mangling of Chinese arguments.
func larkCLICommand(ctx context.Context, bin string, args ...string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(bin)
		if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
			runJS := filepath.Join(filepath.Dir(bin), "node_modules", "@larksuite", "cli", "scripts", "run.js")
			if _, err := os.Stat(runJS); err == nil {
				nodeBin := filepath.Join(filepath.Dir(bin), "node.exe")
				if _, err := os.Stat(nodeBin); err != nil {
					if p, lErr := exec.LookPath("node"); lErr == nil {
						nodeBin = p
					} else {
						nodeBin = ""
					}
				}
				if nodeBin != "" {
					fullArgs := append([]string{runJS}, args...)
					return exec.CommandContext(ctx, nodeBin, fullArgs...)
				}
			}
		}
	}
	return exec.CommandContext(ctx, bin, args...)
}

// FindLarkCLI locates the lark-cli binary on Linux or Windows.
func FindLarkCLI() (string, error) {
	if p, err := exec.LookPath("lark-cli"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "lark-cli"),
		filepath.Join(home, ".npm-global", "bin", "lark-cli"),
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			candidates = append(candidates, filepath.Join(appData, "npm", "lark-cli.cmd"))
		}
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("未找到 lark-cli")
}

// EnsureLarkCLI ensures @larksuite/cli is installed, attempting `npm install -g @larksuite/cli` if missing.
func EnsureLarkCLI(ctx context.Context, onStatus func(string)) (string, error) {
	if p, err := FindLarkCLI(); err == nil {
		return p, nil
	}
	if _, err := exec.LookPath("npm"); err != nil {
		return "", fmt.Errorf("未检测到 lark-cli 或 npm，请先安装 Node.js 后执行: npm install -g @larksuite/cli")
	}
	if onStatus != nil {
		onStatus("正在自动安装飞书官方 CLI (@larksuite/cli)...")
	}
	cmd := exec.CommandContext(ctx, "npm", "install", "-g", "@larksuite/cli")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("自动安装 @larksuite/cli 失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return FindLarkCLI()
}

// RunCLIAutoConnect drives `lark-cli config init --new` and `lark-cli auth login --recommend`,
// automatically opening any authorization URL in the user's browser so they only click Approve.
func RunCLIAutoConnect(ctx context.Context, onStatus func(string)) (*CLIAuthResult, error) {
	bin, err := EnsureLarkCLI(ctx, onStatus)
	if err != nil {
		return nil, err
	}

	st, _ := GetCLIAuthStatus(ctx)

	// Already fully authenticated (both bot & user)
	if st != nil && st.BotReady && st.UserReady {
		res := readLocalCLIConfig()
		if res.AppID == "" {
			res.AppID = st.AppID
		}
		res.Summary = fmt.Sprintf("检测到飞书 CLI 已完成应用(%s)与个人账号授权，已自动接入！", res.AppID)
		return res, nil
	}

	// Step 1: Only run `config init --new` if bot/app isn't ready yet
	if st == nil || (!st.BotReady && st.AppID == "") {
		if onStatus != nil {
			onStatus("正在初始化飞书应用，请在弹出的浏览器中点击同意...")
		}
		if err := runInteractiveAuthCmd(ctx, bin, []string{"config", "init", "--new"}, onStatus); err != nil {
			return nil, fmt.Errorf("飞书应用初始化未完成: %w", err)
		}
	}

	// Step 2: Run `lark-cli auth login` for the exact domains ClipKB uses;
	// note lark-cli may exit with code 3 when optional scopes are partially granted even though login succeeded!
	if st == nil || !st.UserReady {
		if onStatus != nil {
			onStatus("正在请求飞书个人 OAuth 授权，请在弹出的浏览器中点击同意...")
		}
		if err := runInteractiveAuthCmd(ctx, bin, []string{"auth", "login", "--domain", "wiki,docs,drive,im,base"}, onStatus); err != nil {
			if stCheck, sErr := GetCLIAuthStatus(ctx); sErr != nil || !stCheck.UserReady {
				return nil, fmt.Errorf("飞书 OAuth 授权未完成: %w", err)
			}
		}
	}

	stAfter, _ := GetCLIAuthStatus(ctx)
	res := readLocalCLIConfig()
	if res.AppID == "" && stAfter != nil {
		res.AppID = stAfter.AppID
	}
	res.Summary = fmt.Sprintf("飞书 CLI 自动化授权成功（AppID: %s）！已启用个人身份同步飞书文档/知识库。", res.AppID)
	return res, nil
}

// CLIStatus represents parsed JSON output from `lark-cli auth status`.
type CLIStatus struct {
	AppID        string
	BotReady     bool
	UserReady    bool
	BotMessage   string
	UserMessage  string
}

// GetCLIAuthStatus executes `lark-cli auth status` and parses bot + user identity readiness.
func GetCLIAuthStatus(ctx context.Context) (*CLIStatus, error) {
	bin, err := FindLarkCLI()
	if err != nil {
		return nil, err
	}
	cCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := larkCLICommand(cCtx, bin, "auth", "status")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("执行 lark-cli auth status 失败: %w", err)
	}
	raw := strings.TrimSpace(string(out))
	var parsed struct {
		AppID      string `json:"appId"`
		Identities struct {
			Bot struct {
				Status    string `json:"status"`
				Available bool   `json:"available"`
				Message   string `json:"message"`
			} `json:"bot"`
			User struct {
				Status    string `json:"status"`
				Available bool   `json:"available"`
				Message   string `json:"message"`
			} `json:"user"`
		} `json:"identities"`
	}
	if start := strings.Index(raw, "{"); start >= 0 {
		if end := strings.LastIndex(raw, "}"); end > start {
			if jErr := json.Unmarshal([]byte(raw[start:end+1]), &parsed); jErr == nil {
				return &CLIStatus{
					AppID:       parsed.AppID,
					BotReady:    parsed.Identities.Bot.Available || strings.EqualFold(parsed.Identities.Bot.Status, "ready"),
					UserReady:   parsed.Identities.User.Available || strings.EqualFold(parsed.Identities.User.Status, "ready"),
					BotMessage:  parsed.Identities.Bot.Message,
					UserMessage: parsed.Identities.User.Message,
				}, nil
			}
		}
	}
	lower := strings.ToLower(raw)
	ready := strings.Contains(lower, "ready") || strings.Contains(lower, "authenticated") || strings.Contains(lower, "logged in")
	return &CLIStatus{BotReady: ready, UserReady: ready}, nil
}

func runInteractiveAuthCmd(ctx context.Context, bin string, args []string, onStatus func(string)) error {
	cCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()

	cmd := larkCLICommand(cCtx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	opened := make(map[string]bool)
	scanPipe := func(r io.Reader) {
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			if m := urlRe.FindString(line); m != "" {
				m = strings.TrimRight(m, ".,;)")
				if !opened[m] {
					opened[m] = true
					openAuthBrowser(m)
					if onStatus != nil {
						onStatus("已打开浏览器授权页，请点击「同意」完成接入...")
					}
				}
			}
		}
	}

	doneErr := make(chan struct{})
	go func() {
		scanPipe(stderr)
		close(doneErr)
	}()
	scanPipe(stdout)
	<-doneErr
	return cmd.Wait()
}

// SyncNoteViaCLI syncs an organized Markdown note into the user's Feishu Wiki (auto-creating
// a category folder node under my_library or configured wiki_space_id) using lark-cli --as user,
// passing Markdown via stdin (`--content -`) so Windows cmd.exe never mangles special characters.
// Returns (nodeToken, docID, createdNew, error).
func (c *Client) SyncNoteViaCLI(ctx context.Context, note *obsidian.Note) (string, string, bool, error) {
	if note.FeishuDocID != "" && note.FeishuWikiNode != "" {
		return note.FeishuWikiNode, note.FeishuDocID, false, nil
	}
	bin, err := FindLarkCLI()
	if err != nil {
		return "", "", false, err
	}

	spaceID := strings.TrimSpace(c.cfg.WikiSpaceID)
	if spaceID == "" {
		spaceID = "my_library"
	}

	catName := strings.TrimSpace(note.Category)
	if catName == "" || catName == "." || catName == "Root" {
		catName = "未分类"
	}

	// 1. Ensure category folder node exists in the user's Feishu Wiki
	catNodeToken, err := c.ensureCLIWikiCategoryNode(ctx, bin, spaceID, catName)
	if err == nil && catNodeToken != "" {
		// 2. Avoid duplicating a doc with the exact same title under this category
		if children, lErr := listCLIWikiNodes(ctx, bin, spaceID, catNodeToken); lErr == nil {
			for _, ch := range children {
				if strings.EqualFold(strings.TrimSpace(ch.Title), strings.TrimSpace(note.Title)) && ch.NodeToken != "" {
					docID := ch.ObjToken
					if docID == "" {
						docID = ch.NodeToken
					}
					return ch.NodeToken, docID, false, nil
				}
			}
		}
	}

	// 3. Build Markdown body (with <title> on line 1, fed via stdin so Windows never mangles < > |)
	var md strings.Builder
	title := strings.TrimSpace(note.Title)
	if title == "" {
		title = note.ID
	}
	md.WriteString(fmt.Sprintf("<title>%s</title>\n", title))
	md.WriteString(fmt.Sprintf("> 分类：%s | 时间：%s", catName, note.CreatedAt.Format("2006-01-02 15:04")))
	if len(note.Tags) > 0 {
		md.WriteString(" | 标签：#" + strings.Join(note.Tags, " #"))
	}
	if note.Source != "" {
		md.WriteString(" | 来源：" + note.Source)
	}
	md.WriteString("\n\n")
	if strings.TrimSpace(note.Summary) != "" {
		md.WriteString("## AI 摘要\n\n" + strings.TrimSpace(note.Summary) + "\n\n")
	}
	md.WriteString("## 正文记录\n\n" + note.Content + "\n")

	args := []string{"docs", "+create", "--as", "user", "--doc-format", "markdown", "--content", "-"}
	if catNodeToken != "" {
		args = append(args, "--parent-token", catNodeToken)
	} else {
		args = append(args, "--parent-position", "my_library")
	}

	cCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cmd := larkCLICommand(cCtx, bin, args...)
	cmd.Stdin = strings.NewReader(md.String())
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return "", "", false, fmt.Errorf("lark-cli 创建云文档失败: %v (%s)", err, firstLine(strings.TrimSpace(out.String()), 240))
	}

	raw := strings.TrimSpace(out.String())
	nodeTok, docID := parseCLICreateOutput(raw)
	if docID == "" {
		docID = "cli_doc_" + note.ID
	}
	if nodeTok == "" {
		nodeTok = docID
	}
	return nodeTok, docID, true, nil
}

func (c *Client) ensureCLIWikiCategoryNode(ctx context.Context, bin, spaceID, category string) (string, error) {
	cacheKey := "cli:" + spaceID
	wikiCacheMu.Lock()
	if m, ok := wikiCatNodes[cacheKey]; ok {
		if tok, exists := m[category]; exists && tok != "" {
			wikiCacheMu.Unlock()
			return tok, nil
		}
	}
	wikiCacheMu.Unlock()

	nodes, err := listCLIWikiNodes(ctx, bin, spaceID, "")
	if err != nil {
		return "", err
	}

	wikiCacheMu.Lock()
	if wikiCatNodes[cacheKey] == nil {
		wikiCatNodes[cacheKey] = make(map[string]string)
	}
	for _, n := range nodes {
		wikiCatNodes[cacheKey][strings.TrimSpace(n.Title)] = n.NodeToken
	}
	if tok, ok := wikiCatNodes[cacheKey][category]; ok && tok != "" {
		wikiCacheMu.Unlock()
		return tok, nil
	}
	wikiCacheMu.Unlock()

	cCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := larkCLICommand(cCtx, bin, "wiki", "+node-create", "--as", "user", "--space-id", spaceID, "--title", category, "--format", "json")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("lark-cli 创建分类节点 [%s] 失败: %v (%s)", category, err, firstLine(strings.TrimSpace(string(out)), 200))
	}
	nodeTok, _ := parseCLICreateOutput(strings.TrimSpace(string(out)))
	if nodeTok == "" {
		return "", fmt.Errorf("lark-cli 创建分类节点未返回 node_token")
	}
	wikiCacheMu.Lock()
	wikiCatNodes[cacheKey][category] = nodeTok
	wikiCacheMu.Unlock()
	return nodeTok, nil
}

func listCLIWikiNodes(ctx context.Context, bin, spaceID, parentNodeToken string) ([]wikiNode, error) {
	cCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	args := []string{"wiki", "+node-list", "--as", "user", "--space-id", spaceID, "--format", "json"}
	if parentNodeToken != "" {
		args = append(args, "--parent-node-token", parentNodeToken)
	}
	cmd := larkCLICommand(cCtx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("lark-cli 查询知识库节点失败: %v (%s)", err, firstLine(strings.TrimSpace(string(out)), 200))
	}
	raw := strings.TrimSpace(string(out))
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("lark-cli 输出非 JSON")
	}
	var parsed struct {
		OK   bool `json:"ok"`
		Data struct {
			Nodes []wikiNode `json:"nodes"`
			Items []wikiNode `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data.Nodes) > 0 {
		return parsed.Data.Nodes, nil
	}
	return parsed.Data.Items, nil
}

func parseCLICreateOutput(raw string) (nodeToken, docID string) {
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end <= start {
		return "", ""
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw[start:end+1]), &m) != nil {
		return "", ""
	}
	var walk func(any)
	walk = func(v any) {
		switch tv := v.(type) {
		case map[string]any:
			for k, val := range tv {
				if s, ok := val.(string); ok && s != "" {
					switch strings.ToLower(k) {
					case "node_token", "nodetoken":
						if nodeToken == "" {
							nodeToken = s
						}
					case "obj_token", "doc_token", "document_id", "doc_id", "doctoken", "documentid":
						if docID == "" {
							docID = s
						}
					}
				} else {
					walk(val)
				}
			}
		case []any:
			for _, item := range tv {
				walk(item)
			}
		}
	}
	walk(m)
	return nodeToken, docID
}

func hasLocalCLIConfig() bool {
	res := readLocalCLIConfig()
	return res.AppID != ""
}

func readLocalCLIConfig() *CLIAuthResult {
	res := &CLIAuthResult{}
	home, err := os.UserHomeDir()
	if err != nil {
		return res
	}
	paths := []string{
		filepath.Join(home, ".lark-cli", "config.json"),
		filepath.Join(home, ".config", "lark-cli", "config.json"),
	}
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(data, &m) == nil {
			extractCreds(m, res)
			if res.AppID != "" {
				return res
			}
		}
	}
	return res
}

func extractCreds(m map[string]any, res *CLIAuthResult) {
	for k, v := range m {
		kl := strings.ToLower(k)
		switch val := v.(type) {
		case string:
			if (kl == "app_id" || kl == "appid") && res.AppID == "" {
				res.AppID = strings.TrimSpace(val)
			}
			if (kl == "app_secret" || kl == "appsecret") && res.AppSecret == "" {
				res.AppSecret = strings.TrimSpace(val)
			}
		case map[string]any:
			extractCreds(val, res)
		}
	}
}

func openAuthBrowser(rawURL string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "linux":
		_ = exec.Command("xdg-open", rawURL).Start()
	}
}

func firstLine(s string, max int) string {
	s = strings.TrimSpace(strings.Split(s, "\n")[0])
	r := []rune(s)
	if len(r) > max {
		return string(r[:max])
	}
	return s
}
