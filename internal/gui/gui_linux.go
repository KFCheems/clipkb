//go:build linux && cgo

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

extern void goOnAction(int actionID);
extern void goRunIdle(int taskID);

typedef struct {
	GtkWidget *window;
	GtkWidget *status_label;
	GtkWidget *quick_text;
	GtkWidget *quick_source;
	GtkWidget *search_entry;
	GtkWidget *results_view;

	// Settings widgets
	GtkWidget *vault_entry;
	GtkWidget *inbox_entry;
	GtkWidget *moc_check;

	GtkWidget *cap_check;
	GtkWidget *cap_mode;
	GtkWidget *cap_timeout;

	GtkWidget *ai_check;
	GtkWidget *ai_url;
	GtkWidget *ai_key;
	GtkWidget *ai_model;
	GtkWidget *ai_auto;
	GtkWidget *ai_interval;

	GtkWidget *fs_domain;
	GtkWidget *fs_longconn;
	GtkWidget *fs_appid;
	GtkWidget *fs_appsec;
	GtkWidget *fs_wiki_check;
	GtkWidget *fs_wiki_space;
	GtkWidget *fs_bitable_app;
	GtkWidget *fs_bitable_tbl;
	GtkWidget *fs_webhook;
	GtkWidget *fs_autosync;

	GtkWidget *dav_check;
	GtkWidget *dav_url;
	GtkWidget *dav_user;
	GtkWidget *dav_pass;
	GtkWidget *dav_autosync;
} ClipKBUI;

extern ClipKBUI ui;

static void on_btn_clicked(GtkWidget *w, gpointer data) {
	goOnAction((int)(intptr_t)data);
}

static void on_entry_activate(GtkEntry *e, gpointer data) {
	goOnAction((int)(intptr_t)data);
}

static gboolean idle_cb(gpointer data) {
	goRunIdle((int)(intptr_t)data);
	return G_SOURCE_REMOVE;
}

static void schedule_idle(int taskID) {
	g_idle_add(idle_cb, (gpointer)(intptr_t)taskID);
}

static GtkWidget* add_form_row(GtkWidget *grid, int row, const char *label_text, GtkWidget *widget) {
	GtkWidget *lbl = gtk_label_new(label_text);
	gtk_widget_set_halign(lbl, GTK_ALIGN_END);
	gtk_grid_attach(GTK_GRID(grid), lbl, 0, row, 1, 1);
	gtk_widget_set_hexpand(widget, TRUE);
	gtk_grid_attach(GTK_GRID(grid), widget, 1, row, 1, 1);
	return widget;
}

