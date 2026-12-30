package imaging

import (
	"image"
	"image/color"
	"math"
	"os"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
)

func loadTTFFont(bold bool) (*opentype.Font, error) {
	// Prefer crisp system TrueType fonts with broad Unicode/Cyrillic coverage across macOS, Linux, and Windows.
	var candidates []string
	if bold {
		candidates = []string{
			"/System/Library/Fonts/Supplemental/Arial Bold.ttf",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
			"/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf",
			`C:\Windows\Fonts\arialbd.ttf`,
			`C:\Windows\Fonts\segoeuib.ttf`,
		}
	} else {
		candidates = []string{
			"/System/Library/Fonts/Supplemental/Arial.ttf",
			"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf",
			"/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf",
			"/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf",
			`C:\Windows\Fonts\arial.ttf`,
			`C:\Windows\Fonts\segoeui.ttf`,
		}
	}
	for _, p := range candidates {
		if data, err := os.ReadFile(p); err == nil {
			if f, err := opentype.Parse(data); err == nil {
				return f, nil
			}
		}
	}
	// Built-in pure-Go fallback font (embedded in binary, zero external dependencies).
	if bold {
		return opentype.Parse(gobold.TTF)
	}
	return opentype.Parse(goregular.TTF)
}

// RenderText renders UTF-8 text (including Cyrillic) in pure Go across macOS, Linux, and Windows.
func RenderText(text string, width, fontSize int, bold bool, align string) (image.Image, error) {
	if width <= 0 {
		width = proto.DefaultWidthDots
	}
	if fontSize <= 0 {
		fontSize = 32
	}

	ttf, err := loadTTFFont(bold)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{
		Size:    float64(fontSize),
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		return nil, err
	}
	defer face.Close()

	const pad = 18
	maxW := fixed.I(width - pad*2)

	var lines []string
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	for _, para := range strings.Split(normalized, "\n") {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		words := strings.Split(para, " ")
		cur := ""
		for _, w := range words {
			trial := w
			if cur != "" {
				trial = cur + " " + w
			}
			if font.MeasureString(face, trial) <= maxW {
				cur = trial
				continue
			}
			if cur != "" {
				lines = append(lines, cur)
			}
			if font.MeasureString(face, w) > maxW {
				chunk := ""
				for _, r := range w {
					next := chunk + string(r)
					if font.MeasureString(face, next) <= maxW {
						chunk = next
					} else {
						if chunk != "" {
							lines = append(lines, chunk)
						}
						chunk = string(r)
					}
				}
				cur = chunk
			} else {
				cur = w
			}
		}
		if cur != "" {
			lines = append(lines, cur)
		}
	}
	if len(lines) == 0 {
		lines = []string{" "}
	}

	metrics := face.Metrics()
	ascent := metrics.Ascent.Ceil()
	lineH := int(math.Round(float64(fontSize) * 1.28))
	if mH := (metrics.Ascent + metrics.Descent).Ceil() + 4; mH > lineH {
		lineH = mH
	}
	totalH := maxInt(64, pad*2+lineH*len(lines))

	img := image.NewGray(image.Rect(0, 0, width, totalH))
	for i := range img.Pix {
		img.Pix[i] = 255
	}

	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(color.Black),
		Face: face,
	}

	for i, ln := range lines {
		lw := font.MeasureString(face, ln).Ceil()
		x := pad
		switch strings.ToLower(align) {
		case "center":
			x = (width - lw) / 2
		case "right":
			x = width - pad - lw
		}
		if x < pad {
			x = pad
		}
		y := pad + i*lineH + ascent
		d.Dot = fixed.P(x, y)
		d.DrawString(ln)
	}

	return img, nil
}
