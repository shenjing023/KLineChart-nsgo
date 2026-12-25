package raster

import (
	"image"
	"image/png"
	"io"
	"sync"
)

type pngBufferPool struct{ pool sync.Pool }

func (p *pngBufferPool) Get() *png.EncoderBuffer {
	if v := p.pool.Get(); v != nil {
		return v.(*png.EncoderBuffer)
	}
	return new(png.EncoderBuffer)
}
func (p *pngBufferPool) Put(b *png.EncoderBuffer) { p.pool.Put(b) }

var encoderBuffers pngBufferPool

// EncodePNG keeps standard-library pixel/alpha semantics while reusing encoder
// scratch. Compression selection follows measured output size/time tradeoffs.
func EncodePNG(dst io.Writer, img image.Image) error {
	encoder := png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &encoderBuffers}
	return encoder.Encode(dst, img)
}
