package oauth

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	redirectURI = "id.ac.ugm.student.vnext.simaster://oauth2"

	ssoBaseURL = "https://sso.ugm.ac.id"

	clientIDEnv     = "SIMASTER_CLIENT_ID"
	clientSecretEnv = "SIMASTER_CLIENT_SECRET"
)

// clientID and clientSecret hold the Simaster OAuth client credentials. Load
// them once at startup with InitFromEnv.
var (
	clientID     string
	clientSecret string
)

var oauthBaseURL = "https://oauth.simaster.ugm.ac.id"

// InitFromEnv loads the Simaster OAuth client credentials from the environment.
// It returns an error when either variable is empty, so the process fails closed
// instead of sending an empty credential to the SSO token endpoint.
func InitFromEnv() error {
	id := os.Getenv(clientIDEnv)
	if id == "" {
		return fmt.Errorf("%s is not set", clientIDEnv)
	}
	secret := os.Getenv(clientSecretEnv)
	if secret == "" {
		return fmt.Errorf("%s is not set", clientSecretEnv)
	}
	clientID = id
	clientSecret = secret
	return nil
}

type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
}

var valueRe = regexp.MustCompile(`value\s*=\s*"([^"]+)"`)

func inputValue(html, name string) string {
	re := regexp.MustCompile(`<input[^>]*\s+name\s*=\s*"` + name + `"[^>]*>`)
	m := re.FindString(html)
	if m == "" {
		return ""
	}
	vm := valueRe.FindStringSubmatch(m)
	if len(vm) < 2 {
		return ""
	}
	return vm[1]
}

type Client struct {
	http *http.Client
}

func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{http: &http.Client{Jar: jar, CheckRedirect: redirectPolicy}}
}

func redirectPolicy(req *http.Request, via []*http.Request) error {
	if req.URL.Scheme != "https" && req.URL.Scheme != "http" {
		return http.ErrUseLastResponse
	}
	if len(via) >= 10 {
		return http.ErrUseLastResponse
	}
	return nil
}

func (c *Client) doNoRedirect(req *http.Request) (*http.Response, error) {
	saved := c.http.CheckRedirect
	c.http.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	defer func() { c.http.CheckRedirect = saved }()
	return c.http.Do(req)
}

func (c *Client) Login(username, password string) (TokenPair, error) {
	jsessionid, lt, err := c.getAuthPage()
	if err != nil {
		return TokenPair{}, fmt.Errorf("auth page: %w", err)
	}
	ticket, err := c.postLogin(jsessionid, lt, username, password)
	if err != nil {
		return TokenPair{}, fmt.Errorf("login: %w", err)
	}
	sessionCookie, err := c.getSessionCookie(ticket)
	if err != nil {
		return TokenPair{}, fmt.Errorf("session cookie: %w", err)
	}
	code, err := c.authorize(ticket, sessionCookie)
	if err != nil {
		return TokenPair{}, fmt.Errorf("authorize: %w", err)
	}
	token, err := c.exchange(code)
	if err != nil {
		return TokenPair{}, fmt.Errorf("token exchange: %w", err)
	}
	return token, nil
}

func (c *Client) getAuthPage() (jsessionid, lt string, err error) {
	u := fmt.Sprintf("%s/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s&scope=user.read%%20user.read-write-update%%20userDetail.read%%20alumni.read%%20student%%20pegawai.all.read%%20pegawai.unit.read%%20staff%%20tte%%20notif.create-read%%20ldap%%20parent.read%%20parent.read-write-update%%20mygate.read-write%%20vehicle.read%%20transgama.read",
		oauthBaseURL, clientID, url.QueryEscape(redirectURI))

	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.9")
	req.Header.Set("X-Requested-With", "id.ac.ugm.student.vnext.simaster")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "JSESSIONID" {
			jsessionid = cookie.Value
		}
	}
	html := string(body)
	lt = inputValue(html, "lt")
	if lt == "" {
		return "", "", fmt.Errorf("lt token not found in response")
	}
	return jsessionid, lt, nil
}

func (c *Client) getSessionCookie(ticket string) (string, error) {
	u := fmt.Sprintf("%s/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s&scope=user.read%%20user.read-write-update%%20userDetail.read%%20alumni.read%%20student%%20pegawai.all.read%%20pegawai.unit.read%%20staff%%20tte%%20notif.create-read%%20ldap%%20parent.read%%20parent.read-write-update%%20mygate.read-write%%20vehicle.read%%20transgama.read&ticket=%s",
		oauthBaseURL, clientID, url.QueryEscape(redirectURI), ticket)

	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.9")
	req.Header.Set("X-Requested-With", "id.ac.ugm.student.vnext.simaster")

	resp, err := c.doNoRedirect(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)

	for _, cookie := range resp.Cookies() {
		if cookie.Name == "session" {
			return cookie.Value, nil
		}
	}
	return "", nil
}

