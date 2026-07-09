package logbook

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

const baseURL = "https://simaster.ugm.ac.id"

var (
	logbookLinkRe  = regexp.MustCompile(`(?i)<a\s+href=['"]([^'"]*logbook_program[^'"]*)['"][^>]*>.*?pelaksanaan\s+program.*?</a>`)
	dataURLRe      = regexp.MustCompile(`'url'\s*:\s*["'](https://simaster\.ugm\.ac\.id/kkn/kkn/logbook_program_data/[^"']+)`)
	rppLinkRe      = regexp.MustCompile(`href='([^']+logbook_program_rpp[^']+)'`)
	subEntryMainRe = regexp.MustCompile(`^(.*?)\s+\((.*?\d{2}:\d{2}.*?)\)\s+\[(.*?)\]`)
	ajaxifyRe      = regexp.MustCompile(`<a[^>]+ajaxify=["']([^"']+)["'][^>]*>`)
	cookieName     = "simasterUGM_cookie"
)

type SubEntry struct {
	Title          string
	DateTime       string
	Duration       string
	IsAttended     bool
	AttendanceLink string
}

type ProgramEntry struct {
	Title       string
	SubEntries  []SubEntry
	ProgramID   string
}

type Result struct {
	Username  string
	Unattended []UnattendedItem
}

type UnattendedItem struct {
	ProgramTitle string
	SubTitle     string
	AttendanceURL string
}

func FetchUnattended(client *http.Client, username string) ([]UnattendedItem, error) {
	simasterToken, err := fetchKKNPage(client)
	if err != nil {
		return nil, fmt.Errorf("kkn page: %w", err)
	}

	programs, err := fetchPrograms(client, simasterToken)
	if err != nil {
		return nil, fmt.Errorf("programs: %w", err)
	}

	var unattended []UnattendedItem
	for _, p := range programs {
		entries, err := fetchRPPEntries(client, p.actionURL, simasterToken)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			for _, sub := range entry.SubEntries {
				if !sub.IsAttended && sub.AttendanceLink != "" {
					unattended = append(unattended, UnattendedItem{
						ProgramTitle:   p.title,
						SubTitle:       sub.Title,
						AttendanceURL:  sub.AttendanceLink,
					})
				}
			}
		}
	}
	return unattended, nil
}

type programInfo struct {
	title     string
	actionURL string
}

func fetchKKNPage(client *http.Client) (string, error) {
	resp, err := client.Get(baseURL + "/kkn/kkn")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	m := logbookLinkRe.FindStringSubmatch(string(body))
	if len(m) < 2 {
		return "", fmt.Errorf("logbook link not found on KKN page")
	}

	link := m[1]
	if !strings.HasPrefix(link, "http") {
		link = baseURL + "/" + strings.TrimLeft(link, "/")
	}

	req, _ := http.NewRequest("GET", link, nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp2, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)

	var simasterToken string
	for _, c := range resp2.Cookies() {
		if c.Name == cookieName {
			simasterToken = c.Value
			break
		}
	}
	if simasterToken == "" {
		return "", fmt.Errorf("simasterUGM_cookie not found")
	}

	dm := dataURLRe.FindStringSubmatch(string(body2))
	if len(dm) < 2 {
		return "", fmt.Errorf("data URL not found in logbook page")
	}
	_ = dm[1] // data URL, not needed if we use the cookie method directly

	return simasterToken, nil
}

