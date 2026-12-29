package management

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"math"
)

// Every input is decoded and re-encoded: extension/MIME claims and metadata are ignored.
func ProcessCatalogImage(raw []byte) ([]byte, int, int, error) {
	if len(raw) == 0 || len(raw) > 10000000 {
		return nil, 0, 0, &Problem{Status: 422, Code: "INVALID_IMAGE", Key: "errors.invalid_image.size_invalid"}
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 24000000 {
		return nil, 0, 0, &Problem{Status: 422, Code: "INVALID_IMAGE", Key: "errors.invalid_image.format_invalid"}
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, &Problem{Status: 422, Code: "INVALID_IMAGE", Key: "errors.invalid_image.processing_failed"}
	}
	width, height := cfg.Width, cfg.Height
	if width > 1600 || height > 1600 {
		ratio := math.Min(1600/float64(width), 1600/float64(height))
		width = int(float64(width) * ratio)
		height = int(float64(height) * ratio)
		if width < 1 {
			width = 1
		}
		if height < 1 {
			height = 1
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	bounds := src.Bounds()
	// Bilinear sampling keeps the standard-library local adapter dependency-free.
	for y := 0; y < height; y++ {
		sy := (float64(y)+0.5)*float64(cfg.Height)/float64(height) - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= cfg.Height {
			y1 = cfg.Height - 1
		}
		fy := sy - float64(y0)
		for x := 0; x < width; x++ {
			sx := (float64(x)+0.5)*float64(cfg.Width)/float64(width) - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= cfg.Width {
				x1 = cfg.Width - 1
			}
			fx := sx - float64(x0)
			a := opaqueWhite(src.At(bounds.Min.X+x0, bounds.Min.Y+y0))
			b := opaqueWhite(src.At(bounds.Min.X+x1, bounds.Min.Y+y0))
			c := opaqueWhite(src.At(bounds.Min.X+x0, bounds.Min.Y+y1))
			d := opaqueWhite(src.At(bounds.Min.X+x1, bounds.Min.Y+y1))
			mix := func(a, b, c, d uint8) uint8 {
				return uint8(math.Round((1-fy)*((1-fx)*float64(a)+fx*float64(b)) + fy*((1-fx)*float64(c)+fx*float64(d))))
			}
			dst.SetRGBA(x, y, color.RGBA{mix(a.R, b.R, c.R, d.R), mix(a.G, b.G, c.G, d.G), mix(a.B, b.B, c.B, d.B), 255})
		}
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), width, height, nil
}
func opaqueWhite(c color.Color) color.RGBA {
	r, g, b, a := c.RGBA()
	return color.RGBA{uint8((r + 65535 - a) >> 8), uint8((g + 65535 - a) >> 8), uint8((b + 65535 - a) >> 8), 255}
}
