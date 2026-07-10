package presensi

import (
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"presensi/internal/checkpoint"
	"presensi/internal/config"
	"presensi/internal/db"
	"presensi/internal/locations"
	"presensi/internal/logbook"
	"presensi/internal/oauth"
	"presensi/internal/simaster"
	"sync"
	"time"
)

func randomPoint(lat, lng float64, radius int) (float64, float64) {
	angle := rand.Float64() * 2 * math.Pi
	dist := math.Sqrt(rand.Float64()) * float64(radius)
	dLat := dist / 111320.0
	dLng := dist / (111320.0 * math.Cos(lat*math.Pi/180))
	return lat + dLat*math.Cos(angle), lng + dLng*math.Sin(angle)
}

type UserResult struct {
	Username string `json:"username"`
	Feature  string `json:"feature"`
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
}

type Summary struct {
	Results []UserResult `json:"results"`
}

func (s *Summary) AllOK() bool {
	for _, r := range s.Results {
		if r.Status != "ok" && r.Status != "skipped" {
			return false
		}
	}
	return true
}

type credentialProvider func() ([]userCred, error)

type userCred struct {
	Username string
	Password string
	Location string
}

func credsFromConfig(cfg *config.Config) credentialProvider {
	return func() ([]userCred, error) {
		var users []userCred
		for u, v := range cfg.Users {
			users = append(users, userCred{Username: u, Password: v.Password, Location: v.Location})
		}
		return users, nil
	}
}

func credsFromDB(store *db.Store) credentialProvider {
	return func() ([]userCred, error) {
		dbUsers, err := store.LoadUsers()
		if err != nil {
			return nil, err
		}
		users := make([]userCred, len(dbUsers))
		for i, u := range dbUsers {
			users[i] = userCred{Username: u.Username, Password: u.Password, Location: u.Location}
		}
		return users, nil
	}
}

type KKNPresensi struct {
	cfg     *config.Config
	creds   credentialProvider
	results []UserResult
	mu      sync.Mutex
}

func NewKKN(cfg *config.Config) *KKNPresensi {
	return &KKNPresensi{cfg: cfg, creds: credsFromConfig(cfg)}
}

func (k *KKNPresensi) UseDB(store *db.Store) *KKNPresensi {
	k.creds = credsFromDB(store)
	return k
}

func (k *KKNPresensi) Run() *Summary {
	k.results = nil

	users, err := k.creds()
	if err != nil {
		k.results = append(k.results, UserResult{Feature: "kkn", Status: "error", Detail: fmt.Sprintf("load users: %v", err)})
		return &Summary{Results: k.results}
	}

	for _, u := range users {
		r := k.processUser(u.Username, u.Password, u.Location)
		k.mu.Lock()
		k.results = append(k.results, r)
		k.mu.Unlock()
		if r.Status != "error" {
			k.throttle()
		}
	}

	return &Summary{Results: k.results}
}

func (k *KKNPresensi) processUser(username, password, userLocation string) UserResult {
	locName := userLocation
	if locName == "" {
		locName = k.cfg.DefaultLocation
	}

	loc, ok := locations.ResolveByName(locName, k.cfg)
	if !ok {
		fmt.Printf("kkn: ✗ %s: no location configured\n", username)
		return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: "no location configured"}
	}

	if k.cfg.Settings.DryRun {
		msg := fmt.Sprintf("dry run: would check in %s@%s", username, loc.Location)
		fmt.Printf("kkn: %s\n", msg)
		return UserResult{Username: username, Feature: "kkn", Status: "ok", Detail: msg}
	}

	fmt.Printf("kkn: logging in %s...\n", username)
	token, err := oauth.NewClient().Login(username, password)
	if err != nil {
		fmt.Printf("kkn: ✗ %s: oauth login failed: %v\n", username, err)
		return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: fmt.Sprintf("oauth login: %v", err)}
	}

	client := &http.Client{Timeout: 10 * time.Second}

	if k.cfg.Settings.Idempotent {
		session, err := checkpoint.CheckActiveSession(client, username, token)
		if err == nil && session != nil {
			fmt.Printf("kkn: – %s: already checked in (skipping)\n", username)
			return UserResult{Username: username, Feature: "kkn", Status: "skipped", Detail: "already checked in"}
		}
	}

	rlat, rlng := randomPoint(loc.Latitude, loc.Longitude, loc.Radius)
	fmt.Printf("kkn: checking in %s@%s...\n", username, loc.Location)
	if err := checkpoint.CheckIn(client, username, token, loc.QRValue, rlat, rlng); err != nil {
		fmt.Printf("kkn: ✗ %s: %v\n", username, err)
		return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: fmt.Sprintf("checkin: %v", err)}
	}

	fmt.Printf("kkn: ✓ %s@%s\n", username, loc.Location)
	return UserResult{Username: username, Feature: "kkn", Status: "ok", Detail: loc.Location}
}