static void init_clipkb_ui() {
	gtk_init(NULL, NULL);

	ui.window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(ui.window), "ClipKB · 个人知识库 (Obsidian + AI + 飞书)");
	gtk_window_set_default_size(GTK_WINDOW(ui.window), 880, 660);
	g_signal_connect(ui.window, "destroy", G_CALLBACK(gtk_main_quit), NULL);

	GtkWidget *root = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
	gtk_container_set_border_width(GTK_CONTAINER(root), 10);
	gtk_container_add(GTK_CONTAINER(ui.window), root);

	// Top toolbar + status
	GtkWidget *topBar = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 8);
	ui.status_label = gtk_label_new("正在加载状态...");
	gtk_widget_set_halign(ui.status_label, GTK_ALIGN_START);
	gtk_box_pack_start(GTK_BOX(topBar), ui.status_label, TRUE, TRUE, 0);

	GtkWidget *btnOrg = gtk_button_new_with_label("✨ AI 整理 Inbox");
	g_signal_connect(btnOrg, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)3);
	gtk_box_pack_end(GTK_BOX(topBar), btnOrg, FALSE, FALSE, 0);

	GtkWidget *btnSync = gtk_button_new_with_label("☁️ 同步云端");
	g_signal_connect(btnSync, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)4);
	gtk_box_pack_end(GTK_BOX(topBar), btnSync, FALSE, FALSE, 0);

	GtkWidget *btnRef = gtk_button_new_with_label("🔄 刷新");
	g_signal_connect(btnRef, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)5);
	gtk_box_pack_end(GTK_BOX(topBar), btnRef, FALSE, FALSE, 0);
	gtk_box_pack_start(GTK_BOX(root), topBar, FALSE, FALSE, 0);

	// Notebook (Tabs)
	GtkWidget *notebook = gtk_notebook_new();
	gtk_box_pack_start(GTK_BOX(root), notebook, TRUE, TRUE, 0);

	// === Tab 1: Knowledge Base & Search ===
	GtkWidget *tabHome = gtk_box_new(GTK_ORIENTATION_VERTICAL, 8);
	gtk_container_set_border_width(GTK_CONTAINER(tabHome), 8);

	GtkWidget *quickFrame = gtk_frame_new("📥 快速录入 Inbox（默认独立 Markdown 存入 00-Inbox）");
	GtkWidget *quickBox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 6);
	gtk_container_set_border_width(GTK_CONTAINER(quickBox), 8);
	gtk_container_add(GTK_CONTAINER(quickFrame), quickBox);

	GtkWidget *quickScroll = gtk_scrolled_window_new(NULL, NULL);
	gtk_widget_set_size_request(quickScroll, -1, 78);
	gtk_scrolled_window_set_shadow_type(GTK_SCROLLED_WINDOW(quickScroll), GTK_SHADOW_IN);
	ui.quick_text = gtk_text_view_new();
	gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(ui.quick_text), GTK_WRAP_WORD_CHAR);
	gtk_container_add(GTK_CONTAINER(quickScroll), ui.quick_text);
	gtk_box_pack_start(GTK_BOX(quickBox), quickScroll, FALSE, FALSE, 0);

	GtkWidget *quickRow = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.quick_source = gtk_entry_new();
	gtk_entry_set_placeholder_text(GTK_ENTRY(ui.quick_source), "来源备注（可选，如：网页/读书笔记）");
	gtk_box_pack_start(GTK_BOX(quickRow), ui.quick_source, TRUE, TRUE, 0);
	GtkWidget *btnAdd = gtk_button_new_with_label("＋ 加入知识库");
	g_signal_connect(btnAdd, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)1);
	gtk_box_pack_end(GTK_BOX(quickRow), btnAdd, FALSE, FALSE, 0);
	gtk_box_pack_start(GTK_BOX(quickBox), quickRow, FALSE, FALSE, 0);
	gtk_box_pack_start(GTK_BOX(tabHome), quickFrame, FALSE, FALSE, 0);

	// Search bar
	GtkWidget *searchRow = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.search_entry = gtk_entry_new();
	gtk_entry_set_placeholder_text(GTK_ENTRY(ui.search_entry), "输入关键词回车检索（支持中英文、标签、分类）...");
	g_signal_connect(ui.search_entry, "activate", G_CALLBACK(on_entry_activate), (gpointer)2);
	gtk_box_pack_start(GTK_BOX(searchRow), ui.search_entry, TRUE, TRUE, 0);

	GtkWidget *btnSearch = gtk_button_new_with_label("🔍 检索");
	g_signal_connect(btnSearch, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)2);
	gtk_box_pack_start(GTK_BOX(searchRow), btnSearch, FALSE, FALSE, 0);

	GtkWidget *btnInboxOnly = gtk_button_new_with_label("只看 Inbox");
	g_signal_connect(btnInboxOnly, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)6);
	gtk_box_pack_start(GTK_BOX(searchRow), btnInboxOnly, FALSE, FALSE, 0);

	GtkWidget *btnAll = gtk_button_new_with_label("全部笔记");
	g_signal_connect(btnAll, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)7);
	gtk_box_pack_start(GTK_BOX(searchRow), btnAll, FALSE, FALSE, 0);
	gtk_box_pack_start(GTK_BOX(tabHome), searchRow, FALSE, FALSE, 0);

	// Results area
	GtkWidget *resScroll = gtk_scrolled_window_new(NULL, NULL);
	gtk_scrolled_window_set_shadow_type(GTK_SCROLLED_WINDOW(resScroll), GTK_SHADOW_IN);
	ui.results_view = gtk_text_view_new();
	gtk_text_view_set_editable(GTK_TEXT_VIEW(ui.results_view), FALSE);
	gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(ui.results_view), GTK_WRAP_WORD_CHAR);
	gtk_text_view_set_left_margin(GTK_TEXT_VIEW(ui.results_view), 8);
	gtk_text_view_set_right_margin(GTK_TEXT_VIEW(ui.results_view), 8);
	gtk_text_view_set_top_margin(GTK_TEXT_VIEW(ui.results_view), 8);
	gtk_container_add(GTK_CONTAINER(resScroll), ui.results_view);
	gtk_box_pack_start(GTK_BOX(tabHome), resScroll, TRUE, TRUE, 0);

	gtk_notebook_append_page(GTK_NOTEBOOK(notebook), tabHome, gtk_label_new("📚 知识库与检索"));

	// === Tab 2: Native Settings ===
	GtkWidget *setScroll = gtk_scrolled_window_new(NULL, NULL);
	GtkWidget *setBox = gtk_box_new(GTK_ORIENTATION_VERTICAL, 10);
	gtk_container_set_border_width(GTK_CONTAINER(setBox), 10);
	gtk_container_add(GTK_CONTAINER(setScroll), setBox);

	// Obsidian Group
	GtkWidget *obsFrame = gtk_frame_new("🗂️ Obsidian 本地仓库");
	GtkWidget *obsGrid = gtk_grid_new();
	gtk_grid_set_row_spacing(GTK_GRID(obsGrid), 6);
	gtk_grid_set_column_spacing(GTK_GRID(obsGrid), 8);
	gtk_container_set_border_width(GTK_CONTAINER(obsGrid), 8);
	gtk_container_add(GTK_CONTAINER(obsFrame), obsGrid);

	GtkWidget *vaultRow = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.vault_entry = gtk_entry_new();
	gtk_box_pack_start(GTK_BOX(vaultRow), ui.vault_entry, TRUE, TRUE, 0);
	GtkWidget *btnPick = gtk_button_new_with_label("📁 浏览选择");
	g_signal_connect(btnPick, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)10);
	gtk_box_pack_end(GTK_BOX(vaultRow), btnPick, FALSE, FALSE, 0);
	add_form_row(obsGrid, 0, "仓库目录:", vaultRow);

	ui.inbox_entry = add_form_row(obsGrid, 1, "Inbox 目录:", gtk_entry_new());
	ui.moc_check = gtk_check_button_new_with_label("归档后自动更新各分类 _Index.md (MOC)");
	gtk_grid_attach(GTK_GRID(obsGrid), ui.moc_check, 1, 2, 1, 1);
	gtk_box_pack_start(GTK_BOX(setBox), obsFrame, FALSE, FALSE, 0);

	// Capture Group
	GtkWidget *capFrame = gtk_frame_new("🖱️ 鼠标划词监听");
	GtkWidget *capGrid = gtk_grid_new();
	gtk_grid_set_row_spacing(GTK_GRID(capGrid), 6);
	gtk_grid_set_column_spacing(GTK_GRID(capGrid), 8);
	gtk_container_set_border_width(GTK_CONTAINER(capGrid), 8);
	gtk_container_add(GTK_CONTAINER(capFrame), capGrid);

	ui.cap_check = gtk_check_button_new_with_label("启用划词监听（选中文本自动弹出“加入个人知识库”）");
	gtk_grid_attach(GTK_GRID(capGrid), ui.cap_check, 1, 0, 1, 1);
	ui.cap_mode = gtk_combo_box_text_new();
	gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ui.cap_mode), "both", "弹窗 + 快捷键（推荐）");
	gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ui.cap_mode), "popup", "仅划词弹窗");
	gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ui.cap_mode), "hotkey", "仅快捷键");
	add_form_row(capGrid, 1, "触发模式:", ui.cap_mode);
	ui.cap_timeout = add_form_row(capGrid, 2, "弹窗停留(秒):", gtk_entry_new());
	gtk_box_pack_start(GTK_BOX(setBox), capFrame, FALSE, FALSE, 0);

	// AI Group
	GtkWidget *aiFrame = gtk_frame_new("✨ AI 自动分类整理（OpenAI 兼容接口）");
	GtkWidget *aiGrid = gtk_grid_new();
	gtk_grid_set_row_spacing(GTK_GRID(aiGrid), 6);
	gtk_grid_set_column_spacing(GTK_GRID(aiGrid), 8);
	gtk_container_set_border_width(GTK_CONTAINER(aiGrid), 8);
	gtk_container_add(GTK_CONTAINER(aiFrame), aiGrid);

	GtkWidget *aiTop = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.ai_check = gtk_check_button_new_with_label("启用 AI 自动整理");
	gtk_box_pack_start(GTK_BOX(aiTop), ui.ai_check, FALSE, FALSE, 0);
	GtkWidget *bOllama = gtk_button_new_with_label("预设: Ollama");
	g_signal_connect(bOllama, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)20);
	gtk_box_pack_start(GTK_BOX(aiTop), bOllama, FALSE, FALSE, 0);
	GtkWidget *bLlama = gtk_button_new_with_label("预设: llama.cpp");
	g_signal_connect(bLlama, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)21);
	gtk_box_pack_start(GTK_BOX(aiTop), bLlama, FALSE, FALSE, 0);
	GtkWidget *bDS = gtk_button_new_with_label("预设: DeepSeek");
	g_signal_connect(bDS, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)22);
	gtk_box_pack_start(GTK_BOX(aiTop), bDS, FALSE, FALSE, 0);
	GtkWidget *bTestAI = gtk_button_new_with_label("🧪 测试 AI");
	g_signal_connect(bTestAI, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)12);
	gtk_box_pack_end(GTK_BOX(aiTop), bTestAI, FALSE, FALSE, 0);
	gtk_grid_attach(GTK_GRID(aiGrid), aiTop, 0, 0, 2, 1);

	ui.ai_url = add_form_row(aiGrid, 1, "Base URL:", gtk_entry_new());
	ui.ai_key = add_form_row(aiGrid, 2, "API Key:", gtk_entry_new());
	gtk_entry_set_visibility(GTK_ENTRY(ui.ai_key), FALSE);
	ui.ai_model = add_form_row(aiGrid, 3, "模型名称:", gtk_entry_new());
	ui.ai_auto = gtk_check_button_new_with_label("开启后台定时自动整理 Inbox");
	gtk_grid_attach(GTK_GRID(aiGrid), ui.ai_auto, 1, 4, 1, 1);
	ui.ai_interval = add_form_row(aiGrid, 5, "定时间隔(分钟):", gtk_entry_new());
	gtk_box_pack_start(GTK_BOX(setBox), aiFrame, FALSE, FALSE, 0);

	// Feishu Group
	GtkWidget *fsFrame = gtk_frame_new("☁️ 飞书接入（长连接免公网 / 多维表格 / 群机器人）");
	GtkWidget *fsGrid = gtk_grid_new();
	gtk_grid_set_row_spacing(GTK_GRID(fsGrid), 6);
	gtk_grid_set_column_spacing(GTK_GRID(fsGrid), 8);
	gtk_container_set_border_width(GTK_CONTAINER(fsGrid), 8);
	gtk_container_add(GTK_CONTAINER(fsFrame), fsGrid);

	GtkWidget *fsTop = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.fs_longconn = gtk_check_button_new_with_label("启用飞书官方长连接（WebSocket，免公网域名）");
	gtk_box_pack_start(GTK_BOX(fsTop), ui.fs_longconn, TRUE, TRUE, 0);
	GtkWidget *bTestFS = gtk_button_new_with_label("🧪 测试飞书");
	g_signal_connect(bTestFS, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)13);
	gtk_box_pack_end(GTK_BOX(fsTop), bTestFS, FALSE, FALSE, 0);
	GtkWidget *bCLI = gtk_button_new_with_label("🚀 一键飞书授权");
	g_signal_connect(bCLI, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)15);
	gtk_box_pack_end(GTK_BOX(fsTop), bCLI, FALSE, FALSE, 0);
	gtk_grid_attach(GTK_GRID(fsGrid), fsTop, 0, 0, 2, 1);

	ui.fs_domain = gtk_combo_box_text_new();
	gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ui.fs_domain), "https://open.feishu.cn", "飞书中国版 (open.feishu.cn)");
	gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(ui.fs_domain), "https://open.larksuite.com", "Lark 国际版 (open.larksuite.com)");
	add_form_row(fsGrid, 1, "服务区域:", ui.fs_domain);
	ui.fs_appid = add_form_row(fsGrid, 2, "App ID:", gtk_entry_new());
	ui.fs_appsec = add_form_row(fsGrid, 3, "App Secret:", gtk_entry_new());
	gtk_entry_set_visibility(GTK_ENTRY(ui.fs_appsec), FALSE);
	ui.fs_wiki_check = gtk_check_button_new_with_label("启用飞书知识库 Wiki 自动建分类目录并写入云文档（推荐）");
	gtk_grid_attach(GTK_GRID(fsGrid), ui.fs_wiki_check, 1, 4, 1, 1);
	ui.fs_wiki_space = add_form_row(fsGrid, 5, "知识空间 ID(可留空):", gtk_entry_new());
	gtk_entry_set_placeholder_text(GTK_ENTRY(ui.fs_wiki_space), "留空则自动识别机器人所在第一个飞书知识空间");
	ui.fs_bitable_app = add_form_row(fsGrid, 6, "多维表格 App Token:", gtk_entry_new());
	ui.fs_bitable_tbl = add_form_row(fsGrid, 7, "多维表格 Table ID:", gtk_entry_new());
	ui.fs_webhook = add_form_row(fsGrid, 8, "群机器人 Webhook:", gtk_entry_new());
	ui.fs_autosync = gtk_check_button_new_with_label("AI 归档后自动同步到飞书（忽略 Inbox）");
	gtk_grid_attach(GTK_GRID(fsGrid), ui.fs_autosync, 1, 9, 1, 1);
	gtk_box_pack_start(GTK_BOX(setBox), fsFrame, FALSE, FALSE, 0);


	// WebDAV Cloud Sync Group
	GtkWidget *davFrame = gtk_frame_new("🌐 WebDAV 云同步（坚果云 / Alist / Nextcloud / NAS，自动忽略 Inbox）");
	GtkWidget *davGrid = gtk_grid_new();
	gtk_grid_set_row_spacing(GTK_GRID(davGrid), 6);
	gtk_grid_set_column_spacing(GTK_GRID(davGrid), 8);
	gtk_container_set_border_width(GTK_CONTAINER(davGrid), 8);
	gtk_container_add(GTK_CONTAINER(davFrame), davGrid);

	GtkWidget *davTop = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 6);
	ui.dav_check = gtk_check_button_new_with_label("启用 WebDAV 云同步（仅上传正式分类目录，不上传 Inbox）");
	gtk_box_pack_start(GTK_BOX(davTop), ui.dav_check, TRUE, TRUE, 0);
	GtkWidget *bTestDAV = gtk_button_new_with_label("🧪 测试 WebDAV");
	g_signal_connect(bTestDAV, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)14);
	gtk_box_pack_end(GTK_BOX(davTop), bTestDAV, FALSE, FALSE, 0);
	gtk_grid_attach(GTK_GRID(davGrid), davTop, 0, 0, 2, 1);

	ui.dav_url = add_form_row(davGrid, 1, "WebDAV 地址:", gtk_entry_new());
	gtk_entry_set_placeholder_text(GTK_ENTRY(ui.dav_url), "如 https://dav.jianguoyun.com/dav/ObsidianKB");
	ui.dav_user = add_form_row(davGrid, 2, "用户名 / 邮箱:", gtk_entry_new());
	ui.dav_pass = add_form_row(davGrid, 3, "应用密码:", gtk_entry_new());
	gtk_entry_set_visibility(GTK_ENTRY(ui.dav_pass), FALSE);
	ui.dav_autosync = gtk_check_button_new_with_label("AI 整理归档后自动上传到 WebDAV");
	gtk_grid_attach(GTK_GRID(davGrid), ui.dav_autosync, 1, 4, 1, 1);
	gtk_box_pack_start(GTK_BOX(setBox), davFrame, FALSE, FALSE, 0);

	// Save button
	GtkWidget *btnSave = gtk_button_new_with_label("💾 保存配置并立即生效（实时热重载，无需重启）");
	g_signal_connect(btnSave, "clicked", G_CALLBACK(on_btn_clicked), (gpointer)11);
	gtk_box_pack_start(GTK_BOX(setBox), btnSave, FALSE, FALSE, 4);

	gtk_notebook_append_page(GTK_NOTEBOOK(notebook), setScroll, gtk_label_new("⚙️ 可视化设置"));

	gtk_widget_show_all(ui.window);
}

