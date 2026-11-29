//go:build linux && cgo

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

extern void goOnTrayAction(int actionID);

static GtkStatusIcon *tray_icon = NULL;
static GtkWidget *tray_menu = NULL;
static GtkWidget *tray_target_win = NULL;
static int linux_force_quit = 0;

static void on_tray_menu_item(GtkMenuItem *item, gpointer data) {
	goOnTrayAction((int)(intptr_t)data);
}

static void toggle_linux_window() {
	if (!tray_target_win) return;
	if (gtk_widget_get_visible(tray_target_win)) {
		gtk_widget_hide(tray_target_win);
	} else {
		gtk_widget_show_all(tray_target_win);
		gtk_window_present(GTK_WINDOW(tray_target_win));
	}
}

static void on_tray_activate(GtkStatusIcon *icon, gpointer data) {
	toggle_linux_window();
}

static void on_tray_popup(GtkStatusIcon *icon, guint button, guint activate_time, gpointer data) {
	if (!tray_menu) return;
	gtk_menu_popup_at_pointer(GTK_MENU(tray_menu), NULL);
}

static gboolean on_main_delete_event(GtkWidget *w, GdkEvent *ev, gpointer data) {
	if (linux_force_quit) {
		return FALSE;
	}
	gtk_widget_hide(w);
	return TRUE; // Keep running in system tray
}

static void init_linux_icon_and_tray(GtkWidget *win, const char *icon_path) {
	tray_target_win = win;
	linux_force_quit = 0;

	GdkPixbuf *pb = NULL;
	if (icon_path && icon_path[0] != '\0') {
		pb = gdk_pixbuf_new_from_file(icon_path, NULL);
	}
	if (pb) {
		gtk_window_set_icon(GTK_WINDOW(win), pb);
		gtk_window_set_default_icon(pb);
	}

	g_signal_connect(win, "delete-event", G_CALLBACK(on_main_delete_event), NULL);

	G_GNUC_BEGIN_IGNORE_DEPRECATIONS
	if (pb) {
		tray_icon = gtk_status_icon_new_from_pixbuf(pb);
		g_object_unref(pb);
	} else {
		tray_icon = gtk_status_icon_new_from_icon_name("accessories-text-editor");
	}
	gtk_status_icon_set_tooltip_text(tray_icon, "ClipKB · 个人知识库 (左键显隐 / 右键菜单)");
	gtk_status_icon_set_visible(tray_icon, TRUE);
	g_signal_connect(tray_icon, "activate", G_CALLBACK(on_tray_activate), NULL);
	g_signal_connect(tray_icon, "popup-menu", G_CALLBACK(on_tray_popup), NULL);
	G_GNUC_END_IGNORE_DEPRECATIONS

	tray_menu = gtk_menu_new();
	GtkWidget *mToggle = gtk_menu_item_new_with_label("🪟 显示 / 隐藏主窗口");
	g_signal_connect(mToggle, "activate", G_CALLBACK(on_tray_menu_item), (gpointer)1);
	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), mToggle);

	GtkWidget *mOrg = gtk_menu_item_new_with_label("✨ AI 整理 Inbox");
	g_signal_connect(mOrg, "activate", G_CALLBACK(on_tray_menu_item), (gpointer)2);
	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), mOrg);

	GtkWidget *mSync = gtk_menu_item_new_with_label("☁️ 同步到飞书");
	g_signal_connect(mSync, "activate", G_CALLBACK(on_tray_menu_item), (gpointer)3);
	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), mSync);

	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), gtk_separator_menu_item_new());

	GtkWidget *mQuit = gtk_menu_item_new_with_label("❌ 退出 ClipKB");
	g_signal_connect(mQuit, "activate", G_CALLBACK(on_tray_menu_item), (gpointer)9);
	gtk_menu_shell_append(GTK_MENU_SHELL(tray_menu), mQuit);

	gtk_widget_show_all(tray_menu);
}

static void quit_linux_tray() {
	linux_force_quit = 1;
	gtk_main_quit();
}
*/
import "C"

import (
	"unsafe"

	"clipkb/internal/assets"
)

func setupLinuxIconAndTray(win *C.GtkWidget) {
	iconPath := assets.EnsureIconPNGFile()
	cp := C.CString(iconPath)
	defer C.free(unsafe.Pointer(cp))
	C.init_linux_icon_and_tray(win, cp)
}

//export goOnTrayAction
func goOnTrayAction(actionID C.int) {
	switch int(actionID) {
	case 1:
		C.toggle_linux_window()
	case 2:
		goOnAction(3) // AI Organize
	case 3:
		goOnAction(4) // Sync Feishu
	case 9:
		C.quit_linux_tray()
	}
}
