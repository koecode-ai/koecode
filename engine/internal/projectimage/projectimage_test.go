// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package projectimage

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func solid(w, h int, c color.Color) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The app's own files (PNGs of 128, 256 or 512 pixels) are kept byte for
// byte.
func TestNormalizeKeepsTheAppsPNGs(t *testing.T) {
	for _, side := range []int{128, 256, 512} {
		in := encodePNG(t, solid(side, side, color.NRGBA{R: 200, G: 10, B: 10, A: 255}))
		out, err := Normalize(in)
		if err != nil || !bytes.Equal(out, in) {
			t.Fatalf("%d px: changed (%v)", side, err)
		}
	}
}

// A larger picture, or one in another format, is scaled down to fit the
// square (never up), centred on a transparent canvas, as a PNG.
func TestNormalizeFitsTheSquare(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, solid(2000, 1000, color.NRGBA{G: 255, A: 255}), nil); err != nil {
		t.Fatal(err)
	}
	out, err := Normalize(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	if b := img.Bounds(); b.Dx() != Side || b.Dy() != Side {
		t.Fatalf("size %v", b)
	}
	if _, _, _, a := img.At(Side/2, 10).RGBA(); a != 0 {
		t.Fatalf("the band above the picture is not transparent: alpha %d", a)
	}
	if r, g, b, a := img.At(Side/2, Side/2).RGBA(); a>>8 != 255 || g>>8 < 240 || r>>8 > 15 || b>>8 > 15 {
		t.Fatalf("centre %d %d %d %d", r>>8, g>>8, b>>8, a>>8)
	}
	if len(out) > MaxBytes {
		t.Fatalf("%d bytes", len(out))
	}

	// A small GIF-like picture is not scaled up.
	small, err := Normalize(func() []byte {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, solid(40, 20, color.White), nil)
		return b.Bytes()
	}())
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(small)); err != nil || cfg.Width != 40 || cfg.Height != 40 {
		t.Fatalf("small: %+v %v", cfg, err)
	}
}

func TestNormalizeRefusesWhatIsNotAPicture(t *testing.T) {
	broken := encodePNG(t, solid(64, 64, color.Black))
	broken = broken[:len(broken)/2]
	huge := encodePNG(t, image.NewGray(image.Rect(0, 0, MaxSource+1, 1)))
	for name, in := range map[string][]byte{"text": []byte("no es una imagen"), "empty": nil, "cut": broken, "too wide": huge} {
		if _, err := Normalize(in); !errors.Is(err, ErrNotImage) {
			t.Errorf("%s: %v, want ErrNotImage", name, err)
		}
	}
}

func TestHash(t *testing.T) {
	if got := Hash([]byte("abc")); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatal(got)
	}
}
