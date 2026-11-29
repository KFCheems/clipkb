//go:build linux && cgo

package gui

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <gdk/gdk.h>
#include <cairo.h>
#include <math.h>
#include <stdlib.h>

extern void goOnPillClicked();

static GtkWidget *pill_win = NULL;
static GtkWidget *pill_area = NULL;
static guint pill_hide_timer = 0;
static guint pill_watch_timer = 0;
static int pill_was_pressed = 0;
static int pill_hovered = 0;
static int pill_saved = 0;

static void hide_pill_now() {
	if (pill_hide_timer > 0) {
		g_source_remove(pill_hide_timer);
		pill_hide_timer = 0;
	}
	if (pill_watch_timer > 0) {
		g_source_remove(pill_watch_timer);
		pill_watch_timer = 0;
	}
	pill_hovered = 0;
	pill_saved = 0;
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
	return G_SOURCE_REMOVE;
}

static void draw_rounded_rect(cairo_t *cr, double x, double y, double w, double h, double r) {
	const double deg = M_PI / 180.0;
	cairo_new_sub_path(cr);
	cairo_arc(cr, x + w - r, y + r, r, -90 * deg, 0 * deg);
	cairo_arc(cr, x + w - r, y + h - r, r, 0 * deg, 90 * deg);
	cairo_arc(cr, x + r, y + h - r, r, 90 * deg, 180 * deg);
	cairo_arc(cr, x + r, y + r, r, 180 * deg, 270 * deg);
	cairo_close_path(cr);
}

static gboolean on_pill_draw(GtkWidget *w, cairo_t *cr, gpointer data) {
	cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
	cairo_set_source_rgba(cr, 0, 0, 0, 0);
	cairo_paint(cr);
	cairo_set_operator(cr, CAIRO_OPERATOR_OVER);

	double cx = 15.0, cy = 15.0, r = 13.0;

	// Subtle ambient drop shadow
	cairo_arc(cr, cx, cy + 1.0, r, 0, 2.0 * M_PI);
	cairo_set_source_rgba(cr, 0.0, 0.0, 0.0, 0.24);
	cairo_fill(cr);

	// Circular frosted translucent glass fill (works cleanly on both light & dark apps)
	cairo_arc(cr, cx, cy, r, 0, 2.0 * M_PI);
	cairo_pattern_t *bg = cairo_pattern_create_linear(cx - r, cy - r, cx + r, cy + r);
	if (pill_saved) {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.06, 0.76, 0.52, 0.90);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.02, 0.59, 0.41, 0.92);
	} else if (pill_hovered) {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.32, 0.46, 0.98, 0.88);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.48, 0.34, 0.95, 0.90);
	} else {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.14, 0.19, 0.31, 0.72);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.22, 0.27, 0.44, 0.76);
	}
	cairo_set_source(cr, bg);
	cairo_fill_preserve(cr);
	cairo_pattern_destroy(bg);

	// Soft top glass sheen
	cairo_save(cr);
	cairo_clip(cr);
	cairo_pattern_t *sheen = cairo_pattern_create_linear(0, cy - r, 0, cy + 2.0);
	cairo_pattern_add_color_stop_rgba(sheen, 0.0, 1.0, 1.0, 1.0, 0.34);
	cairo_pattern_add_color_stop_rgba(sheen, 1.0, 1.0, 1.0, 1.0, 0.0);
	cairo_set_source(cr, sheen);
	cairo_rectangle(cr, cx - r, cy - r, r * 2.0, r + 2.0);
	cairo_fill(cr);
	cairo_pattern_destroy(sheen);
	cairo_restore(cr);

	// Crisp thin luminous ring
	cairo_arc(cr, cx, cy, r - 0.5, 0, 2.0 * M_PI);
	cairo_set_line_width(cr, 1.0);
	cairo_set_source_rgba(cr, 1.0, 1.0, 1.0, pill_hovered ? 0.78 : 0.46);
	cairo_stroke(cr);

	// Minimalist white symbol: crisp 4-point spark (✦) or checkmark (✓)
	cairo_set_source_rgba(cr, 1.0, 1.0, 1.0, 0.96);
	if (pill_saved) {
		cairo_set_line_width(cr, 2.2);
		cairo_set_line_cap(cr, CAIRO_LINE_CAP_ROUND);
		cairo_set_line_join(cr, CAIRO_LINE_JOIN_ROUND);
		cairo_move_to(cr, 10.2, 15.4);
		cairo_line_to(cr, 13.6, 18.8);
		cairo_line_to(cr, 20.2, 11.4);
		cairo_stroke(cr);
	} else {
		// Sleek 4-point star/spark emblem
		double s = 7.4;
		double k = 1.6;
		cairo_move_to(cr, cx, cy - s);
		cairo_curve_to(cr, cx + k*0.35, cy - k, cx + k, cy - k*0.35, cx + s, cy);
		cairo_curve_to(cr, cx + k, cy + k*0.35, cx + k*0.35, cy + k, cx, cy + s);
		cairo_curve_to(cr, cx - k*0.35, cy + k, cx - k, cy + k*0.35, cx - s, cy);
		cairo_curve_to(cr, cx - k, cy - k*0.35, cx - k*0.35, cy - k, cx, cy - s);
		cairo_close_path(cr);
		cairo_fill(cr);
	}
	return FALSE;
}

