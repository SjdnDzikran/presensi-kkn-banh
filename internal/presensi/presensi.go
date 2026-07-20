package presensi

import (
	"errors"
	"fmt"
	"log/slog"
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
	"strings"
	"sync"
	"time"
)

const simasterKKNPageURL = "https://simaster.ugm.ac.id/kkn/kkn"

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
	cfg      *config.Config
	creds    credentialProvider
	store    *db.Store
	results  []UserResult
	mu       sync.Mutex
	location string
}

func NewKKN(cfg *config.Config) *KKNPresensi {
	return &KKNPresensi{cfg: cfg, creds: credsFromConfig(cfg)}
}

func (k *KKNPresensi) UseDB(store *db.Store) *KKNPresensi {
	k.creds = credsFromDB(store)
	k.store = store
	return k
}

func (k *KKNPresensi) WithLocation(location string) *KKNPresensi {
	k.location = location
	return k
}

func (k *KKNPresensi) Run() *Summary {
	k.results = nil

	users, err := k.creds()
	if err != nil {
		slog.Error("failed to load users", "feature", "kkn", "error", err)
		k.results = append(k.results, UserResult{Feature: "kkn", Status: "error", Detail: fmt.Sprintf("load users: %v", err)})
		return &Summary{Results: k.results}
	}

	users = filterByLocation(users, k.location, k.cfg.DefaultLocation)

	slog.Info("starting kkn presensi", "users", len(users), "location", orDefault(k.location, "all"))

	shuffleUsers(users)
	for _, u := range users {
		r := k.processUser(u.Username, u.Password, u.Location)
		k.mu.Lock()
		k.results = append(k.results, r)
		k.mu.Unlock()
		if r.Status != "error" {
			k.throttle(u.Username)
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
		slog.Error("no location configured", "feature", "kkn", "username", username)
		return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: "no location configured"}
	}

	if k.cfg.Settings.DryRun {
		msg := fmt.Sprintf("dry run: would check in %s@%s", username, loc.Location)
		slog.Info("dry run, skipping check-in", "feature", "kkn", "username", username, "location", loc.Location)
		return UserResult{Username: username, Feature: "kkn", Status: "ok", Detail: msg}
	}

	token, err := k.getToken(username, password)
	if err != nil {
		slog.Error("failed to obtain token", "feature", "kkn", "username", username, "error", err)
		return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: fmt.Sprintf("oauth: %v", err)}
	}

	client := &http.Client{Timeout: 10 * time.Second}

	if k.cfg.Settings.Idempotent {
		session, _ := checkpoint.CheckActiveSession(client, username, token)
		if session != nil {
			slog.Info("already checked in, skipping", "feature", "kkn", "username", username)
			return UserResult{Username: username, Feature: "kkn", Status: "skipped", Detail: "already checked in"}
		}
	}

	rlat, rlng := randomPoint(loc.Latitude, loc.Longitude, loc.Radius)
	slog.Info("checking in", "feature", "kkn", "username", username, "location", loc.Location)
	if err := checkpoint.CheckIn(client, username, token, loc.QRValue, rlat, rlng); err != nil {
		var expErr *checkpoint.TokenExpiredError
		if errors.As(err, &expErr) {
			slog.Warn("token expired during check-in, re-logging in", "feature", "kkn", "username", username)
			token, err = k.loginAndStore(username, password)
			if err != nil {
				slog.Error("re-login failed", "feature", "kkn", "username", username, "error", err)
				return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: fmt.Sprintf("re-login: %v", err)}
			}
			err = checkpoint.CheckIn(client, username, token, loc.QRValue, rlat, rlng)
		}
		if err != nil {
			slog.Error("check-in failed", "feature", "kkn", "username", username, "location", loc.Location, "error", err)
			return UserResult{Username: username, Feature: "kkn", Status: "error", Detail: fmt.Sprintf("checkin: %v", err)}
		}
	}

	slog.Info("check-in successful", "feature", "kkn", "username", username, "location", loc.Location)
	return UserResult{Username: username, Feature: "kkn", Status: "ok", Detail: loc.Location}
}

