package main

import (
	"bufio"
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
	"presensi/internal/db"
	"presensi/internal/oauth"
	"presensi/internal/presensi"
	"presensi/internal/simaster"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))

	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: presensi <kkn|logbook|all|schedule|db> [--config path]")
		os.Exit(1)
	}

	cmd := os.Args[1]
	cfgPath := "config.yaml"
	extraFlags := os.Args[2:]

	for i, a := range os.Args {
		if a == "--config" && i+1 < len(os.Args) {
			cfgPath = os.Args[i+1]
		}
	}

	if cmd == "db" {
		runDB(cfgPath, extraFlags)
		return
	}

	cfg, err := config.Load(cfgPath)
	if err != nil {
		slog.Error("failed to load config", "path", cfgPath, "error", err)
		os.Exit(1)
	}

	maybeStore, err := openStore(cfg)
	if err != nil {
		slog.Error("failed to connect database", "error", err)
		os.Exit(1)
	}
	if maybeStore != nil {
		defer maybeStore.Close()
	}

	if err := oauth.InitFromEnv(); err != nil {
		slog.Error("failed to load Simaster OAuth credentials", "error", err)
		os.Exit(1)
	}

	if err := simaster.InitSolverFromEnv(); err != nil {
		slog.Warn("captcha solver not available, SSO captcha will fail if needed", "error", err)
	}

	if cmd == "schedule" {
		runScheduler(cfg, maybeStore)
		return
	}

	slog.Info("running one-shot command", "command", cmd)
	summary := execute(cfg, maybeStore, cmd)

	if err := writeResult(summary); err != nil {
		slog.Error("failed to write result.json", "error", err)
	}

	printSummary(summary)

	if !summary.AllOK() {
		os.Exit(1)
	}
}

func execute(cfg *config.Config, store *db.Store, cmd string, locations ...string) *presensi.Summary {
	loc := ""
	if len(locations) > 0 {
		loc = locations[0]
	}
	switch cmd {
	case "kkn":
		p := presensi.NewKKN(cfg)
		if store != nil {
			p.UseDB(store)
		}
		if loc != "" {
			p.WithLocation(loc)
		}
		return p.Run()
	case "logbook":
		p := presensi.NewLogbook(cfg)
		if store != nil {
			p.UseDB(store)
		}
		if loc != "" {
			p.WithLocation(loc)
		}
		return p.Run()
	case "all":
		k := presensi.NewKKN(cfg)
		if store != nil {
			k.UseDB(store)
		}
		if loc != "" {
			k.WithLocation(loc)
		}
		kknResult := k.Run()

		l := presensi.NewLogbook(cfg)
		if store != nil {
			l.UseDB(store)
		}
		if loc != "" {
			l.WithLocation(loc)
		}
		logbookResult := l.Run()

		return &presensi.Summary{
			Results: append(kknResult.Results, logbookResult.Results...),
		}
	default:
		slog.Error("unknown command", "command", cmd, "valid", "kkn, logbook, all, schedule, db")
		os.Exit(1)
		return nil
	}
}

func executeLogbookScheduled(cfg *config.Config, store *db.Store, locations ...string) *presensi.Summary {
	loc := ""
	if len(locations) > 0 {
		loc = locations[0]
	}
	l := presensi.NewLogbook(cfg)
	if store != nil {
		l.UseDB(store)
	}
	if loc != "" {
		l.WithLocation(loc)
	}
	return l.RunScheduled()
}

func runScheduler(cfg *config.Config, store *db.Store) {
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
				return execute(cfg, store, "kkn", l)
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
				return executeLogbookScheduled(cfg, store, l)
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

func openStore(cfg *config.Config) (*db.Store, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, nil
	}
	return db.New(dsn, "ENCRYPTION_KEY")
}

func runDB(cfgPath string, args []string) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		slog.Error("failed to load config", "path", cfgPath, "error", err)
		os.Exit(1)
	}

	store, err := openStore(cfg)
	if err != nil {
		slog.Error("failed to connect database", "error", err)
		os.Exit(1)
	}
	defer store.Close()

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: presensi db <tambah|daftar|hapus|ubah>")
		os.Exit(1)
	}

	switch args[0] {
	case "tambah":
		fmt.Print("Username: ")
		username, _ := readLine()
		fmt.Print("Password: ")
		password, _ := readLine()
		fmt.Print("Lokasi (opsional): ")
		location, _ := readLine()

		if username == "" || password == "" {
			fmt.Fprintln(os.Stderr, "username dan password wajib diisi")
			os.Exit(1)
		}

		if err := store.AddUser(username, password, location); err != nil {
			slog.Error("tambah gagal", "username", username, "error", err)
			os.Exit(1)
		}
		fmt.Printf("✓ ditambahkan %s\n", username)

	case "daftar":
		users, err := store.ListUsers()
		if err != nil {
			slog.Error("daftar gagal", "error", err)
			os.Exit(1)
		}
		if len(users) == 0 {
			fmt.Println("belum ada mahasiswa")
			return
		}
		fmt.Printf("%-20s  %s\n", "USERNAME", "LOKASI")
		for _, u := range users {
			fmt.Printf("%-20s  %s\n", u.Username, u.Location)
		}

	case "hapus":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: presensi db hapus <username>")
			os.Exit(1)
		}
		if err := store.RemoveUser(args[1]); err != nil {
			slog.Error("hapus gagal", "username", args[1], "error", err)
			os.Exit(1)
		}
		fmt.Printf("✓ dihapus %s\n", args[1])

	case "ubah":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: presensi db ubah <username>")
			os.Exit(1)
		}
		username := args[1]
		fmt.Printf("Mengubah %s (kosongkan untuk membiarkan tetap)\n", username)
		fmt.Print("Username baru: ")
		newUsername, _ := readLine()
		fmt.Print("Password baru: ")
		password, _ := readLine()
		fmt.Print("Lokasi baru: ")
		location, _ := readLine()

		changed := false
		if newUsername != "" {
			if err := store.UpdateUserUsername(username, newUsername); err != nil {
				slog.Error("ubah username gagal", "username", username, "error", err)
				os.Exit(1)
			}
			username = newUsername
			changed = true
		}
		if password != "" {
			if err := store.UpdateUserPassword(username, password); err != nil {
				slog.Error("ubah password gagal", "username", username, "error", err)
				os.Exit(1)
			}
			changed = true
		}
		if location != "" {
			if err := store.UpdateUserLocation(username, location); err != nil {
				slog.Error("ubah lokasi gagal", "username", username, "error", err)
				os.Exit(1)
			}
			changed = true
		}
		if !changed {
			fmt.Println("tidak ada perubahan")
			return
		}
		fmt.Printf("✓ diubah %s\n", username)

	default:
		fmt.Fprintf(os.Stderr, "unknown db command: %s\n", args[0])
		os.Exit(1)
	}
}

var scanner = bufio.NewScanner(os.Stdin)

func readLine() (string, error) {
	scanner.Scan()
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return strings.TrimSpace(scanner.Text()), nil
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
