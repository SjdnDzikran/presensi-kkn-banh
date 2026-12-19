package main

import (
	"testing"
	"time"

	"presensi/internal/config"
)

func TestVillagesWithUsersGroupsAndDedupes(t *testing.T) {
	cfg := config.Default()
	cfg.DefaultLocation = "ketos"
	cfg.Users = map[string]config.User{
		"alice": {Password: "a", Location: "mrico"},
		"bob":   {Password: "b", Location: "ketos"},
		"carol": {Password: "c", Location: ""},
		"dave":  {Password: "d", Location: "mrico"},
	}

	got := villagesWithUsers(&cfg)
	want := []string{"ketos", "mrico"}

	if len(got) != len(want) {
		t.Fatalf("expected villages %v, got %v", want, got)
	}
	for i, v := range want {
		if got[i] != v {
			t.Fatalf("expected villages %v, got %v", want, got)
		}
	}
}

func TestVillagesWithUsersEmptyWhenNoUsers(t *testing.T) {
	cfg := config.Default()
	if got := villagesWithUsers(&cfg); len(got) != 0 {
		t.Fatalf("expected no villages, got %v", got)
	}
}

func TestVillageWaitBoundsFromDefaults(t *testing.T) {
	cfg := config.Default()

	min, max := villageWaitBounds(&cfg)
	if min != 20 || max != 90 {
		t.Fatalf("expected default bounds 20-90, got %d-%d", min, max)
	}
}

func TestVillageWaitBoundsExplicitZeroMeansNoWait(t *testing.T) {
	cfg := config.Default()
	cfg.Settings.VillageWaitMin = 0
	cfg.Settings.VillageWaitMax = 0

	min, max := villageWaitBounds(&cfg)
	if min != 0 || max != 0 {
		t.Fatalf("expected bounds 0-0, got %d-%d", min, max)
	}
}

func TestVillageWaitBoundsSwapsWhenReversed(t *testing.T) {
	cfg := config.Default()
	cfg.Settings.VillageWaitMin = 60
	cfg.Settings.VillageWaitMax = 30

	min, max := villageWaitBounds(&cfg)
	if min != 30 || max != 60 {
		t.Fatalf("expected swapped bounds 30-60, got %d-%d", min, max)
	}
}

func TestRandomVillageWaitZeroBounds(t *testing.T) {
	if d := randomVillageWait(0, 0); d != 0 {
		t.Fatalf("expected zero wait, got %s", d)
	}
}

func TestRandomVillageWaitWithinBounds(t *testing.T) {
	min, max := 20, 90
	for i := 0; i < 200; i++ {
		d := randomVillageWait(min, max)
		if d < 20*time.Minute || d > 90*time.Minute {
			t.Fatalf("wait %s outside [%d, %d] minutes", d, min, max)
		}
		if d%time.Minute != 0 {
			t.Fatalf("wait %s is not whole minutes", d)
		}
	}
}

func TestCronCommandDefaultsToScheduleCommand(t *testing.T) {
	t.Setenv("CRON_COMMAND", "")
	cfg := config.Default()
	cfg.Schedule.Command = "kkn"

	if got := cronCommand(&cfg); got != "kkn" {
		t.Fatalf("expected kkn, got %q", got)
	}
}

func TestCronCommandEnvOverride(t *testing.T) {
	t.Setenv("CRON_COMMAND", "all")
	cfg := config.Default()

	if got := cronCommand(&cfg); got != "all" {
		t.Fatalf("expected all, got %q", got)
	}
}
