package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type User struct {
	Password string `yaml:"password"`
	Location string `yaml:"location,omitempty"`
}

type Location struct {
	QRValue   float64 `yaml:"qr_value"`
	Latitude  float64 `yaml:"latitude"`
	Longitude float64 `yaml:"longitude"`
	Radius    int     `yaml:"radius"`
}

type Settings struct {
	Idempotent     bool    `yaml:"idempotent"`
	DryRun         bool    `yaml:"dry_run"`
	MaxRetries     int     `yaml:"max_retries"`
	RetryBackoff   float64 `yaml:"retry_backoff"`
	ThrottleMin    int     `yaml:"throttle_min"`
	ThrottleMax    int     `yaml:"throttle_max"`
	VillageWaitMin int     `yaml:"village_wait_min"`
	VillageWaitMax int     `yaml:"village_wait_max"`
}

type Schedule struct {
	Time      string `yaml:"time"`
	JitterMin int    `yaml:"jitter_min"`
	Command   string `yaml:"command"`
}

type Config struct {
	Users           map[string]User     `yaml:"users,omitempty"`
	Locations       map[string]Location `yaml:"locations,omitempty"`
	DefaultLocation string              `yaml:"default_location,omitempty"`
	Settings        Settings            `yaml:"settings"`
	Schedule        Schedule            `yaml:"schedule"`
	ScheduleLogbook Schedule            `yaml:"schedule_logbook"`
}

func Default() Config {
	return Config{
		Settings: Settings{
			Idempotent:     true,
			DryRun:         false,
			MaxRetries:     3,
			RetryBackoff:   2.0,
			ThrottleMin:    5,
			ThrottleMax:    10,
			VillageWaitMin: 20,
			VillageWaitMax: 90,
		},
		Schedule: Schedule{
			Time:      "06:00",
			JitterMin: 120,
			Command:   "kkn",
		},
		ScheduleLogbook: Schedule{
			Time:      "04:00",
			JitterMin: 60,
			Command:   "logbook",
		},
	}
}

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := Default()
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
