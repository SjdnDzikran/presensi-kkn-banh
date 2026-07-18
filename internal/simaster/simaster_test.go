package simaster

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractLTToken(t *testing.T) {
	tests := []struct {
		name  string
		html  string
		want  string
		found bool
	}{
		{
			name:  "standard lt token",
			html:  `<input type="hidden" name="lt" value="LT-1234567890-abcdefgh" />`,
			want:  "LT-1234567890-abcdefgh",
			found: true,
		},
		{
			name:  "lt token in full form",
			html:  `<form><input type="hidden" name="lt" value="LT-98765-bcd" /><input type="submit" /></form>`,
			want:  "LT-98765-bcd",
			found: true,
		},
		{
			name:  "no lt token",
			html:  `<form><input type="text" name="username" /></form>`,
			want:  "",
			found: false,
		},
		{
			name:  "empty html",
			html:  "",
			want:  "",
			found: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := extractLTToken(tt.html)
			if got != tt.want || found != tt.found {
				t.Errorf("extractLTToken() = (%q, %v), want (%q, %v)", got, found, tt.want, tt.found)
			}
		})
	}
}

func TestExtractCaptchaToken(t *testing.T) {
	tests := []struct {
		name  string
		html  string
		want  string
		found bool
	}{
		{
			name:  "standard captcha token",
			html:  `<input type="hidden" name="simasterUGM_token" value="abc123def456" />`,
			want:  "abc123def456",
			found: true,
		},
		{
			name:  "token with extra attributes",
			html:  `<input type="hidden" name="simasterUGM_token" id="csrf" value="xyz789" />`,
			want:  "xyz789",
			found: true,
		},
		{
			name:  "token with single quotes",
			html:  `<input type='hidden' name='simasterUGM_token' value='single-quote-token' />`,
			want:  "single-quote-token",
			found: true,
		},
		{
			name:  "token with value before name",
			html:  `<input value="reordered-token" type="hidden" name="simasterUGM_token" />`,
			want:  "reordered-token",
			found: true,
		},
		{
			name:  "no captcha token",
			html:  `<form><input type="text" name="captcha" /></form>`,
			want:  "",
			found: false,
		},
		{
			name:  "empty html",
			html:  "",
			want:  "",
			found: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := extractCaptchaToken(tt.html)
			if got != tt.want || found != tt.found {
				t.Errorf("extractCaptchaToken() = (%q, %v), want (%q, %v)", got, found, tt.want, tt.found)
			}
		})
	}
}

func TestIsCaptchaRequired(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want bool
	}{
		{
			name: "captcha verification url",
			url:  "https://simaster.ugm.ac.id/ugmfw/signin_simaster/captchasound_verification",
			want: true,
		},
		{
			name: "beranda url",
			url:  "https://simaster.ugm.ac.id/beranda",
			want: false,
		},
		{
			name: "login url",
			url:  "https://sso.ugm.ac.id/cas/login?service=https://simaster.ugm.ac.id",
			want: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isCaptchaRequired(tt.url); got != tt.want {
				t.Errorf("isCaptchaRequired(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestCaptchaVerifyResult(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want captchaStatus
	}{
		{
			name: "still on captcha page - wrong answer",
			url:  "https://simaster.ugm.ac.id/ugmfw/signin_simaster/captchasound_verification",
			want: captchaWrong,
		},
		{
			name: "redirected to login - session lost",
			url:  "https://simaster.ugm.ac.id/ugmfw/signin_simaster/login",
			want: captchaSessionLost,
		},
		{
			name: "redirected to signin - session lost",
			url:  "https://sso.ugm.ac.id/cas/signin",
			want: captchaSessionLost,
		},
		{
			name: "beranda - success",
			url:  "https://simaster.ugm.ac.id/beranda",
			want: captchaSuccess,
		},
		{
			name: "dashboard - success",
			url:  "https://simaster.ugm.ac.id/dashboard",
			want: captchaSuccess,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := captchaVerifyResult(tt.url); got != tt.want {
				t.Errorf("captchaVerifyResult(%q) = %v, want %v", tt.url, got, tt.want)
			}
		})
	}
}

func TestCaptchaCacheBuster(t *testing.T) {
	b1 := captchaCacheBuster()
	b2 := captchaCacheBuster()

	if len(b1) != 32 {
		t.Errorf("captchaCacheBuster() returned %q, want 32 chars", b1)
	}
	if b1 == b2 {
		t.Errorf("captchaCacheBuster() returned same value twice: %q", b1)
	}
}

func TestExtractServiceParam(t *testing.T) {
	tests := []struct {
		name   string
		ssoURL string
		want   string
	}{
		{
			name:   "with service param",
			ssoURL: "https://sso.ugm.ac.id/cas/login?service=https://simaster.ugm.ac.id/ugmfw/signin_simaster/signin_proses",
			want:   "https://simaster.ugm.ac.id/ugmfw/signin_simaster/signin_proses",
		},
		{
			name:   "without service param",
			ssoURL: "https://sso.ugm.ac.id/cas/login",
			want:   "",
		},
		{
			name:   "with multiple params",
			ssoURL: "https://sso.ugm.ac.id/cas/login?service=https://example.com&other=val",
			want:   "https://example.com",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := extractServiceParam(tt.ssoURL); got != tt.want {
				t.Errorf("extractServiceParam(%q) = %q, want %q", tt.ssoURL, got, tt.want)
			}
		})
	}
}

