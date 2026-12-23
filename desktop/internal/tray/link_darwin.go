package tray

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa

void tppWatchLinks(void);
*/
import "C"

import "sync"

// Opening one of the app's tpp:// links on macOS.
//
// macOS puts the link in no argument: it sends the running app a "get URL"
// Apple Event, or starts the app and sends it then. link_darwin.m takes the
// event and this file hands the link on.

var (
	linkMu sync.Mutex
	onLink func(string)
)

// watchLinks calls fn with each link the app is asked to open. It must be
// called before the event loop starts: the link that launched the app is
// delivered while the loop is still starting up, and only once.
func watchLinks(fn func(link string)) {
	linkMu.Lock()
	onLink = fn
	linkMu.Unlock()
	C.tppWatchLinks()
}

//export tppOpenLink
func tppOpenLink(link *C.char) {
	// Copied now: the string belongs to the event.
	s := C.GoString(link)
	linkMu.Lock()
	fn := onLink
	linkMu.Unlock()
	if fn != nil {
		// Off the main thread, as in reopen_darwin.go.
		go fn(s)
	}
}
