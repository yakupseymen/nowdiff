// Package imageproto renders images for terminals. It uses Unicode half
// blocks with 24-bit color, which works in every modern terminal without
// requiring a graphics protocol.
package imageproto

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const MaxPixels = 50_000_000

var ErrTooLarge = errors.New("image dimensions are too large")

type Info struct {
	Format string
	Width  int
	Height int
	Bytes  int64
}

var extensions = map[string]bool{
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".gif":  true,
	".webp": true,
	".bmp":  true,
	".tif":  true,
	".tiff": true,
}

// IsImage reports whether path looks like a supported image.
func IsImage(path string) bool {
	return extensions[strings.ToLower(filepath.Ext(path))]
}

// Render decodes data and returns half-block lines sized for a terminal cell
// area. cellsH is the number of text rows; each row holds two pixel rows.
func Render(data []byte, path string, cellsW, cellsH int, colors bool) ([]string, Info, error) {
	info := Info{Bytes: int64(len(data))}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, info, fmt.Errorf("decode image: %w", err)
	}
	info.Format = format
	info.Width = cfg.Width
	info.Height = cfg.Height
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, info, errors.New("image has no pixels")
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, info, ErrTooLarge
	}
	if !colors {
		return nil, info, nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, info, fmt.Errorf("decode image: %w", err)
	}
	lines := renderHalfBlocks(src, cellsW, cellsH)
	return lines, info, nil
}

func renderHalfBlocks(src image.Image, cellsW, cellsH int) []string {
	if cellsW < 2 || cellsH < 1 {
		return nil
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	targetW := cellsW
	targetH := cellsH * 2
	scaleW := float64(targetW) / float64(sw)
	scaleH := float64(targetH) / float64(sh)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	w := int(float64(sw) * scale)
	h := int(float64(sh) * scale)
	if w < 1 {
		w = 1
	}
	if h < 2 {
		h = 2
	}
	if w > cellsW {
		w = cellsW
	}
	if h > targetH {
		h = targetH
	}
	if h%2 != 0 {
		h--
	}
	if h < 2 {
		h = 2
	}
	if w < 1 {
		w = 1
	}

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, b, xdraw.Over, nil)

	lines := make([]string, 0, h/2)
	for y := 0; y < h; y += 2 {
		var sb strings.Builder
		sb.Grow(w * 24)
		for x := 0; x < w; x++ {
			top := blend(dst.RGBAAt(x, y))
			bottom := top
			if y+1 < h {
				bottom = blend(dst.RGBAAt(x, y+1))
			}
			fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm\x1b[48;2;%d;%d;%dm▀",
				top[0], top[1], top[2], bottom[0], bottom[1], bottom[2])
		}
		sb.WriteString("\x1b[0m")
		lines = append(lines, sb.String())
	}
	return lines
}

func blend(c color.RGBA) [3]uint8 {
	const bg = 30
	a := uint32(c.A)
	inv := 255 - a
	r := (uint32(c.R)*a + bg*inv) / 255
	g := (uint32(c.G)*a + bg*inv) / 255
	bl := (uint32(c.B)*a + bg*inv) / 255
	return [3]uint8{uint8(r), uint8(g), uint8(bl)}
}
