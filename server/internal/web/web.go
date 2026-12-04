// Package web serves IPvexa's lightweight browser and phone view: one self-contained
// page (no external scripts, fonts or CDNs, so it works fully offline).
package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"net/http"
	"strings"
)

//go:embed index.html
var index []byte

// The page compressed once at start (about a fifth of its size), and a tag
// that changes with its content: a browser that already has this version gets
// a 304 instead of the page.
var indexGz, indexTag = func() ([]byte, string) {
	var b bytes.Buffer
	z, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	z.Write(index)
	z.Close()
	sum := sha256.Sum256(index)
	return b.Bytes(), `"` + hex.EncodeToString(sum[:8]) + `"`
}()

// Register mounts the web view at /web/ and redirects / there.
func Register(mux *http.ServeMux) {
	page := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// Everything is inline and same-origin; nothing is loaded from elsewhere.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
		w.Header().Set("ETag", indexTag)
		w.Header().Set("Vary", "Accept-Encoding")
		if strings.Contains(r.Header.Get("If-None-Match"), indexTag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(indexGz)
			return
		}
		w.Write(index)
	}
	mux.HandleFunc("GET /web/{$}", page)
	mux.HandleFunc("GET /web", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/web/", http.StatusFound) })
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/web/", http.StatusFound) })
}
