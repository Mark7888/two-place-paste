package applink

/*
#cgo LDFLAGS: -framework CoreServices
#include <CoreServices/CoreServices.h>

// tppRegisterBundle has Launch Services read this app's Info.plist again.
static OSStatus tppRegisterBundle(void) {
	CFBundleRef bundle = CFBundleGetMainBundle();
	if (bundle == NULL) {
		return fnfErr;
	}
	CFURLRef url = CFBundleCopyBundleURL(bundle);
	if (url == NULL) {
		return fnfErr;
	}
	OSStatus status = LSRegisterURL(url, true);
	CFRelease(url);
	return status;
}
*/
import "C"

import (
	"fmt"
	"strings"
)

// register asks macOS to look at the bundle again. The scheme itself is
// declared in Info.plist (packaging/macos), which an update brings along with
// the rest of the bundle; what an update does not reliably do is make Launch
// Services notice that a bundle it already knows now declares one.
func register(exe string) error {
	// Not from a bundle there is no Info.plist to read, and Gatekeeper's
	// translocated copy is gone after this launch.
	if !strings.Contains(exe, ".app/Contents/MacOS/") || strings.Contains(exe, "/AppTranslocation/") {
		return ErrNotRegistered
	}
	if status := C.tppRegisterBundle(); status != 0 {
		return fmt.Errorf("applink: register the app with Launch Services: status %d", int(status))
	}
	return nil
}
