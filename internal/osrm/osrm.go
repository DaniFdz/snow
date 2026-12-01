package osrm

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

const (
	baseURL = "https://router.project-osrm.org/route/v1/driving"
	ttl     = 90 * 24 * time.Hour
)

type Route struct {
	DistanceKM  float64 `json:"distance_km"`
	DurationMin int     `json:"duration_min"`
	FreeFlow    bool    `json:"free_flow"`
}

func FetchRoute(ctx context.Context, client *httpcache.Client, fromLat, fromLon, toLat, toLon float64) (*Route, error) {
	u := fmt.Sprintf("%s/%.5f,%.5f;%.5f,%.5f?overview=false", baseURL, fromLon, fromLat, toLon, toLat)
	body, err := client.Get(ctx, u, nil, ttl)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Code   string `json:"code"`
		Routes []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
		} `json:"routes"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	if resp.Code != "Ok" || len(resp.Routes) == 0 {
		return nil, fmt.Errorf("osrm routing failed: %s", resp.Code)
	}
	r := resp.Routes[0]
	return &Route{
		DistanceKM:  math.Round(r.Distance/100.0) / 10.0,
		DurationMin: int(math.Round(r.Duration / 60.0)),
		FreeFlow:    true,
	}, nil
}
