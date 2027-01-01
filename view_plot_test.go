package klinechart

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
)

func TestBitmapFitsRequiresDevicePixelAlignment(t *testing.T) {
	if !bitmapFits(core.Size{Width: 1610.4, Height: 720}, 1.25) {
		t.Fatal("float32 layout noise rejected a device-pixel-aligned bitmap")
	}
	if bitmapFits(core.Size{Width: 1279.2, Height: 720}, 1.5) {
		t.Fatal("fractional device-pixel width accepted a bitmap")
	}
}
