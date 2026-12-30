//go:build darwin && cgo

package oslocale

/*
#cgo LDFLAGS: -framework CoreFoundation

#include <CoreFoundation/CoreFoundation.h>

// tppLanguageCount reports how many languages the array holds.
static int tppLanguageCount(CFArrayRef langs) {
	return langs == NULL ? 0 : (int)CFArrayGetCount(langs);
}

// tppLanguageAt copies one language tag into buf, or returns 0.
static int tppLanguageAt(CFArrayRef langs, int i, char *buf, int size) {
	CFTypeRef v = CFArrayGetValueAtIndex(langs, i);
	if (v == NULL || CFGetTypeID(v) != CFStringGetTypeID()) {
		return 0;
	}
	return CFStringGetCString((CFStringRef)v, buf, size, kCFStringEncodingUTF8) ? 1 : 0;
}

static void tppLanguagesFree(CFArrayRef langs) {
	if (langs != NULL) {
		CFRelease(langs);
	}
}
*/
import "C"

// preferred returns System Settings' list of preferred languages.
func preferred() []string {
	langs := C.CFLocaleCopyPreferredLanguages()
	defer C.tppLanguagesFree(langs)

	var tags []string
	// Longer than any language tag macOS hands out; a longer one is skipped.
	var buf [128]C.char
	for i := range int(C.tppLanguageCount(langs)) {
		if C.tppLanguageAt(langs, C.int(i), &buf[0], C.int(len(buf))) == 0 {
			continue
		}
		if tag := C.GoString(&buf[0]); tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}
