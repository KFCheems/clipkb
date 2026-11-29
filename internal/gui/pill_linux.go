//go:build linux && cgo

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <gdk/gdk.h>
#include <stdlib.h>

extern void goOnPillClicked();

static GtkWidget *pill_win = NULL;
static GtkWidget *pill_btn = NULL;
static guint pill_hide_timer = 0;
static guint pill_watch_timer = 0;
static int pill_was_pressed = 0;

static void hide_pill_now() {
	if (pill_hide_timer > 0) {
		g_source_remove(pill_hide_timer);
		pill_hide_timer = 0;
	}
	if (pill_watch_timer > 0) {
		g_source_remove(pill_watch_timer);
		pill_watch_timer = 0;
	}
	if (pill_win) {
		gtk_widget_hide(pill_win);
	}
}

static gboolean on_pill_timeout(gpointer data) {
	pill_hide_timer = 0;
	hide_pill_now();
	return G_SOURCE_REMOVE;
}

static gboolean on_pill_watch_click_outside(gpointer data) {
	if (!pill_win || !gtk_widget_get_visible(pill_win)) {
		pill_watch_timer = 0;
		return G_SOURCE_REMOVE;
	}
	GdkDisplay *display = gdk_display_get_default();
	if (!display) return G_SOURCE_CONTINUE;
	GdkSeat *seat = gdk_display_get_default_seat(display);
	if (!seat) return G_SOURCE_CONTINUE;
	GdkDevice *ptr = gdk_seat_get_pointer(seat);
	if (!ptr) return G_SOURCE_CONTINUE;

	GdkWindow *root = gdk_get_default_root_window();
	gint px = 0, py = 0;
	GdkModifierType mask = 0;
	gdk_window_get_device_position(root, ptr, &px, &py, &mask);

	int down = (mask & (GDK_BUTTON1_MASK | GDK_BUTTON3_MASK)) != 0;
	if (down && !pill_was_pressed) {
		// Check if click is outside pill_win bounds; if outside, hide immediately!
		gint wx = 0, wy = 0, ww = 0, wh = 0;
		gtk_window_get_position(GTK_WINDOW(pill_win), &wx, &wy);
		gtk_window_get_size(GTK_WINDOW(pill_win), &ww, &wh);
		if (px < wx - 4 || px > wx + ww + 4 || py < wy - 4 || py > wy + wh + 4) {
			hide_pill_now();
			return G_SOURCE_REMOVE;
		}
	}
	pill_was_pressed = down;
	return G_SOURCE_CONTINUE;
}

static gboolean on_pill_saved_reset(gpointer data) {
	hide_pill_now();
	if (pill_btn) {
		gtk_button_set_label(GTK_BUTTON(pill_btn), "+ 知识库");
	}
	return G_SOURCE_REMOVE;
}

static void on_pill_btn_clicked(GtkWidget *w, gpointer data) {
	if (pill_hide_timer > 0) {
		g_source_remove(pill_hide_timer);
		pill_hide_timer = 0;
	}
	if (pill_watch_timer > 0) {
		g_source_remove(pill_watch_timer);
		pill_watch_timer = 0;
	}
	gtk_button_set_label(GTK_BUTTON(pill_btn), "✓ 已存");
	goOnPillClicked();
	g_timeout_add(550, on_pill_saved_reset, NULL);
}

static void ensure_pill_created() {
	if (pill_win) return;

	pill_win = gtk_window_new(GTK_WINDOW_POPUP);
	gtk_window_set_decorated(GTK_WINDOW(pill_win), FALSE);
	gtk_window_set_keep_above(GTK_WINDOW(pill_win), TRUE);
	gtk_window_set_accept_focus(GTK_WINDOW(pill_win), FALSE);
	gtk_window_set_skip_taskbar_hint(GTK_WINDOW(pill_win), TRUE);
	gtk_window_set_skip_pager_hint(GTK_WINDOW(pill_win), TRUE);
	gtk_window_set_resizable(GTK_WINDOW(pill_win), FALSE);

	pill_btn = gtk_button_new_with_label("+ 知识库");
	gtk_widget_set_name(pill_btn, "clipkb-pill-btn");
	g_signal_connect(pill_btn, "clicked", G_CALLBACK(on_pill_btn_clicked), NULL);
	gtk_container_add(GTK_CONTAINER(pill_win), pill_btn);

	GtkCssProvider *css = gtk_css_provider_new();
	const char *style =
		"#clipkb-pill-btn {"
		"  background: #3b5bdb;"
		"  color: #ffffff;"
		"  border: 1px solid #5c7cfa;"
		"  border-radius: 6px;"
		"  padding: 2px 9px;"
		"  min-height: 22px;"
		"  min-width: 0;"
		"  font-size: 12px;"
		"  font-weight: 600;"
		"}"
		"#clipkb-pill-btn:hover {"
		"  background: #4c6ef5;"
		"}";
	gtk_css_provider_load_from_data(css, style, -1, NULL);
	gtk_style_context_add_provider_for_screen(
		gdk_screen_get_default(),
		GTK_STYLE_PROVIDER(css),
		GTK_STYLE_PROVIDER_PRIORITY_APPLICATION
	);
	g_object_unref(css);
}

static void show_pill_at_cursor(int timeout_ms) {
	ensure_pill_created();
	if (pill_hide_timer > 0) {
		g_source_remove(pill_hide_timer);
		pill_hide_timer = 0;
	}
	if (pill_watch_timer > 0) {
		g_source_remove(pill_watch_timer);
		pill_watch_timer = 0;
	}

	gtk_button_set_label(GTK_BUTTON(pill_btn), "+ 知识库");

	gint x = 300, y = 300;
	GdkDisplay *display = gdk_display_get_default();
	if (display) {
		GdkSeat *seat = gdk_display_get_default_seat(display);
		if (seat) {
			GdkDevice *ptr = gdk_seat_get_pointer(seat);
			if (ptr) {
				gdk_device_get_position(ptr, NULL, &x, &y);
			}
		}
	}

	gtk_window_move(GTK_WINDOW(pill_win), x + 12, y + 14);
	gtk_widget_show_all(pill_win);

	pill_was_pressed = 0;
	pill_watch_timer = g_timeout_add(40, on_pill_watch_click_outside, NULL);
	if (timeout_ms > 0) {
		pill_hide_timer = g_timeout_add((guint)timeout_ms, on_pill_timeout, NULL);
	}
}
*/
import "C"

import (
	"sync"

	"clipkb/internal/capture"
)

var (
	pillMu      sync.Mutex
	pillConfirm func()
)

func registerLinuxPillHooks() {
	capture.RegisterPopupHooks(capture.PopupHooks{
		Show: func(onConfirm func()) {
			pillMu.Lock()
			pillConfirm = onConfirm
			pillMu.Unlock()
			runOnGTK(func() {
				C.show_pill_at_cursor(C.int(4500))
			})
		},
		Hide: func() {
			pillMu.Lock()
			pillConfirm = nil
			pillMu.Unlock()
			runOnGTK(func() {
				C.hide_pill_now()
			})
		},
	})
}

//export goOnPillClicked
func goOnPillClicked() {
	pillMu.Lock()
	fn := pillConfirm
	pillConfirm = nil
	pillMu.Unlock()
	if fn != nil {
		go func() {
			fn()
			runOnGTK(func() {
				refreshHomeGTK("", "")
			})
		}()
	}
}
