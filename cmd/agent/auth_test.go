package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTokenRoles(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	h := tokens{admin: "admin-secret", read: "read-secret"}.middleware(ok)
	cases := []struct {
		method, path, header string
		want                 int
	}{
		{"GET", "/api/v1/topology", "", 401},
		{"GET", "/api/v1/topology", "Bearer wrong", 401},
		{"GET", "/api/v1/topology", "Bearer admin-secret", 200},
		{"GET", "/api/v1/topology", "Bearer read-secret", 200},
		{"GET", "/api/v1/stream?token=read-secret", "", 200},
		{"POST", "/api/v1/config/baseline", "Bearer read-secret", 403},
		{"POST", "/api/v1/config/baseline", "Bearer admin-secret", 200},
		{"GET", "/api/v1/trace", "Bearer read-secret", 403},
		{"GET", "/api/v1/trace", "Bearer admin-secret", 200},
		{"GET", "/", "", 200},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %s %q: got %d want %d", c.method, c.path, c.header, rec.Code, c.want)
		}
	}
}

func TestNoTokensMeansOpen(t *testing.T) {
	rec := httptest.NewRecorder()
	tokens{}.middleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})).ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/x", nil))
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
}

func TestReadTokenAloneDoesNotUnlock(t *testing.T) {
	if (tokens{read: "r"}).enabled() {
		t.Fatal("a read token without an admin token must not enable auth")
	}
}