static void set_label_text(GtkWidget *w, const char *s) { gtk_label_set_text(GTK_LABEL(w), s); }
static void set_entry_text(GtkWidget *w, const char *s) { gtk_entry_set_text(GTK_ENTRY(w), s); }
static const char* get_entry_text(GtkWidget *w) { return gtk_entry_get_text(GTK_ENTRY(w)); }
static void set_check(GtkWidget *w, int v) { gtk_toggle_button_set_active(GTK_TOGGLE_BUTTON(w), v != 0); }
static int get_check(GtkWidget *w) { return gtk_toggle_button_get_active(GTK_TOGGLE_BUTTON(w)) ? 1 : 0; }
static void set_combo_id(GtkWidget *w, const char *id) { gtk_combo_box_set_active_id(GTK_COMBO_BOX(w), id); }
static const char* get_combo_id(GtkWidget *w) { return gtk_combo_box_get_active_id(GTK_COMBO_BOX(w)); }

static void set_textview_text(GtkWidget *w, const char *s) {
	GtkTextBuffer *buf = gtk_text_view_get_buffer(GTK_TEXT_VIEW(w));
	gtk_text_buffer_set_text(buf, s, -1);
}

static char* get_textview_text(GtkWidget *w) {
	GtkTextBuffer *buf = gtk_text_view_get_buffer(GTK_TEXT_VIEW(w));
	GtkTextIter start, end;
	gtk_text_buffer_get_bounds(buf, &start, &end);
	return gtk_text_buffer_get_text(buf, &start, &end, FALSE);
}

