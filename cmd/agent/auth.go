package main

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

type tokens struct{ admin, read string }

var adminOnlyReads = map[string]bool{"/api/v1/trace": true}

func (t tokens) enabled() bool { return t.admin != "" }

func (t tokens) role(r *http.Request) string {
	given := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if given == "" {
		given = r.URL.Query().Get("token")
	}
	switch {
	case equal(given, t.admin):
		return "admin"
	case t.read != "" && equal(given, t.read):
		return "read"
	}
	return ""
}

func equal(a, b string) bool { return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (t tokens) middleware(next http.Handler) http.Handler {
	if !t.enabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		switch role := t.role(r); {
		case role == "":
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		case role == "read" && (r.Method != http.MethodGet || adminOnlyReads[r.URL.Path]):
			http.Error(w, "this action needs the admin token", http.StatusForbidden)
		default:
			next.ServeHTTP(w, r)
		}
	})
}
