package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireToken(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {})
	h := requireToken("s3cret", ok)
	cases := []struct {
		path, header string
		want         int
	}{
		{"/api/v1/topology", "", 401},
		{"/api/v1/topology", "Bearer wrong", 401},
		{"/api/v1/topology", "Bearer s3cret", 200},
		{"/api/v1/stream?token=s3cret", "", 200},
		{"/", "", 200},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", c.path, nil)
		if c.header != "" {
			req.Header.Set("Authorization", c.header)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %q: got %d want %d", c.path, c.header, rec.Code, c.want)
		}
	}
	if requireToken("", ok) == nil {
		t.Fatal("empty token must pass through")
	}
}
