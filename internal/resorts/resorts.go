package resorts

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

//go:embed resorts.json
var embeddedResorts []byte

type ReportSource struct {
	Adapter string `json:"adapter"`
	ID      string `json:"id,omitempty"`
	URL     string `json:"url,omitempty"`
}

type Resort struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Country  string       `json:"country"`
	Region   string       `json:"region"`
	Lat      float64      `json:"lat"`
	Lon      float64      `json:"lon"`
	DriveLat float64      `json:"drive_lat,omitempty"`
	DriveLon float64      `json:"drive_lon,omitempty"`
	AltBase  int          `json:"alt_base"`
	AltMid   int          `json:"alt_mid"`
	AltTop   int          `json:"alt_top"`
	PisteKM  int          `json:"piste_km"`
	PassEUR  int          `json:"pass_eur"`
	Timezone string       `json:"timezone"`
	Report   ReportSource `json:"report"`
}

func (r Resort) DrivingCoords() (float64, float64) {
	if r.DriveLat != 0 || r.DriveLon != 0 {
		return r.DriveLat, r.DriveLon
	}
	return r.Lat, r.Lon
}

func (r Resort) ResolveElevation(spec string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "", "mid":
		if r.AltMid <= 0 {
			return 0, fmt.Errorf("resort %s has no alt_mid", r.ID)
		}
		return r.AltMid, nil
	case "base":
		if r.AltBase <= 0 {
			return r.AltMid, nil
		}
		return r.AltBase, nil
	case "top":
		if r.AltTop <= 0 {
			return r.AltMid, nil
		}
		return r.AltTop, nil
	default:
		v, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(spec)), "m"))
		if err != nil || v <= 0 {
			return 0, fmt.Errorf("invalid elevation %q (use base, mid, top, or meters)", spec)
		}
		return v, nil
	}
}

func Load(path string) ([]Resort, error) {
	raw := embeddedResorts
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read resorts file %s: %w", path, err)
		}
		raw = b
	}
	var list []Resort
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("parse resorts JSON: %w", err)
	}
	return list, nil
}

func Filter(list []Resort, names []string, countries []string, region string) []Resort {
	var out []Resort
	countrySet := make(map[string]bool)
	for _, c := range countries {
		for _, part := range strings.Split(c, ",") {
			if s := strings.ToUpper(strings.TrimSpace(part)); s != "" {
				countrySet[s] = true
			}
		}
	}
	var queries []string
	for _, n := range names {
		for _, part := range strings.Split(n, ",") {
			if s := strings.ToLower(strings.TrimSpace(part)); s != "" {
				queries = append(queries, s)
			}
		}
	}
	reg := strings.ToLower(strings.TrimSpace(region))

	for _, r := range list {
		if len(countrySet) > 0 && !countrySet[strings.ToUpper(r.Country)] {
			continue
		}
		if reg != "" && !strings.Contains(strings.ToLower(r.Region), reg) {
			continue
		}
		if len(queries) > 0 {
			matched := false
			idL := strings.ToLower(r.ID)
			nameL := strings.ToLower(r.Name)
			for _, q := range queries {
				if idL == q || strings.Contains(idL, q) || strings.Contains(nameL, q) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

type Place struct {
	Name string  `json:"name"`
	Lat  float64 `json:"lat"`
	Lon  float64 `json:"lon"`
}

var builtinPlaces = map[string]Place{
	"madrid":        {Name: "Madrid", Lat: 40.4168, Lon: -3.7038},
	"barcelona":     {Name: "Barcelona", Lat: 41.3874, Lon: 2.1686},
	"zaragoza":      {Name: "Zaragoza", Lat: 41.6488, Lon: -0.8891},
	"bilbao":        {Name: "Bilbao", Lat: 43.2630, Lon: -2.9350},
	"san sebastian": {Name: "San Sebastian", Lat: 43.3183, Lon: -1.9812},
	"donostia":      {Name: "Donostia-San Sebastian", Lat: 43.3183, Lon: -1.9812},
	"pamplona":      {Name: "Pamplona", Lat: 42.8125, Lon: -1.6458},
	"valencia":      {Name: "Valencia", Lat: 39.4699, Lon: -0.3763},
	"granada":       {Name: "Granada", Lat: 37.1773, Lon: -3.5986},
	"malaga":        {Name: "Malaga", Lat: 36.7213, Lon: -4.4214},
	"toulouse":      {Name: "Toulouse", Lat: 43.6047, Lon: 1.4442},
	"pau":           {Name: "Pau", Lat: 43.2951, Lon: -0.3708},
	"bordeaux":      {Name: "Bordeaux", Lat: 44.8378, Lon: -0.5792},
	"lyon":          {Name: "Lyon", Lat: 45.7640, Lon: 4.8357},
	"geneva":        {Name: "Geneva", Lat: 46.2044, Lon: 6.1432},
	"milan":         {Name: "Milan", Lat: 45.4642, Lon: 9.1900},
	"turin":         {Name: "Turin", Lat: 45.0703, Lon: 7.6869},
	"andorra":       {Name: "Andorra la Vella", Lat: 42.5063, Lon: 1.5218},
}

func ResolveOrigin(ctx context.Context, client *httpcache.Client, raw string) (Place, error) {
	q := strings.TrimSpace(raw)
	if q == "" {
		return Place{}, fmt.Errorf("origin is required")
	}
	if parts := strings.Split(q, ","); len(parts) == 2 {
		lat, err1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
		lon, err2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if err1 == nil && err2 == nil {
			return Place{Name: fmt.Sprintf("%.4f,%.4f", lat, lon), Lat: lat, Lon: lon}, nil
		}
	}
	if p, ok := builtinPlaces[strings.ToLower(q)]; ok {
		return p, nil
	}

	u := "https://geocoding-api.open-meteo.com/v1/search?count=1&language=en&format=json&name=" + url.QueryEscape(q)
	body, err := client.Get(ctx, u, nil, 30*24*time.Hour)
	if err != nil {
		return Place{}, fmt.Errorf("geocode %q: %w", q, err)
	}
	var resp struct {
		Results []struct {
			Name        string  `json:"name"`
			Country     string  `json:"country"`
			CountryCode string  `json:"country_code"`
			Latitude    float64 `json:"latitude"`
			Longitude   float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || len(resp.Results) == 0 {
		return Place{}, fmt.Errorf("place %q not found", q)
	}
	r := resp.Results[0]
	label := r.Name
	if r.Country != "" {
		label += ", " + r.Country
	} else if r.CountryCode != "" {
		label += ", " + r.CountryCode
	}
	return Place{Name: label, Lat: r.Latitude, Lon: r.Longitude}, nil
}