func fetchPrograms(client *http.Client, simasterToken string) ([]programInfo, error) {
	// Re-fetch the logbook page to get fresh data URL
	resp, err := client.Get(baseURL + "/kkn/kkn")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	m := logbookLinkRe.FindStringSubmatch(string(body))
	if len(m) < 2 {
		return nil, fmt.Errorf("logbook link not found")
	}
	link := m[1]
	if !strings.HasPrefix(link, "http") {
		link = baseURL + "/" + strings.TrimLeft(link, "/")
	}

	req, _ := http.NewRequest("GET", link, nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp2, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp2.Body.Close()
	body2, _ := io.ReadAll(resp2.Body)

	dm := dataURLRe.FindStringSubmatch(string(body2))
	if len(dm) < 2 {
		return nil, fmt.Errorf("data URL not found")
	}
	dataURL := dm[1]

	// Update token from fresh cookies
	var token string
	for _, c := range resp2.Cookies() {
		if c.Name == cookieName {
			token = c.Value
			break
		}
	}
	if token == "" {
		token = simasterToken
	}

	dtPayload := buildDataTablesPayload(token)

	req3, _ := http.NewRequest("POST", dataURL, strings.NewReader(dtPayload.Encode()))
	req3.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req3.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp3, err := client.Do(req3)
	if err != nil {
		return nil, err
	}
	defer resp3.Body.Close()
	body3, _ := io.ReadAll(resp3.Body)

	var dtResp struct {
		Data []struct {
			ProgramMhsID    string `json:"program_mhs_id"`
			ProgramMhsJudul string `json:"program_mhs_judul"`
			Action          string `json:"action"`
		} `json:"data"`
		CSRFValue string `json:"csrf_value"`
	}
	// Try to parse JSON
	dec := json.NewDecoder(strings.NewReader(string(body3)))
	if err := dec.Decode(&dtResp); err != nil {
		// Try with a simple map approach
		return nil, fmt.Errorf("decoding programs: %w", err)
	}

	if dtResp.CSRFValue != "" {
		client.Jar.SetCookies(
			&url.URL{Scheme: "https", Host: "simaster.ugm.ac.id"},
			[]*http.Cookie{{Name: cookieName, Value: dtResp.CSRFValue}},
		)
	}

	var programs []programInfo
	for _, p := range dtResp.Data {
		rm := rppLinkRe.FindStringSubmatch(p.Action)
		if len(rm) < 2 {
			continue
		}
		actionURL := rm[1]
		if !strings.HasPrefix(actionURL, "http") {
			actionURL = baseURL + "/" + strings.TrimLeft(actionURL, "/")
		}
		programs = append(programs, programInfo{
			title:     p.ProgramMhsJudul,
			actionURL: actionURL,
		})
	}
	return programs, nil
}

func fetchRPPEntries(client *http.Client, actionURL, simasterToken string) ([]ProgramEntry, error) {
	resp, err := client.Get(actionURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	html := string(body)

	var entries []ProgramEntry
	// Split by <tr> to process rows
	// Simple state machine approach
	rows := strings.Split(html, "<tr")
	var currentEntry *ProgramEntry

	for _, row := range rows {
		if !strings.Contains(row, "</tr>") {
			continue
		}
		row = strings.TrimSpace(row)
		row = strings.TrimSuffix(row, "</tr>")
		row = strings.TrimPrefix(row, ">")

		// Count columns by finding <td>
		tdCount := strings.Count(row, "<td")

		if tdCount >= 5 {
			// Entry header row: has index, title, date, location, action
			tds := extractTDContents(row)
			if len(tds) >= 2 {
				entryTitle := stripTags(tds[1])
				entryTitle = strings.TrimSpace(strings.ReplaceAll(entryTitle, "&nbsp;", " "))
				if entryTitle != "" {
					currentEntry = &ProgramEntry{
						Title:      entryTitle,
						SubEntries: nil,
					}
					entries = append(entries, ProgramEntry{})
					entries[len(entries)-1] = *currentEntry
					continue
				}
			}
		}

		if tdCount >= 2 && currentEntry != nil {
			// Sub-entry row
			tds := extractTDContents(row)
			if len(tds) >= 2 {
				content := tds[1]
				if content == "" {
					continue
				}

				attendanceLink := ""
				am := ajaxifyRe.FindStringSubmatch(content)
				if len(am) > 1 {
					attendanceLink = am[1]
				}

				isAttended := false
				if strings.Contains(content, "Sudah Presensi") {
					isAttended = true
				}

				// Clean text: remove span.label, span.pull-right, etc
				cleanText := stripTags(content)
				cleanText = strings.TrimSpace(strings.ReplaceAll(cleanText, "&nbsp;", " "))

				// Try to parse sub-entry format
				sm := subEntryMainRe.FindStringSubmatch(cleanText)
				var subTitle, dateTime, duration string
				if len(sm) > 3 {
					subTitle = strings.TrimSpace(sm[1])
					dateTime = strings.TrimSpace(sm[2])
					duration = strings.TrimSpace(sm[3])
				} else {
					subTitle = cleanText
				}

				if subTitle != "" {
					idx := len(entries) - 1
					if idx >= 0 {
						entries[idx].SubEntries = append(entries[idx].SubEntries, SubEntry{
							Title:          subTitle,
							DateTime:       dateTime,
							Duration:       duration,
							IsAttended:     isAttended,
							AttendanceLink: attendanceLink,
						})
					}
				}
			}
		}
	}

	return entries, nil
}

func extractTDContents(row string) []string {
	var contents []string
	re := regexp.MustCompile(`<td[^>]*>(.*?)</td>`)
	for _, m := range re.FindAllStringSubmatch(row, -1) {
		contents = append(contents, m[1])
	}
	return contents
}

func stripTags(s string) string {
	re := regexp.MustCompile(`<[^>]+>`)
	return re.ReplaceAllString(s, "")
}

func buildDataTablesPayload(token string) url.Values {
	v := url.Values{}
	v.Set("draw", "1")
	v.Set("start", "0")
	v.Set("length", "25")
	v.Set("search[value]", "")
	v.Set("search[regex]", "false")
	v.Set("dt", "{}")
	v.Set("simasterUGM_token", token)

	cols := []string{"no", "program_nama", "program_mhs_judul", "program_jenis_id", "program_mhs_keberlanjutan", "status_nama", "action"}
	for i, c := range cols {
		searchable := "false"
		orderable := "false"
		if i >= 1 && i <= 5 {
			searchable = "true"
			orderable = "true"
		}
		v.Set(fmt.Sprintf("columns[%d][data]", i), c)
		v.Set(fmt.Sprintf("columns[%d][name]", i), "")
		v.Set(fmt.Sprintf("columns[%d][searchable]", i), searchable)
		v.Set(fmt.Sprintf("columns[%d][orderable]", i), orderable)
		v.Set(fmt.Sprintf("columns[%d][search][value]", i), "")
		v.Set(fmt.Sprintf("columns[%d][search][regex]", i), "false")
	}
	return v
}
