//go:build darwin && cgo && !purego

package main

import (
	"os"
	goruntime "runtime"
	"testing"
)

var mainThreadTasks = make(chan func())

func init() {
	goruntime.LockOSThread()
}

func TestMain(m *testing.M) {
	done := make(chan int, 1)
	go func() {
		done <- m.Run()
	}()
	for {
		select {
		case fn := <-mainThreadTasks:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func runOnMainThread(fn func()) {
	done := make(chan struct{})
	mainThreadTasks <- func() {
		defer close(done)
		fn()
	}
	<-done
}

func TestConfigureNativePopoverWebView(t *testing.T) {
	if found, _, _ := configureNativePopoverWebView(nil); found {
		t.Fatal("expected nil window handle to return found=false")
	}

	var before, after int
	var ok bool
	runOnMainThread(func() {
		before, after, ok = probeHighRefreshRateToggle()
	})
	if before == -1 {
		t.Skip("WebKit PreferPageRenderingUpdatesNear60FPSEnabled feature not exposed on this macOS version")
	}
	if before != 1 {
		t.Fatalf("expected 60fps cap enabled by default, got %d", before)
	}
	if !ok {
		t.Fatal("expected 60fps cap disable helper to succeed")
	}
	if after != 0 {
		t.Fatalf("expected 60fps cap disabled after toggle, got %d", after)
	}
}

func TestDisableNativePopoverOverscroll(t *testing.T) {
	var res overscrollProbeResult
	runOnMainThread(func() {
		res = probeWebViewOverscrollDisable()
	})
	if res.rubberBandBefore == -1 && res.bounceVBefore == -1 && res.bounceHBefore == -1 {
		t.Skip("WKWebView rubber-banding SPI not exposed on this macOS version")
	}
	if res.applied == 0 {
		t.Fatal("expected at least one overscroll flag to be disabled")
	}
	if res.rubberBandBefore != -1 && res.rubberBandAfter != 0 {
		t.Fatalf("expected _rubberBandingEnabled=0 after disable, got %d", res.rubberBandAfter)
	}
	if res.bounceVBefore != -1 && res.bounceVAfter != 0 {
		t.Fatalf("expected _alwaysBounceVertical=0 after disable, got %d", res.bounceVAfter)
	}
	if res.bounceHBefore != -1 && res.bounceHAfter != 0 {
		t.Fatalf("expected _alwaysBounceHorizontal=0 after disable, got %d", res.bounceHAfter)
	}
}

func TestActivateNativePopoverSafetyAndSelectors(t *testing.T) {
	if activateNativePopover(nil) {
		t.Fatal("expected nil window handle to return false")
	}
	if activateNativePopoverIfVisible(nil) {
		t.Fatal("expected nil window handle to return false")
	}
	var appOK, winOK bool
	runOnMainThread(func() {
		appOK, winOK = probeActivationSelectors()
	})
	if !appOK {
		t.Fatal("expected NSApplication to respond to activate/activateIgnoringOtherApps:")
	}
	if !winOK {
		t.Fatal("expected NSWindow to respond to makeKeyAndOrderFront:")
	}
}

func TestPopoverWindowPropertiesAndShortCircuit(t *testing.T) {
	if ensureNativePopoverWindowProperties(nil) {
		t.Fatal("expected nil window handle to return false")
	}

	var res popoverWindowProbeResult
	runOnMainThread(func() {
		res = probePopoverWindowProperties()
	})
	if !res.animNone {
		t.Fatal("expected popover animationBehavior to be NSWindowAnimationBehaviorNone")
	}
	if !res.hasAllSpaces {
		t.Fatal("expected popover collectionBehavior to include CanJoinAllSpaces")
	}
	if !res.hasFullScreen {
		t.Fatal("expected popover collectionBehavior to include FullScreenAuxiliary without FullScreenPrimary")
	}
	if res.hasStationary {
		t.Fatal("expected popover collectionBehavior to omit Stationary (prevents SkyLight stale-Space pinning)")
	}
	if !res.hasIgnoreCycle {
		t.Fatal("expected popover collectionBehavior to include IgnoresCycle")
	}
	if res.hiddenActivate {
		t.Fatal("expected activateNativePopoverIfVisible to short-circuit on hidden window")
	}

	cases := []struct {
		name      string
		isVisible bool
		appActive bool
		winKey    bool
		wantSkip  bool
	}{
		{"hidden", false, false, false, true},
		{"hidden_even_if_active_key", false, true, true, true},
		{"visible_active_and_key", true, true, true, true},
		{"visible_inactive_not_key", true, false, false, false},
		{"visible_inactive_key", true, false, true, false},
		{"visible_active_not_key", true, true, false, false},
	}
	for _, tc := range cases {
		if got := probeShouldSkipActivation(tc.isVisible, tc.appActive, tc.winKey); got != tc.wantSkip {
			t.Fatalf("%s: shouldSkipActivation(%v,%v,%v) = %v, want %v", tc.name, tc.isVisible, tc.appActive, tc.winKey, got, tc.wantSkip)
		}
	}
}

func TestPopoverOffScreenHealAndSpaceRebind(t *testing.T) {
	if healVisibleNativePopover(nil) {
		t.Fatal("expected nil window handle to return false")
	}

	screens := []rect4{
		{0, 0, 1440, 900},
		{1440, 0, 1920, 1080},
	}
	visibles := []rect4{
		{0, 48, 1440, 828},
		{1440, 0, 1920, 1055},
	}

	// Already on primary screen -> unchanged.
	onPrimary := rect4{1000, 380, 372, 480}
	got, healed := probeHealFrame(onPrimary, screens, visibles, 1200, 890)
	if healed || got != onPrimary {
		t.Fatalf("expected on-primary frame unchanged, got %+v (healed=%v)", got, healed)
	}

	// Already on secondary screen -> unchanged.
	onSecondary := rect4{2800, 500, 372, 480}
	got, healed = probeHealFrame(onSecondary, screens, visibles, 3000, 1070)
	if healed || got != onSecondary {
		t.Fatalf("expected on-secondary frame unchanged, got %+v (healed=%v)", got, healed)
	}

	// Disconnected third monitor -> pulled onto cursor's secondary screen below menu bar.
	disconnected := rect4{4200, 400, 372, 480}
	got, healed = probeHealFrame(disconnected, screens, visibles, 3100, 1072)
	if !healed {
		t.Fatal("expected off-screen popover frame to be healed")
	}
	if got.x < visibles[1].x || got.x+got.w > visibles[1].x+visibles[1].w {
		t.Fatalf("expected healed x within secondary visibleFrame, got %+v", got)
	}
	if got.y < visibles[1].y || got.y+got.h > visibles[1].y+visibles[1].h {
		t.Fatalf("expected healed y within secondary visibleFrame, got %+v", got)
	}

	// Barely peeking (<48pt visible) -> pulled back onto primary screen.
	peeking := rect4{-360, 380, 372, 480}
	got, healed = probeHealFrame(peeking, screens, visibles, 1200, 890)
	if !healed {
		t.Fatal("expected barely-visible peeking popover to be healed")
	}
	if got.x < visibles[0].x || got.x+got.w > visibles[0].x+visibles[0].w {
		t.Fatalf("expected healed x within primary visibleFrame, got %+v", got)
	}

	// Empty screen list -> no-op.
	got, healed = probeHealFrame(disconnected, nil, nil, 0, 0)
	if healed || got != disconnected {
		t.Fatalf("expected empty screen list to leave frame unchanged, got %+v (healed=%v)", got, healed)
	}

	// Real NSWindow Space rebind must not throw and must preserve canonical collectionBehavior.
	var rebindOK, hasStationary bool
	runOnMainThread(func() {
		rebindOK, hasStationary = probeSpaceRebindPreservesBehavior()
	})
	if !rebindOK {
		t.Fatal("expected Space rebind to restore canonical popover collectionBehavior")
	}
	if hasStationary {
		t.Fatal("expected Space rebind never to re-introduce Stationary")
	}
}
