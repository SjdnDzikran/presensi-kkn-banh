package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/signal"
	"presensi/internal/config"
	"presensi/internal/presensi"
	"presensi/internal/simaster"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: presensi <kkn|logbook|all|schedule|cron> [--config path]")
		os.Exit(1)
	}

	cmd := os.Args[1]
	cfgPath := "config.yaml"

	for i, a := range os.Args {
		if a == "--config" && i+1 < len(os.Args) {
			cfgPath = os.Args[i+1]
		}
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		slog.Error("failed to load config", "path", cfgPath, "error", err)
		os.Exit(1)
	}

	if err := simaster.InitSolverFromEnv(); err != nil {
		slog.Warn("captcha solver not available, SSO captcha will fail if needed", "error", err)
	}

	if cmd == "cron" {
		runCron(cfg)
		return
	}

	if cmd == "schedule" {
		runScheduler(cfg)
		return
	}

	slog.Info("running one-shot command", "command", cmd)
	summary := execute(cfg, cmd)

	if err := writeResult(summary); err != nil {
		slog.Error("failed to write result.json", "error", err)
	}

	printSummary(summary)

	if !summary.AllOK() {
		os.Exit(1)
	}
}

func execute(cfg *config.Config, cmd string, locations ...string) *presensi.Summary {
	loc := ""
	if len(locations) > 0 {
		loc = locations[0]
	}
	switch cmd {
	case "kkn":
		p := presensi.NewKKN(cfg)
		if loc != "" {
			p.WithLocation(loc)
		}
		return p.Run()
	case "logbook":
		p := presensi.NewLogbook(cfg)
		if loc != "" {
			p.WithLocation(loc)
		}
		return p.Run()
	case "all":
		k := presensi.NewKKN(cfg)
		if loc != "" {
			k.WithLocation(loc)
		}
		kknResult := k.Run()

		l := presensi.NewLogbook(cfg)
		if loc != "" {
			l.WithLocation(loc)
		}
		logbookResult := l.Run()

		return &presensi.Summary{
			Results: append(kknResult.Results, logbookResult.Results...),
		}
	default:
		slog.Error("unknown command", "command", cmd, "valid", "kkn, logbook, all, schedule, cron")
		os.Exit(1)
		return nil
	}
}

func executeLogbookScheduled(cfg *config.Config, locations ...string) *presensi.Summary {
	loc := ""
	if len(locations) > 0 {
		loc = locations[0]
	}
	l := presensi.NewLogbook(cfg)
	if loc != "" {
		l.WithLocation(loc)
	}
	return l.RunScheduled()
}

// runCron is the GitHub Actions entrypoint. It is triggered once (e.g. at
// 06:00 WIB), then for every village that has users it waits a random amount
// of time before running the presensi for that village, sequentially:
//
//	trigger -> [wait 20-90m] village A -> [wait 20-90m] village B -> ...
func runCron(cfg *config.Config) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	command := cronCommand(cfg)
	villages := villagesWithUsers(cfg)
	if len(villages) == 0 {
		slog.Warn("no users configured in config.yaml, nothing to do")
		return
	}

	// Random village order on top of the random waits.
	rand.Shuffle(len(villages), func(i, j int) { villages[i], villages[j] = villages[j], villages[i] })

	wmin, wmax := villageWaitBounds(cfg)
	slog.Info("cron run starting",
		"command", command,
		"villages", strings.Join(villages, ","),
		"wait_per_village", fmt.Sprintf("%d-%d min", wmin, wmax),
		"dry_run", cfg.Settings.DryRun,
	)

	all := &presensi.Summary{}

	for i, village := range villages {
		wait := randomVillageWait(wmin, wmax)
		target := time.Now().Add(wait)
		slog.Info("waiting before next village",
			"village", village,
			"position", fmt.Sprintf("%d/%d", i+1, len(villages)),
			"wait", wait.Round(time.Second).String(),
			"start_at", target.Format("15:04:05"),
		)

		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			slog.Info("cron run interrupted", "village", village)
			return
		}

		slog.Info("running village", "village", village)
		start := time.Now()
		summary := execute(cfg, command, village)

		// Persist incrementally so partial results survive a killed job.
		all.Results = append(all.Results, summary.Results...)
		if err := writeResult(all); err != nil {
			slog.Error("failed to write result.json", "error", err)
		}
		printSummary(summary)
		slog.Info("village finished", "village", village, "duration", time.Since(start).Round(time.Second).String())
	}

	slog.Info("cron run completed", "villages", len(villages))

	if !all.AllOK() {
		os.Exit(1)
	}
}

// cronCommand picks which feature the cron run executes. It can be forced
// with the CRON_COMMAND env var (kkn, logbook or all); default is kkn.
func cronCommand(cfg *config.Config) string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CRON_COMMAND"))) {
	case "kkn", "logbook", "all":
		return strings.ToLower(strings.TrimSpace(os.Getenv("CRON_COMMAND")))
	default:
		return cfg.Schedule.Command
	}
}

// villagesWithUsers returns the locations that actually have at least one
// user assigned (users without a location count for default_location).
func villagesWithUsers(cfg *config.Config) []string {
	seen := map[string]bool{}
	var villages []string
	for _, u := range cfg.Users {
		loc := u.Location
		if loc == "" {
			loc = cfg.DefaultLocation
		}
		if loc == "" || seen[loc] {
			continue
		}
		seen[loc] = true
		villages = append(villages, loc)
	}
	sort.Strings(villages)
	return villages
}

