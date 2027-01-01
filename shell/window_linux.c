#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <string.h>
#include "window_linux.h"
#include "_cgo_export.h"

static GtkWidget *win;
static WebKitWebView *web;

static void on_message(WebKitUserContentManager *m, WebKitJavascriptResult *r, gpointer d) {
	char *s = jsc_value_to_string(webkit_javascript_result_get_js_value(r));
	goMessage(s);
	g_free(s);
}
static gboolean on_close(GtkWidget *w, GdkEvent *e, gpointer d) { goClose(); return TRUE; }
static gboolean no_menu(WebKitWebView *v, WebKitContextMenu *m, GdkEvent *e, WebKitHitTestResult *h, gpointer d) { return !webkit_hit_test_result_context_is_editable(h); }
// The page is part of the app; nothing may load in its place.
static gboolean on_policy(WebKitWebView *v, WebKitPolicyDecision *d, WebKitPolicyDecisionType t, gpointer u) {
	if (t == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) return FALSE;
	WebKitNavigationAction *a = webkit_navigation_policy_decision_get_navigation_action(WEBKIT_NAVIGATION_POLICY_DECISION(d));
	if (t == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION && !strcmp(webkit_uri_request_get_uri(webkit_navigation_action_get_request(a)), "about:blank")) return FALSE;
	webkit_policy_decision_ignore(d);
	return TRUE;
}

int win_open(const char *title, const char *html, const char *id, const unsigned char *png, int len) {
	g_set_prgname(id);
	if (!gtk_init_check(NULL, NULL)) return 0;
	GdkPixbufLoader *l = gdk_pixbuf_loader_new();
	if (gdk_pixbuf_loader_write(l, png, len, NULL) && gdk_pixbuf_loader_close(l, NULL)) gtk_window_set_default_icon(gdk_pixbuf_loader_get_pixbuf(l));
	win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(win), title);
	GdkRectangle area = {0, 0, 0, 900};
	GdkMonitor *mon = gdk_display_get_primary_monitor(gdk_display_get_default());
	if (!mon) mon = gdk_display_get_monitor(gdk_display_get_default(), 0);
	if (mon) gdk_monitor_get_workarea(mon, &area);
	gtk_window_set_default_size(GTK_WINDOW(win), 420, MIN(800, MAX(560, area.height - 60)));
	gtk_widget_set_size_request(win, 360, 540);
	WebKitUserContentManager *m = webkit_user_content_manager_new();
	g_signal_connect(m, "script-message-received::app", G_CALLBACK(on_message), NULL);
	webkit_user_content_manager_register_script_message_handler(m, "app");
	WebKitWebContext *ctx = webkit_web_context_new_ephemeral();
	web = WEBKIT_WEB_VIEW(g_object_new(WEBKIT_TYPE_WEB_VIEW, "web-context", ctx, "user-content-manager", m, NULL));
	// The page is fully drawn either way, and some drivers show nothing with it on.
	webkit_settings_set_hardware_acceleration_policy(webkit_web_view_get_settings(web), WEBKIT_HARDWARE_ACCELERATION_POLICY_NEVER);
	gboolean dark = FALSE;
	char *theme = NULL;
	g_object_get(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", &dark, "gtk-theme-name", &theme, NULL);
	GdkRGBA bg;
	gdk_rgba_parse(&bg, dark || (theme && strstr(theme, "ark")) ? "#111214" : "#e9e4dc");
	g_free(theme);
	webkit_web_view_set_background_color(web, &bg);
	g_signal_connect(web, "context-menu", G_CALLBACK(no_menu), NULL);
	g_signal_connect(web, "decide-policy", G_CALLBACK(on_policy), NULL);
	g_signal_connect(win, "delete-event", G_CALLBACK(on_close), NULL);
	gtk_container_add(GTK_CONTAINER(win), GTK_WIDGET(web));
	webkit_web_view_load_html(web, html, NULL);
	gtk_widget_show_all(win);
	return 1;
}
void win_run(void) { gtk_main(); }
static gboolean quit1(gpointer d) { gtk_widget_hide(win); gtk_main_quit(); return G_SOURCE_REMOVE; }
void win_quit(void) { g_idle_add(quit1, NULL); }
static gboolean show1(gpointer how) {
	if (how == GINT_TO_POINTER(1)) gtk_window_present(GTK_WINDOW(win));
	else if (how == GINT_TO_POINTER(2)) gtk_window_iconify(GTK_WINDOW(win));
	else gtk_widget_hide(win);
	return G_SOURCE_REMOVE;
}
void win_show(int how) { g_idle_add(show1, GINT_TO_POINTER(how)); }
static gboolean eval1(gpointer js) { webkit_web_view_evaluate_javascript(web, js, -1, NULL, NULL, NULL, NULL, NULL); free(js); return G_SOURCE_REMOVE; }
void win_eval(char *js) { g_idle_add_full(G_PRIORITY_DEFAULT, eval1, js, NULL); }
static gboolean do1(gpointer d) { goDo(); return G_SOURCE_REMOVE; }
void win_do(void) { g_idle_add(do1, NULL); }
static gboolean copy1(gpointer t) { gtk_clipboard_set_text(gtk_clipboard_get(GDK_SELECTION_CLIPBOARD), t, -1); g_free(t); return G_SOURCE_REMOVE; }
void win_copy(const char *t) { g_idle_add(copy1, g_strdup(t)); }
char *win_paste(void) { return gtk_clipboard_wait_for_text(gtk_clipboard_get(GDK_SELECTION_CLIPBOARD)); }

char *win_pick(int save, const char *name) {
	GtkFileChooserNative *c = gtk_file_chooser_native_new(save ? "Save" : "Open", GTK_WINDOW(win), save ? GTK_FILE_CHOOSER_ACTION_SAVE : GTK_FILE_CHOOSER_ACTION_OPEN, NULL, NULL);
	char *out = NULL;
	if (save) {
		gtk_file_chooser_set_current_name(GTK_FILE_CHOOSER(c), name);
		gtk_file_chooser_set_do_overwrite_confirmation(GTK_FILE_CHOOSER(c), TRUE);
	} else {
		gtk_file_chooser_set_select_multiple(GTK_FILE_CHOOSER(c), TRUE);
		GtkFileFilter *f = gtk_file_filter_new();
		char **kinds = g_strsplit(name, " ", 0);
		gtk_file_filter_set_name(f, "VPN files");
		for (char **k = kinds; *k; k++) { char *p = g_strdup_printf("*.%s", *k); gtk_file_filter_add_pattern(f, p); g_free(p); }
		g_strfreev(kinds);
		gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(c), f);
	}
	if (gtk_native_dialog_run(GTK_NATIVE_DIALOG(c)) == GTK_RESPONSE_ACCEPT) {
		GString *s = g_string_new(NULL);
		GSList *l = gtk_file_chooser_get_filenames(GTK_FILE_CHOOSER(c));
		for (GSList *i = l; i; i = i->next) g_string_append_printf(s, "%s%s", s->len ? "\n" : "", (char *)i->data);
		g_slist_free_full(l, g_free);
		out = g_string_free(s, FALSE);
	}
	g_object_unref(c);
	return out;
}
void win_fail(const char *title, const char *why) {
	if (!gtk_init_check(NULL, NULL)) return;
	GtkWidget *d = gtk_message_dialog_new(NULL, 0, GTK_MESSAGE_ERROR, GTK_BUTTONS_CLOSE, "%s", why);
	gtk_window_set_title(GTK_WINDOW(d), title);
	gtk_dialog_run(GTK_DIALOG(d));
}