func (k *KKNPresensi) getToken(username, password string) (string, error) {
	if k.store != nil {
		if stored, err := k.store.LoadToken(username); err == nil && stored != nil {
			if time.Until(stored.ExpiresAt) > 5*time.Minute {
				slog.Info("using cached token", "feature", "kkn", "username", username)
				return stored.AccessToken, nil
			}
			if stored.RefreshToken != "" {
				if refreshed, err := oauth.NewClient().Refresh(stored.RefreshToken); err == nil {
					slog.Info("token refreshed", "feature", "kkn", "username", username)
					k.store.SaveToken(username, refreshed)
					return refreshed.AccessToken, nil
				}
			}
		}
	}
	return k.loginAndStore(username, password)
}

func (k *KKNPresensi) loginAndStore(username, password string) (string, error) {
	slog.Info("logging in via oauth", "feature", "kkn", "username", username)
	pair, err := oauth.NewClient().Login(username, password)
	if err != nil {
		return "", err
	}
	if k.store != nil {
		if err := k.store.SaveToken(username, pair); err != nil {
			slog.Warn("failed to save token", "feature", "kkn", "username", username, "error", err)
		}
	}
	return pair.AccessToken, nil
}

func (k *KKNPresensi) throttle(username string) {
	min, max := k.cfg.Settings.ThrottleMin, k.cfg.Settings.ThrottleMax
	if min <= 0 || max <= 0 {
		min, max = 5, 10
	}
	d := time.Duration(rand.Intn(max-min+1)+min) * time.Second
	slog.Debug("throttling before next user", "feature", "kkn", "after", username, "wait", d.String())
	time.Sleep(d)
}

type LogbookPresensi struct {
	cfg      *config.Config
	creds    credentialProvider
	results  []UserResult
	mu       sync.Mutex
	location string
}

func NewLogbook(cfg *config.Config) *LogbookPresensi {
	return &LogbookPresensi{cfg: cfg, creds: credsFromConfig(cfg)}
}

func (l *LogbookPresensi) UseDB(store *db.Store) *LogbookPresensi {
	l.creds = credsFromDB(store)
	return l
}

func (l *LogbookPresensi) WithLocation(location string) *LogbookPresensi {
	l.location = location
	return l
}

func (l *LogbookPresensi) Run() *Summary {
	l.results = nil

	users, err := l.creds()
	if err != nil {
		slog.Error("failed to load users", "feature", "logbook", "error", err)
		l.results = append(l.results, UserResult{Feature: "logbook", Status: "error", Detail: fmt.Sprintf("load users: %v", err)})
		return &Summary{Results: l.results}
	}

	users = filterByLocation(users, l.location, l.cfg.DefaultLocation)

	slog.Info("starting logbook presensi", "users", len(users), "location", orDefault(l.location, "all"))

	shuffleUsers(users)
	for _, u := range users {
		r := l.processUser(u.Username, u.Password, u.Location)
		l.mu.Lock()
		l.results = append(l.results, r)
		l.mu.Unlock()
		if r.Status != "error" {
			l.throttle(u.Username)
		}
	}

	return &Summary{Results: l.results}
}

type scheduledPost struct {
	username   string
	password   string
	loc        *locations.Resolved
	item       logbook.UnattendedItem
	postAt     time.Time
}

