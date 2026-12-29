package handler

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAllowHosts(t *testing.T) {
	h := AllowHosts([]string{"signs.example.com"})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for host, want := range map[string]int{
		"localhost:8080":           http.StatusOK,
		"127.0.0.1:8080":           http.StatusOK,
		"[::1]:8080":               http.StatusOK,
		"[::1]":                    http.StatusOK,
		"signs.example.com":        http.StatusOK,
		"Signs.Example.com:443":    http.StatusOK,
		"evil.example:8080":        http.StatusForbidden,
		"signs.example.com.evil":   http.StatusForbidden,
		"127.0.0.1.evil.test:8080": http.StatusForbidden,
		"":                         http.StatusForbidden,
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.Host = host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %q: got %d, want %d", host, rec.Code, want)
		}
	}
}
