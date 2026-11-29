package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"clipkb/internal/ai"
	"clipkb/internal/capture"
	"clipkb/internal/config"
	"clipkb/internal/feishu"
	"clipkb/internal/obsidian"
	"clipkb/internal/search"
	"clipkb/internal/server"
	"clipkb/internal/tray"
)

func main() {
	// Zero-argument launch (e.g. double-clicking the executable) directly starts the GUI daemon!
	if len(os.Args) < 2 {
		runDaemon(nil)
		return
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "init":
		runInit(args)
	case "run":
		runDaemon(args)
	case "capture":
		runCaptureOnce(args)
	case "add":
		runAdd(args)
	case "search":
		runSearch(args)
	case "organize":
		runOrganize(args)
	case "sync-feishu":
		runSyncFeishu(args)
	case "-h", "--help", "help":
		printUsage()
	default:
		// If flags are passed directly without subcommand (e.g. clipkb --no-browser), treat as run.
		if strings.HasPrefix(cmd, "-") {
			runDaemon(os.Args[1:])
			return
		}
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", cmd)
		printUsage()
		os.Exit(1)
	}
}

func defaultConfigPath() string {
	if env := os.Getenv("CLIPKB_CONFIG"); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(home, ".config", "clipkb", "config.json")
}

func printUsage() {
	fmt.Println(`ClipKB — 跨平台个人知识库划词收集与 AI 整理工具 (Obsidian + 飞书)

用法:
  clipkb             [--no-browser] [-c config.json]  直接启动并打开图形化控制台（推荐，双击即可运行）
  clipkb run         [--no-browser] [-c config.json]  同上（systemd 后台自启可加 --no-browser）
  clipkb capture     [-c config.json]                 立即抓取当前鼠标选区/剪贴板存入 Inbox
  clipkb add         [-c config.json] [-s 来源] <内容> 命令行直接录入一条消息到 Inbox
  clipkb search      [-c config.json] <关键词>         在终端快速全文检索 Obsidian 知识库
  clipkb organize    [-c config.json]                 立即调用 AI 分类整理 00-Inbox
  clipkb sync-feishu [-c config.json]                 手动同步到飞书多维表格/群机器人`)
}

func loadApp(cfgPath string) (*config.Config, *obsidian.Vault, *ai.Organizer, *feishu.Client, *server.Server) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		log.Fatalf("加载配置失败 (%s): %v", cfgPath, err)
	}
	vault, err := obsidian.NewVault(cfg.Obsidian.VaultPath, cfg.Obsidian.InboxFolder, cfg.Obsidian.Categories, cfg.Obsidian.UpdateMOC)
	if err != nil {
		log.Fatalf("初始化 Obsidian Vault 失败 (%s): %v", cfg.Obsidian.VaultPath, err)
	}
	org := ai.NewOrganizer(cfg.AI)
	fsCli := feishu.NewClient(cfg.Feishu)
	srv := server.New(cfgPath, cfg, vault, org, fsCli)
	return cfg, vault, org, fsCli, srv
}

func runInit(args []string) {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	_ = fs.Parse(args)

	cfg := config.DefaultConfig()
	if err := config.Save(*cfgPath, cfg); err != nil {
		log.Fatalf("生成配置失败: %v", err)
	}
	fmt.Printf("✓ 已生成默认配置: %s（推荐直接运行 clipkb 在图形界面中完成配置）\n", *cfgPath)
}

// workerManager manages hot-reloadable background workers (capture watcher, Feishu WS, AI timer).
type workerManager struct {
	rootCtx context.Context
	srv     *server.Server
	mu      sync.Mutex
	cancel  context.CancelFunc
}

func (m *workerManager) Restart(cfg *config.Config) {
	m.mu.Lock()
	if m.cancel != nil {
		m.cancel()
	}
	wCtx, cancel := context.WithCancel(m.rootCtx)
	m.cancel = cancel
	m.mu.Unlock()

	_, vault, org, fsCli, bot := m.srv.Snapshot()

	// 1. Desktop mouse-selection watcher & popup
	if cfg.Capture.Enabled {
		go func() {
			opts := capture.Options{
				Mode:            cfg.Capture.Mode,
				PollIntervalMs:  cfg.Capture.PollIntervalMs,
				PopupTimeoutSec: cfg.Capture.PopupTimeoutSec,
				MinTextLen:      cfg.Capture.MinTextLen,
				Hotkey:          cfg.Capture.Hotkey,
			}
			err := capture.StartWatcher(wCtx, opts, func(text, source string) error {
				note, err := m.srv.AddInboxAndNotify(wCtx, text, source, nil)
				if err != nil {
					return err
				}
				log.Printf("[inbox] 已收录 (%s) -> %s", source, note.RelPath)
				return nil
			})
			if err != nil && wCtx.Err() == nil {
				log.Printf("[capture] 监听器退出: %v", err)
			}
		}()
	}

	// 2. Feishu WebSocket Long Connection
	if cfg.Feishu.LongConnection && fsCli.AppEnabled() {
		wsClient := feishu.NewLongConnClient(fsCli, bot)
		go wsClient.Start(wCtx)
	}

	// 3. Optional background AI auto-organizer
	if cfg.AI.AutoOrganize && org.Enabled() {
		mins := cfg.AI.OrganizeIntervalMins
		if mins <= 0 {
			mins = 10
		}
		go func() {
			ticker := time.NewTicker(time.Duration(mins) * time.Minute)
			defer ticker.Stop()
			log.Printf("[ai] 后台定时整理已开启，每 %d 分钟扫描一次 %s", mins, cfg.Obsidian.InboxFolder)
			for {
				select {
				case <-wCtx.Done():
					return
				case <-ticker.C:
					count, errs := org.OrganizeInbox(wCtx, vault, func(n *obsidian.Note) {
						if fsCli.BitableEnabled() && cfg.Feishu.AutoSync {
							if recID, err := fsCli.SyncNoteToBitable(wCtx, n); err == nil && recID != "" {
								_ = vault.UpdateFeishuRecordID(n, recID)
							}
						}
					})
					if count > 0 || len(errs) > 0 {
						log.Printf("[ai] 定时整理完成: 归档 %d 条, 失败 %d 条", count, len(errs))
					}
				}
			}
		}()
	}
}

