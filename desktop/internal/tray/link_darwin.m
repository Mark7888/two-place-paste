// The Apple Event half of link_darwin.go.

#import <Cocoa/Cocoa.h>

#include "_cgo_export.h"

@interface TPPLinkHandler : NSObject
- (void)willFinishLaunching:(NSNotification *)note;
- (void)handleLink:(NSAppleEventDescriptor *)event withReplyEvent:(NSAppleEventDescriptor *)reply;
@end

@implementation TPPLinkHandler

// The one moment that works for the link that launched the app: AppKit has
// installed its own handlers, which would replace one set earlier, and has not
// delivered the launch's event yet, which one set later would miss.
- (void)willFinishLaunching:(NSNotification *)note {
	[[NSAppleEventManager sharedAppleEventManager]
		setEventHandler:self
		    andSelector:@selector(handleLink:withReplyEvent:)
		  forEventClass:kInternetEventClass
		     andEventID:kAEGetURL];
}

- (void)handleLink:(NSAppleEventDescriptor *)event withReplyEvent:(NSAppleEventDescriptor *)reply {
	NSString *link = [[event paramDescriptorForKeyword:keyDirectObject] stringValue];
	const char *text = [link UTF8String];
	if (text != NULL) {
		tppOpenLink((char *)text);
	}
}

@end

static TPPLinkHandler *tppLinkHandler;

void tppWatchLinks(void) {
	@autoreleasepool {
		if (tppLinkHandler != nil) {
			return;
		}
		tppLinkHandler = [[TPPLinkHandler alloc] init];
		// A notification rather than the application delegate, which is the
		// systray library's.
		[[NSNotificationCenter defaultCenter]
			addObserver:tppLinkHandler
			   selector:@selector(willFinishLaunching:)
			       name:NSApplicationWillFinishLaunchingNotification
			     object:nil];
	}
}
