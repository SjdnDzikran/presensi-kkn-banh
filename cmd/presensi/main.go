package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"presensi/internal/config"
	"presensi/internal/db"
	"presensi/internal/presensi"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: presensi <kkn|logbook|all|db> [--config path]")
		os.Exit(1)
	}

	cmd := os.Args[1]
	cfgPath := "config.yaml"
	extraFlags := os.Args[2:]

	// Detect --config in any position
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
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	maybeStore, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database: %v\n", err)
		os.Exit(1)
	}
	if maybeStore != nil {
		defer maybeStore.Close()
	}

	var summary *presensi.Summary

	switch cmd {
	case "kkn":
		p := presensi.NewKKN(cfg)
		if maybeStore != nil {
			p.UseDB(maybeStore)
		}
		summary = p.Run()
	case "logbook":
		p := presensi.NewLogbook(cfg)
		if maybeStore != nil {
			p.UseDB(maybeStore)
		}
		summary = p.Run()
	case "all":
		k := presensi.NewKKN(cfg)
		if maybeStore != nil {
			k.UseDB(maybeStore)
		}
		kknResult := k.Run()

		l := presensi.NewLogbook(cfg)
		if maybeStore != nil {
			l.UseDB(maybeStore)
		}
		logbookResult := l.Run()

		summary = &presensi.Summary{
			Results: append(kknResult.Results, logbookResult.Results...),
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s (use kkn, logbook, all, or db)\n", cmd)
		os.Exit(1)
	}

	if err := writeResult(summary); err != nil {
		fmt.Fprintf(os.Stderr, "writing result.json: %v\n", err)
	}

	printSummary(summary)

	if !summary.AllOK() {
		os.Exit(1)
	}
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
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	store, err := openStore(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "database: %v\n", err)
		os.Exit(1)
	}
	defer store.Close()

	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: presensi db <tambah|daftar|hapus>")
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
			fmt.Fprintf(os.Stderr, "tambah: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ ditambahkan %s\n", username)

	case "daftar":
		users, err := store.ListUsers()
		if err != nil {
			fmt.Fprintf(os.Stderr, "daftar: %v\n", err)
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
			fmt.Fprintf(os.Stderr, "hapus: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ dihapus %s\n", args[1])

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

func printSummary(s *presensi.Summary) {
	for _, r := range s.Results {
		status := "✓"
		if r.Status == "error" {
			status = "✗"
		} else if r.Status == "skipped" {
			status = "–"
		}
		fmt.Printf("%s %s/%s: %s\n", status, r.Username, r.Feature, r.Detail)
	}

	ok, fail := 0, 0
	for _, r := range s.Results {
		if r.Status == "ok" || r.Status == "skipped" {
			ok++
		} else {
			fail++
		}
	}
	if fail == 0 {
		fmt.Printf("\n✓ All %d operations successful\n", ok)
	} else {
		fmt.Printf("\n✓ %d ok, ✗ %d failed\n", ok, fail)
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
