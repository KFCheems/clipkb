#ifdef __linux__
#include <gtk/gtk.h>

typedef struct {
	GtkWidget *window;
	GtkWidget *status_label;
	GtkWidget *quick_text;
	GtkWidget *quick_source;
	GtkWidget *search_entry;
	GtkWidget *results_view;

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

ClipKBUI ui;
#endif
