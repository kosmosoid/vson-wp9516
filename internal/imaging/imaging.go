package imaging

import (
	"image"
	"image/color"
	"math"

	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
)

var bayer4x4 = [4][4]float64{
	{0, 128, 32, 160},
	{192, 64, 224, 96},
	{48, 176, 16, 144},
	{240, 112, 208, 80},
}

type Options struct {
	Width      int
	Dither     string  // atkinson, floyd, bayer, threshold
	Threshold  int     // 0..255 (for threshold mode)
	Gamma      float64 // Thermal dot-gain lift (>1.0 brightens midtones so 300 DPI doesn't crush shadows; 1.0 = linear)
	Brightness float64 // -100..+100 additive shift
	Contrast   float64 // -100..+100 contrast shift
	Rotate     int     // 0, 90, 180, 270
	Invert     bool
	TrimBlank  bool
	MarginTop  float64 // mm
	FeedMM     float64 // mm trailing blank feed
}

func DefaultOptions() Options {
	return Options{
		Width:     proto.DefaultWidthDots,
		Dither:    "atkinson",
		Threshold: 128,
		Gamma:     proto.DefaultGamma,
		FeedMM:    proto.DefaultFeedMM,
	}
}

// Rasterize converts any Go image.Image into packed 1-bit MSB-first rows (1=black, 0=white)
// plus a 1-bit preview image.Gray (0=black, 255=white).
func Rasterize(src image.Image, opts Options) ([]byte, *image.Gray) {
	if opts.Width <= 0 {
		opts.Width = proto.DefaultWidthDots
	}
	if opts.Gamma <= 0 {
		opts.Gamma = 1.0
	}
	if opts.Threshold <= 0 {
		opts.Threshold = 128
	}

	// 1. Flatten alpha onto white & rotate into grayscale float buffer
	gray, w, h := toGrayscaleResized(src, opts.Width, opts.Rotate)

	// 2. Optional top/bottom blank trim
	if opts.TrimBlank && h > 24 {
		top, bot := 0, h-1
		for top < h && isRowBlank(gray[top*w:(top+1)*w]) {
			top++
		}
		for bot > top && isRowBlank(gray[bot*w:(bot+1)*w]) {
			bot--
		}
		top = maxInt(0, top-10)
		bot = minInt(h-1, bot+10)
		if bot >= top {
			h = bot - top + 1
			gray = gray[top*w : (bot+1)*w]
		}
	}

	// 3. Apply thermal dot-gain gamma, contrast, brightness, invert
	cFactor := (259.0 * (opts.Contrast + 255.0)) / (255.0 * (259.0 - opts.Contrast))
	invGamma := 1.0 / opts.Gamma
	work := make([]float64, len(gray))
	for i, lum := range gray {
		if opts.Gamma != 1.0 {
			lum = math.Pow(clamp255(lum)/255.0, invGamma) * 255.0
		}
		lum = cFactor*(lum-128.0) + 128.0 + opts.Brightness
		if opts.Invert {
			lum = 255.0 - lum
		}
		work[i] = clamp255(lum)
	}

	// 4. Dither to 1-bit (1 = black, 0 = white)
	bits := make([]uint8, w*h)
	switch opts.Dither {
	case "threshold":
		thr := float64(opts.Threshold)
		for i, v := range work {
			if v < thr {
				bits[i] = 1
			}
		}
	case "bayer":
		for y := 0; y < h; y++ {
			brow := bayer4x4[y&3]
			row := y * w
			for x := 0; x < w; x++ {
				if work[row+x] <= brow[x&3] {
					bits[row+x] = 1
				}
			}
		}
	case "floyd", "floyd-steinberg", "fs":
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				idx := row + x
				old := work[idx]
				newVal := 0.0
				if old >= 128.0 {
					newVal = 255.0
				} else {
					bits[idx] = 1
				}
				err := old - newVal
				if x+1 < w {
					work[idx+1] += err * 7.0 / 16.0
				}
				if y+1 < h {
					ny := row + w
					if x > 0 {
						work[ny+x-1] += err * 3.0 / 16.0
					}
					work[ny+x] += err * 5.0 / 16.0
					if x+1 < w {
						work[ny+x+1] += err * 1.0 / 16.0
					}
				}
			}
		}
	default: // Atkinson
		for y := 0; y < h; y++ {
			row := y * w
			for x := 0; x < w; x++ {
				idx := row + x
				old := work[idx]
				newVal := 0.0
				if old >= 128.0 {
					newVal = 255.0
				} else {
					bits[idx] = 1
				}
				err := (old - newVal) / 8.0
				if x+1 < w {
					work[idx+1] += err
				}
				if x+2 < w {
					work[idx+2] += err
				}
				if y+1 < h {
					ny := row + w
					if x > 0 {
						work[ny+x-1] += err
					}
					work[ny+x] += err
					if x+1 < w {
						work[ny+x+1] += err
					}
				}
				if y+2 < h {
					work[row+2*w+x] += err
				}
			}
		}
	}

	topPx := maxInt(0, int(math.Round(opts.MarginTop*proto.DotsPerMM)))
	botPx := maxInt(0, int(math.Round(opts.FeedMM*proto.DotsPerMM)))
	totalH := topPx + h + botPx
	stride := w / 8
	raw := make([]byte, totalH*stride)

	preview := image.NewGray(image.Rect(0, 0, w, totalH))
	for i := range preview.Pix {
		preview.Pix[i] = 255
	}

	for y := 0; y < h; y++ {
		dstY := y + topPx
		rowOff := dstY * stride
		pixOff := y * w
		prevOff := dstY * preview.Stride
		for bx := 0; bx < stride; bx++ {
			var b byte
			x0 := pixOff + bx*8
			for bit := 0; bit < 8; bit++ {
				if bits[x0+bit] != 0 {
					b |= 1 << (7 - bit)
					preview.Pix[prevOff+bx*8+bit] = 0
				}
			}
			raw[rowOff+bx] = b
		}
	}

	return raw, preview
}

