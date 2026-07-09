package locations

import "presensi/internal/config"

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
	loc, ok := cfg.Locations[name]
	if !ok {
		return nil, false
	}
	return &Resolved{
		Location:  name,
		Latitude:  loc.Latitude,
		Longitude: loc.Longitude,
		Radius:    loc.Radius,
		QRValue:   loc.QRValue,
	}, true
}
