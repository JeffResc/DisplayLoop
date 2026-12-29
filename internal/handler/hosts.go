package handler

import (
	"net"
	"net/http"
	"slices"
	"strings"
)

// AllowHosts rejects requests whose Host is neither a loopback name nor in
// hosts. The origin checks only compare Origin with Host, so without this a web
// page could pass them by pointing its own hostname at 127.0.0.1 (DNS rebinding).
func AllowHosts(hosts []string) func(http.Handler) http.Handler {
	allowed := append([]string{"localhost", "127.0.0.1", "::1"}, hosts...)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			host := r.Host
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			host = strings.Trim(host, "[]")
			if !slices.ContainsFunc(allowed, func(a string) bool { return strings.EqualFold(a, host) }) {
				http.Error(w, "hostname not allowed: add it to allowed_hosts in config.toml", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
