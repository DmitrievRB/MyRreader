package media

import (
	"bytes"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// DefaultCoverMaxWidth is the target max cover width (~360px JPEG per ADR-004).
	DefaultCoverMaxWidth = 360
	// DefaultJPEGQuality balances crisp book covers with small disk footprint.
	DefaultJPEGQuality = 85
)

// ResizeCoverJPEG decodes a cover image, scales it down proportionally to fit
// within maxWidth x (maxWidth*1.5), flattens transparency onto white, and encodes as JPEG.
// If decoding fails (e.g. unsupported format like SVG or synthetic bytes), it returns src unchanged.
func ResizeCoverJPEG(src []byte, origExt string, maxWidth int) ([]byte, string) {
	if len(src) == 0 {
		return src, origExt
	}
	if maxWidth <= 0 {
		maxWidth = DefaultCoverMaxWidth
	}
	maxHeight := maxWidth * 3 / 2

	img, format, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return src, origExt
	}

	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return src, origExt
	}

	newW, newH := fitDimensions(w, h, maxWidth, maxHeight)
	if newW == w && newH == h && strings.EqualFold(format, "jpeg") && len(src) <= 45*1024 {
		return src, ".jpg"
	}

	dst := image.NewRGBA(image.Rect(0, 0, newW, newH))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)

	if newW != w || newH != h {
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Over, nil)
	} else {
		draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Over)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: DefaultJPEGQuality}); err != nil {
		return src, origExt
	}
	return buf.Bytes(), ".jpg"
}

// ImageDimensions decodes image dimensions without decoding full pixel buffers.
func ImageDimensions(data []byte) (int, int, bool) {
	if len(data) == 0 {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func fitDimensions(w, h, maxW, maxH int) (int, int) {
	newW, newH := w, h
	if newW > maxW {
		newH = max(1, (newH*maxW)/newW)
		newW = maxW
	}
	if newH > maxH {
		newW = max(1, (newW*maxH)/newH)
		newH = maxH
	}
	return newW, newH
}
