// Package diag contains the optional WinBench measurements.
package diag

// PixelDelta describes the first rejected readback relative to the pre-input image.
type PixelDelta struct {
	ChangedPixels  int    `json:"changed_pixels"`
	ChangedRows    int    `json:"changed_rows"`
	QualifiedRows  int    `json:"qualified_rows"`
	SampledChanges int    `json:"sampled_changes"`
	Phase          string `json:"phase,omitempty"`
	Width          int    `json:"width,omitempty"`
	Height         int    `json:"height,omitempty"`
	MinRowPixels   int    `json:"min_row_pixels,omitempty"`
	Stride         int    `json:"stride,omitempty"`
}
