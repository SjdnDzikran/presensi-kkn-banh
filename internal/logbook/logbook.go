package logbook

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"presensi/internal/simaster"
	"regexp"
	"strings"
	"sync"
	"time"
)

const baseURL = "https://simaster.ugm.ac.id"

// maxPoolSize caps how many parallel sessions we create for RPP fetching.
// SIMASTER enforces a per-session server-side lock on RPP page fetches,
// so distributing work across multiple logged-in sessions avoids the
// lock/unlock chain that would otherwise make fetching sequential (~2.5s per page).
const maxPoolSize = 8

var (
	logbookLinkRe   = regexp.MustCompile(`(?is)<a\s+href=['"]([^'"]*logbook_program[^'"]*)['"][^>]*>.*?pelaksanaan\s+program.*?</a>`)
	dataURLRe       = regexp.MustCompile(`'url'\s*:\s*["'](https://simaster\.ugm\.ac\.id/kkn/kkn/logbook_program_data/[^"']+)`)
	rppLinkRe       = regexp.MustCompile(`href='([^']+logbook_program_rpp[^']+)'`)
	subEntryMainRe  = regexp.MustCompile(`^(.*?)\s+\((.*?\d{2}:\d{2}.*?)\)\s+\[(.*?)\]`)
	presensiLinkRe  = regexp.MustCompile(`ajaxify=["']([^"']*logbook_kegiatan_presensi[^"']*)["']`)
	utamaMarkerRe   = regexp.MustCompile(`(?i)Program</b>\s*Utama`)
	bantuMarkerRe   = regexp.MustCompile(`(?i)Program</b>\s*Bantu`)
	cookieName      = "simasterUGM_cookie"
	ownerNIMRe      = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
	ownerCharsRe    = regexp.MustCompile(`[^a-z0-9]+`)
)

const (
	SectionUtama = "UTAMA"
	SectionBantu = "BANTU"
)

type SubEntry struct {
	Title          string
	DateTime       string
	Duration       string
	IsAttended     bool
	AttendanceLink string
}

type ProgramEntry struct {
	Title      string
	Date       string
	Section    string
	SubEntries []SubEntry
	ProgramID  string
}

type Result struct {
	Username   string
	Unattended []UnattendedItem
}

type UnattendedItem struct {
	ProgramTitle  string
	SubTitle      string
	Section       string
	DateTime      string
	AttendanceURL string
}

// FetchUnattended fetches all unattended logbook sub-entries for the logged-in user.
// It creates a pool of parallel sessions to speed up RPP page scraping,
// working around SIMASTER's per-session server-side lock.
func FetchUnattended(client *http.Client, username, password string) ([]UnattendedItem, error) {
	programs, err := fetchPrograms(client)
	if err != nil {
		return nil, fmt.Errorf("programs: %w", err)
	}

	if len(programs) == 0 {
		return nil, nil
	}

	pool := buildClientPool(username, password, len(programs))
	if len(pool) == 0 {
		pool = []*http.Client{client}
	}

	type rppResult struct {
		entries []ProgramEntry
		err     error
	}

	results := make([]rppResult, len(programs))
	var wg sync.WaitGroup

	for i, p := range programs {
		wg.Add(1)
		go func(idx int, actionURL string, worker *http.Client) {
			defer wg.Done()
			entries, err := fetchRPPEntries(worker, actionURL, username)
			results[idx] = rppResult{entries: entries, err: err}
		}(i, p.actionURL, pool[i%len(pool)])
	}

	wg.Wait()

	var unattended []UnattendedItem
	seenBantu := make(map[string]bool)
	for i, p := range programs {
		if results[i].err != nil {
			continue
		}
		for _, entry := range results[i].entries {
			for _, sub := range entry.SubEntries {
				if !sub.IsAttended && sub.AttendanceLink != "" {
					if entry.Section == SectionBantu {
						key := sub.Title + "|" + sub.DateTime
						if seenBantu[key] {
							continue
						}
						seenBantu[key] = true
					}
					unattended = append(unattended, UnattendedItem{
						ProgramTitle:  p.title,
						SubTitle:      sub.Title,
						Section:       entry.Section,
						DateTime:      sub.DateTime,
						AttendanceURL: sub.AttendanceLink,
					})
				}
			}
		}
	}

	return unattended, nil
}

// buildClientPool creates up to poolSize freshly authenticated HTTP clients.
// Each client gets its own cookie jar so SIMASTER treats them as independent sessions.
func buildClientPool(username, password string, count int) []*http.Client {
	poolSize := count
	if poolSize > maxPoolSize {
		poolSize = maxPoolSize
	}

	pool := make([]*http.Client, 0, poolSize)
	for i := 0; i < poolSize; i++ {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, Timeout: 30 * time.Second}
		if err := simaster.Login(c, username, password); err != nil {
			continue
		}
		pool = append(pool, c)
	}
	return pool
}

type programInfo struct {
	title     string
	actionURL string
}