func (l *LogbookPresensi) RunScheduled() *Summary {
	l.results = nil

	users, err := l.creds()
	if err != nil {
		slog.Error("failed to load users", "feature", "logbook", "error", err)
		l.results = append(l.results, UserResult{Feature: "logbook", Status: "error", Detail: fmt.Sprintf("load users: %v", err)})
		return &Summary{Results: l.results}
	}

	users = filterByLocation(users, l.location, l.cfg.DefaultLocation)

	buffer := 15 * time.Minute

	shuffleUsers(users)

	var posts []scheduledPost
	for _, u := range users {
		locName := u.Location
		if locName == "" {
			locName = l.cfg.DefaultLocation
		}
		loc, ok := locations.ResolveByName(locName, l.cfg)
		if !ok {
			slog.Error("no location configured", "feature", "logbook", "username", u.Username)
			l.mu.Lock()
			l.results = append(l.results, UserResult{Username: u.Username, Feature: "logbook", Status: "error", Detail: "no location configured"})
			l.mu.Unlock()
			continue
		}

		if l.cfg.Settings.DryRun {
			slog.Info("dry run, skipping logbook fetch", "feature", "logbook", "username", u.Username)
			l.mu.Lock()
			l.results = append(l.results, UserResult{Username: u.Username, Feature: "logbook", Status: "ok", Detail: "dry run"})
			l.mu.Unlock()
			continue
		}

		jar, _ := cookiejar.New(nil)
		client := &http.Client{Jar: jar, Timeout: 30 * time.Second}

		slog.Info("logging in to fetch logbook entries", "feature", "logbook", "username", u.Username)
		if err := simaster.Login(client, u.Username, u.Password); err != nil {
			slog.Error("login failed", "feature", "logbook", "username", u.Username, "error", err)
			l.mu.Lock()
			l.results = append(l.results, UserResult{Username: u.Username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("login: %v", err)})
			l.mu.Unlock()
			continue
		}

		items, err := logbook.FetchUnattended(client, u.Username, u.Password)
		if err != nil {
			slog.Error("fetch failed", "feature", "logbook", "username", u.Username, "error", err)
			l.mu.Lock()
			l.results = append(l.results, UserResult{Username: u.Username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("fetch: %v", err)})
			l.mu.Unlock()
			continue
		}

		slog.Info("found active presensi buttons", "feature", "logbook", "username", u.Username, "count", len(items))

		for _, item := range items {
			postAt := time.Now()
			if start, end, err := logbook.ParseTimeWindow(item.DateTime); err == nil {
				postAt = logbook.RandomTimeInWindow(start, end, buffer)
			}
			posts = append(posts, scheduledPost{
				username: u.Username,
				password: u.Password,
				loc:      loc,
				item:     item,
				postAt:   postAt,
			})
		}
	}

	if len(posts) == 0 {
		slog.Info("no active presensi buttons found", "feature", "logbook")
		return &Summary{Results: l.results}
	}

	slog.Info("scheduling logbook presensi posts", "feature", "logbook", "total_posts", len(posts))

	var wg sync.WaitGroup
	for _, sp := range posts {
		wg.Add(1)
		go func(sp scheduledPost) {
			defer wg.Done()

			wait := time.Until(sp.postAt)
			if wait > 0 {
				slog.Info("scheduling post",
					"feature", "logbook", "username", sp.username,
					"entry", sp.item.SubTitle,
					"post_at", sp.postAt.Format("15:04:05"),
					"wait", wait.Round(time.Second).String(),
				)
				time.Sleep(wait)
			}

			ok := l.postSingleEntry(sp.username, sp.password, sp.loc, sp.item)
			l.mu.Lock()
			if ok {
				l.results = append(l.results, UserResult{
					Username: sp.username, Feature: "logbook",
					Status: "ok", Detail: sp.item.SubTitle,
				})
			} else {
				l.results = append(l.results, UserResult{
					Username: sp.username, Feature: "logbook",
					Status: "error", Detail: sp.item.SubTitle,
				})
			}
			l.mu.Unlock()
		}(sp)
	}
	wg.Wait()

	posted := 0
	for _, r := range l.results {
		if r.Status == "ok" {
			posted++
		}
	}
	slog.Info("logbook scheduled run completed", "feature", "logbook", "posted", posted, "total", len(posts))

	return &Summary{Results: l.results}
}

func (l *LogbookPresensi) postSingleEntry(username, password string, loc *locations.Resolved, item logbook.UnattendedItem) bool {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}

	if err := simaster.Login(client, username, password); err != nil {
		slog.Error("re-login failed for scheduled post", "feature", "logbook", "username", username, "entry", item.SubTitle, "error", err)
		return false
	}

	token, err := ensureSimasterToken(client, warmupSimasterSession)
	if err != nil {
		slog.Error("no simasterUGM_cookie", "feature", "logbook", "username", username, "entry", item.SubTitle, "error", err)
		return false
	}

	rlat, rlng := randomPoint(loc.Latitude, loc.Longitude, loc.Radius)
	ok, err := simaster.PostAttendance(client, token, item.AttendanceURL, rlat, rlng)
	if err != nil || !ok {
		slog.Error("failed to post attendance", "feature", "logbook", "username", username, "entry", item.SubTitle, "error", err)
		return false
	}

	slog.Info("attendance posted", "feature", "logbook", "username", username, "entry", item.SubTitle, "section", item.Section)
	return true
}

