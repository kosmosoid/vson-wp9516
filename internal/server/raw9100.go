package server

import (
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"github.com/kosmosoid/vson-wp9516/internal/config"
	"github.com/kosmosoid/vson-wp9516/internal/imaging"
	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
	"github.com/kosmosoid/vson-wp9516/internal/transport"
)

// ListenRaw9100 starts an AppSocket / HP JetDirect TCP listener (port 9100).
// macOS CUPS uses Apple's built-in signed `socket://127.0.0.1:9100` backend to
// stream Cmd+P and AirPrint jobs here with zero sandbox or permission issues.
func ListenRaw9100(addr string, pq *PrintQueue, store *config.Store) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	log.Printf("[wp9516] AppSocket (CUPS/AirPrint TCP) listening on %s", addr)

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				log.Printf("[wp9516] raw9100 accept error: %v", err)
				continue
			}
			go handleRawConn(conn, pq, store)
		}
	}()
	return nil
}

func handleRawConn(conn net.Conn, pq *PrintQueue, store *config.Store) {
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))

	data, err := io.ReadAll(io.LimitReader(conn, 64*1024*1024))
	if err != nil {
		log.Printf("[wp9516] raw9100 read error from %s: %v", conn.RemoteAddr(), err)
		return
	}
	if len(data) == 0 {
		return
	}

	log.Printf("[wp9516] raw9100 received %d bytes from %s", len(data), conn.RemoteAddr())

	pages, err := imaging.LoadPagesFromBytes(data, "cups-job")
	if err != nil {
		log.Printf("[wp9516] raw9100 decode error: %v", err)
		return
	}

	cfg := store.Get()
	stitched := imaging.StitchPages(pages, proto.DefaultWidthDots, 24)
	opts := imaging.Options{
		Width:     proto.DefaultWidthDots,
		Dither:    cfg.Dither,
		Gamma:     cfg.Gamma,
		TrimBlank: cfg.TrimBlank,
		FeedMM:    cfg.FeedMM,
	}
	raw, _ := imaging.Rasterize(stitched, opts)

	title := fmt.Sprintf("CUPS / AirPrint (%d pg)", len(pages))
	job, doneCh := pq.Enqueue(raw, title, "cups-9100", transport.PrintParams{
		Device:    cfg.DevicePrefix,
		WidthDots: proto.DefaultWidthDots,
		Density:   cfg.Density,
		PaperType: 1,
	})
	log.Printf("[wp9516] raw9100 queued job %s (%d lines, density=%d, gamma=%.2f)", job.ID, job.TotalLines, cfg.Density, cfg.Gamma)

	// Wait until BLE print finishes before closing TCP so CUPS tracks accurate job state
	<-doneCh
	if final, ok := pq.GetJob(job.ID); ok && final.Status == "error" {
		log.Printf("[wp9516] raw9100 job %s failed: %s", job.ID, final.Error)
	} else {
		log.Printf("[wp9516] raw9100 job %s complete", job.ID)
	}
}