func runDaemon(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	noBrowser := fs.Bool("no-browser", false, "启动时不自动打开图形化界面")
	_ = fs.Parse(args)

	cfg, vault, _, fsCli, srv := loadApp(*cfgPath)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	wm := &workerManager{rootCtx: ctx, srv: srv}
	srv.SetReloadHook(func(newCfg *config.Config) {
		log.Printf("[config] 检测到图形界面配置更新，正在热重载服务...")
		wm.Restart(newCfg)
	})
	wm.Restart(cfg)

	webURL := "http://" + cfg.Server.ListenAddr
	if strings.HasPrefix(cfg.Server.ListenAddr, ":") {
		webURL = "http://127.0.0.1" + cfg.Server.ListenAddr
	} else if strings.HasPrefix(cfg.Server.ListenAddr, "0.0.0.0:") {
		webURL = "http://127.0.0.1:" + strings.TrimPrefix(cfg.Server.ListenAddr, "0.0.0.0:")
	}

	// Windows native system tray icon & menu
	go tray.Start(ctx, tray.Callbacks{
		OpenWebUI: func() {
			openBrowser(webURL)
		},
		CaptureNow: func() {
			text, source, err := capture.CaptureOnce()
			if err != nil {
				log.Printf("[tray] 抓取剪贴板失败: %v", err)
				return
			}
			if note, err := srv.AddInboxAndNotify(ctx, text, source, nil); err != nil {
				log.Printf("[tray] 写入 Inbox 失败: %v", err)
			} else {
				log.Printf("[tray] 已收录: %s", note.RelPath)
			}
		},
		OrganizeInbox: func() {
			c, v, o, f, _ := srv.Snapshot()
			if !o.Enabled() {
				log.Printf("[tray] AI 整理未启用")
				return
			}
			count, errs := o.OrganizeInbox(ctx, v, func(n *obsidian.Note) {
				if f.BitableEnabled() && c.Feishu.AutoSync {
					if recID, err := f.SyncNoteToBitable(ctx, n); err == nil && recID != "" {
						_ = v.UpdateFeishuRecordID(n, recID)
					}
				}
			})
			log.Printf("[tray] AI 整理完成: 归档 %d 条, 失败 %d 条", count, len(errs))
		},
		SyncFeishu: func() {
			_, v, _, f, _ := srv.Snapshot()
			synced := syncAllToFeishu(ctx, v, f)
			log.Printf("[tray] 飞书同步完成: 共处理 %d 条", synced)
		},
		Quit: func() {
			stop()
		},
	})

	httpSrv := &http.Server{
		Addr:    cfg.Server.ListenAddr,
		Handler: srv.Handler(),
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutCtx)
	}()

	// Auto-open GUI window shortly after server starts listening
	if !*noBrowser {
		go func() {
			time.Sleep(450 * time.Millisecond)
			openBrowser(webURL)
		}()
	}

	log.Printf("ClipKB 已启动!")
	log.Printf("  Obsidian Vault : %s", vault.Root)
	log.Printf("  图形化控制台    : %s", webURL)
	if cfg.Feishu.LongConnection && fsCli.AppEnabled() {
		log.Printf("  飞书机器人模式  : 长连接 (WebSocket，免公网)")
	}

	if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("HTTP 服务启动失败: %v", err)
	}
}

