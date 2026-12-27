// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package projectimage turns a picture into a project's picture as the
// engine keeps it (KoeWire `ProjectImage`): a PNG of at most Side × Side pixels,
// small enough to travel in one frame.
//
// The pictures imported from the Mac app are PNGs of 128, 256 or 512 pixels:
// those are kept byte for byte. Anything else is decoded, scaled down to fit
// the square (never up) with an area average, centred on a transparent canvas
// and encoded as PNG.
package projectimage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // decoders for image.Decode
	_ "image/jpeg"
	"image/png"
)

const (
	// Side is the largest side of a kept picture, in pixels.
	Side = 512
	// MaxSource is the largest side of a picture the engine reads.
	MaxSource = 8192
	// MaxBytes is the largest PNG kept: project.image answers it in one
	// frame (welcome.max_frame_bytes is 1 MiB).
	MaxBytes = 900 << 10
)

// ErrNotImage is a picture the engine does not read: not PNG, JPEG or GIF,
// broken, or larger than MaxSource on a side.
var ErrNotImage = errors.New("projectimage: not a PNG, JPEG or GIF picture the engine reads")

// Normalize is data as the engine keeps it, or ErrNotImage.
func Normalize(data []byte) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxSource || cfg.Height > MaxSource {
		return nil, fmt.Errorf("%w: %d × %d pixels", ErrNotImage, cfg.Width, cfg.Height)
	}
	if format == "png" && cfg.Width <= Side && cfg.Height <= Side && len(data) <= MaxBytes {
		// It must decode whole, not only its header.
		if _, err := png.Decode(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrNotImage, err)
		}
		return bytes.Clone(data), nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotImage, err)
	}
	for side := Side; ; side /= 2 {
		out, err := encode(fit(src, side))
		if err != nil {
			return nil, err
		}
		if len(out) <= MaxBytes || side <= 64 {
			return out, nil
		}
	}
}

// Hash is the picture's KoeWire hash: SHA-256, lower-case hex.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func encode(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fit is src scaled down (never up) to fit side × side, centred on a
// transparent square as large as its longer side.
func fit(src image.Image, side int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if w > side || h > side {
		if w >= h {
			dw, dh = side, max(1, h*side/w)
		} else {
			dw, dh = max(1, w*side/h), side
		}
	}
	square := max(dw, dh)
	out := image.NewRGBA(image.Rect(0, 0, square, square))
	draw.Draw(out, out.Bounds(), image.Transparent, image.Point{}, draw.Src)
	ox, oy := (square-dw)/2, (square-dh)/2
	for y := range dh {
		sy0, sy1 := b.Min.Y+y*h/dh, b.Min.Y+(y+1)*h/dh
		if sy1 == sy0 {
			sy1++
		}
		for x := range dw {
			sx0, sx1 := b.Min.X+x*w/dw, b.Min.X+(x+1)*w/dw
			if sx1 == sx0 {
				sx1++
			}
			out.SetRGBA(ox+x, oy+y, average(src, sx0, sy0, sx1, sy1))
		}
	}
	return out
}

// average is the mean of src over [x0, x1) × [y0, y1), premultiplied.
func average(src image.Image, x0, y0, x1, y1 int) color.RGBA {
	var r, g, b, a, n uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			cr, cg, cb, ca := src.At(x, y).RGBA()
			r, g, b, a = r+uint64(cr), g+uint64(cg), b+uint64(cb), a+uint64(ca)
			n++
		}
	}
	// Each channel of RGBA() is at most 0xffff, so is its mean: >>8 fits.
	return color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(b / n >> 8), A: uint8(a / n >> 8)} //nolint:gosec // see above
}