static gboolean on_pill_enter(GtkWidget *w, GdkEventCrossing *ev, gpointer data) {
	pill_hovered = 1;
	gtk_widget_queue_draw(pill_area);
	return FALSE;
}

static gboolean on_pill_leave(GtkWidget *w, GdkEventCrossing *ev, gpointer data) {
	pill_hovered = 0;
	gtk_widget_queue_draw(pill_area);
	return FALSE;
}

static gboolean on_pill_press(GtkWidget *w, GdkEventButton *ev, gpointer data) {
	if (ev->button != 1) return FALSE;
	if (pill_hide_timer > 0) {
		g_source_remove(pill_hide_timer);
		pill_hide_timer = 0;
	}
	if (pill_watch_timer > 0) {
		g_source_remove(pill_watch_timer);
		pill_watch_timer = 0;
	}
	pill_saved = 1;
	gtk_widget_queue_draw(pill_area);
	goOnPillClicked();
	g_timeout_add(480, on_pill_saved_reset, NULL);
	return TRUE;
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
	gtk_widget_set_app_paintable(pill_win, TRUE);

	GdkScreen *screen = gtk_widget_get_screen(pill_win);
	GdkVisual *visual = gdk_screen_get_rgba_visual(screen);
	if (visual) {
		gtk_widget_set_visual(pill_win, visual);
	}

	pill_area = gtk_drawing_area_new();
	gtk_widget_set_size_request(pill_area, 30, 30);
	gtk_widget_add_events(pill_area, GDK_BUTTON_PRESS_MASK | GDK_ENTER_NOTIFY_MASK | GDK_LEAVE_NOTIFY_MASK);
	gtk_widget_set_tooltip_text(pill_area, "加入个人知识库 Inbox");
	g_signal_connect(pill_area, "draw", G_CALLBACK(on_pill_draw), NULL);
	g_signal_connect(pill_area, "button-press-event", G_CALLBACK(on_pill_press), NULL);
	g_signal_connect(pill_area, "enter-notify-event", G_CALLBACK(on_pill_enter), NULL);
	g_signal_connect(pill_area, "leave-notify-event", G_CALLBACK(on_pill_leave), NULL);

	gtk_container_add(GTK_CONTAINER(pill_win), pill_area);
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

	pill_hovered = 0;
	pill_saved = 0;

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

	gtk_window_move(GTK_WINDOW(pill_win), x + 10, y + 12);
	gtk_widget_show_all(pill_win);
	gtk_widget_queue_draw(pill_area);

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
