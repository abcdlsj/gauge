//go:build darwin && cgo && !purego

package main

/*
#cgo CFLAGS: -mmacosx-version-min=10.13 -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit

#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <math.h>
#import <objc/message.h>
#import <objc/runtime.h>

static WKWebView *gaugeFindWebViewInView(NSView *view) {
	if (!view) {
		return nil;
	}
	if ([view isKindOfClass:[WKWebView class]]) {
		return (WKWebView *)view;
	}
	for (NSView *sub in [view subviews]) {
		WKWebView *found = gaugeFindWebViewInView(sub);
		if (found) {
			return found;
		}
	}
	return nil;
}

static WKWebView *gaugeFindWebView(NSWindow *window) {
	if (!window) {
		return nil;
	}
	SEL webViewSel = NSSelectorFromString(@"webView");
	if ([window respondsToSelector:webViewSel]) {
		id candidate = ((id (*)(id, SEL))objc_msgSend)(window, webViewSel);
		if ([candidate isKindOfClass:[WKWebView class]]) {
			return (WKWebView *)candidate;
		}
	}
	return gaugeFindWebViewInView([window contentView]);
}

// Disables WebKit's default 60fps cap on ProMotion displays so scrolling and
// popover animations run at native 120Hz. Missing SPI degrades cleanly to a no-op.
static int gaugeDisable60FPSCapOnPreferences(WKPreferences *prefs) {
	if (!prefs) {
		return 0;
	}
	NSString *targetKey = @"PreferPageRenderingUpdatesNear60FPSEnabled";
	SEL keySel = NSSelectorFromString(@"key");

	struct {
		NSString *listSelName;
		NSString *setSelName;
	} variants[2] = {
		{ @"_features", @"_setEnabled:forFeature:" },
		{ @"_experimentalFeatures", @"_setEnabled:forExperimentalFeature:" },
	};

	Class prefsClass = [WKPreferences class];
	for (int i = 0; i < 2; i++) {
		SEL listSel = NSSelectorFromString(variants[i].listSelName);
		SEL setSel = NSSelectorFromString(variants[i].setSelName);
		if (![prefsClass respondsToSelector:listSel] || ![prefs respondsToSelector:setSel]) {
			continue;
		}
		NSArray *features = ((id (*)(id, SEL))objc_msgSend)(prefsClass, listSel);
		if (![features isKindOfClass:[NSArray class]]) {
			continue;
		}
		for (id feature in features) {
			if (![feature respondsToSelector:keySel]) {
				continue;
			}
			id key = ((id (*)(id, SEL))objc_msgSend)(feature, keySel);
			if ([key isKindOfClass:[NSString class]] && [(NSString *)key isEqualToString:targetKey]) {
				((void (*)(id, SEL, BOOL, id))objc_msgSend)(prefs, setSel, NO, feature);
				return 1;
			}
		}
	}
	return 0;
}

static int gaugeDisableWebViewOverscroll(WKWebView *webView) {
	if (!webView) {
		return 0;
	}
	webView.allowsBackForwardNavigationGestures = NO;
	webView.allowsMagnification = NO;

	int applied = 0;
	NSString *selectors[3] = {
		@"_setRubberBandingEnabled:",
		@"_setAlwaysBounceVertical:",
		@"_setAlwaysBounceHorizontal:",
	};
	for (int i = 0; i < 3; i++) {
		SEL sel = NSSelectorFromString(selectors[i]);
		if ([webView respondsToSelector:sel]) {
			((void (*)(id, SEL, BOOL))objc_msgSend)(webView, sel, NO);
			applied++;
		}
	}
	return applied;
}

// Deliberately omits Stationary: combining Stationary with CanJoinAllSpaces on
// an ordered-out window can cause SkyLight to pin its CGWindowID to a stale Space
// across sleep/wake or Mission Control Space churn.
static NSWindowCollectionBehavior gaugePopoverCollectionBehavior(void) {
	return NSWindowCollectionBehaviorCanJoinAllSpaces |
		NSWindowCollectionBehaviorFullScreenAuxiliary |
		NSWindowCollectionBehaviorIgnoresCycle;
}

static BOOL gaugePointInRectInclusive(NSPoint pt, NSRect rect) {
	return pt.x >= NSMinX(rect) && pt.x <= NSMaxX(rect) &&
		pt.y >= NSMinY(rect) && pt.y <= NSMaxY(rect);
}

// Checks whether a popover frame has sufficient visible overlap with any connected
// screen's visibleFrame. If not (e.g. disconnected external monitor or stale frame
// after sleep/wake), returns a healed frame anchored beneath the menu bar on the
// cursor's screen (or screens[0] fallback).
static NSRect gaugeHealFrameForScreens(
	NSRect frame,
	const NSRect *screenFrames,
	const NSRect *visibleFrames,
	int count,
	NSPoint cursor,
	BOOL *healedOut
) {
	if (healedOut) {
		*healedOut = NO;
	}
	if (count <= 0 || !screenFrames || !visibleFrames) {
		return frame;
	}

	CGFloat minVisW = fmin(48.0, fmax(1.0, frame.size.width));
	CGFloat minVisH = fmin(48.0, fmax(1.0, frame.size.height));
	for (int i = 0; i < count; i++) {
		NSRect inter = NSIntersectionRect(frame, visibleFrames[i]);
		if (inter.size.width >= minVisW && inter.size.height >= minVisH) {
			return frame;
		}
	}

	int targetIdx = 0;
	for (int i = 0; i < count; i++) {
		if (gaugePointInRectInclusive(cursor, screenFrames[i])) {
			targetIdx = i;
			break;
		}
	}

	NSRect vis = visibleFrames[targetIdx];
	CGFloat w = fmin(frame.size.width, vis.size.width);
	CGFloat h = fmin(frame.size.height, vis.size.height);

	CGFloat marginX = 8.0;
	CGFloat minX = NSMinX(vis) + marginX;
	CGFloat maxX = NSMaxX(vis) - w - marginX;
	CGFloat x;
	if (maxX < minX) {
		x = NSMinX(vis);
	} else {
		x = round(cursor.x - w * 0.5);
		if (x < minX) x = minX;
		if (x > maxX) x = maxX;
	}

	CGFloat topOffset = 6.0;
	CGFloat marginBottom = 8.0;
	CGFloat minY = NSMinY(vis) + marginBottom;
	CGFloat maxY = NSMaxY(vis) - h - topOffset;
	CGFloat y;
	if (maxY < minY) {
		y = NSMinY(vis);
	} else {
		y = round(maxY);
	}

	if (healedOut) {
		*healedOut = YES;
	}
	return NSMakeRect(x, y, w, h);
}

static BOOL gaugePullPopoverOnScreenIfNeeded(NSWindow *window) {
	if (!window) {
		return NO;
	}
	NSArray<NSScreen *> *screens = [NSScreen screens];
	NSUInteger n = [screens count];
	if (n == 0) {
		return NO;
	}
	NSRect *screenFrames = (NSRect *)calloc(n, sizeof(NSRect));
	NSRect *visibleFrames = (NSRect *)calloc(n, sizeof(NSRect));
	if (!screenFrames || !visibleFrames) {
		free(screenFrames);
		free(visibleFrames);
		return NO;
	}
	for (NSUInteger i = 0; i < n; i++) {
		NSScreen *s = screens[i];
		screenFrames[i] = [s frame];
		visibleFrames[i] = [s visibleFrame];
	}
	BOOL healed = NO;
	NSRect nextFrame = gaugeHealFrameForScreens(
		[window frame],
		screenFrames,
		visibleFrames,
		(int)n,
		[NSEvent mouseLocation],
		&healed
	);
	free(screenFrames);
	free(visibleFrames);
	if (healed) {
		[window setFrame:nextFrame display:YES animate:NO];
		[window invalidateShadow];
	}
	return healed;
}

static BOOL gaugeIsNonActivatingPanel(NSWindow *window) {
	return window != nil &&
		[window isKindOfClass:[NSPanel class]] &&
		([window styleMask] & NSWindowStyleMaskNonactivatingPanel) != 0;
}

// Forces SkyLight to detach a stale CGWindowID Space binding by cycling through
// MoveToActiveSpace (mutually exclusive with CanJoinAllSpaces) and restoring the
// canonical popover collectionBehavior.
static void gaugeRebindPopoverToActiveSpace(NSWindow *window) {
	if (!window) {
		return;
	}
	NSWindowCollectionBehavior desired = gaugePopoverCollectionBehavior();
	NSWindowCollectionBehavior rebind =
		(desired & ~NSWindowCollectionBehaviorCanJoinAllSpaces) |
		NSWindowCollectionBehaviorMoveToActiveSpace;
	[window setCollectionBehavior:rebind];
	[window orderOut:nil];
	[window orderFrontRegardless];
	if (gaugeIsNonActivatingPanel(window)) {
		[window makeKeyWindow];
	} else {
		[window makeKeyAndOrderFront:nil];
	}
	[window setCollectionBehavior:desired];
	[window invalidateShadow];
}

static BOOL gaugeWindowNeedsSpaceRebind(NSWindow *window) {
	if (!window) {
		return NO;
	}
	if (![window isVisible]) {
		return YES;
	}
	if ([window respondsToSelector:@selector(isOnActiveSpace)] && ![window isOnActiveSpace]) {
		return YES;
	}
	return NO;
}

// Enforces fullscreen-space overlay behavior and disables DocumentWindow
// zoom/fade animation so the menubar popover snaps cleanly.
static int gaugeEnforcePopoverWindowProperties(NSWindow *window, BOOL invalidateShadow) {
	if (!window) {
		return 0;
	}
	NSWindowCollectionBehavior desired = gaugePopoverCollectionBehavior();
	BOOL changed = NO;
	if ([window collectionBehavior] != desired) {
		[window setCollectionBehavior:desired];
		changed = YES;
	}
	if ([window level] != NSPopUpMenuWindowLevel) {
		[window setLevel:NSPopUpMenuWindowLevel];
		changed = YES;
	}
	if ([window isKindOfClass:[NSPanel class]]) {
		NSPanel *panel = (NSPanel *)window;
		if (![panel isFloatingPanel]) {
			[panel setFloatingPanel:YES];
			changed = YES;
		}
		if ([panel hidesOnDeactivate]) {
			[panel setHidesOnDeactivate:NO];
			changed = YES;
		}
	}
	if ([window animationBehavior] != NSWindowAnimationBehaviorNone) {
		[window setAnimationBehavior:NSWindowAnimationBehaviorNone];
		changed = YES;
	}
	if (invalidateShadow || changed) {
		[window invalidateShadow];
	}
	return 1;
}

static int gaugeEnsurePopoverWindowProperties(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		return gaugeEnforcePopoverWindowProperties(window, NO);
	}
}

static int gaugeConfigurePopoverWebView(void *nsWindowPtr, int *refreshUnlockedOut, int *overscrollAppliedOut) {
	if (refreshUnlockedOut) *refreshUnlockedOut = 0;
	if (overscrollAppliedOut) *overscrollAppliedOut = 0;
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		gaugeEnforcePopoverWindowProperties(window, YES);
		WKWebView *webView = gaugeFindWebView(window);
		if (!webView) {
			return 0;
		}
		int unlocked = gaugeDisable60FPSCapOnPreferences(webView.configuration.preferences);
		int overscroll = gaugeDisableWebViewOverscroll(webView);
		if (refreshUnlockedOut) *refreshUnlockedOut = unlocked;
		if (overscrollAppliedOut) *overscrollAppliedOut = overscroll;
		return 1;
	}
}

static void gaugeActivateApp(void) {
	if ([NSApp respondsToSelector:@selector(activate)]) {
		[NSApp activate];
	} else {
		[NSApp activateIgnoringOtherApps:YES];
	}
}

static void gaugePresentPopoverWindow(NSWindow *window) {
	if (!window) {
		return;
	}
	if (gaugeIsNonActivatingPanel(window)) {
		[window orderFrontRegardless];
		[window makeKeyWindow];
		return;
	}
	gaugeActivateApp();
	[window makeKeyAndOrderFront:nil];
}

static BOOL gaugeShouldSkipActivation(BOOL isVisible, BOOL appActive, BOOL winKey) {
	return !isVisible || (appActive && winKey);
}

// Self-heals an already-visible popover that drifted off connected displays or
// remained pinned to an inactive Space after long uptime / display sleep-wake.
static int gaugeSelfHealVisiblePopover(NSWindow *window) {
	if (!window || ![window isVisible]) {
		return 0;
	}
	if ([NSApp isHidden]) {
		[NSApp unhideWithoutActivation];
	}
	gaugeEnforcePopoverWindowProperties(window, NO);
	BOOL moved = gaugePullPopoverOnScreenIfNeeded(window);
	BOOL rebound = NO;
	if ([window respondsToSelector:@selector(isOnActiveSpace)] && ![window isOnActiveSpace]) {
		if (!gaugeIsNonActivatingPanel(window)) {
			gaugeActivateApp();
		}
		gaugeRebindPopoverToActiveSpace(window);
		rebound = YES;
	}
	return (moved || rebound) ? 1 : 0;
}

static int gaugeHealVisiblePopover(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		return gaugeSelfHealVisiblePopover(window);
	}
}

// Orders the popover front cleanly, self-healing off-screen or stale-Space frames.
// For a non-activating NSPanel, orders front and makes key without activating NSApp
// so the popover floats directly above native fullscreen Spaces without switching.
static int gaugeActivatePopover(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if ([NSApp isHidden]) {
			[NSApp unhideWithoutActivation];
		}
		gaugeEnforcePopoverWindowProperties(window, NO);
		BOOL moved = gaugePullPopoverOnScreenIfNeeded(window);
		BOOL onActiveSpace = ![window respondsToSelector:@selector(isOnActiveSpace)] || [window isOnActiveSpace];
		BOOL nonActivating = gaugeIsNonActivatingPanel(window);
		BOOL alreadyFocused = nonActivating
			? ([window isVisible] && [window isKeyWindow])
			: ([window isVisible] && [NSApp isActive] && [window isKeyWindow]);
		if (alreadyFocused && onActiveSpace && !moved) {
			return 0;
		}
		gaugePresentPopoverWindow(window);
		if (gaugeWindowNeedsSpaceRebind(window)) {
			gaugeRebindPopoverToActiveSpace(window);
		}
		return 1;
	}
}

static int gaugeActivatePopoverIfVisible(void *nsWindowPtr) {
	if (!nsWindowPtr || ![NSThread isMainThread]) {
		return 0;
	}
	@autoreleasepool {
		NSWindow *window = (__bridge NSWindow *)nsWindowPtr;
		if (![window isVisible]) {
			return 0;
		}
		BOOL healed = gaugeSelfHealVisiblePopover(window) != 0;
		BOOL skip = gaugeIsNonActivatingPanel(window)
			? [window isKeyWindow]
			: gaugeShouldSkipActivation([window isVisible], [NSApp isActive], [window isKeyWindow]);
		if (!healed && skip) {
			return 0;
		}
		gaugePresentPopoverWindow(window);
		if (gaugeWindowNeedsSpaceRebind(window)) {
			gaugeRebindPopoverToActiveSpace(window);
		}
		return 1;
	}
}

static int gaugeReadBoolSelector(id obj, NSString *selName) {
	if (!obj) {
		return -1;
	}
	SEL sel = NSSelectorFromString(selName);
	if (![obj respondsToSelector:sel]) {
		return -1;
	}
	return ((BOOL (*)(id, SEL))objc_msgSend)(obj, sel) ? 1 : 0;
}

static int gaugeRead60FPSCapOnPreferences(WKPreferences *prefs) {
	if (!prefs) {
		return -1;
	}
	NSString *targetKey = @"PreferPageRenderingUpdatesNear60FPSEnabled";
	SEL keySel = NSSelectorFromString(@"key");
	struct {
		NSString *listSelName;
		NSString *isSelName;
	} variants[2] = {
		{ @"_features", @"_isEnabledForFeature:" },
		{ @"_experimentalFeatures", @"_isEnabledForExperimentalFeature:" },
	};
	Class prefsClass = [WKPreferences class];
	for (int i = 0; i < 2; i++) {
		SEL listSel = NSSelectorFromString(variants[i].listSelName);
		SEL isSel = NSSelectorFromString(variants[i].isSelName);
		if (![prefsClass respondsToSelector:listSel] || ![prefs respondsToSelector:isSel]) {
			continue;
		}
		NSArray *features = ((id (*)(id, SEL))objc_msgSend)(prefsClass, listSel);
		if (![features isKindOfClass:[NSArray class]]) {
			continue;
		}
		for (id feature in features) {
			if (![feature respondsToSelector:keySel]) {
				continue;
			}
			id key = ((id (*)(id, SEL))objc_msgSend)(feature, keySel);
			if ([key isKindOfClass:[NSString class]] && [(NSString *)key isEqualToString:targetKey]) {
				return ((BOOL (*)(id, SEL, id))objc_msgSend)(prefs, isSel, feature) ? 1 : 0;
			}
		}
	}
	return -1;
}

static void gaugeProbe60FPSCapToggle(int *beforeOut, int *afterOut, int *okOut) {
	@autoreleasepool {
		WKPreferences *prefs = [[WKPreferences alloc] init];
		*beforeOut = gaugeRead60FPSCapOnPreferences(prefs);
		*okOut = gaugeDisable60FPSCapOnPreferences(prefs);
		*afterOut = gaugeRead60FPSCapOnPreferences(prefs);
		[prefs release];
	}
}

static void gaugeProbeWebViewOverscrollDisable(
	int *rbBefore, int *rbAfter,
	int *bvBefore, int *bvAfter,
	int *bhBefore, int *bhAfter,
	int *appliedOut
) {
	@autoreleasepool {
		WKWebView *webView = [[WKWebView alloc] initWithFrame:NSMakeRect(0, 0, 320, 240)];
		*rbBefore = gaugeReadBoolSelector(webView, @"_rubberBandingEnabled");
		*bvBefore = gaugeReadBoolSelector(webView, @"_alwaysBounceVertical");
		*bhBefore = gaugeReadBoolSelector(webView, @"_alwaysBounceHorizontal");
		*appliedOut = gaugeDisableWebViewOverscroll(webView);
		*rbAfter = gaugeReadBoolSelector(webView, @"_rubberBandingEnabled");
		*bvAfter = gaugeReadBoolSelector(webView, @"_alwaysBounceVertical");
		*bhAfter = gaugeReadBoolSelector(webView, @"_alwaysBounceHorizontal");
		[webView release];
	}
}

static void gaugeProbeActivationSelectors(int *appRespondsOut, int *winRespondsOut) {
	BOOL hasActivate = [[NSApplication class] instancesRespondToSelector:@selector(activate)] ||
		[[NSApplication class] instancesRespondToSelector:@selector(activateIgnoringOtherApps:)];
	*appRespondsOut = hasActivate ? 1 : 0;
	*winRespondsOut = [[NSWindow class] instancesRespondToSelector:@selector(makeKeyAndOrderFront:)] ? 1 : 0;
}

static void gaugeProbePopoverWindowProperties(
	int *animNoneOut,
	int *hasAllSpacesOut,
	int *hasFullScreenAuxOut,
	int *hasStationaryOut,
	int *hasIgnoresCycleOut,
	int *hiddenActivateOut
) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 372, 480)
			styleMask:NSWindowStyleMaskBorderless
			backing:NSBackingStoreBuffered
			defer:NO];
		// Start with Wails' default FullScreenPrimary to verify replacement.
		[w setCollectionBehavior:NSWindowCollectionBehaviorFullScreenPrimary];
		[w setAnimationBehavior:NSWindowAnimationBehaviorDocumentWindow];
		gaugeEnforcePopoverWindowProperties(w, YES);

		NSWindowCollectionBehavior cb = [w collectionBehavior];
		*animNoneOut = ([w animationBehavior] == NSWindowAnimationBehaviorNone) ? 1 : 0;
		*hasAllSpacesOut = ((cb & NSWindowCollectionBehaviorCanJoinAllSpaces) != 0) ? 1 : 0;
		*hasFullScreenAuxOut = ((cb & NSWindowCollectionBehaviorFullScreenAuxiliary) != 0 &&
			(cb & NSWindowCollectionBehaviorFullScreenPrimary) == 0) ? 1 : 0;
		*hasStationaryOut = ((cb & NSWindowCollectionBehaviorStationary) != 0) ? 1 : 0;
		*hasIgnoresCycleOut = ((cb & NSWindowCollectionBehaviorIgnoresCycle) != 0) ? 1 : 0;
		*hiddenActivateOut = gaugeActivatePopoverIfVisible((__bridge void *)w);
		[w release];
	}
}

static int gaugeProbeShouldSkipActivation(int isVisible, int appActive, int winKey) {
	return gaugeShouldSkipActivation(isVisible != 0, appActive != 0, winKey != 0) ? 1 : 0;
}

static void gaugeProbeHealFrame(
	double fx, double fy, double fw, double fh,
	const double *screenRects, const double *visibleRects, int count,
	double cx, double cy,
	double *outX, double *outY, double *outW, double *outH, int *healedOut
) {
	NSRect *sf = count > 0 ? (NSRect *)calloc((size_t)count, sizeof(NSRect)) : NULL;
	NSRect *vf = count > 0 ? (NSRect *)calloc((size_t)count, sizeof(NSRect)) : NULL;
	for (int i = 0; i < count; i++) {
		sf[i] = NSMakeRect(screenRects[i*4], screenRects[i*4+1], screenRects[i*4+2], screenRects[i*4+3]);
		vf[i] = NSMakeRect(visibleRects[i*4], visibleRects[i*4+1], visibleRects[i*4+2], visibleRects[i*4+3]);
	}
	BOOL healed = NO;
	NSRect res = gaugeHealFrameForScreens(NSMakeRect(fx, fy, fw, fh), sf, vf, count, NSMakePoint(cx, cy), &healed);
	free(sf);
	free(vf);
	*outX = res.origin.x;
	*outY = res.origin.y;
	*outW = res.size.width;
	*outH = res.size.height;
	*healedOut = healed ? 1 : 0;
}

static void gaugeProbeSpaceRebindPreservesBehavior(int *okOut, int *hasStationaryOut) {
	@autoreleasepool {
		NSWindow *w = [[NSWindow alloc]
			initWithContentRect:NSMakeRect(0, 0, 372, 480)
			styleMask:NSWindowStyleMaskBorderless
			backing:NSBackingStoreBuffered
			defer:NO];
		gaugeEnforcePopoverWindowProperties(w, NO);
		gaugeRebindPopoverToActiveSpace(w);
		NSWindowCollectionBehavior cb = [w collectionBehavior];
		*okOut = (cb == gaugePopoverCollectionBehavior()) ? 1 : 0;
		*hasStationaryOut = ((cb & NSWindowCollectionBehaviorStationary) != 0) ? 1 : 0;
		[w orderOut:nil];
		[w release];
	}
}
*/
import "C"

