package simaster

import (
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const (
	ssoBaseURL         = "https://sso.ugm.ac.id"
	signinPath         = "/ugmfw/signin_simaster/signin_proses"
	captchaVerifyPath  = "/ugmfw/signin_simaster/captchasound_verification"
	captchaImagePath   = "/ugmfw/signin_simaster/captcha_sound/"
	homePath           = "/beranda"
	maxCaptchaAttempts = 5
	maxRedirects       = 10

	ssoUserAgent = "Mozilla/5.0 (Linux; Android 12; sdk_gphone64_x86_64 Build/SE1A.220826.008; wv) " +
		"AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/91.0.4472.114 Mobile Safari/537.36"
)

type captchaStatus int

const (
	captchaSuccess captchaStatus = iota
	captchaWrong
	captchaSessionLost
)

type captchaSolver interface {
	Solve(imgBytes []byte) (string, error)
}

var (
	inputTagRe  = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	attrRe      = regexp.MustCompile(`(?i)([a-zA-Z_:][a-zA-Z0-9_:\-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

func extractLTToken(html string) (string, bool) {
	return extractInputValue(html, "lt")
}

func extractCaptchaToken(html string) (string, bool) {
	return extractInputValue(html, "simasterUGM_token")
}

func extractInputValue(html, name string) (string, bool) {
	for _, tag := range inputTagRe.FindAllString(html, -1) {
		attrs := map[string]string{}
		for _, m := range attrRe.FindAllStringSubmatch(tag, -1) {
			value := m[2]
			if value == "" {
				value = m[3]
			}
			attrs[strings.ToLower(m[1])] = value
		}
		if attrs["name"] == name {
			value, ok := attrs["value"]
			if ok {
				return value, true
			}
		}
	}
	return "", false
}

func isCaptchaRequired(rawURL string) bool {
	return strings.Contains(rawURL, "/captchasound_verification")
}

func captchaVerifyResult(rawURL string) captchaStatus {
	lower := strings.ToLower(rawURL)
	if strings.Contains(lower, "captcha") {
		return captchaWrong
	}
	if strings.Contains(lower, "login") || strings.Contains(lower, "signin") {
		return captchaSessionLost
	}
	return captchaSuccess
}

func captchaCacheBuster() string {
	b := make([]byte, 16)
	rand.Read(b)
	h := md5.Sum([]byte(fmt.Sprintf("%x", b)))
	return hex.EncodeToString(h[:])
}

func extractServiceParam(ssoURL string) string {
	u, err := url.Parse(ssoURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("service")
}

func resolveLocation(baseURL, location string) string {
	if strings.HasPrefix(location, "http") {
		return location
	}
	base, err := url.Parse(baseURL)
	if err != nil {
		return location
	}
	ref, err := url.Parse(location)
	if err != nil {
		return location
	}
	return base.ResolveReference(ref).String()
}

func ssoLogin(base string, client *http.Client, username, password string, solver captchaSolver) error {
	nrc := *client
	nrc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	client = &nrc

	signinURL := base + signinPath

	resp, err := client.Get(signinURL)
	if err != nil {
		return fmt.Errorf("sso: signin_proses request failed: %w", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return fmt.Errorf("sso: unexpected status %d from signin_proses", resp.StatusCode)
	}

	ssoURL := resolveLocation(signinURL, resp.Header.Get("Location"))
	if ssoURL == "" {
		return fmt.Errorf("sso: no redirect from signin_proses")
	}

	resp, err = getFollowingRedirects(client, ssoURL, maxRedirects)
	if err != nil {
		return fmt.Errorf("sso: failed to load SSO page: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	ltToken, ok := extractLTToken(string(body))
	if !ok {
		return fmt.Errorf("sso: could not extract lt token from SSO page")
	}

	service := extractServiceParam(ssoURL)

	ssoParsed, _ := url.Parse(ssoURL)
	var jsessionID string
	if client.Jar != nil {
		for _, c := range client.Jar.Cookies(ssoParsed) {
			if c.Name == "JSESSIONID" {
				jsessionID = c.Value
				break
			}
		}
	}

	casLoginURL := ssoParsed.Scheme + "://" + ssoParsed.Host + "/cas/login"
	if jsessionID != "" {
		casLoginURL += ";jsessionid=" + jsessionID
	}

	form := url.Values{
		"username": {username},
		"password": {password},
		"lt":       {ltToken},
		"_eventId": {"submit"},
		"submit":   {"LOGIN"},
	}
	if service != "" {
		form.Set("service", service)
	}

	req, err := http.NewRequest(http.MethodPost, casLoginURL, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("sso: failed to create CAS login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", ssoUserAgent)
	req.Header.Set("Origin", ssoParsed.Scheme+"://"+ssoParsed.Host)
	req.Header.Set("Referer", ssoURL)

	resp, err = client.Do(req)
	if err != nil {
		return fmt.Errorf("sso: CAS login request failed: %w", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusFound {
		return fmt.Errorf("sso: CAS login rejected (status %d)", resp.StatusCode)
	}

	ticketURL := resolveLocation(casLoginURL, resp.Header.Get("Location"))
	if ticketURL == "" {
		return fmt.Errorf("sso: no redirect after CAS login")
	}

	for i := 0; i < maxRedirects; i++ {
		nextURL := ticketURL

		resp, err = client.Get(nextURL)
		if err != nil {
			return fmt.Errorf("sso: redirect chain failed: %w", err)
		}

		if isCaptchaRequired(nextURL) {
			if resp.StatusCode >= 300 && resp.StatusCode < 400 {
				location := resp.Header.Get("Location")
				io.Copy(io.Discard, resp.Body)
				resp.Body.Close()

				if location == "" {
					return fmt.Errorf("sso: captcha redirect missing location")
				}

				redirectURL := resolveLocation(nextURL, location)
				switch captchaVerifyResult(redirectURL) {
				case captchaSuccess:
					break
				case captchaSessionLost:
					return fmt.Errorf("sso: session lost before captcha page loaded")
				default:
					ticketURL = redirectURL
					continue
				}
				break
			}

			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			if solver == nil {
				return fmt.Errorf("sso: captcha required but no solver available")
			}

			if err := solveCaptcha(client, base, string(body), solver); err != nil {
				return fmt.Errorf("sso: captcha verification failed: %w", err)
			}
			break
		}

		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			break
		}

		location := resp.Header.Get("Location")
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()

		if location == "" {
			break
		}
		ticketURL = resolveLocation(nextURL, location)
	}

	homeURL := base + homePath
	resp, err = getFollowingRedirects(client, homeURL, maxRedirects)
	if err != nil {
		return fmt.Errorf("sso: session validation failed: %w", err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sso: session not valid (beranda status %d)", resp.StatusCode)
	}

	finalURL := resp.Request.URL.String()
	lower := strings.ToLower(finalURL)
	if strings.Contains(lower, "notfound") || strings.Contains(lower, "login") {
		return fmt.Errorf("sso: session not valid (redirected to %s)", finalURL)
	}

	slog.Info("SSO login successful", "username", username)
	return nil
}

func solveCaptcha(client *http.Client, base, captchaPageHTML string, solver captchaSolver) error {
	token, ok := extractCaptchaToken(captchaPageHTML)
	if !ok {
		return fmt.Errorf("could not extract simasterUGM_token from captcha page")
	}

	verifyURL := base + captchaVerifyPath
	imageBaseURL := base + captchaImagePath

	for attempt := 1; attempt <= maxCaptchaAttempts; attempt++ {
		slog.Info("solving captcha", "attempt", attempt, "max", maxCaptchaAttempts)

		captchaURL := imageBaseURL + "?_=" + captchaCacheBuster()
		imgResp, err := client.Get(captchaURL)
		if err != nil {
			return fmt.Errorf("failed to fetch captcha image: %w", err)
		}
		if imgResp.StatusCode != http.StatusOK {
			imgResp.Body.Close()
			return fmt.Errorf("captcha image returned status %d", imgResp.StatusCode)
		}
		imgBytes, _ := io.ReadAll(imgResp.Body)
		imgResp.Body.Close()

		captchaText, err := solver.Solve(imgBytes)
		if err != nil {
			slog.Warn("captcha OCR failed", "error", err)
			continue
		}
		if captchaText == "" {
			slog.Warn("captcha OCR returned empty result")
			continue
		}

		slog.Info("captcha solved", "text", captchaText)

		form := url.Values{
			"simasterUGM_token": {token},
			"captcha":           {captchaText},
		}

		req, err := http.NewRequest(http.MethodPost, verifyURL, strings.NewReader(form.Encode()))
		if err != nil {
			return fmt.Errorf("failed to create captcha verify request: %w", err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("User-Agent", ssoUserAgent)
		req.Header.Set("Referer", verifyURL)

		verifyResp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("captcha verify request failed: %w", err)
		}

		verifyResp, err = followRedirectsFrom(client, verifyResp, maxRedirects)
		if err != nil {
			return fmt.Errorf("captcha verify redirect chain failed: %w", err)
		}

		finalURL := verifyResp.Request.URL.String()
		body, _ := io.ReadAll(verifyResp.Body)
		verifyResp.Body.Close()

		switch captchaVerifyResult(finalURL) {
		case captchaWrong:
			slog.Warn("captcha verification failed, retrying", "attempt", attempt)
			if newToken, ok := extractCaptchaToken(string(body)); ok {
				token = newToken
			}
			continue
		case captchaSessionLost:
			return fmt.Errorf("session lost during captcha verification")
		case captchaSuccess:
			slog.Info("captcha verification successful")
			return nil
		}
	}

	return fmt.Errorf("captcha verification failed after %d attempts", maxCaptchaAttempts)
}

func getFollowingRedirects(client *http.Client, rawURL string, maxHops int) (*http.Response, error) {
	for i := 0; i < maxHops; i++ {
		resp, err := client.Get(rawURL)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			location := resp.Header.Get("Location")
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if location == "" {
				return nil, fmt.Errorf("redirect with no Location header")
			}
			rawURL = resolveLocation(rawURL, location)
			continue
		}
		return resp, nil
	}
	return nil, fmt.Errorf("too many redirects")
}

func followRedirectsFrom(client *http.Client, resp *http.Response, maxHops int) (*http.Response, error) {
	currentURL := resp.Request.URL.String()
	for i := 0; i < maxHops; i++ {
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			return resp, nil
		}
		location := resp.Header.Get("Location")
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if location == "" {
			return nil, fmt.Errorf("redirect with no Location header")
		}
		nextURL := resolveLocation(currentURL, location)
		var err error
		resp, err = client.Get(nextURL)
		if err != nil {
			return nil, err
		}
		currentURL = nextURL
	}
	return nil, fmt.Errorf("too many redirects")
}
