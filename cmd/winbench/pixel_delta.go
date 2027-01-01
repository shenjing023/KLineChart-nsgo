package main

import "github.com/shenjing023/KLineChart-nsgo/cmd/winbench/diag"

type pixelDelta = diag.PixelDelta

func measurePixelDelta(before, after []byte, width, minRowPixels, stride int) pixelDelta {
	var delta pixelDelta
	pixels := min(len(before), len(after)) / 4
	if width <= 0 || width > pixels {
		return delta
	}
	end := (pixels - pixels%width) * 4
	rowBytes := width * 4
	for i := 0; i < end; i += rowBytes {
		n := changedPixels(before[i:i+rowBytes], after[i:i+rowBytes], 1)
		delta.ChangedPixels += n
		if n > 0 {
			delta.ChangedRows++
		}
		if n >= minRowPixels {
			delta.QualifiedRows++
		}
	}
	delta.SampledChanges = delta.ChangedPixels
	if stride > 1 && delta.ChangedPixels > 0 {
		delta.SampledChanges = changedPixels(before[:end], after[:end], stride)
	}
	return delta
}
