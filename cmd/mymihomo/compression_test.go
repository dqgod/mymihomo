package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestGatewayGzip(t *testing.T) {
	g := testGateway(t)
	cookie := loginCookie(t, g)
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/configs" {
			respondJSON(w, 200, map[string]bool{"ok": true})
			return
		}
		respondJSON(w, 200, map[string]string{"nodes": strings.Repeat("proxy", 360)})
	}))
	defer core.Close()
	target, err := url.Parse(core.URL)
	if err != nil {
		t.Fatal(err)
	}
	g.proxy = httputil.NewSingleHostReverseProxy(target)
	script := strings.Repeat("console.log('test');", 500)
	g.ui = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		http.ServeContent(w, r, "app.js", time.Time{}, strings.NewReader(script))
	})
	for _, tc := range []struct {
		path, encoding, byteRange string
		status                    int
		gzip                      bool
	}{
		{"/ui/zashboard/app.js", "br, gzip", "", 200, true},
		{"/ui/zashboard/app.js", "gzip", "bytes=0-1023", 206, false},
		{"/api/profiles", "GZip;q=0.7", "", 200, true},
		{"/providers/proxies", "gzip", "", 200, true},
		{"/configs", "gzip", "", 200, false},
		{"/proxies", "*;q=1, gzip;q=0", "", 200, false},
		{"/proxies", "br", "", 200, false},
		{"/proxies", "", "", 200, false},
		{"/logs", "gzip", "", 200, false},
	} {
		req := httptest.NewRequest("GET", tc.path, nil)
		req.AddCookie(cookie)
		req.Header.Set("Accept-Encoding", tc.encoding)
		if tc.byteRange != "" {
			req.Header.Set("Range", tc.byteRange)
		}
		rec := httptest.NewRecorder()
		g.ServeHTTP(rec, req)
		if rec.Code != tc.status || (rec.Header().Get("Content-Encoding") == "gzip") != tc.gzip {
			t.Fatalf("%+v: status %d, encoding %q", tc, rec.Code, rec.Header().Get("Content-Encoding"))
		}
		if tc.gzip {
			if rec.Header().Get("Content-Length") != "" || rec.Header().Get("Vary") != "Accept-Encoding" {
				t.Fatal("compressed response metadata")
			}
			reader, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(reader)
			reader.Close()
			if err != nil || len(body) == 0 {
				t.Fatalf("bad gzip stream: %v", err)
			}
			if strings.HasSuffix(tc.path, ".js") && !bytes.Equal(body, []byte(script)) {
				t.Fatal("script changed")
			}
		}
	}
}

func TestCompressionPreservesEncodedAndStreamingResponses(t *testing.T) {
	for _, path := range []string{"/traffic", "/memory", "/connections", "/logs"} {
		if compressibleRequest(httptest.NewRequest("GET", path, nil)) {
			t.Fatal(path)
		}
	}
	req := httptest.NewRequest("GET", "/proxies", nil)
	req.Header.Set("Upgrade", "websocket")
	if compressibleRequest(req) {
		t.Fatal("upgrade must bypass compression")
	}
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "application/json")
	rec.Header().Set("Content-Encoding", "br")
	w := &gzipResponse{ResponseWriter: rec}
	w.Write([]byte("already encoded"))
	w.close()
	if rec.Body.String() != "already encoded" || rec.Header().Get("Content-Encoding") != "br" {
		t.Fatal("encoded twice")
	}
}
