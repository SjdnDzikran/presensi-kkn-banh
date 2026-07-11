package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolveHealthListenAddrDefaultsTo8080(t *testing.T) {
	addr, err := resolveHealthListenAddr("")
	if err != nil {
		t.Fatalf("resolveHealthListenAddr returned error: %v", err)
	}
	if addr != ":8080" {
		t.Fatalf("expected :8080, got %q", addr)
	}
}

func TestResolveHealthListenAddrUsesProvidedPort(t *testing.T) {
	addr, err := resolveHealthListenAddr("9090")
	if err != nil {
		t.Fatalf("resolveHealthListenAddr returned error: %v", err)
	}
	if addr != ":9090" {
		t.Fatalf("expected :9090, got %q", addr)
	}
}

func TestResolveHealthListenAddrRejectsInvalidPort(t *testing.T) {
	if _, err := resolveHealthListenAddr("not-a-port"); err == nil {
		t.Fatal("expected error for invalid port")
	}
}

func TestHealthHandlerRespondsOK(t *testing.T) {
	handler := newHealthHandler()

	for _, path := range []string{"/", "/healthz"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		res := httptest.NewRecorder()

		handler.ServeHTTP(res, req)

		if res.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", path, res.Code)
		}
		if body := res.Body.String(); body != "ok\n" {
			t.Fatalf("expected body ok\\n for %s, got %q", path, body)
		}
	}
}
