package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestResizeCoverJPEG_DownscalesLargePNG(t *testing.T) {
	srcImg := image.NewNRGBA(image.Rect(0, 0, 1000, 1500))
	for y := 0; y < 1500; y++ {
		for x := 0; x < 1000; x++ {
			srcImg.SetNRGBA(x, y, color.NRGBA{R: uint8(x % 256), G: uint8(y % 256), B: 180, A: 200})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, srcImg); err != nil {
		t.Fatal(err)
	}

	out, ext := ResizeCoverJPEG(pngBuf.Bytes(), ".png", DefaultCoverMaxWidth)
	if ext != ".jpg" {
		t.Fatalf("got ext %q, want .jpg", ext)
	}
	if len(out) >= pngBuf.Len() {
		t.Errorf("expected JPEG (%d bytes) to be smaller than PNG (%d bytes)", len(out), pngBuf.Len())
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("DecodeConfig on resized output failed: %v", err)
	}
	if format != "jpeg" {
		t.Errorf("got format %q, want jpeg", format)
	}
	if cfg.Width != 360 || cfg.Height != 540 {
		t.Errorf("got dimensions %dx%d, want 360x540", cfg.Width, cfg.Height)
	}
}

func TestResizeCoverJPEG_FallbackOnInvalidBytes(t *testing.T) {
	raw := []byte{0xFF, 0xD8, 0xFF, 0xE0}
	out, ext := ResizeCoverJPEG(raw, ".jpg", 360)
	if ext != ".jpg" || !bytes.Equal(out, raw) {
		t.Errorf("expected graceful fallback returning original bytes")
	}
}

func TestResizeCoverJPEG_KeepsSmallJPEG(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}

	out, ext := ResizeCoverJPEG(buf.Bytes(), ".jpg", 360)
	if ext != ".jpg" {
		t.Errorf("got ext %q, want .jpg", ext)
	}
	w, h, ok := ImageDimensions(out)
	if !ok || w != 200 || h != 300 {
		t.Errorf("unexpected dimensions: %dx%d (ok=%v)", w, h, ok)
	}
}
