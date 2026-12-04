package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPageCompressedAndCached(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)
	get := func(h map[string]string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/web/", nil)
		for k, v := range h {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	plain := get(nil)
	if plain.Code != 200 || !bytes.Equal(plain.Body.Bytes(), index) || plain.Header().Get("Content-Encoding") != "" {
		t.Fatalf("plain: code %d, encoding %q", plain.Code, plain.Header().Get("Content-Encoding"))
	}
	tag := plain.Header().Get("ETag")
	if tag == "" {
		t.Fatal("no ETag")
	}

	gz := get(map[string]string{"Accept-Encoding": "gzip, deflate, br"})
	if gz.Header().Get("Content-Encoding") != "gzip" || gz.Body.Len() >= len(index)/2 {
		t.Fatalf("gzip: encoding %q, %d of %d bytes", gz.Header().Get("Content-Encoding"), gz.Body.Len(), len(index))
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); !bytes.Equal(got, index) {
		t.Fatal("gzip body differs from the page")
	}

	if again := get(map[string]string{"If-None-Match": tag}); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Fatalf("revalidation: code %d, %d bytes", again.Code, again.Body.Len())
	}
	if other := get(map[string]string{"If-None-Match": `"old"`}); other.Code != 200 {
		t.Fatalf("stale tag: code %d", other.Code)
	}
}
