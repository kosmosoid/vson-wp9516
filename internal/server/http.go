package server

import (
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/kosmosoid/vson-wp9516/internal/config"
	"github.com/kosmosoid/vson-wp9516/internal/imaging"
	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
	"github.com/kosmosoid/vson-wp9516/internal/transport"
)

func NewHTTPHandler(webFS fs.FS, pq *PrintQueue, store *config.Store) http.Handler {
	mux := http.NewServeMux()

	withCORS := func(w http.ResponseWriter) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, HEAD, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Job-Title, X-Job-Source")
	}

	writeJSON := func(w http.ResponseWriter, status int, v any) {
		withCORS(w)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			withCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		cfg := store.Get()
		jobs := pq.ListJobs()
		if len(jobs) > 15 {
			jobs = jobs[:15]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"service":         "wp9516-go-daemon",
			"device_prefix":   cfg.DevicePrefix,
			"width_dots":      proto.DefaultWidthDots,
			"default_feed_mm": cfg.FeedMM,
			"config":          cfg,
			"jobs":            jobs,
		})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			withCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": store.Get()})
			return
		}
		if r.Method == http.MethodPost {
			next := store.Get()
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&next); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			saved, err := store.Update(next)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "config": saved})
			return
		}
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "error": "method not allowed"})
	})

	mux.HandleFunc("/api/printer/info", func(w http.ResponseWriter, r *http.Request) {
		var info *proto.PrinterInfo
		err := pq.WithBLELock(func() error {
			var e error
			info, e = transport.GetInfo(store.Get().DevicePrefix, 8.0)
			return e
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "printer": info})
	})

	mux.HandleFunc("/api/printer/scan", func(w http.ResponseWriter, r *http.Request) {
		var devs []transport.ScanDevice
		err := pq.WithBLELock(func() error {
			var e error
			devs, e = transport.Scan(4.5)
			return e
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "devices": devs})
	})

	mux.HandleFunc("/api/jobs/", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Path, "/api/jobs/")
		if j, ok := pq.GetJob(id); ok {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job": j})
			return
		}
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "job not found"})
	})

	mux.HandleFunc("/api/feed", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			withCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mm := qFloat(r, "mm", 15.0)
		var res *transport.Event
		err := pq.WithBLELock(func() error {
			var e error
			res, e = transport.Feed(mm, store.Get().DevicePrefix)
			return e
		})
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
	})

	mux.HandleFunc("/api/print/raw", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			withCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 50*1024*1024))
		if err != nil || len(body) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "empty bitmap payload"})
			return
		}
		cfg := store.Get()
		params := transport.PrintParams{
			Device:    cfg.DevicePrefix,
			WidthDots: qInt(r, "width", proto.DefaultWidthDots),
			Density:   proto.ResolveDensity(qStr(r, "density", strconv.Itoa(cfg.Density))),
			PaperType: qInt(r, "paper_type", 1),
			LabelMM:   qFloat(r, "label_mm", 0),
			GapMM:     qFloat(r, "gap_mm", 0),
			Copies:    qInt(r, "copies", 1),
		}
		title := r.Header.Get("X-Job-Title")
		if title == "" {
			title = qStr(r, "title", "Studio Print")
		}
		source := r.Header.Get("X-Job-Source")
		if source == "" {
			source = qStr(r, "source", "studio")
		}
		job, doneCh := pq.Enqueue(body, title, source, params)
		if qBool(r, "sync", false) {
			<-doneCh
			final, _ := pq.GetJob(job.ID)
			code := http.StatusOK
			if final != nil && final.Status != "done" {
				code = http.StatusInternalServerError
			}
			writeJSON(w, code, map[string]any{"ok": code == http.StatusOK, "job": final})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "job": job})
	})

	mux.HandleFunc("/api/print/file", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			withCORS(w)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 50*1024*1024))
		if err != nil || len(body) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "empty file payload"})
			return
		}
		cfg := store.Get()
		filename := qStr(r, "filename", "job")
		pages, err := imaging.LoadPagesFromBytes(body, filename)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		paperType := qInt(r, "paper_type", 1)
		feedMM := qFloat(r, "feed_mm", cfg.FeedMM)
		if paperType == 2 {
			feedMM = 0
		}
		stitched := imaging.StitchPages(pages, proto.DefaultWidthDots, 24)
		raw, _ := imaging.Rasterize(stitched, imaging.Options{
			Width:      proto.DefaultWidthDots,
			Dither:     qStr(r, "dither", cfg.Dither),
			Gamma:      qFloat(r, "gamma", cfg.Gamma),
			Brightness: qFloat(r, "brightness", 0),
			Contrast:   qFloat(r, "contrast", 0),
			Rotate:     qInt(r, "rotate", 0),
			Invert:     qBool(r, "invert", false),
			TrimBlank:  qBool(r, "trim", cfg.TrimBlank),
			FeedMM:     feedMM,
		})

		title := r.Header.Get("X-Job-Title")
		if title == "" {
			title = filename
		}
		source := r.Header.Get("X-Job-Source")
		if source == "" {
			source = qStr(r, "source", "api")
		}
		job, doneCh := pq.Enqueue(raw, title, source, transport.PrintParams{
			Device:    cfg.DevicePrefix,
			WidthDots: proto.DefaultWidthDots,
			Density:   proto.ResolveDensity(qStr(r, "density", strconv.Itoa(cfg.Density))),
			PaperType: paperType,
			LabelMM:   qFloat(r, "label_mm", 0),
			GapMM:     qFloat(r, "gap_mm", 0),
			Copies:    qInt(r, "copies", 1),
		})
		if qBool(r, "sync", false) {
			<-doneCh
			final, _ := pq.GetJob(job.ID)
			code := http.StatusOK
			if final != nil && final.Status != "done" {
				code = http.StatusInternalServerError
			}
			writeJSON(w, code, map[string]any{"ok": code == http.StatusOK, "job": final})
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "job": job})
	})

	// Serve embedded Web Studio PWA
	subFS, err := fs.Sub(webFS, "web")
	if err != nil {
		log.Fatalf("embed web FS error: %v", err)
	}
	fileSrv := http.FileServer(http.FS(subFS))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		withCORS(w)
		w.Header().Set("Cache-Control", "no-cache")
		fileSrv.ServeHTTP(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mux.ServeHTTP(w, r)
	})
}

func qStr(r *http.Request, key, def string) string {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	return v
}

func qInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func qFloat(r *http.Request, key string, def float64) float64 {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func qBool(r *http.Request, key string, def bool) bool {
	v := strings.ToLower(r.URL.Query().Get(key))
	if v == "" {
		return def
	}
	return v == "1" || v == "true" || v == "yes" || v == "on"
}
