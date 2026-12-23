package player

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchURLLimit(t *testing.T) {
	const maxBytes = 8 << 20

	t.Run("exact limit permitted", func(t *testing.T) {
		payload := bytes.Repeat([]byte("a"), maxBytes)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "8388608")
			w.Write(payload)
		}))
		defer srv.Close()

		got, err := fetchURL(context.Background(), srv.URL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("got %d bytes, want %d", len(got), len(payload))
		}
	})

	t.Run("oversized known length rejected", func(t *testing.T) {
		payload := bytes.Repeat([]byte("a"), maxBytes+1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "8388609")
			w.Write(payload)
		}))
		defer srv.Close()

		if _, err := fetchURL(context.Background(), srv.URL); err == nil {
			t.Fatal("expected error for oversized response")
		}
	})

	t.Run("oversized unknown length rejected", func(t *testing.T) {
		payload := bytes.Repeat([]byte("a"), maxBytes+1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			flusher := w.(http.Flusher)
			flusher.Flush()
			w.Write(payload)
		}))
		defer srv.Close()

		if _, err := fetchURL(context.Background(), srv.URL); err == nil {
			t.Fatal("expected error for oversized chunked response")
		}
	})

	t.Run("read error preserved", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "100")
			w.Write([]byte("short"))
		}))
		defer srv.Close()

		_, err := fetchURL(context.Background(), srv.URL)
		if err == nil {
			t.Fatal("expected read error")
		}
		if err == io.EOF {
			t.Fatalf("expected unexpected EOF, got plain EOF")
		}
	})

	t.Run("user agent", func(t *testing.T) {
		var got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = r.Header.Get("User-Agent")
			w.Write([]byte("ok"))
		}))
		defer srv.Close()

		if _, err := fetchURL(context.Background(), srv.URL); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "vibe.music/0.1.0" {
			t.Fatalf("User-Agent = %q, want vibe.music/0.1.0", got)
		}
	})
}