import (
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func configureNativePopoverWebView(nativeWindow unsafe.Pointer) (found, refreshUnlocked bool, overscrollApplied int) {
	if nativeWindow == nil {
		return false, false, 0
	}
	var unlocked, overscroll C.int
	ok := C.gaugeConfigurePopoverWebView(nativeWindow, &unlocked, &overscroll)
	return ok != 0, unlocked != 0, int(overscroll)
}

func ensureNativePopoverWindowProperties(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.gaugeEnsurePopoverWindowProperties(nativeWindow) != 0
}

func activateNativePopover(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.gaugeActivatePopover(nativeWindow) != 0
}

func activateNativePopoverIfVisible(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.gaugeActivatePopoverIfVisible(nativeWindow) != 0
}

func healVisibleNativePopover(nativeWindow unsafe.Pointer) bool {
	if nativeWindow == nil {
		return false
	}
	return C.gaugeHealVisiblePopover(nativeWindow) != 0
}

func probeHighRefreshRateToggle() (before, after int, ok bool) {
	var b, a, o C.int
	C.gaugeProbe60FPSCapToggle(&b, &a, &o)
	return int(b), int(a), o != 0
}

type overscrollProbeResult struct {
	rubberBandBefore, rubberBandAfter int
	bounceVBefore, bounceVAfter       int
	bounceHBefore, bounceHAfter       int
	applied                           int
}

func probeWebViewOverscrollDisable() overscrollProbeResult {
	var rbB, rbA, bvB, bvA, bhB, bhA, applied C.int
	C.gaugeProbeWebViewOverscrollDisable(&rbB, &rbA, &bvB, &bvA, &bhB, &bhA, &applied)
	return overscrollProbeResult{
		rubberBandBefore: int(rbB),
		rubberBandAfter:  int(rbA),
		bounceVBefore:    int(bvB),
		bounceVAfter:     int(bvA),
		bounceHBefore:    int(bhB),
		bounceHAfter:     int(bhA),
		applied:          int(applied),
	}
}

func probeActivationSelectors() (appResponds, winResponds bool) {
	var appOK, winOK C.int
	C.gaugeProbeActivationSelectors(&appOK, &winOK)
	return appOK != 0, winOK != 0
}

type popoverWindowProbeResult struct {
	animNone       bool
	hasAllSpaces   bool
	hasFullScreen  bool
	hasStationary  bool
	hasIgnoreCycle bool
	hiddenActivate bool
}

func probePopoverWindowProperties() popoverWindowProbeResult {
	var animNone, allSpaces, fullScreen, stationary, ignoreCycle, hiddenAct C.int
	C.gaugeProbePopoverWindowProperties(&animNone, &allSpaces, &fullScreen, &stationary, &ignoreCycle, &hiddenAct)
	return popoverWindowProbeResult{
		animNone:       animNone != 0,
		hasAllSpaces:   allSpaces != 0,
		hasFullScreen:  fullScreen != 0,
		hasStationary:  stationary != 0,
		hasIgnoreCycle: ignoreCycle != 0,
		hiddenActivate: hiddenAct != 0,
	}
}

func probeShouldSkipActivation(isVisible, appActive, winKey bool) bool {
	b2i := func(v bool) C.int {
		if v {
			return 1
		}
		return 0
	}
	return C.gaugeProbeShouldSkipActivation(b2i(isVisible), b2i(appActive), b2i(winKey)) != 0
}

type rect4 struct {
	x, y, w, h float64
}

func probeHealFrame(frame rect4, screens, visibles []rect4, cursorX, cursorY float64) (rect4, bool) {
	n := len(screens)
	var sFlat, vFlat []C.double
	var sPtr, vPtr *C.double
	if n > 0 {
		sFlat = make([]C.double, n*4)
		vFlat = make([]C.double, n*4)
		for i := 0; i < n; i++ {
			sFlat[i*4+0] = C.double(screens[i].x)
			sFlat[i*4+1] = C.double(screens[i].y)
			sFlat[i*4+2] = C.double(screens[i].w)
			sFlat[i*4+3] = C.double(screens[i].h)
			vFlat[i*4+0] = C.double(visibles[i].x)
			vFlat[i*4+1] = C.double(visibles[i].y)
			vFlat[i*4+2] = C.double(visibles[i].w)
			vFlat[i*4+3] = C.double(visibles[i].h)
		}
		sPtr = &sFlat[0]
		vPtr = &vFlat[0]
	}
	var ox, oy, ow, oh C.double
	var healed C.int
	C.gaugeProbeHealFrame(
		C.double(frame.x), C.double(frame.y), C.double(frame.w), C.double(frame.h),
		sPtr, vPtr, C.int(n),
		C.double(cursorX), C.double(cursorY),
		&ox, &oy, &ow, &oh, &healed,
	)
	return rect4{float64(ox), float64(oy), float64(ow), float64(oh)}, healed != 0
}

func probeSpaceRebindPreservesBehavior() (ok, hasStationary bool) {
	var okC, statC C.int
	C.gaugeProbeSpaceRebindPreservesBehavior(&okC, &statC)
	return okC != 0, statC != 0
}

func attachPopoverWebViewConfig(app *application.App, popover *application.WebviewWindow) func() {
	var done atomic.Bool
	applyNow := func() {
		if popover == nil {
			return
		}
		nw := popover.NativeWindow()
		if nw == nil {
			return
		}
		if done.Load() {
			ensureNativePopoverWindowProperties(nw)
			return
		}
		found, _, _ := configureNativePopoverWebView(nw)
		if found {
			done.Store(true)
		}
	}
	tryConfigure := func() {
		application.InvokeAsync(applyNow)
	}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		tryConfigure()
	})
	popover.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			applyNow()
			if popover != nil {
				healVisibleNativePopover(popover.NativeWindow())
			}
		})
	})
	return applyNow
}

var popoverPresentGen atomic.Uint64

func presentPopover(tray *application.SystemTray, popover *application.WebviewWindow, ensureConfigured func(), followUpDelay time.Duration) {
	if tray == nil || popover == nil {
		return
	}
	gen := popoverPresentGen.Add(1)
	application.InvokeAsync(func() {
		if ensureConfigured != nil {
			ensureConfigured()
		}
		tray.ShowWindow()
		// tray.ShowWindow already positions and orders front; ensure macOS 14+
		// cooperative activation only if the window is not already active + key.
		activateNativePopoverIfVisible(popover.NativeWindow())
	})
	if followUpDelay > 0 {
		time.AfterFunc(followUpDelay, func() {
			if popoverPresentGen.Load() != gen {
				return
			}
			application.InvokeAsync(func() {
				if popoverPresentGen.Load() != gen {
					return
				}
				activateNativePopoverIfVisible(popover.NativeWindow())
			})
		})
	}
}