static void show_msg_dialog(const char *title, const char *msg, int is_err) {
	GtkWidget *dlg = gtk_message_dialog_new(
		GTK_WINDOW(ui.window),
		GTK_DIALOG_MODAL,
		is_err ? GTK_MESSAGE_ERROR : GTK_MESSAGE_INFO,
		GTK_BUTTONS_OK,
		"%s", title
	);
	gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(dlg), "%s", msg);
	gtk_dialog_run(GTK_DIALOG(dlg));
	gtk_widget_destroy(dlg);
}

static char* pick_folder_gtk(const char *initial) {
	GtkWidget *dlg = gtk_file_chooser_dialog_new(
		"选择 Obsidian 知识库目录",
		GTK_WINDOW(ui.window),
		GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER,
		"取消", GTK_RESPONSE_CANCEL,
		"选择此目录", GTK_RESPONSE_ACCEPT,
		NULL
	);
	if (initial && initial[0] != '\0') {
		gtk_file_chooser_set_current_folder(GTK_FILE_CHOOSER(dlg), initial);
	}
	char *res = NULL;
	if (gtk_dialog_run(GTK_DIALOG(dlg)) == GTK_RESPONSE_ACCEPT) {
		res = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(dlg));
	}
	gtk_widget_destroy(dlg);
	return res;
}

