package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"image/png"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	root "github.com/kosmosoid/vson-wp9516"
	"github.com/kosmosoid/vson-wp9516/internal/config"
	"github.com/kosmosoid/vson-wp9516/internal/imaging"
	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
	"github.com/kosmosoid/vson-wp9516/internal/server"
	"github.com/kosmosoid/vson-wp9516/internal/transport"
)

func usage() {
	fmt.Fprintf(os.Stderr, `VSON WP9516 — Open Go driver, CLI, Print Studio & CUPS/AirPrint bridge

Usage:
  wp9516 scan   [--timeout 5]
  wp9516 info   [--device 9516#]
  wp9516 feed   [--mm 15] [--device 9516#]
  wp9516 print  [flags] <file>
  wp9516 text   [flags] [message]
  wp9516 serve  [--http 0.0.0.0:9516] [--raw 127.0.0.1:9100] [--device 9516#]
`)
}

func progressPrinter(ev transport.Event) {
	switch ev.Event {
	case "connecting":
		fmt.Printf("Connecting to %s (RSSI %d)...\n", ev.Name, ev.RSSI)
	case "info":
		fmt.Printf("Printer ready: %dmm / %d dots (hw=%s)\n", ev.WidthMM, ev.WidthDots, ev.HWVersion)
	case "progress":
		pct := 0
		if ev.Total > 0 {
			pct = ev.Sent * 100 / ev.Total
		}
		fmt.Printf("\rPrinting: %d/%d lines (%d%%)", ev.Sent, ev.Total, pct)
	case "retransmit":
		fmt.Printf("\nBuffer flow control: resending from line %d\n", ev.RequestedRow)
	case "done":
		fmt.Printf("\nDone! Printed %d lines (retries: %d).\n", ev.TotalLines, ev.Retries)
	}
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "scan":
		fs := flag.NewFlagSet("scan", flag.ExitOnError)
		timeout := fs.Float64("timeout", 5.0, "scan timeout in seconds")
		_ = fs.Parse(args)
		devs, err := transport.Scan(*timeout)
		dieIf(err)
		printJSON(devs)

	case "info":
		fs := flag.NewFlagSet("info", flag.ExitOnError)
		device := fs.String("device", proto.DefaultNamePrefix, "BLE device prefix or UUID")
		_ = fs.Parse(args)
		info, err := transport.GetInfo(*device, 10.0)
		dieIf(err)
		printJSON(info)

	case "feed":
		fs := flag.NewFlagSet("feed", flag.ExitOnError)
		mm := fs.Float64("mm", 15.0, "millimeters to feed")
		device := fs.String("device", proto.DefaultNamePrefix, "BLE device prefix")
		_ = fs.Parse(args)
		res, err := transport.Feed(*mm, *device)
		dieIf(err)
		fmt.Printf("Fed %.1f mm (%d lines).\n", *mm, res.TotalLines)

	case "print":
		fs := flag.NewFlagSet("print", flag.ExitOnError)
		device := fs.String("device", proto.DefaultNamePrefix, "BLE device prefix")
		dither := fs.String("dither", "atkinson", "atkinson|floyd|bayer|threshold")
		density := fs.String("density", "22", "density 8..60 or photo|normal|text|dark")
		gamma := fs.Float64("gamma", proto.DefaultGamma, "thermal dot-gain gamma (1.0=linear, 1.9=photo)")
		brightness := fs.Float64("brightness", 0, "brightness shift (-80..+80)")
		contrast := fs.Float64("contrast", 0, "contrast shift (-80..+80)")
		rotate := fs.Int("rotate", 0, "rotation 0|90|180|270")
		invert := fs.Bool("invert", false, "invert colors")
		trim := fs.Bool("trim", false, "trim blank top/bottom margins")
		feedMM := fs.Float64("feed-mm", proto.DefaultFeedMM, "trailing tear-off feed in mm")
		labelMM := fs.Float64("label-mm", 0, "die-cut label length in mm (0 = continuous)")
		gapMM := fs.Float64("gap-mm", 3.0, "die-cut gap in mm")
		copies := fs.Int("copies", 1, "copies")
		preview := fs.String("preview", "", "save 1-bit preview PNG instead of printing")
		_ = fs.Parse(args)
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "error: missing input file path")
			os.Exit(1)
		}
		path := fs.Arg(0)
		data, err := os.ReadFile(path)
		dieIf(err)
		pages, err := imaging.LoadPagesFromBytes(data, filepath.Base(path))
		dieIf(err)
		paperType := 1
		effFeed := *feedMM
		if *labelMM > 0 {
			paperType = 2
			effFeed = 0
		}
		stitched := imaging.StitchPages(pages, proto.DefaultWidthDots, 24)
		raw, prevImg := imaging.Rasterize(stitched, imaging.Options{
			Width:      proto.DefaultWidthDots,
			Dither:     *dither,
			Gamma:      *gamma,
			Brightness: *brightness,
			Contrast:   *contrast,
			Rotate:     *rotate,
			Invert:     *invert,
			TrimBlank:  *trim,
			FeedMM:     effFeed,
		})
		if *preview != "" {
			f, err := os.Create(*preview)
			dieIf(err)
			dieIf(png.Encode(f, prevImg))
			f.Close()
			fmt.Printf("Saved 1-bit preview (%dx%d) to %s\n", prevImg.Bounds().Dx(), prevImg.Bounds().Dy(), *preview)
			return
		}
		_, err = transport.PrintRaw(raw, transport.PrintParams{
			Device:    *device,
			WidthDots: proto.DefaultWidthDots,
			Density:   proto.ResolveDensity(*density),
			PaperType: paperType,
			LabelMM:   *labelMM,
			GapMM:     *gapMM,
			Copies:    *copies,
		}, progressPrinter)
		dieIf(err)

	case "text":
		fs := flag.NewFlagSet("text", flag.ExitOnError)
		device := fs.String("device", proto.DefaultNamePrefix, "BLE device prefix")
		size := fs.Int("size", 32, "font size in px")
		bold := fs.Bool("bold", false, "bold font")
		align := fs.String("align", "left", "left|center|right")
		density := fs.String("density", "28", "density (default 28 for crisp text)")
		feedMM := fs.Float64("feed-mm", proto.DefaultFeedMM, "trailing feed in mm")
		_ = fs.Parse(args)
		var msg string
		if fs.NArg() > 0 {
			msg = strings.Join(fs.Args(), " ")
		} else {
			b, err := io.ReadAll(os.Stdin)
			dieIf(err)
			msg = string(b)
		}
		img, err := imaging.RenderText(msg, proto.DefaultWidthDots, *size, *bold, *align)
		dieIf(err)
		raw, _ := imaging.Rasterize(img, imaging.Options{
			Width:     proto.DefaultWidthDots,
			Dither:    "threshold",
			Threshold: 160,
			Gamma:     1.0,
			FeedMM:    *feedMM,
		})
		_, err = transport.PrintRaw(raw, transport.PrintParams{
			Device:    *device,
			WidthDots: proto.DefaultWidthDots,
			Density:   proto.ResolveDensity(*density),
			PaperType: 1,
		}, progressPrinter)
		dieIf(err)

	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		httpAddr := fs.String("http", "0.0.0.0:9516", "HTTP address for Web Studio & REST API")
		rawAddr := fs.String("raw", "0.0.0.0:9100", "TCP AppSocket address for CUPS/AirPrint/Windows")
		device := fs.String("device", "", "override BLE device prefix")
		_ = fs.Parse(args)

		if err := transport.EnsureAdapter(); err != nil {
			log.Printf("[wp9516] WARNING: Bluetooth adapter init failed: %v", err)
		} else {
			log.Printf("[wp9516] Bluetooth adapter enabled")
		}

		store := config.NewStore()
		if *device != "" {
			c := store.Get()
			c.DevicePrefix = *device
			_, _ = store.Update(c)
		}
		pq := server.NewPrintQueue(store)

		if *rawAddr != "" {
			if err := server.ListenRaw9100(*rawAddr, pq, store); err != nil {
				log.Fatalf("Failed to bind raw9100 %s: %v", *rawAddr, err)
			}
		}

		handler := server.NewHTTPHandler(root.WebFS, pq, store)
		log.Printf("[wp9516] Print Studio & API listening on http://%s (device=%s)", *httpAddr, store.Get().DevicePrefix)
		log.Fatal(http.ListenAndServe(*httpAddr, handler))

	default:
		usage()
		os.Exit(1)
	}
}

func dieIf(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func printJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}
