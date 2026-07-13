package simaster

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

type loginResponse struct {
	IsLogin      interface{} `json:"isLogin"`
	NamaLengkap  string      `json:"namaLengkap,omitempty"`
	Nama         string      `json:"nama,omitempty"`
	Message      string      `json:"message,omitempty"`
}

type attendanceResponse struct {
	Status  string `json:"status"`
	Message string `json:"message,omitempty"`
	Msg     string `json:"msg,omitempty"`
}

const baseURL = "https://simaster.ugm.ac.id"

func Login(client *http.Client, username, password string) error {
	if err := serviceLogin(client, username, password); err == nil {
		return nil
	}
	slog.Info("service_login failed, trying SSO fallback", "username", username)
	return ssoLogin(baseURL, client, username, password, Solver)
}

func serviceLogin(client *http.Client, username, password string) error {
	form := url.Values{
		"aId":      {""},
		"username": {username},
		"password": {password},
	}

	resp, err := client.PostForm(baseURL+"/services/simaster/service_login", form)
	if err != nil {
		return fmt.Errorf("login request failed: %w", err)
	}
	defer func() {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	var lr loginResponse
	if err := json.NewDecoder(resp.Body).Decode(&lr); err != nil {
		return fmt.Errorf("login response decode failed: %w", err)
	}

	switch v := lr.IsLogin.(type) {
	case float64:
		if v == 1 {
			return nil
		}
	case int:
		if v == 1 {
			return nil
		}
	}

	msg := lr.Message
	if msg == "" {
		msg = lr.Nama
	}
	if msg == "" {
		msg = lr.NamaLengkap
	}
	return fmt.Errorf("login failed: %s", msg)
}

func PostAttendance(client *http.Client, token string, urlStr string, lat, lng float64) (bool, error) {
	segments := strings.FieldsFunc(strings.TrimRight(urlStr, "/"), func(r rune) bool {
		return r == '/'
	})

	n := len(segments)
	if n < 5 {
		return false, fmt.Errorf("url path has insufficient segments: %s", urlStr)
	}

	timelineId := segments[n-5]
	rppJenisProgram := segments[n-4]
	rppMhsId := segments[n-3]
	kegiatanMhsId := segments[n-2]
	programMhsId := segments[n-1]

	form := url.Values{
		"timelineId":          {timelineId},
		"rppJenisProgram":     {rppJenisProgram},
		"rppMhsId":            {rppMhsId},
		"kegiatanMhsId":       {kegiatanMhsId},
		"programMhsId":        {programMhsId},
		"agreement":           {"1"},
		"latitude":            {fmt.Sprintf("%v", lat)},
		"longtitude":          {fmt.Sprintf("%v", lng)},
		"simasterUGM_token":   {token},
	}

	resp, err := client.PostForm(baseURL+"/kkn/kkn/logbook_kegiatan_presensi", form)
	if err != nil {
		return false, fmt.Errorf("attendance request failed: %w", err)
	}
	defer func() {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	var ar attendanceResponse
	if err := json.NewDecoder(resp.Body).Decode(&ar); err != nil {
		return false, fmt.Errorf("attendance response decode failed: %w", err)
	}

	if ar.Status == "success" {
		return true, nil
	}

	msg := ar.Message
	if msg == "" {
		msg = ar.Msg
	}
	return false, fmt.Errorf("attendance failed: %s", msg)
}