func (k *KKNPresensi) throttle() {
	min, max := k.cfg.Settings.ThrottleMin, k.cfg.Settings.ThrottleMax
	if min <= 0 || max <= 0 {
		min, max = 5, 10
	}
	d := time.Duration(rand.Intn(max-min+1)+min) * time.Second
	time.Sleep(d)
}

type LogbookPresensi struct {
	cfg     *config.Config
	creds   credentialProvider
	results []UserResult
	mu      sync.Mutex
}

func NewLogbook(cfg *config.Config) *LogbookPresensi {
	return &LogbookPresensi{cfg: cfg, creds: credsFromConfig(cfg)}
}

func (l *LogbookPresensi) UseDB(store *db.Store) *LogbookPresensi {
	l.creds = credsFromDB(store)
	return l
}

func (l *LogbookPresensi) Run() *Summary {
	l.results = nil

	users, err := l.creds()
	if err != nil {
		l.results = append(l.results, UserResult{Feature: "logbook", Status: "error", Detail: fmt.Sprintf("load users: %v", err)})
		return &Summary{Results: l.results}
	}

	for _, u := range users {
		r := l.processUser(u.Username, u.Password, u.Location)
		l.mu.Lock()
		l.results = append(l.results, r)
		l.mu.Unlock()
		if r.Status != "error" {
			l.throttle()
		}
	}

	return &Summary{Results: l.results}
}

func (l *LogbookPresensi) processUser(username, password, userLocation string) UserResult {
	locName := userLocation
	if locName == "" {
		locName = l.cfg.DefaultLocation
	}

	loc, ok := locations.ResolveByName(locName, l.cfg)
	if !ok {
		fmt.Printf("logbook: ✗ %s: no location configured\n", username)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: "no location configured"}
	}

	if l.cfg.Settings.DryRun {
		msg := fmt.Sprintf("dry run: would process logbook for %s@%s", username, loc.Location)
		fmt.Printf("logbook: %s\n", msg)
		return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: msg}
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}

	fmt.Printf("logbook: logging in %s...\n", username)
	if err := simaster.Login(client, username, password); err != nil {
		fmt.Printf("logbook: ✗ %s: login failed: %v\n", username, err)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("login: %v", err)}
	}

	fmt.Printf("logbook: fetching unattended entries for %s...\n", username)
	items, err := logbook.FetchUnattended(client, username, password)
	if err != nil {
		fmt.Printf("logbook: ✗ %s: fetch failed: %v\n", username, err)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("fetch: %v", err)}
	}

	if len(items) == 0 {
		fmt.Printf("logbook: ✓ %s: no unattended entries\n", username)
		return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: "no unattended entries"}
	}

	token := getSimasterToken(client)
	if token == "" {
		fmt.Printf("logbook: ✗ %s: no simasterUGM_token in cookies\n", username)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: "no simasterUGM_token in cookies"}
	}

	posted := 0
	for _, item := range items {
		fmt.Printf("logbook:   posting \"%s\"...\n", item.SubTitle)
		rlat, rlng := randomPoint(loc.Latitude, loc.Longitude, loc.Radius)
		ok, err := simaster.PostAttendance(client, token, item.AttendanceURL, rlat, rlng)
		if err != nil || !ok {
			fmt.Printf("logbook:   ✗ \"%s\" failed\n", item.SubTitle)
			continue
		}
		fmt.Printf("logbook:   ✓ \"%s\"\n", item.SubTitle)
		posted++
	}

	msg := fmt.Sprintf("posted %d/%d attendance(s)", posted, len(items))
	fmt.Printf("logbook: ✓ %s: %s\n", username, msg)
	return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: msg}
}

func (l *LogbookPresensi) throttle() {
	min, max := l.cfg.Settings.ThrottleMin, l.cfg.Settings.ThrottleMax
	if min <= 0 || max <= 0 {
		min, max = 5, 10
	}
	d := time.Duration(rand.Intn(max-min+1)+min) * time.Second
	time.Sleep(d)
}

func getSimasterToken(client *http.Client) string {
	if client.Jar == nil {
		return ""
	}
	for _, c := range client.Jar.Cookies(&url.URL{Scheme: "https", Host: "simaster.ugm.ac.id"}) {
		if c.Name == "simasterUGM_cookie" {
			return c.Value
		}
	}
	return ""
}