func villageWaitBounds(cfg *config.Config) (min, max int) {
	min, max = cfg.Settings.VillageWaitMin, cfg.Settings.VillageWaitMax
	if max < min {
		min, max = max, min
	}
	if min < 0 {
		min = 0
	}
	if max < 0 {
		max = 0
	}
	return min, max
}

func randomVillageWait(min, max int) time.Duration {
	minutes := rand.Intn(max-min+1) + min
	return time.Duration(minutes) * time.Minute
}

func runScheduler(cfg *config.Config) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := startHealthServer(ctx); err != nil {
		slog.Error("failed to start health endpoint", "error", err)
		os.Exit(1)
	}

	var wg sync.WaitGroup

	locations := make([]string, 0, len(cfg.Locations))
	for name := range cfg.Locations {
		locations = append(locations, name)
	}
	if len(locations) == 0 {
		locations = append(locations, "")
	}

	for _, locName := range locations {
		l := locName
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "kkn"
			if l != "" {
				name = "kkn-" + l
			}
			scheduleLoop(ctx, cfg, cfg.Schedule, name, func() *presensi.Summary {
				return execute(cfg, "kkn", l)
			})
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			name := "logbook"
			if l != "" {
				name = "logbook-" + l
			}
			scheduleLoop(ctx, cfg, cfg.ScheduleLogbook, name, func() *presensi.Summary {
				return executeLogbookScheduled(cfg, l)
			})
		}()
	}

	wg.Wait()
}

func scheduleLoop(ctx context.Context, cfg *config.Config, sched config.Schedule, name string, run func() *presensi.Summary) {
	hour, min := 6, 0
	if parts := strings.Split(sched.Time, ":"); len(parts) == 2 {
		if h, err := strconv.Atoi(parts[0]); err == nil {
			hour = h
		}
		if m, err := strconv.Atoi(parts[1]); err == nil {
			min = m
		}
	}

	jitterMin := sched.JitterMin
	if jitterMin <= 0 {
		jitterMin = 120
	}

	schedTime := fmt.Sprintf("%02d:%02d", hour, min)
	slog.Info("schedule started",
		"name", name,
		"time", schedTime,
		"jitter_min", jitterMin,
		"dry_run", cfg.Settings.DryRun,
	)

	for {
		now := time.Now()
		base := time.Date(now.Year(), now.Month(), now.Day(), hour, min, 0, 0, now.Location())
		if !base.After(now) {
			base = base.Add(24 * time.Hour)
		}

		jitterSec := rand.Intn(jitterMin * 60)
		next := base.Add(time.Duration(jitterSec) * time.Second)
		wait := time.Until(next)

		slog.Info("next run scheduled",
			"name", name,
			"trigger_at", next.Format("2006-01-02 15:04:05"),
			"wait_duration", wait.Round(time.Second).String(),
		)

		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
			timer.Stop()
			slog.Info("run triggered", "name", name)
			start := time.Now()
			summary := run()
			elapsed := time.Since(start).Round(time.Second)

			if err := writeResult(summary); err != nil {
				slog.Error("failed to write result.json", "error", err)
			}

			ok, fail := countResults(summary)
			slog.Info("run completed",
				"name", name,
				"ok", ok,
				"failed", fail,
				"duration", elapsed.String(),
			)
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			slog.Info("shutting down schedule", "name", name)
			return
		}
	}
}

func resolveHealthListenAddr(port string) (string, error) {
	if port == "" {
		return ":8080", nil
	}

	parsed, err := strconv.Atoi(port)
	if err != nil || parsed < 1 || parsed > 65535 {
		return "", fmt.Errorf("invalid health port %q", port)
	}

	return fmt.Sprintf(":%d", parsed), nil
}

func newHealthHandler() http.Handler {
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	}
	mux.HandleFunc("/", health)
	mux.HandleFunc("/healthz", health)
	return mux
}

func startHealthServer(ctx context.Context) error {
	addr, err := resolveHealthListenAddr(os.Getenv("PORT"))
	if err != nil {
		return err
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	server := &http.Server{Handler: newHealthHandler()}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
			slog.Error("health endpoint shutdown failed", "error", err)
		}
	}()

	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("health endpoint stopped unexpectedly", "error", err)
		}
	}()

	slog.Info("health endpoint started",
		"addr", listener.Addr().String(),
		"paths", "/,/healthz",
	)

	return nil
}

func countResults(s *presensi.Summary) (ok, fail int) {
	for _, r := range s.Results {
		if r.Status == "ok" || r.Status == "skipped" {
			ok++
		} else {
			fail++
		}
	}
	return
}

func printSummary(s *presensi.Summary) {
	ok, fail := countResults(s)
	for _, r := range s.Results {
		slog.Info("result",
			"username", r.Username,
			"feature", r.Feature,
			"status", r.Status,
			"detail", r.Detail,
		)
	}
	if fail == 0 {
		slog.Info("all operations successful", "count", ok)
	} else {
		slog.Warn("run completed with failures", "ok", ok, "failed", fail)
	}
}

func writeResult(s *presensi.Summary) error {
	os.MkdirAll("reports", 0755)
	f, err := os.Create("reports/result.json")
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}
