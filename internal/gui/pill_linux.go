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
	// Clear to fully transparent background
	cairo_set_operator(cr, CAIRO_OPERATOR_SOURCE);
	cairo_set_source_rgba(cr, 0, 0, 0, 0);
	cairo_paint(cr);
	cairo_set_operator(cr, CAIRO_OPERATOR_OVER);

	double size = 34.0;
	double pad = 2.0;
	double box = size - pad * 2.0;
	double radius = 11.0;

	// Subtle ambient shadow
	draw_rounded_rect(cr, pad, pad + 1.2, box, box, radius);
	cairo_set_source_rgba(cr, 0.05, 0.08, 0.22, 0.28);
	cairo_fill(cr);

	// Translucent glossy glass body gradient
	draw_rounded_rect(cr, pad, pad, box, box, radius);
	cairo_pattern_t *bg = cairo_pattern_create_linear(pad, pad, pad + box, pad + box);
	if (pill_saved) {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.06, 0.76, 0.52, 0.92);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.02, 0.59, 0.41, 0.92);
	} else if (pill_hovered) {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.34, 0.48, 0.99, 0.92);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.52, 0.36, 0.96, 0.94);
	} else {
		cairo_pattern_add_color_stop_rgba(bg, 0.0, 0.25, 0.39, 0.92, 0.82);
		cairo_pattern_add_color_stop_rgba(bg, 1.0, 0.45, 0.30, 0.91, 0.86);
	}
	cairo_set_source(cr, bg);
	cairo_fill_preserve(cr);
	cairo_pattern_destroy(bg);

	// Top glossy light sheen (modern glass reflection)
	cairo_save(cr);
	cairo_clip(cr);
	cairo_pattern_t *sheen = cairo_pattern_create_linear(0, pad, 0, pad + box * 0.58);
	cairo_pattern_add_color_stop_rgba(sheen, 0.0, 1.0, 1.0, 1.0, 0.36);
	cairo_pattern_add_color_stop_rgba(sheen, 1.0, 1.0, 1.0, 1.0, 0.0);
	cairo_set_source(cr, sheen);
	cairo_rectangle(cr, pad, pad, box, box * 0.58);
	cairo_fill(cr);
	cairo_pattern_destroy(sheen);
	cairo_restore(cr);

	// Luminous translucent glass rim
	draw_rounded_rect(cr, pad + 0.5, pad + 0.5, box - 1.0, box - 1.0, radius - 0.5);
	cairo_set_line_width(cr, 1.1);
	cairo_set_source_rgba(cr, 1.0, 1.0, 1.0, pill_hovered ? 0.72 : 0.48);
	cairo_stroke(cr);

	// Foreground crisp white symbol: Bookmark Logo or Checkmark
	cairo_set_source_rgba(cr, 1.0, 1.0, 1.0, 0.96);
	if (pill_saved) {
		cairo_set_line_width(cr, 2.4);
		cairo_set_line_cap(cr, CAIRO_LINE_CAP_ROUND);
		cairo_set_line_join(cr, CAIRO_LINE_JOIN_ROUND);
		cairo_move_to(cr, 11.0, 17.5);
		cairo_line_to(cr, 15.2, 21.8);
		cairo_line_to(cr, 23.2, 12.8);
		cairo_stroke(cr);
	} else {
		// Clean rounded bookmark logo with knowledge lines
		cairo_move_to(cr, 12.2, 9.6);
		cairo_line_to(cr, 21.8, 9.6);
		cairo_curve_to(cr, 22.8, 9.6, 23.2, 10.1, 23.2, 11.0);
		cairo_line_to(cr, 23.2, 24.4);
		cairo_line_to(cr, 17.0, 20.6);
		cairo_line_to(cr, 10.8, 24.4);
		cairo_line_to(cr, 10.8, 11.0);
		cairo_curve_to(cr, 10.8, 10.1, 11.2, 9.6, 12.2, 9.6);
		cairo_close_path(cr);
		cairo_fill(cr);

		// Two crisp translucent accent lines inside bookmark
		cairo_set_source_rgba(cr, 0.28, 0.36, 0.88, 0.88);
		cairo_set_line_width(cr, 1.5);
		cairo_set_line_cap(cr, CAIRO_LINE_CAP_ROUND);
		cairo_move_to(cr, 13.8, 13.6);
		cairo_line_to(cr, 20.2, 13.6);
		cairo_move_to(cr, 13.8, 16.6);
		cairo_line_to(cr, 18.4, 16.6);
		cairo_stroke(cr);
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
	gtk_widget_set_size_request(pill_area, 34, 34);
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