func TestSSOLogin_FullFlow_WithCaptcha(t *testing.T) {
	const (
		testUser     = "testuser"
		testPass     = "testpass"
		ltToken      = "LT-12345-testtoken"
		captchaToken = "csrf-abc123"
	)

	var solverCalled bool
	mockSolver := &mockCaptchaSolver{
		result: "abcd",
		onSolve: func() {
			solverCalled = true
		},
	}

	srv := newSSOTestServer(t, ltToken, captchaToken, true, "abcd")
	defer srv.Close()

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	err := ssoLogin(srv.URL, client, testUser, testPass, mockSolver)
	if err != nil {
		t.Fatalf("ssoLogin() error = %v", err)
	}
	if !solverCalled {
		t.Error("captcha solver was not called")
	}
}

func TestSSOLogin_NoCaptcha(t *testing.T) {
	const (
		testUser = "testuser"
		testPass = "testpass"
		ltToken  = "LT-9999-notoken"
	)

	srv := newSSOTestServer(t, ltToken, "", false, "")
	defer srv.Close()

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	err := ssoLogin(srv.URL, client, testUser, testPass, nil)
	if err != nil {
		t.Fatalf("ssoLogin() error = %v", err)
	}
}

func TestSSOLogin_CaptchaRequiredButNoSolver(t *testing.T) {
	const ltToken = "LT-5555-nosolver"

	srv := newSSOTestServer(t, ltToken, "csrf-token", true, "")
	defer srv.Close()

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	err := ssoLogin(srv.URL, client, "user", "pass", nil)
	if err == nil {
		t.Fatal("ssoLogin() expected error when captcha required but no solver, got nil")
	}
	if !strings.Contains(err.Error(), "captcha") {
		t.Errorf("ssoLogin() error should mention captcha, got: %v", err)
	}
}

func TestSSOLogin_CaptchaURLRedirectsToBeranda(t *testing.T) {
	const (
		testUser = "testuser"
		testPass = "testpass"
		ltToken  = "LT-redirect-success"
	)

	var solverCalled bool
	mockSolver := &mockCaptchaSolver{
		result: "abcd",
		onSolve: func() {
			solverCalled = true
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ugmfw/signin_simaster/signin_proses", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "ticket=") {
			http.Redirect(w, r, "/ugmfw/signin_simaster/captchasound_verification", http.StatusFound)
			return
		}
		http.Redirect(w, r, "/cas/login?service=/ugmfw/signin_simaster/signin_proses", http.StatusFound)
	})
	mux.HandleFunc("/cas/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Redirect(w, r, "/ugmfw/signin_simaster/signin_proses?ticket=ST-redirect-ticket", http.StatusFound)
			return
		}
		w.Write([]byte(`<form><input type="hidden" name="lt" value="` + ltToken + `" /></form>`))
	})
	mux.HandleFunc("/ugmfw/signin_simaster/captchasound_verification", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/beranda", http.StatusFound)
	})
	mux.HandleFunc("/beranda", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("<html><body>Welcome</body></html>"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	err := ssoLogin(srv.URL, client, testUser, testPass, mockSolver)
	if err != nil {
		t.Fatalf("ssoLogin() error = %v", err)
	}
	if solverCalled {
		t.Fatal("captcha solver should not be called when captcha URL redirects to beranda")
	}
}

type mockCaptchaSolver struct {
	result  string
	onSolve func()
}

func (m *mockCaptchaSolver) Solve(imgBytes []byte) (string, error) {
	if m.onSolve != nil {
		m.onSolve()
	}
	return m.result, nil
}

func newSSOTestServer(t *testing.T, ltToken, captchaToken string, requireCaptcha bool, captchaAnswer string) *httptest.Server {
	t.Helper()

	mux := http.NewServeMux()

	mux.HandleFunc("/ugmfw/signin_simaster/signin_proses", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "ticket=") {
			if requireCaptcha {
				http.Redirect(w, r, "/ugmfw/signin_simaster/captchasound_verification", http.StatusFound)
			} else {
				http.Redirect(w, r, "/beranda", http.StatusFound)
			}
			return
		}
		ssoURL := "/cas/login?service=" + r.Host + "/ugmfw/signin_simaster/signin_proses"
		http.Redirect(w, r, ssoURL, http.StatusFound)
	})

	mux.HandleFunc("/cas/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			ticketURL := "/ugmfw/signin_simaster/signin_proses?ticket=ST-fake-ticket"
			http.Redirect(w, r, ticketURL, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form><input type="hidden" name="lt" value="` + ltToken + `" /></form>`))
	})

	mux.HandleFunc("/ugmfw/signin_simaster/captchasound_verification", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Redirect(w, r, "/beranda", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<form><input type="hidden" name="simasterUGM_token" value="` + captchaToken + `" /></form>`))
	})

	mux.HandleFunc("/ugmfw/signin_simaster/captcha_sound/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("fake-image-bytes"))
	})

	mux.HandleFunc("/beranda", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("<html><body>Welcome</body></html>"))
	})

	return httptest.NewServer(mux)
}
