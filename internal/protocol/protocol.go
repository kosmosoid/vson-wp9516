package protocol9516

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	ServiceUUID       = "0000fff0-0000-1000-8000-00805f9b34fb"
	WriteUUID         = "0000fff1-0000-1000-8000-00805f9b34fb"
	NotifyUUID        = "0000fff4-0000-1000-8000-00805f9b34fb"
	DefaultNamePrefix = "9516#"

	DefaultWidthMM   = 48
	DefaultWidthDots = 576
	DotsPerMM        = 12   // 576 dots / 48 mm = 12 dots/mm (304.8 DPI)
	DefaultFeedMM    = 13.0 // Calibrated for clean tear-off right above WP9516 teeth
	DefaultDensity   = 22   // Balanced for 300 DPI thermal head (photos + crisp text)
	DefaultGamma     = 1.9  // Thermal dot-gain compensation for 300 DPI midtones
)

var DensityPresets = map[string]int{
	"ultra_light": 14,
	"photo":       20,
	"light":       20,
	"normal":      26,
	"text":        30,
	"dark":        32,
	"max":         40,
}

type PrinterInfo struct {
	Name      string `json:"name"`
	WidthMM   int    `json:"width_mm"`
	WidthDots int    `json:"width_dots"`
	Busy      bool   `json:"busy"`
	Errors    []int  `json:"errors"`
	HasError  bool   `json:"has_error"`
	HWVersion string `json:"hw_version"`
	RawHex    string `json:"raw_hex"`
}

func ResolveDensity(raw string) int {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return DefaultDensity
	}
	if v, ok := DensityPresets[s]; ok {
		return v
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return DefaultDensity
	}
	if v < 8 {
		return 8
	}
	if v > 60 {
		return 60
	}
	return v
}

func BuildJobHeader(totalLines, density, paperType int, labelMM, gapMM float64, copies int) ([]byte, error) {
	if totalLines <= 0 || totalLines > 65535 {
		return nil, fmt.Errorf("totalLines must be 1..65535, got %d", totalLines)
	}
	if density < 8 {
		density = 8
	}
	if density > 60 {
		density = 60
	}
	hdr := []byte{
		0x02,
		byte(totalLines & 0xff),
		byte((totalLines >> 8) & 0xff),
		0x00, 0x00, 0x00,
		byte(paperType & 0xff),
		byte(density & 0xff),
	}
	if paperType == 2 {
		if copies < 1 {
			copies = 1
		}
		hdr = append(hdr,
			byte(clampInt(int(labelMM+0.5), 1, 255)),
			byte(clampInt(int(gapMM*10+0.5), 0, 255)),
			byte(clampInt(copies, 1, 255)),
		)
	}
	return hdr, nil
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