func isRowBlank(row []float64) bool {
	for _, v := range row {
		if v < 242.0 {
			return false
		}
	}
	return true
}

func pixelLum(c color.Color) float64 {
	r, g, b, a := c.RGBA()
	if a == 0 {
		return 255.0
	}
	// Un-premultiply and composite onto white
	af := float64(a) / 65535.0
	rf := (float64(r)/65535.0 + (1.0 - af)) * 255.0
	gf := (float64(g)/65535.0 + (1.0 - af)) * 255.0
	bf := (float64(b)/65535.0 + (1.0 - af)) * 255.0
	return 0.299*rf + 0.587*gf + 0.114*bf
}

func toGrayscaleResized(src image.Image, targetW int, rotate int) ([]float64, int, int) {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	rot := ((rotate % 360) + 360) % 360

	// Extract rotated grayscale array
	var rw, rh int
	if rot == 90 || rot == 270 {
		rw, rh = sh, sw
	} else {
		rw, rh = sw, sh
	}
	gbuf := make([]float64, rw*rh)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			lum := pixelLum(src.At(b.Min.X+x, b.Min.Y+y))
			var dx, dy int
			switch rot {
			case 90:
				dx, dy = sh-1-y, x
			case 180:
				dx, dy = sw-1-x, sh-1-y
			case 270:
				dx, dy = y, sw-1-x
			default:
				dx, dy = x, y
			}
			gbuf[dy*rw+dx] = lum
		}
	}

	if rw == targetW {
		return gbuf, rw, rh
	}

	// Area-averaged downscale / bilinear upscale to exact targetW
	targetH := maxInt(1, int(math.Round(float64(rh)*float64(targetW)/float64(rw))))
	out := make([]float64, targetW*targetH)
	scaleX := float64(rw) / float64(targetW)
	scaleY := float64(rh) / float64(targetH)

	if scaleX > 1.0 && scaleY > 1.0 {
		// Box-filter area average for sharp downscaling
		for dy := 0; dy < targetH; dy++ {
			y0 := float64(dy) * scaleY
			y1 := float64(dy+1) * scaleY
			iy0 := int(math.Floor(y0))
			iy1 := minInt(rh-1, int(math.Ceil(y1))-1)
			for dx := 0; dx < targetW; dx++ {
				x0 := float64(dx) * scaleX
				x1 := float64(dx+1) * scaleX
				ix0 := int(math.Floor(x0))
				ix1 := minInt(rw-1, int(math.Ceil(x1))-1)
				var sum, weight float64
				for sy := iy0; sy <= iy1; sy++ {
					wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
					if wy <= 0 {
						continue
					}
					for sx := ix0; sx <= ix1; sx++ {
						wx := math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx))
						if wx <= 0 {
							continue
						}
						wgt := wx * wy
						sum += gbuf[sy*rw+sx] * wgt
						weight += wgt
					}
				}
				if weight > 0 {
					out[dy*targetW+dx] = sum / weight
				} else {
					out[dy*targetW+dx] = 255
				}
			}
		}
	} else {
		// Bilinear interpolation
		for dy := 0; dy < targetH; dy++ {
			fy := (float64(dy)+0.5)*scaleY - 0.5
			y0 := clampInt(int(math.Floor(fy)), 0, rh-1)
			y1 := clampInt(y0+1, 0, rh-1)
			wy := math.Max(0, math.Min(1, fy-float64(y0)))
			for dx := 0; dx < targetW; dx++ {
				fx := (float64(dx)+0.5)*scaleX - 0.5
				x0 := clampInt(int(math.Floor(fx)), 0, rw-1)
				x1 := clampInt(x0+1, 0, rw-1)
				wx := math.Max(0, math.Min(1, fx-float64(x0)))
				v00 := gbuf[y0*rw+x0]
				v10 := gbuf[y0*rw+x1]
				v01 := gbuf[y1*rw+x0]
				v11 := gbuf[y1*rw+x1]
				out[dy*targetW+dx] = (v00*(1-wx)+v10*wx)*(1-wy) + (v01*(1-wx)+v11*wx)*wy
			}
		}
	}
	return out, targetW, targetH
}

func StitchPages(pages []image.Image, width int, gapPx int) image.Image {
	if len(pages) == 1 {
		return pages[0]
	}
	type scaled struct {
		gray []float64
		h    int
	}
	var items []scaled
	totalH := 0
	for i, p := range pages {
		g, _, h := toGrayscaleResized(p, width, 0)
		items = append(items, scaled{gray: g, h: h})
		totalH += h
		if i > 0 {
			totalH += gapPx
		}
	}
	canvas := image.NewGray(image.Rect(0, 0, width, totalH))
	for i := range canvas.Pix {
		canvas.Pix[i] = 255
	}
	y := 0
	for _, it := range items {
		for row := 0; row < it.h; row++ {
			dstOff := (y + row) * canvas.Stride
			srcOff := row * width
			for x := 0; x < width; x++ {
				canvas.Pix[dstOff+x] = uint8(clamp255(it.gray[srcOff+x]))
			}
		}
		y += it.h + gapPx
	}
	return canvas
}

func clamp255(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
