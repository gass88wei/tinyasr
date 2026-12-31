//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

extern void tinyasrGoFileDropped(char *path);
extern void tinyasrGoDragHover(int on);

static guint tinyasr_allowed_port = 0;

// Only the app's own localhost origin (plus inline/blank pages) may be loaded
// in the window. Everything else - most importantly the file:// URL that
// WebKitGTK navigates to when a file is dropped on the webview - is ignored
// and (for files) handed to the app as a dropped media file.
static gboolean tinyasr_uri_allowed(const char *uri) {
    if (!uri) return TRUE;
    if (g_str_has_prefix(uri, "about:blank")) return TRUE;
    if (g_str_has_prefix(uri, "data:")) return TRUE;
    if (g_str_has_prefix(uri, "blob:")) return TRUE;
    char prefix[64];
    g_snprintf(prefix, sizeof(prefix), "http://127.0.0.1:%u/", tinyasr_allowed_port);
    return g_str_has_prefix(uri, prefix);
}

static gboolean tinyasr_on_decide_policy(WebKitWebView *view,
                                         WebKitPolicyDecision *decision,
                                         WebKitPolicyDecisionType type,
                                         gpointer data) {
    (void)view; (void)data;
    const char *uri = NULL;
    if (type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION) {
        WebKitNavigationAction *act =
            webkit_navigation_policy_decision_get_navigation_action(
                WEBKIT_NAVIGATION_POLICY_DECISION(decision));
        if (act) {
            WebKitURIRequest *req = webkit_navigation_action_get_request(act);
            if (req) uri = webkit_uri_request_get_uri(req);
        }
    } else if (type == WEBKIT_POLICY_DECISION_TYPE_RESPONSE) {
        WebKitURIRequest *req = webkit_response_policy_decision_get_request(
            WEBKIT_RESPONSE_POLICY_DECISION(decision));
        if (req) uri = webkit_uri_request_get_uri(req);
    } else if (type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
        webkit_policy_decision_ignore(decision);
        return TRUE;
    } else {
        return FALSE;
    }
    if (tinyasr_uri_allowed(uri)) return FALSE;
    if (uri && g_str_has_prefix(uri, "file://")) {
        gchar *path = g_filename_from_uri(uri, NULL, NULL);
        if (path) {
            tinyasrGoFileDropped(path);
            g_free(path);
        }
    }
    webkit_policy_decision_ignore(decision);
    return TRUE;
}

static WebKitWebView *tinyasr_on_create(WebKitWebView *view,
                                        WebKitNavigationAction *act,
                                        gpointer data) {
    (void)view; (void)act; (void)data;
    return NULL;  // links with target=_blank never open a second window
}

static void tinyasr_handle_uri_list(GtkSelectionData *sel) {
    gchar **uris = gtk_selection_data_get_uris(sel);
    if (!uris) return;
    for (int i = 0; uris[i]; i++) {
        if (!g_str_has_prefix(uris[i], "file://")) continue;
        gchar *path = g_filename_from_uri(uris[i], NULL, NULL);
        if (path) {
            tinyasrGoFileDropped(path);
            g_free(path);
            break;
        }
    }
    g_strfreev(uris);
}

static gboolean tinyasr_drag_has_uri(GdkDragContext *ctx) {
    GList *targets = gdk_drag_context_list_targets(ctx);
    for (GList *l = targets; l; l = l->next) {
        if (l->data == (gpointer)gdk_atom_intern_static_string("text/uri-list"))
            return TRUE;
    }
    return FALSE;
}

static gboolean tinyasr_on_window_drag_motion(GtkWidget *w, GdkDragContext *ctx,
                                              gint x, gint y, guint time,
                                              gpointer data) {
    (void)w; (void)x; (void)y; (void)data;
    if (!tinyasr_drag_has_uri(ctx)) return FALSE;
    GdkDragAction act = gdk_drag_context_get_suggested_action(ctx);
    if (act & GDK_ACTION_COPY) act = GDK_ACTION_COPY;
    else if (act & GDK_ACTION_MOVE) act = GDK_ACTION_MOVE;
    else if (act & GDK_ACTION_LINK) act = GDK_ACTION_LINK;
    gdk_drag_status(ctx, act, time);
    tinyasrGoDragHover(1);
    return TRUE;
}

static void tinyasr_on_window_drag_leave(GtkWidget *w, GdkDragContext *ctx,
                                         guint time, gpointer data) {
    (void)w; (void)ctx; (void)time; (void)data;
    tinyasrGoDragHover(0);
}

