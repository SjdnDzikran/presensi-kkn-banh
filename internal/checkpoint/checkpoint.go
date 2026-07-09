package checkpoint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type TokenExpiredError struct {
	Username string
}

func (e *TokenExpiredError) Error() string {
	return fmt.Sprintf("token expired for user %s", e.Username)
}

type Session struct {
	ID       string
	Location string
	Time     string
}

func readAndCheckBody(resp *http.Response) ([]byte, error) {
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}
	return body, nil
}

func checkForTokenExpired(body []byte, username string, statusCode int) error {
	if statusCode == http.StatusUnauthorized && strings.Contains(string(body), "TOKEN_EXPIRED") {
		return &TokenExpiredError{Username: username}
	}
	return nil
}

func CheckIn(client *http.Client, username string, token string, qrValue float64, lat float64, lng float64) error {
	url := fmt.Sprintf("https://api.simaster.ugm.ac.id/vnext/v1/checkpoint/checkin/%s/%v?lat=%v&long=%v", username, qrValue, lat, lng)

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewBuffer(nil))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to execute request: %w", err)
	}

	body, err := readAndCheckBody(resp)
	if err != nil {
		return err
	}

	if resp.StatusCode == http.StatusUnauthorized {
		if err := checkForTokenExpired(body, username, resp.StatusCode); err != nil {
			return err
		}
	}

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("checkin failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	return nil
}

func CheckActiveSession(client *http.Client, username string, token string) (*Session, error) {
	url := fmt.Sprintf("https://api.simaster.ugm.ac.id/vnext/v1/checkpoint/get_active_session/%s", username)

	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}

	body, err := readAndCheckBody(resp)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}

	if resp.StatusCode == http.StatusUnauthorized {
		if err := checkForTokenExpired(body, username, resp.StatusCode); err != nil {
			return nil, err
		}
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get active session failed with status code %d", resp.StatusCode)
	}

	var result struct {
		CheckPointLogID      int    `json:"check_point_log_id"`
		CheckPointNama       string `json:"check_point_nama"`
		CheckPointLogCheckIn string `json:"check_point_log_check_in"`
	}

	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &Session{
		ID:       fmt.Sprintf("%d", result.CheckPointLogID),
		Location: result.CheckPointNama,
		Time:     result.CheckPointLogCheckIn,
	}, nil
}