func (l *LogbookPresensi) processUser(username, password, userLocation string) UserResult {
	locName := userLocation
	if locName == "" {
		locName = l.cfg.DefaultLocation
	}

	loc, ok := locations.ResolveByName(locName, l.cfg)
	if !ok {
		slog.Error("no location configured", "feature", "logbook", "username", username)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: "no location configured"}
	}

	if l.cfg.Settings.DryRun {
		msg := fmt.Sprintf("dry run: would process logbook for %s@%s", username, loc.Location)
		slog.Info("dry run, skipping logbook", "feature", "logbook", "username", username, "location", loc.Location)
		return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: msg}
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}

	slog.Info("logging in to simaster", "feature", "logbook", "username", username)
	if err := simaster.Login(client, username, password); err != nil {
		slog.Error("simaster login failed", "feature", "logbook", "username", username, "error", err)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("login: %v", err)}
	}

	slog.Info("fetching unattended logbook entries", "feature", "logbook", "username", username)
	items, err := logbook.FetchUnattended(client, username, password)
	if err != nil {
		slog.Error("fetch unattended entries failed", "feature", "logbook", "username", username, "error", err)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: fmt.Sprintf("fetch: %v", err)}
	}

	if len(items) == 0 {
		slog.Info("no unattended entries found", "feature", "logbook", "username", username)
		return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: "no unattended entries"}
	}

	token := getSimasterToken(client)
	if token == "" {
		slog.Error("no simasterUGM_token in cookies", "feature", "logbook", "username", username)
		return UserResult{Username: username, Feature: "logbook", Status: "error", Detail: "no simasterUGM_token in cookies"}
	}

	slog.Info("posting attendance", "feature", "logbook", "username", username, "entries", len(items))
	posted := 0
	for _, item := range items {
		rlat, rlng := randomPoint(loc.Latitude, loc.Longitude, loc.Radius)
		ok, err := simaster.PostAttendance(client, token, item.AttendanceURL, rlat, rlng)
		if err != nil || !ok {
			slog.Error("failed to post attendance", "feature", "logbook", "username", username, "entry", item.SubTitle, "error", err)
			continue
		}
		slog.Info("attendance posted", "feature", "logbook", "username", username, "entry", item.SubTitle)
		posted++
	}

	msg := fmt.Sprintf("posted %d/%d attendance(s)", posted, len(items))
	slog.Info("logbook completed", "feature", "logbook", "username", username, "posted", posted, "total", len(items))
	return UserResult{Username: username, Feature: "logbook", Status: "ok", Detail: msg}
}

func (l *LogbookPresensi) throttle(username string) {
	min, max := l.cfg.Settings.ThrottleMin, l.cfg.Settings.ThrottleMax
	if min <= 0 || max <= 0 {
		min, max = 5, 10
	}
	d := time.Duration(rand.Intn(max-min+1)+min) * time.Second
	slog.Debug("throttling before next user", "feature", "logbook", "after", username, "wait", d.String())
	time.Sleep(d)
}

func shuffleUsers(users []userCred) {
	rand.Shuffle(len(users), func(i, j int) {
		users[i], users[j] = users[j], users[i]
	})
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

func ensureSimasterToken(client *http.Client, warmup func(*http.Client) error) (string, error) {
	token := getSimasterToken(client)
	if token != "" {
		return token, nil
	}
	if warmup != nil {
		if err := warmup(client); err != nil {
			return "", err
		}
	}
	token = getSimasterToken(client)
	if token == "" {
		return "", fmt.Errorf("simasterUGM_cookie not found after login warm-up")
	}
	return token, nil
}

func warmupSimasterSession(client *http.Client) error {
	resp, err := client.Get(simasterKKNPageURL)
	if err != nil {
		return fmt.Errorf("warm up simaster session: %w", err)
	}
	defer resp.Body.Close()
	return nil
}

func filterByLocation(users []userCred, location, defaultLoc string) []userCred {
	if location == "" {
		return users
	}
	target := strings.ToLower(location)
	var filtered []userCred
	for _, u := range users {
		loc := u.Location
		if loc == "" {
			loc = defaultLoc
		}
		if strings.ToLower(loc) == target {
			filtered = append(filtered, u)
		}
	}
	return filtered
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
