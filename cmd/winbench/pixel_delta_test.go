package main

import (
	"encoding/json"
	"testing"
)

func TestPixelDeltaMatchesProbe(t *testing.T) {
	const width = 3
	before := make([]byte, 4*width*4)
	after := make([]byte, len(before))
	after[3] = 255
	copy(after[4:], []byte{3, 3, 3})
	copy(after[8:], []byte{3, 3, 4})
	for _, i := range []int{3, 4, 6, 7, 8} {
		before[i*4] = 10
	}
	for _, stride := range []int{1, 2, 3, 4} {
		got := measurePixelDelta(before, after, width, 2, stride)
		want := pixelDelta{
			ChangedPixels:  6,
			ChangedRows:    3,
			QualifiedRows:  2,
			SampledChanges: changedPixels(before, after, stride),
		}
		if got != want || got.QualifiedRows != changedRows(before, after, width, 2) {
			t.Fatalf("stride %d: got %+v, want %+v", stride, got, want)
		}
	}
}

func TestPixelDeltaUsesCompleteRows(t *testing.T) {
	before, after := make([]byte, 16), make([]byte, 12)
	after[8] = 255
	for _, width := range []int{0, 2, 4} {
		if got := measurePixelDelta(before, after, width, 1, 2); got != (pixelDelta{}) {
			t.Fatalf("width %d: unexpected changes %+v", width, got)
		}
	}
}

func TestPixelDeltaZeroIsExplicit(t *testing.T) {
	pixels := make([]byte, 12)
	got, err := json.Marshal(measurePixelDelta(pixels, pixels, 3, 1, 2))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"changed_pixels":0,"changed_rows":0,"qualified_rows":0,"sampled_changes":0}`
	if string(got) != want {
		t.Fatalf("zero delta: got %s, want %s", got, want)
	}
}