func (c *Client) postLogin(jsessionid, lt, username, password string) (string, error) {
	service := fmt.Sprintf("%s/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s&scope=user.read%%20user.read-write-update%%20userDetail.read%%20alumni.read%%20student%%20pegawai.all.read%%20pegawai.unit.read%%20staff%%20tte%%20notif.create-read%%20ldap%%20parent.read%%20parent.read-write-update%%20mygate.read-write%%20vehicle.read%%20transgama.read",
		oauthBaseURL, clientID, url.QueryEscape(redirectURI))

	u := fmt.Sprintf("%s/cas/login;jsessionid=%s?service=%s", ssoBaseURL, jsessionid, url.QueryEscape(service))

	data := url.Values{
		"username":  {username},
		"password":  {password},
		"lt":        {lt},
		"_eventId":  {"submit"},
		"submit":    {"LOGIN"},
	}

	req, _ := http.NewRequest("POST", u, strings.NewReader(data.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36")
	req.Header.Set("Origin", ssoBaseURL)
	req.Header.Set("Referer", u)

	resp, err := c.doNoRedirect(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 302 {
		io.Copy(io.Discard, resp.Body)
		return "", fmt.Errorf("login failed with status %d", resp.StatusCode)
	}

	loc := resp.Header.Get("Location")
	if loc == "" {
		return "", fmt.Errorf("no redirect location after login")
	}

	parsed, _ := url.Parse(loc)
	return parsed.Query().Get("ticket"), nil
}

func (c *Client) authorize(ticket, sessionCookie string) (string, error) {
	u := fmt.Sprintf("%s/oauth/authorize?response_type=code&client_id=%s&redirect_uri=%s&scope=user.read%%20user.read-write-update%%20userDetail.read%%20alumni.read%%20student%%20pegawai.all.read%%20pegawai.unit.read%%20staff%%20tte%%20notif.create-read%%20ldap%%20parent.read%%20parent.read-write-update%%20mygate.read-write%%20vehicle.read%%20transgama.read&ticket=%s",
		oauthBaseURL, clientID, url.QueryEscape(redirectURI), ticket)

	if sessionCookie != "" {
		c.http.Jar.SetCookies(
			&url.URL{Scheme: "https", Host: "oauth.simaster.ugm.ac.id"},
			[]*http.Cookie{{Name: "session", Value: sessionCookie}},
		)
	}

	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36")
	req.Header.Set("Cache-Control", "max-age=0")
	req.Header.Set("Origin", oauthBaseURL)
	req.Header.Set("Referer", u)

	// Step 1: GET consent page
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	// If auto-redirected with code, return it
	if resp.StatusCode == 302 {
		loc := resp.Header.Get("Location")
		if parsed, err := url.Parse(loc); err == nil {
			if code := parsed.Query().Get("code"); code != "" {
				return code, nil
			}
		}
	}

	// Extract CSRF token
	csrfToken := inputValue(string(body), "csrf_token")

	// Update session
	for _, cookie := range resp.Cookies() {
		if cookie.Name == "session" {
			sessionCookie = cookie.Value
			c.http.Jar.SetCookies(
				&url.URL{Scheme: "https", Host: "oauth.simaster.ugm.ac.id"},
				[]*http.Cookie{{Name: "session", Value: sessionCookie}},
			)
		}
	}

	// Step 2: POST consent
	data := url.Values{"confirm": {"Izinkan"}}
	if csrfToken != "" {
		data.Set("csrf_token", csrfToken)
	}

	req2, _ := http.NewRequest("POST", u, strings.NewReader(data.Encode()))
	req2.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req2.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36")
	req2.Header.Set("Origin", oauthBaseURL)
	req2.Header.Set("Referer", u)

	resp2, err := c.doNoRedirect(req2)
	if err != nil {
		return "", err
	}
	defer resp2.Body.Close()
	io.Copy(io.Discard, resp2.Body)

	if resp2.StatusCode != 302 {
		return "", fmt.Errorf("authorize POST returned %d", resp2.StatusCode)
	}

	loc := resp2.Header.Get("Location")
	parsed, _ := url.Parse(loc)
	return parsed.Query().Get("code"), nil
}

func (c *Client) requestToken(data url.Values) (TokenPair, error) {
	u := oauthBaseURL + "/oauth/token"

	req, _ := http.NewRequest("POST", u, strings.NewReader(data.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Dart/3.1 (dart:io)")
	req.Header.Set("Accept-Encoding", "gzip")

	resp, err := c.http.Do(req)
	if err != nil {
		return TokenPair{}, err
	}
	defer resp.Body.Close()

	var result struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return TokenPair{}, err
	}
	if result.AccessToken == "" {
		return TokenPair{}, fmt.Errorf("no access_token in response")
	}
	return TokenPair{
		AccessToken:  result.AccessToken,
		RefreshToken: result.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(result.ExpiresIn) * time.Second),
	}, nil
}

func (c *Client) exchange(code string) (TokenPair, error) {
	return c.requestToken(url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
	})
}

func (c *Client) Refresh(refreshToken string) (TokenPair, error) {
	return c.requestToken(url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {clientID},
		"client_secret": {clientSecret},
	})
}
