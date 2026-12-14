//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>

// Drop the system title bar from our main window(s). Wails already calls
// gtk_window_set_decorated(FALSE), but under X11/XWayland some window managers
// still add a frame, so we also set the decoration hints on the GDK window.
// File-chooser dialogs (non-normal type hints) are left alone.
static gboolean undecorate_all(gpointer data) {
    GList *wins = gtk_window_list_toplevels();
    for (GList *l = wins; l != NULL; l = l->next) {
        GtkWindow *w = GTK_WINDOW(l->data);
        if (gtk_window_get_window_type(w) != GTK_WINDOW_TOPLEVEL)
            continue;
        if (gtk_window_get_type_hint(w) != GDK_WINDOW_TYPE_HINT_NORMAL)
            continue;
        gtk_window_set_decorated(w, FALSE);
        GdkWindow *gw = gtk_widget_get_window(GTK_WIDGET(w));
        if (gw != NULL)
            gdk_window_set_decorations(gw, 0);
    }
    g_list_free(wins);
    return G_SOURCE_REMOVE;
}

// g_idle_add is thread-safe: the work runs on the GTK main loop.
static void schedule_undecorate(void) { g_idle_add(undecorate_all, NULL); }
*/
import "C"

import "os"

// preferNativeWayland stops Wails from falling back to X11 (XWayland) when the
// session type isn't in the environment but a Wayland display is available.
// Under native Wayland GTK draws the window frame itself, so frameless works.
func preferNativeWayland() {
	if os.Getenv("GDK_BACKEND") == "" && os.Getenv("WAYLAND_DISPLAY") != "" {
		os.Setenv("GDK_BACKEND", "wayland")
	}
}

// hideSystemTitleBar removes any system title bar once the window exists.
func hideSystemTitleBar() { C.schedule_undecorate() }
