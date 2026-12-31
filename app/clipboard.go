//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static void tinyasr_clipboard_set(const char *s) {
    GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    gtk_clipboard_set_text(cb, s, -1);
}

static char *tinyasr_clipboard_get(void) {
    GtkClipboard *cb = gtk_clipboard_get(GDK_SELECTION_CLIPBOARD);
    return gtk_clipboard_wait_for_text(cb);
}

static void tinyasr_clipboard_free(char *s) {
    if (s) g_free(s);
}
*/
import "C"

import (
	"errors"
	"unsafe"
)

// copyText puts text on the system clipboard through GTK, on the same UI
// thread the webview runs on. The page calls the tinyasrCopy binding instead
// of navigator.clipboard, which WebKitGTK does not reliably grant.
func copyText(text string) error {
	if text == "" {
		return errors.New("没有可复制的文本")
	}
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	C.tinyasr_clipboard_set(cs)
	return nil
}

// clipboardText reads the clipboard back (used by --selftest to prove the
// text really landed there).
func clipboardText() string {
	p := C.tinyasr_clipboard_get()
	if p == nil {
		return ""
	}
	defer C.tinyasr_clipboard_free(p)
	return C.GoString(p)
}
