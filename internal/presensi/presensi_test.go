package presensi

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
)

func TestFilterByLocation_MatchesCaseInsensitiveLocation(t *testing.T) {
	users := []userCred{{Username: "alviannomuhammadrasyied", Location: "Mrico"}}

	filtered := filterByLocation(users, "mrico", "ketos")

	if len(filtered) != 1 {
		t.Fatalf("filterByLocation() returned %d users, want 1", len(filtered))
	}
	if filtered[0].Username != "alviannomuhammadrasyied" {
		t.Fatalf("filterByLocation() kept %q, want %q", filtered[0].Username, "alviannomuhammadrasyied")
	}
}

func TestEnsureSimasterToken_ReturnsExistingCookie(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	jar.SetCookies(&url.URL{Scheme: "https", Host: "simaster.ugm.ac.id"}, []*http.Cookie{{
		Name:  "simasterUGM_cookie",
		Value: "existing-token",
	}})

	called := false
	token, err := ensureSimasterToken(client, func(*http.Client) error {
		called = true
		return nil
	})
	if err != nil {
		t.Fatalf("ensureSimasterToken() error = %v", err)
	}
	if token != "existing-token" {
		t.Fatalf("ensureSimasterToken() = %q, want %q", token, "existing-token")
	}
	if called {
		t.Fatal("warm-up callback should not run when cookie already exists")
	}
}

func TestEnsureSimasterToken_WarmsUpSessionWhenCookieMissing(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	token, err := ensureSimasterToken(client, func(c *http.Client) error {
		c.Jar.SetCookies(&url.URL{Scheme: "https", Host: "simaster.ugm.ac.id"}, []*http.Cookie{{
			Name:  "simasterUGM_cookie",
			Value: "warmed-token",
		}})
		return nil
	})
	if err != nil {
		t.Fatalf("ensureSimasterToken() error = %v", err)
	}
	if token != "warmed-token" {
		t.Fatalf("ensureSimasterToken() = %q, want %q", token, "warmed-token")
	}
}

func TestEnsureSimasterToken_ErrorsWhenCookieStillMissing(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	_, err := ensureSimasterToken(client, func(*http.Client) error { return nil })
	if err == nil {
		t.Fatal("ensureSimasterToken() expected error when cookie remains missing, got nil")
	}
}