func runCaptureOnce(args []string) {
	fs := flag.NewFlagSet("capture", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	_ = fs.Parse(args)

	_, _, _, _, srv := loadApp(*cfgPath)
	text, source, err := capture.CaptureOnce()
	if err != nil {
		log.Fatalf("抓取失败: %v", err)
	}
	note, err := srv.AddInboxAndNotify(context.Background(), text, source, nil)
	if err != nil {
		log.Fatalf("写入 Inbox 失败: %v", err)
	}
	fmt.Printf("✓ 已存入 Obsidian Inbox: %s (%s)\n", note.Title, note.RelPath)
}

func runAdd(args []string) {
	fs := flag.NewFlagSet("add", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	source := fs.String("s", "CLI", "来源备注")
	_ = fs.Parse(args)

	text := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if text == "" {
		raw, _ := io.ReadAll(os.Stdin)
		text = strings.TrimSpace(string(raw))
	}
	if text == "" {
		log.Fatal("请提供要录入的文本，或通过标准输入管道传入")
	}

	_, _, _, _, srv := loadApp(*cfgPath)
	note, err := srv.AddInboxAndNotify(context.Background(), text, *source, nil)
	if err != nil {
		log.Fatalf("录入失败: %v", err)
	}
	fmt.Printf("✓ 已存入 Inbox: %s\n  路径: %s\n", note.Title, note.RelPath)
}

func runSearch(args []string) {
	fs := flag.NewFlagSet("search", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	cat := fs.String("cat", "", "按分类筛选")
	tag := fs.String("tag", "", "按标签筛选")
	limit := fs.Int("n", 15, "最多返回条数")
	_ = fs.Parse(args)

	query := strings.TrimSpace(strings.Join(fs.Args(), " "))
	_, vault, _, _, _ := loadApp(*cfgPath)
	notes, err := vault.ListNotes()
	if err != nil {
		log.Fatalf("读取知识库失败: %v", err)
	}
	hits := search.Search(notes, query, *cat, *tag, *limit)
	if len(hits) == 0 {
		fmt.Println("未找到匹配笔记。")
		return
	}
	for i, h := range hits {
		fmt.Printf("[%d] %s  (%s | %s)\n    路径: %s\n    摘要: %s\n\n",
			i+1, h.Note.Title, h.Note.Category, h.Note.Status, h.Note.RelPath, h.Snippet)
	}
}

func runOrganize(args []string) {
	fs := flag.NewFlagSet("organize", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	_ = fs.Parse(args)

	cfg, vault, org, fsCli, _ := loadApp(*cfgPath)
	if !org.Enabled() {
		log.Fatal("AI 未启用，请先在图形界面「设置」中配置 AI 接口")
	}
	ctx := context.Background()
	count, errs := org.OrganizeInbox(ctx, vault, func(n *obsidian.Note) {
		fmt.Printf("✨ 已归档: %s -> %s (标签: %s)\n", n.Title, n.RelPath, strings.Join(n.Tags, ", "))
		if fsCli.BitableEnabled() && cfg.Feishu.AutoSync {
			if recID, err := fsCli.SyncNoteToBitable(ctx, n); err == nil && recID != "" {
				_ = vault.UpdateFeishuRecordID(n, recID)
			}
		}
	})
	fmt.Printf("\n整理完成：成功 %d 条，失败 %d 条。\n", count, len(errs))
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "  错误: %v\n", e)
	}
}

func runSyncFeishu(args []string) {
	fs := flag.NewFlagSet("sync-feishu", flag.ExitOnError)
	cfgPath := fs.String("c", defaultConfigPath(), "配置文件路径")
	_ = fs.Parse(args)

	_, vault, _, fsCli, _ := loadApp(*cfgPath)
	if !fsCli.BitableEnabled() && !fsCli.WebhookEnabled() {
		log.Fatal("飞书未配置，请先在图形界面「设置」中填写飞书参数")
	}
	synced := syncAllToFeishu(context.Background(), vault, fsCli)
	fmt.Printf("☁️ 飞书同步完成：共处理 %d 条笔记。\n", synced)
}

func syncAllToFeishu(ctx context.Context, vault *obsidian.Vault, fsCli *feishu.Client) int {
	notes, err := vault.ListNotes()
	if err != nil {
		log.Printf("读取知识库失败: %v", err)
		return 0
	}
	synced := 0
	for _, n := range notes {
		if fsCli.BitableEnabled() {
			recID, err := fsCli.SyncNoteToBitable(ctx, n)
			if err != nil {
				log.Printf("同步 %s 失败: %v", n.ID, err)
				continue
			}
			if recID != "" && recID != n.FeishuRecordID {
				_ = vault.UpdateFeishuRecordID(n, recID)
			}
			synced++
		} else if fsCli.WebhookEnabled() {
			if err := fsCli.PushNoteToWebhook(ctx, n); err != nil {
				log.Printf("推送 %s 失败: %v", n.ID, err)
				continue
			}
			synced++
		}
	}
	return synced
}

func openBrowser(rawURL string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL).Start()
	case "linux":
		// Prefer standalone app-window mode if Chromium/Chrome/Edge is available, fallback to xdg-open.
		for _, browser := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
			if _, err := exec.LookPath(browser); err == nil {
				_ = exec.Command(browser, "--app="+rawURL).Start()
				return
			}
		}
		_ = exec.Command("xdg-open", rawURL).Start()
	}
}