static void tinyasr_on_window_drop(GtkWidget *w, GdkDragContext *ctx, gint x,
                                   gint y, GtkSelectionData *sel, guint info,
                                   guint time, gpointer data) {
    (void)w; (void)x; (void)y; (void)info; (void)data;
    tinyasr_handle_uri_list(sel);
    gtk_drag_finish(ctx, TRUE, FALSE, time);
    tinyasrGoDragHover(0);
}

// When WebKitGTK itself accepts the drag, its class handler may consume it; we
// still tap the signal so the drop has a second chance. No gtk_drag_finish()
// here: WebKit finishes the drag.
static void tinyasr_on_webview_drop(GtkWidget *w, GdkDragContext *ctx, gint x,
                                    gint y, GtkSelectionData *sel, guint info,
                                    guint time, gpointer data) {
    (void)w; (void)ctx; (void)x; (void)y; (void)info; (void)time; (void)data;
    tinyasr_handle_uri_list(sel);
}

static void tinyasr_install_hooks(GtkWindow *win, guint port) {
    tinyasr_allowed_port = port;
    GtkWidget *ww = GTK_WIDGET(win);
    GtkWidget *web = gtk_bin_get_child(GTK_BIN(ww));
    if (web) {
        g_signal_connect(web, "decide-policy",
                         G_CALLBACK(tinyasr_on_decide_policy), NULL);
        g_signal_connect(web, "create", G_CALLBACK(tinyasr_on_create), NULL);
        g_signal_connect(web, "drag-data-received",
                         G_CALLBACK(tinyasr_on_webview_drop), NULL);
    }
    GtkTargetEntry targets[] = {{(gchar *)"text/uri-list", 0, 0}};
    gtk_drag_dest_set(ww, GTK_DEST_DEFAULT_ALL, targets, 1, GDK_ACTION_COPY);
    g_signal_connect(ww, "drag-motion",
                     G_CALLBACK(tinyasr_on_window_drag_motion), NULL);
    g_signal_connect(ww, "drag-leave",
                     G_CALLBACK(tinyasr_on_window_drag_leave), NULL);
    g_signal_connect(ww, "drag-data-received",
                     G_CALLBACK(tinyasr_on_window_drop), NULL);
}

static char *tinyasr_pick_media_file(GtkWindow *parent) {
    GtkWidget *dlg = gtk_file_chooser_dialog_new(
        "选择音频或视频文件", parent, GTK_FILE_CHOOSER_ACTION_OPEN,
        "_取消", GTK_RESPONSE_CANCEL, "_打开", GTK_RESPONSE_ACCEPT, NULL);
    gtk_window_set_modal(GTK_WINDOW(dlg), TRUE);
    GtkFileFilter *media = gtk_file_filter_new();
    gtk_file_filter_set_name(media, "音频 / 视频");
    gtk_file_filter_add_mime_type(media, "audio/*");
    gtk_file_filter_add_mime_type(media, "video/*");
    gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(dlg), media);
    GtkFileFilter *all = gtk_file_filter_new();
    gtk_file_filter_set_name(all, "所有文件");
    gtk_file_filter_add_pattern(all, "*");
    gtk_file_chooser_add_filter(GTK_FILE_CHOOSER(dlg), all);
    char *path = NULL;
    if (gtk_dialog_run(GTK_DIALOG(dlg)) == GTK_RESPONSE_ACCEPT)
        path = gtk_file_chooser_get_filename(GTK_FILE_CHOOSER(dlg));
    gtk_widget_destroy(dlg);
    return path;
}

static void tinyasr_free_string(char *s) {
    g_free(s);
}
*/
import "C"

import (
	"unsafe"
)

// installDesktopHooks wires the native GTK window: it blocks navigation away
// from the app's localhost origin (WebKitGTK otherwise opens a dropped file
// in place of the page) and accepts file drops on the window itself.
func installDesktopHooks(window unsafe.Pointer, port int) {
	if window == nil {
		return
	}
	C.tinyasr_install_hooks((*C.GtkWindow)(window), C.guint(port))
}

// pickMediaFile opens a native GTK file chooser and returns the chosen path.
// An empty string means the dialog was cancelled.
func pickMediaFile(window unsafe.Pointer) (string, error) {
	if window == nil {
		return "", nil
	}
	p := C.tinyasr_pick_media_file((*C.GtkWindow)(window))
	if p == nil {
		return "", nil
	}
	defer C.tinyasr_free_string(p)
	return C.GoString(p), nil
}