static void present_main_window() {
	if (ui.window) {
		gtk_window_present(GTK_WINDOW(ui.window));
	}
}
*/
import "C"

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"clipkb/internal/config"
)

var (
	gtkCtrl *AppController
	idleMu  sync.Mutex
	idleSeq int
	idleMap = make(map[int]func())
)

func runOnGTK(fn func()) {
	idleMu.Lock()
	idleSeq++
	id := idleSeq
	idleMap[id] = fn
	idleMu.Unlock()
	C.schedule_idle(C.int(id))
}

//export goRunIdle
func goRunIdle(taskID C.int) {
	idleMu.Lock()
	fn := idleMap[int(taskID)]
	delete(idleMap, int(taskID))
	idleMu.Unlock()
	if fn != nil {
		fn()
	}
}

// RunMainWindow launches the native GTK3 desktop window on Linux (blocks until closed or ctx cancelled).
func RunMainWindow(ctx context.Context, ctrl *AppController) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	gtkCtrl = ctrl
	C.init_clipkb_ui()
	registerLinuxPillHooks()
	setupLinuxIconAndTray(C.ui.window)
	loadSettingsIntoGTK()
	refreshHomeGTK("", "")

	go func() {
		<-ctx.Done()
		runOnGTK(func() {
			C.gtk_main_quit()
		})
	}()

	C.gtk_main()
	if ctrl.OnQuit != nil {
		ctrl.OnQuit()
	}
}

