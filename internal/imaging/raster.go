package imaging

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
)

// RenderPDFBytes renders PDF pages to Go images across macOS, Linux, and Windows.
// Resolution order: pdftoppm (Poppler) -> mutool (MuPDF) -> Ghostscript -> macOS built-in cgpdftoraster.
func RenderPDFBytes(pdf []byte, width int) ([]image.Image, error) {
	if width <= 0 {
		width = proto.DefaultWidthDots
	}
	tmp, err := os.MkdirTemp("", "wp9516_pdf_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	inPath := filepath.Join(tmp, "input.pdf")
	outDir := filepath.Join(tmp, "pages")
	if err := os.WriteFile(inPath, pdf, 0o600); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return nil, err
	}

	// 1. Poppler pdftoppm (macOS Homebrew, Linux, Windows Scoop/Winget)
	if pdftoppm, err := exec.LookPath("pdftoppm"); err == nil {
		cmd := exec.Command(pdftoppm, "-png", "-r", "300", inPath, filepath.Join(outDir, "page"))
		if _, err := cmd.CombinedOutput(); err == nil {
			if imgs, lerr := loadPNGDir(outDir); lerr == nil && len(imgs) > 0 {
				return imgs, nil
			}
		}
	}

	// 2. MuPDF mutool
	if mutool, err := exec.LookPath("mutool"); err == nil {
		cmd := exec.Command(mutool, "draw", "-r", "300", "-o", filepath.Join(outDir, "page-%03d.png"), inPath)
		if _, err := cmd.CombinedOutput(); err == nil {
			if imgs, lerr := loadPNGDir(outDir); lerr == nil && len(imgs) > 0 {
				return imgs, nil
			}
		}
	}

	// 3. Ghostscript (gs / gswin64c)
	for _, gsName := range []string{"gs", "gswin64c", "gswin32c"} {
		if gs, err := exec.LookPath(gsName); err == nil {
			cmd := exec.Command(gs, "-dSAFER", "-dBATCH", "-dNOPAUSE", "-sDEVICE=pnggray", "-r300",
				"-sOutputFile="+filepath.Join(outDir, "page-%03d.png"), inPath)
			if _, err := cmd.CombinedOutput(); err == nil {
				if imgs, lerr := loadPNGDir(outDir); lerr == nil && len(imgs) > 0 {
					return imgs, nil
				}
			}
		}
	}

	// 4. macOS built-in CUPS CoreGraphics PDF-to-Raster filter (ships with every macOS install)
	if runtime.GOOS == "darwin" {
		const cgFilter = "/usr/libexec/cups/filter/cgpdftoraster"
		if _, err := os.Stat(cgFilter); err == nil {
			cmd := exec.Command(cgFilter, "1", "user", "pdf", "1", "media=Custom.48x150mm Resolution=300dpi", inPath)
			if out, err := cmd.Output(); err == nil && len(out) > 4 {
				if imgs, derr := DecodeCUPSRaster(out); derr == nil && len(imgs) > 0 {
					return imgs, nil
				}
			}
		}
	}

	return nil, fmt.Errorf("no PDF renderer found; install poppler (pdftoppm), mutool, or Ghostscript")
}

func loadPNGDir(dir string) ([]image.Image, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".png") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var pages []image.Image
	for _, nm := range names {
		f, err := os.Open(filepath.Join(dir, nm))
		if err != nil {
			return nil, err
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			return nil, err
		}
		pages = append(pages, img)
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no pages rendered")
	}
	return pages, nil
}

// decodePackBitsLines decodes Apple URF / PWG Raster PackBits-compressed rows.
func decodePackBitsLines(data []byte, offset, width, height, bppBytes int) ([]byte, int) {
	stride := width * bppBytes
	out := make([]byte, height*stride)
	n := len(data)
	y := 0
	for y < height && offset < n {
		repeatLine := int(data[offset]) + 1
		offset++
		line := make([]byte, 0, stride)
		for len(line) < stride && offset < n {
			code := data[offset]
			offset++
			if code == 128 {
				for len(line) < stride {
					line = append(line, 0xff)
				}
				break
			} else if code < 128 {
				count := int(code) + 1
				if offset+bppBytes > n {
					break
				}
				px := data[offset : offset+bppBytes]
				offset += bppBytes
				for i := 0; i < count && len(line) < stride; i++ {
					line = append(line, px...)
				}
			} else {
				count := 257 - int(code)
				need := count * bppBytes
				if offset+need > n {
					need = n - offset
				}
				line = append(line, data[offset:offset+need]...)
				offset += need
			}
		}
		for len(line) < stride {
			line = append(line, 0xff)
		}
		line = line[:stride]
		for i := 0; i < repeatLine && y < height; i++ {
			copy(out[y*stride:(y+1)*stride], line)
			y++
		}
	}
	return out, offset
}

