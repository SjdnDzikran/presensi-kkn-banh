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
		fmt.Fprintln(os.Stderr, "usage: presensi db <init|add-user|list-users|remove-user> [...]")
		os.Exit(1)
	}

	switch args[0] {
	case "init":
		if err := store.Init(); err != nil {
			fmt.Fprintf(os.Stderr, "init: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("✓ users table created")

	case "add-user":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: presensi db add-user <username> [--location <loc>]")
			os.Exit(1)
		}
		username := args[1]
		location := ""
		for i, a := range args {
			if a == "--location" && i+1 < len(args) {
				location = args[i+1]
			}
		}

		fmt.Print("Password: ")
		password, err := readPassword()
		if err != nil {
			fmt.Fprintf(os.Stderr, "read password: %v\n", err)
			os.Exit(1)
		}

		if err := store.AddUser(username, password, location); err != nil {
			fmt.Fprintf(os.Stderr, "add-user: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ added %s\n", username)

	case "list-users":
		users, err := store.ListUsers()
		if err != nil {
			fmt.Fprintf(os.Stderr, "list: %v\n", err)
			os.Exit(1)
		}
		if len(users) == 0 {
			fmt.Println("no users")
			return
		}
		fmt.Printf("%-20s  %s\n", "USERNAME", "LOCATION")
		for _, u := range users {
			fmt.Printf("%-20s  %s\n", u.Username, u.Location)
		}

	case "remove-user":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: presensi db remove-user <username>")
			os.Exit(1)
		}
		if err := store.RemoveUser(args[1]); err != nil {
			fmt.Fprintf(os.Stderr, "remove: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("✓ removed %s\n", args[1])

	default:
		fmt.Fprintf(os.Stderr, "unknown db command: %s\n", args[0])
		os.Exit(1)
	}
}

func readPassword() (string, error) {
	reader := bufio.NewReader(os.Stdin)
	s, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(s), nil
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
