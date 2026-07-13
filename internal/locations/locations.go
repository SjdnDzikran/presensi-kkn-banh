package locations

import (
	"strings"

	"presensi/internal/config"
)

type Resolved struct {
	Location  string
	Latitude  float64
	Longitude float64
	Radius    int
	QRValue   float64
}

func Resolve(username string, cfg *config.Config) (*Resolved, bool) {
	user, ok := cfg.Users[username]
	if !ok {
		return nil, false
	}
	locName := user.Location
	if locName == "" {
		locName = cfg.DefaultLocation
	}
	return ResolveByName(locName, cfg)
}

func ResolveByName(name string, cfg *config.Config) (*Resolved, bool) {
	if name == "" {
		name = cfg.DefaultLocation
	}
	if name == "" {
		return nil, false
	}
	loc, ok := findLocation(name, cfg.Locations)
	if !ok {
		return nil, false
	}
	return &Resolved{
		Location:  loc.Key,
		Latitude:  loc.Loc.Latitude,
		Longitude: loc.Loc.Longitude,
		Radius:    loc.Loc.Radius,
		QRValue:   loc.Loc.QRValue,
	}, true
}

type namedLocation struct {
	Key string
	Loc config.Location
}

func findLocation(name string, locations map[string]config.Location) (namedLocation, bool) {
	if loc, ok := locations[name]; ok {
		return namedLocation{Key: name, Loc: loc}, true
	}
	name = strings.ToLower(name)
	for k, v := range locations {
		if strings.ToLower(k) == name {
			return namedLocation{Key: k, Loc: v}, true
		}
	}
	return namedLocation{}, false
}