// ShowMainWindow brings the native GTK3 window to the front.
func ShowMainWindow() {
	runOnGTK(func() {
		C.present_main_window()
	})
}

func setEntry(w *C.GtkWidget, s string) {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	C.set_entry_text(w, cs)
}

func getEntry(w *C.GtkWidget) string {
	return strings.TrimSpace(C.GoString(C.get_entry_text(w)))
}

func setLabel(w *C.GtkWidget, s string) {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	C.set_label_text(w, cs)
}

func setTextView(w *C.GtkWidget, s string) {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	C.set_textview_text(w, cs)
}

func showDialog(title, msg string, isErr bool) {
	ct := C.CString(title)
	cm := C.CString(msg)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(cm))
	v := C.int(0)
	if isErr {
		v = 1
	}
	C.show_msg_dialog(ct, cm, v)
}

func refreshHomeGTK(query, tag string) {
	if gtkCtrl == nil {
		return
	}
	setLabel(C.ui.status_label, gtkCtrl.StatsText())
	hits, err := gtkCtrl.Search(query, "", tag)
	if err != nil {
		setTextView(C.ui.results_view, "读取知识库失败: "+err.Error())
		return
	}
	setTextView(C.ui.results_view, strings.ReplaceAll(FormatHits(hits), "\r\n", "\n"))
}

func loadSettingsIntoGTK() {
	c := gtkCtrl.GetConfig()
	setEntry(C.ui.vault_entry, c.Obsidian.VaultPath)
	setEntry(C.ui.inbox_entry, c.Obsidian.InboxFolder)
	if c.Obsidian.UpdateMOC {
		C.set_check(C.ui.moc_check, 1)
	} else {
		C.set_check(C.ui.moc_check, 0)
	}

	if c.Capture.Enabled {
		C.set_check(C.ui.cap_check, 1)
	} else {
		C.set_check(C.ui.cap_check, 0)
	}
	cmode := C.CString(c.Capture.Mode)
	C.set_combo_id(C.ui.cap_mode, cmode)
	C.free(unsafe.Pointer(cmode))
	setEntry(C.ui.cap_timeout, strconv.Itoa(c.Capture.PopupTimeoutSec))

	if c.AI.Enabled {
		C.set_check(C.ui.ai_check, 1)
	} else {
		C.set_check(C.ui.ai_check, 0)
	}
	setEntry(C.ui.ai_url, c.AI.BaseURL)
	setEntry(C.ui.ai_key, c.AI.APIKey)
	setEntry(C.ui.ai_model, c.AI.Model)
	if c.AI.AutoOrganize {
		C.set_check(C.ui.ai_auto, 1)
	} else {
		C.set_check(C.ui.ai_auto, 0)
	}
	setEntry(C.ui.ai_interval, strconv.Itoa(c.AI.OrganizeIntervalMins))

	cdom := C.CString(c.Feishu.Domain)
	C.set_combo_id(C.ui.fs_domain, cdom)
	C.free(unsafe.Pointer(cdom))
	if c.Feishu.LongConnection {
		C.set_check(C.ui.fs_longconn, 1)
	} else {
		C.set_check(C.ui.fs_longconn, 0)
	}
	setEntry(C.ui.fs_appid, c.Feishu.AppID)
	setEntry(C.ui.fs_appsec, c.Feishu.AppSecret)
	if c.Feishu.WikiEnabled {
		C.set_check(C.ui.fs_wiki_check, 1)
	} else {
		C.set_check(C.ui.fs_wiki_check, 0)
	}
	setEntry(C.ui.fs_wiki_space, c.Feishu.WikiSpaceID)
	setEntry(C.ui.fs_bitable_app, c.Feishu.BitableAppToken)
	setEntry(C.ui.fs_bitable_tbl, c.Feishu.BitableTableID)
	setEntry(C.ui.fs_webhook, c.Feishu.WebhookURL)
	if c.Feishu.AutoSync {
		C.set_check(C.ui.fs_autosync, 1)
	} else {
		C.set_check(C.ui.fs_autosync, 0)
	}
	if c.WebDAV.Enabled {
		C.set_check(C.ui.dav_check, 1)
	} else {
		C.set_check(C.ui.dav_check, 0)
	}
	setEntry(C.ui.dav_url, c.WebDAV.URL)
	setEntry(C.ui.dav_user, c.WebDAV.Username)
	setEntry(C.ui.dav_pass, c.WebDAV.Password)
	if c.WebDAV.AutoSync {
		C.set_check(C.ui.dav_autosync, 1)
	} else {
		C.set_check(C.ui.dav_autosync, 0)
	}
}

