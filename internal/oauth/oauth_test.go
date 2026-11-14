package oauth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestExchangeParsesTokenPair(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/oauth/token" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "test-access",
			"refresh_token": "test-refresh",
			"expires_in":     3600,
		})
	}))
	defer srv.Close()

	orig := oauthBaseURL
	oauthBaseURL = srv.URL
	defer func() { oauthBaseURL = orig }()

	c := NewClient()
	pair, err := c.exchange("test-code")
	if err != nil {
		t.Fatalf("exchange failed: %v", err)
	}
	if pair.AccessToken != "test-access" {
		t.Errorf("access_token: want test-access, got %s", pair.AccessToken)
	}
	if pair.RefreshToken != "test-refresh" {
		t.Errorf("refresh_token: want test-refresh, got %s", pair.RefreshToken)
	}
	if d := time.Until(pair.ExpiresAt); d > 3600*time.Second || d < 3500*time.Second {
		t.Errorf("expires_at: want ~3600s, got %v", d)
	}
}

func TestRefreshSendsCorrectGrantType(t *testing.T) {
	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got, _ = url.ParseQuery(string(body))
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "new-access",
			"refresh_token": "new-refresh",
			"expires_in":     7200,
		})
	}))
	defer srv.Close()

	orig := oauthBaseURL
	oauthBaseURL = srv.URL
	defer func() { oauthBaseURL = orig }()

	c := NewClient()
	pair, err := c.Refresh("old-refresh-token")
	if err != nil {
		t.Fatalf("refresh failed: %v", err)
	}
	if got.Get("grant_type") != "refresh_token" {
		t.Errorf("grant_type: want refresh_token, got %s", got.Get("grant_type"))
	}
	if got.Get("refresh_token") != "old-refresh-token" {
		t.Errorf("refresh_token: want old-refresh-token, got %s", got.Get("refresh_token"))
	}
	if pair.AccessToken != "new-access" {
		t.Errorf("access_token: want new-access, got %s", pair.AccessToken)
	}
}

func TestRefreshReturnsErrorOnEmptyToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{})
	}))
	defer srv.Close()

	orig := oauthBaseURL
	oauthBaseURL = srv.URL
	defer func() { oauthBaseURL = orig }()

	c := NewClient()
	_, err := c.Refresh("some-token")
	if err == nil {
		t.Fatal("expected error for empty access_token")
	}
	if !strings.Contains(err.Error(), "no access_token") {
		t.Errorf("error: want 'no access_token', got %v", err)
	}
}

func TestInitFromEnvFailsClosed(t *testing.T) {
	origID, origSecret := clientID, clientSecret
	defer func() { clientID, clientSecret = origID, origSecret }()

	t.Setenv("SIMASTER_CLIENT_ID", "")
	t.Setenv("SIMASTER_CLIENT_SECRET", "")
	if err := InitFromEnv(); err == nil {
		t.Fatal("expected error when credentials are unset")
	}

	t.Setenv("SIMASTER_CLIENT_ID", "test-id")
	t.Setenv("SIMASTER_CLIENT_SECRET", "")
	if err := InitFromEnv(); err == nil {
		t.Fatal("expected error when only the client secret is unset")
	}
}

func TestInitFromEnvLoadsCredentialsIntoTokenRequest(t *testing.T) {
	origID, origSecret := clientID, clientSecret
	defer func() { clientID, clientSecret = origID, origSecret }()

	var got url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got, _ = url.ParseQuery(string(body))
		json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "new-access",
			"refresh_token": "new-refresh",
			"expires_in":    3600,
		})
	}))
	defer srv.Close()

	origBase := oauthBaseURL
	oauthBaseURL = srv.URL
	defer func() { oauthBaseURL = origBase }()

	t.Setenv("SIMASTER_CLIENT_ID", "env-client-id")
	t.Setenv("SIMASTER_CLIENT_SECRET", "env-client-secret")
	if err := InitFromEnv(); err != nil {
		t.Fatalf("InitFromEnv: %v", err)
	}

	if _, err := NewClient().Refresh("some-refresh-token"); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if got.Get("client_id") != "env-client-id" {
		t.Errorf("client_id: want env-client-id, got %q", got.Get("client_id"))
	}
	if got.Get("client_secret") != "env-client-secret" {
		t.Errorf("client_secret: want env-client-secret, got %q", got.Get("client_secret"))
	}
}