// fetchPrograms fetches the KKN landing page, follows the "Pelaksanaan Program"
// link, and POSTs to the DataTables data URL to retrieve the full program list.
func fetchPrograms(client *http.Client) ([]programInfo, error) {
	resp, err := client.Get(baseURL + "/kkn/kkn")
	if err != nil {
		return nil, fmt.Errorf("kkn page: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	m := logbookLinkRe.FindStringSubmatch(string(body))
	if len(m) < 2 {
		return nil, fmt.Errorf("logbook link not found on KKN page")
	}

	link := m[1]
	if !strings.HasPrefix(link, "http") {
		link = baseURL + "/" + strings.TrimLeft(link, "/")
	}

	req, _ := http.NewRequest("GET", link, nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp2, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("logbook page: %w", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()

	var simasterToken string
	for _, c := range resp2.Cookies() {
		if c.Name == cookieName {
			simasterToken = c.Value
			break
		}
	}
	if simasterToken == "" {
		return nil, fmt.Errorf("simasterUGM_cookie not found")
	}

	dm := dataURLRe.FindStringSubmatch(string(body2))
	if len(dm) < 2 {
		return nil, fmt.Errorf("data URL not found in logbook page")
	}
	dataURL := dm[1]

	dtPayload := buildDataTablesPayload(simasterToken)

	req3, _ := http.NewRequest("POST", dataURL, strings.NewReader(dtPayload.Encode()))
	req3.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req3.Header.Set("X-Requested-With", "XMLHttpRequest")
	resp3, err := client.Do(req3)
	if err != nil {
		return nil, fmt.Errorf("data request: %w", err)
	}
	body3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()

	var dtResp struct {
		Data []struct {
			ProgramMhsID    string `json:"program_mhs_id"`
			ProgramMhsJudul string `json:"program_mhs_judul"`
			Action          string `json:"action"`
		} `json:"data"`
		CSRFValue string `json:"csrf_value"`
	}
	if err := json.Unmarshal(body3, &dtResp); err != nil {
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

func fetchRPPEntries(client *http.Client, actionURL string, owner string) ([]ProgramEntry, error) {
	resp, err := client.Get(actionURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return ParseRPPEntries(string(body), owner), nil
}

func ParseRPPEntries(html, owner string) []ProgramEntry {
	var entries []ProgramEntry

	utamaIdx := utamaMarkerRe.FindStringIndex(html)
	bantuIdx := bantuMarkerRe.FindStringIndex(html)

	var utamaHTML, bantuHTML string
	if utamaIdx != nil {
		endIdx := len(html)
		if bantuIdx != nil && bantuIdx[0] > utamaIdx[0] {
			endIdx = bantuIdx[0]
		}
		utamaHTML = html[utamaIdx[0]:endIdx]
	}
	if bantuIdx != nil {
		bantuHTML = html[bantuIdx[0]:]
	}

	entries = append(entries, parseSection(utamaHTML, SectionUtama, 2)...)
	entries = append(entries, parseSection(bantuHTML, SectionBantu, 4)...)

	return entries
}

func parseSection(html, section string, dateCol int) []ProgramEntry {
	var entries []ProgramEntry
	rows := strings.Split(html, "<tr")
	currentIdx := -1

	for _, row := range rows {
		if !strings.Contains(row, "</tr>") {
			continue
		}
		row = strings.TrimSpace(row)
		row = strings.TrimSuffix(row, "</tr>")
		row = strings.TrimPrefix(row, ">")

		tdCount := strings.Count(row, "<td")
		tds := extractTDContents(row)

		if tdCount >= 5 {
			currentIdx = -1
			if len(tds) < 4 {
				continue
			}
			entryTitle := cleanCellText(tds[1])
			if entryTitle == "" {
				continue
			}
			entryDate := ""
			if dateCol < len(tds) {
				entryDate = cleanCellText(tds[dateCol])
			}
			entries = append(entries, ProgramEntry{
				Title:   entryTitle,
				Date:    entryDate,
				Section: section,
			})
			currentIdx = len(entries) - 1
			continue
		}

		if tdCount >= 2 && currentIdx >= 0 {
			if len(tds) < 2 {
				continue
			}
			content := tds[1]
			if content == "" {
				continue
			}

			attendanceLink := ""
			if pm := presensiLinkRe.FindStringSubmatch(content); len(pm) > 1 {
				attendanceLink = pm[1]
			}

			isAttended := strings.Contains(content, "Sudah Presensi")
			cleanText := cleanCellText(content)

			sm := subEntryMainRe.FindStringSubmatch(cleanText)
			var subTitle, dateTime, duration string
			if len(sm) > 3 {
				subTitle = strings.TrimSpace(sm[1])
				dateTime = strings.TrimSpace(sm[2])
				duration = strings.TrimSpace(sm[3])
			} else {
				subTitle = cleanText
			}

			if subTitle == "" {
				continue
			}
			entries[currentIdx].SubEntries = append(entries[currentIdx].SubEntries, SubEntry{
				Title:          subTitle,
				DateTime:       dateTime,
				Duration:       duration,
				IsAttended:     isAttended,
				AttendanceLink: attendanceLink,
			})
		}
	}

	return entries
}

func matchesOwnerName(ownerCell, owner string) bool {
	if owner == "" {
		return true
	}
	normalizedOwnerCell := normalizeOwnerToken(ownerCell)
	normalizedOwner := normalizeOwnerToken(owner)
	if normalizedOwnerCell == "" || normalizedOwner == "" {
		return false
	}
	return normalizedOwnerCell == normalizedOwner || strings.Contains(normalizedOwnerCell, normalizedOwner) || strings.Contains(normalizedOwner, normalizedOwnerCell)
}

func normalizeOwnerToken(s string) string {
	s = cleanCellText(s)
	s = strings.ToLower(ownerNIMRe.ReplaceAllString(s, ""))
	return ownerCharsRe.ReplaceAllString(s, "")
}

func cleanCellText(s string) string {
	s = stripTags(s)
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func extractTDContents(row string) []string {
	var contents []string
	re := regexp.MustCompile(`(?s)<td[^>]*>(.*?)</td>`)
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