func collectGTKConfig() *config.Config {
	base := gtkCtrl.GetConfig()
	timeoutSec, _ := strconv.Atoi(getEntry(C.ui.cap_timeout))
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	aiMins, _ := strconv.Atoi(getEntry(C.ui.ai_interval))
	if aiMins <= 0 {
		aiMins = 10
	}

	mode := "both"
	if cm := C.get_combo_id(C.ui.cap_mode); cm != nil {
		mode = C.GoString(cm)
	}
	dom := "https://open.feishu.cn"
	if cd := C.get_combo_id(C.ui.fs_domain); cd != nil {
		dom = C.GoString(cd)
	}

	base.Obsidian.VaultPath = getEntry(C.ui.vault_entry)
	base.Obsidian.InboxFolder = getEntry(C.ui.inbox_entry)
	base.Obsidian.UpdateMOC = C.get_check(C.ui.moc_check) != 0

	base.Capture.Enabled = C.get_check(C.ui.cap_check) != 0
	base.Capture.Mode = mode
	base.Capture.PopupTimeoutSec = timeoutSec

	base.AI.Enabled = C.get_check(C.ui.ai_check) != 0
	base.AI.BaseURL = getEntry(C.ui.ai_url)
	base.AI.APIKey = getEntry(C.ui.ai_key)
	base.AI.Model = getEntry(C.ui.ai_model)
	base.AI.AutoOrganize = C.get_check(C.ui.ai_auto) != 0
	base.AI.OrganizeIntervalMins = aiMins

	base.Feishu.Domain = dom
	base.Feishu.LongConnection = C.get_check(C.ui.fs_longconn) != 0
	base.Feishu.AppID = getEntry(C.ui.fs_appid)
	base.Feishu.AppSecret = getEntry(C.ui.fs_appsec)
	base.Feishu.WikiEnabled = C.get_check(C.ui.fs_wiki_check) != 0
	base.Feishu.WikiSpaceID = getEntry(C.ui.fs_wiki_space)
	base.Feishu.BitableAppToken = getEntry(C.ui.fs_bitable_app)
	base.Feishu.BitableTableID = getEntry(C.ui.fs_bitable_tbl)
	base.Feishu.WebhookURL = getEntry(C.ui.fs_webhook)
	base.Feishu.AutoSync = C.get_check(C.ui.fs_autosync) != 0
	base.WebDAV.Enabled = C.get_check(C.ui.dav_check) != 0
	base.WebDAV.URL = getEntry(C.ui.dav_url)
	base.WebDAV.Username = getEntry(C.ui.dav_user)
	base.WebDAV.Password = getEntry(C.ui.dav_pass)
	base.WebDAV.AutoSync = C.get_check(C.ui.dav_autosync) != 0
	return base
}