// DecodeURF decodes Apple AirPrint UNIRAST (image/urf) streams.
func DecodeURF(data []byte) ([]image.Image, error) {
	if len(data) < 12 || string(data[:8]) != "UNIRAST\x00" {
		return nil, fmt.Errorf("invalid URF header")
	}
	pageCount := int(binary.BigEndian.Uint32(data[8:12]))
	offset := 12
	var pages []image.Image
	for p := 0; p < pageCount && offset+32 <= len(data); p++ {
		bpp := int(data[offset])
		cspace := int(data[offset+1])
		w := int(binary.BigEndian.Uint32(data[offset+12 : offset+16]))
		h := int(binary.BigEndian.Uint32(data[offset+16 : offset+20]))
		offset += 32
		if w <= 0 || h <= 0 {
			break
		}
		bppBytes := maxInt(1, bpp/8)
		raw, nextOff := decodePackBitsLines(data, offset, w, h, bppBytes)
		offset = nextOff
		pages = append(pages, pixelsToImage(raw, w, h, bppBytes, cspace == 4))
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no pages in URF stream")
	}
	return pages, nil
}

// DecodeCUPSRaster decodes CUPS Raster (RaS2/RaS3/2SaR/3SaR) & PWG Raster streams.
func DecodeCUPSRaster(data []byte) ([]image.Image, error) {
	if len(data) < 4 {
		return nil, fmt.Errorf("short raster data")
	}
	magic := string(data[:4])
	var bo binary.ByteOrder
	var compressed bool
	switch magic {
	case "RaS2":
		bo, compressed = binary.BigEndian, false
	case "RaS3":
		bo, compressed = binary.BigEndian, true
	case "2SaR":
		bo, compressed = binary.LittleEndian, false
	case "3SaR":
		bo, compressed = binary.LittleEndian, true
	default:
		return nil, fmt.Errorf("unknown raster magic %q", magic)
	}
	offset := 4
	var pages []image.Image
	for offset+1796 <= len(data) {
		hdr := data[offset : offset+1796]
		offset += 1796
		w := int(bo.Uint32(hdr[372:376]))
		h := int(bo.Uint32(hdr[376:380]))
		bpp := int(bo.Uint32(hdr[388:392]))
		bpl := int(bo.Uint32(hdr[392:396]))
		cspace := int(bo.Uint32(hdr[400:404]))
		if w <= 0 || h <= 0 {
			break
		}
		var raw []byte
		if compressed {
			raw, offset = decodePackBitsLines(data, offset, w, h, maxInt(1, bpp/8))
		} else {
			need := h * bpl
			if offset+need > len(data) {
				need = len(data) - offset
			}
			raw = data[offset : offset+need]
			offset += need
		}
		if bpp == 1 {
			img := image.NewGray(image.Rect(0, 0, w, h))
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					bIdx := y*bpl + x/8
					var bit uint8
					if bIdx < len(raw) {
						bit = (raw[bIdx] >> (7 - uint(x&7))) & 1
					}
					var v uint8 = 255
					if cspace == 3 {
						if bit == 1 {
							v = 0
						}
					} else {
						if bit == 0 {
							v = 0
						}
					}
					img.SetGray(x, y, color.Gray{Y: v})
				}
			}
			pages = append(pages, img)
		} else {
			pages = append(pages, pixelsToImage(raw, w, h, maxInt(1, bpp/8), cspace == 3))
		}
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no pages in raster stream")
	}
	return pages, nil
}

func pixelsToImage(raw []byte, w, h, bppBytes int, invertK bool) image.Image {
	if bppBytes == 3 {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := (y*w + x) * 3
				if i+2 < len(raw) {
					img.SetRGBA(x, y, color.RGBA{R: raw[i], G: raw[i+1], B: raw[i+2], A: 255})
				}
			}
		}
		return img
	}
	img := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * bppBytes
			var v uint8 = 255
			if i < len(raw) {
				v = raw[i]
				if invertK {
					v = 255 - v
				}
			}
			img.SetGray(x, y, color.Gray{Y: v})
		}
	}
	return img
}

// LoadPagesFromBytes auto-detects PDF, URF, CUPS/PWG Raster, PNG/JPG/GIF/WebP/BMP/TIFF, or UTF-8 Text.
func LoadPagesFromBytes(data []byte, filename string) ([]image.Image, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("empty input")
	}
	if bytes.HasPrefix(data, []byte("%PDF")) {
		return RenderPDFBytes(data, proto.DefaultWidthDots)
	}
	if bytes.HasPrefix(data, []byte("UNIRAST\x00")) {
		return DecodeURF(data)
	}
	if len(data) >= 4 {
		m := string(data[:4])
		if m == "RaS2" || m == "RaS3" || m == "2SaR" || m == "3SaR" {
			return DecodeCUPSRaster(data)
		}
	}
	if img, _, err := image.Decode(bytes.NewReader(data)); err == nil {
		return []image.Image{img}, nil
	}
	// Fallback: plain UTF-8 text (no NUL bytes in first 512 bytes)
	sample := data
	if len(sample) > 512 {
		sample = sample[:512]
	}
	if !bytes.ContainsRune(sample, 0) {
		img, err := RenderText(string(data), proto.DefaultWidthDots, 32, false, "left")
		if err != nil {
			return nil, err
		}
		return []image.Image{img}, nil
	}
	return nil, fmt.Errorf("unsupported file format (%s, %d bytes)", filename, len(data))
}
