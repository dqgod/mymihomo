package main

import (
	"compress/gzip"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

// Limit compression to finite reads. WebSocket upgrades, event streams and
// range responses must retain their original writer and framing.
func compressibleRequest(r *http.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" {
		return false
	}
	switch r.URL.Path {
	case "/proxies", "/providers/proxies", "/rules", "/providers/rules",
		"/configs", "/api/profiles", "/api/runtime-edits":
		return true
	}
	return strings.HasPrefix(r.URL.Path, "/ui/zashboard/")
}

func acceptsGzip(header http.Header) bool {
	wildcard := false
	for _, line := range header.Values("Accept-Encoding") {
		for _, part := range strings.Split(line, ",") {
			coding, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil {
				continue
			}
			enabled := true
			if q, ok := params["q"]; ok {
				weight, err := strconv.ParseFloat(q, 64)
				enabled = err == nil && weight > 0 && weight <= 1
			}
			switch coding {
			case "gzip":
				return enabled
			case "*":
				wildcard = enabled
			}
		}
	}
	return wildcard
}

type gzipResponse struct {
	http.ResponseWriter
	writer *gzip.Writer
	sent   bool
}

func (w *gzipResponse) WriteHeader(status int) {
	if w.sent {
		return
	}
	w.sent = true
	h := w.Header()
	if status == http.StatusOK && h.Get("Content-Encoding") == "" && h.Get("Content-Range") == "" {
		size, err := strconv.ParseInt(h.Get("Content-Length"), 10, 64)
		contentType, _, _ := mime.ParseMediaType(h.Get("Content-Type"))
		switch contentType {
		case "application/json", "application/javascript", "text/javascript",
			"text/css", "text/html", "image/svg+xml", "font/ttf":
			if err != nil || size >= 1024 {
				h.Del("Content-Length")
				h.Del("Accept-Ranges")
				h.Set("Content-Encoding", "gzip")
				w.writer = gzip.NewWriter(w.ResponseWriter)
			}
		}
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponse) Write(data []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	if w.writer != nil {
		return w.writer.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

func (w *gzipResponse) close() {
	if w.writer != nil {
		w.writer.Close()
	}
}