//export goOnAction
func goOnAction(actionID C.int) {
	switch int(actionID) {
	case 1: // Add Inbox
		raw := C.get_textview_text(C.ui.quick_text)
		text := strings.TrimSpace(C.GoString(raw))
		C.g_free(C.gpointer(raw))
		if text == "" {
			showDialog("提示", "录入内容不能为空", true)
			return
		}
		src := getEntry(C.ui.quick_source)
		if _, err := gtkCtrl.AddInbox(text, src); err != nil {
			showDialog("录入失败", err.Error(), true)
			return
		}
		setTextView(C.ui.quick_text, "")
		refreshHomeGTK(getEntry(C.ui.search_entry), "")

	case 2: // Search
		refreshHomeGTK(getEntry(C.ui.search_entry), "")

	case 3: // AI Organize
		setLabel(C.ui.status_label, "✨ 正在调用 AI 整理 Inbox，请稍候...")
		go func() {
			count, errs := gtkCtrl.OrganizeInbox()
			runOnGTK(func() {
				refreshHomeGTK(getEntry(C.ui.search_entry), "")
				if len(errs) > 0 && count == 0 {
					showDialog("AI 整理失败", errs[0].Error(), true)
				} else {
					showDialog("AI 整理完成", fmt.Sprintf("成功归档 %d 条笔记（失败 %d 条）", count, len(errs)), false)
				}
			})
		}()

	case 4: // Sync Feishu
		setLabel(C.ui.status_label, "☁️ 正在同步到飞书...")
		go func() {
			synced, err := gtkCtrl.SyncFeishu()
			runOnGTK(func() {
				refreshHomeGTK(getEntry(C.ui.search_entry), "")
				if err != nil {
					showDialog("飞书同步失败", err.Error(), true)
				} else {
					showDialog("飞书同步完成", fmt.Sprintf("共同步 %d 条笔记到飞书", synced), false)
				}
			})
		}()

	case 5: // Refresh
		refreshHomeGTK(getEntry(C.ui.search_entry), "")

	case 6: // Only Inbox
		refreshHomeGTK(getEntry(C.ui.search_entry), "inbox")

	case 7: // All notes
		setEntry(C.ui.search_entry, "")
		refreshHomeGTK("", "")

	case 10: // Native GTK Folder Picker
		cur := C.CString(getEntry(C.ui.vault_entry))
		picked := C.pick_folder_gtk(cur)
		C.free(unsafe.Pointer(cur))
		if picked != nil {
			setEntry(C.ui.vault_entry, C.GoString(picked))
			C.g_free(C.gpointer(picked))
		}

	case 11: // Save Config + Hot Reload
		cfg := collectGTKConfig()
		if err := gtkCtrl.SaveConfig(cfg); err != nil {
			showDialog("保存配置失败", err.Error(), true)
			return
		}
		refreshHomeGTK("", "")
		showDialog("保存成功", "配置已保存并实时生效，无需重启软件！", false)

	case 12: // Test AI
		cfg := collectGTKConfig()
		setLabel(C.ui.status_label, "🧪 正在测试 AI 接口连通性...")
		go func() {
			msg, err := gtkCtrl.TestAI(cfg.AI)
			runOnGTK(func() {
				setLabel(C.ui.status_label, gtkCtrl.StatsText())
				if err != nil {
					showDialog("AI 连接失败", err.Error(), true)
				} else {
					showDialog("AI 测试通过", msg, false)
				}
			})
		}()

	case 13: // Test Feishu
		cfg := collectGTKConfig()
		setLabel(C.ui.status_label, "🧪 正在验证飞书应用凭据...")
		go func() {
			msg, err := gtkCtrl.TestFeishu(cfg.Feishu)
			runOnGTK(func() {
				setLabel(C.ui.status_label, gtkCtrl.StatsText())
				if err != nil {
					showDialog("飞书验证失败", err.Error(), true)
				} else {
					showDialog("飞书验证通过", msg, false)
				}
			})
		}()

	case 14: // Test WebDAV
		cfg := collectGTKConfig()
		setLabel(C.ui.status_label, "🧪 正在测试 WebDAV 连接...")
		go func() {
			msg, err := gtkCtrl.TestWebDAV(cfg.WebDAV)
			runOnGTK(func() {
				setLabel(C.ui.status_label, gtkCtrl.StatsText())
				if err != nil {
					showDialog("WebDAV 连接失败", err.Error(), true)
				} else {
					showDialog("WebDAV 测试通过", msg, false)
				}
			})
		}()

	case 15: // One-click Feishu CLI OAuth
		setLabel(C.ui.status_label, "🚀 正在启动飞书 CLI 自动化授权，请留意浏览器弹窗...")
		go func() {
			res, err := gtkCtrl.ConnectFeishuCLI(func(st string) {
				runOnGTK(func() { setLabel(C.ui.status_label, "🚀 "+st) })
			})
			runOnGTK(func() {
				loadSettingsIntoGTK()
				setLabel(C.ui.status_label, gtkCtrl.StatsText())
				if err != nil {
					showDialog("飞书 CLI 授权未完成", err.Error(), true)
				} else {
					showDialog("飞书授权成功", res.Summary, false)
				}
			})
		}()

	case 20: // Ollama preset
		C.set_check(C.ui.ai_check, 1)
		setEntry(C.ui.ai_url, "http://127.0.0.1:11434/v1")
		setEntry(C.ui.ai_key, "ollama")
		setEntry(C.ui.ai_model, "qwen2.5:7b")

	case 21: // llama.cpp preset
		C.set_check(C.ui.ai_check, 1)
		setEntry(C.ui.ai_url, "http://127.0.0.1:18103/v1")
		setEntry(C.ui.ai_key, "local")
		setEntry(C.ui.ai_model, "qwen")

	case 22: // DeepSeek preset
		C.set_check(C.ui.ai_check, 1)
		setEntry(C.ui.ai_url, "https://api.deepseek.com/v1")
		setEntry(C.ui.ai_model, "deepseek-chat")
	}
}
