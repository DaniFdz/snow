package reports

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchNPy(ctx context.Context, client *httpcache.Client, resortID string) (Report, error) {
	u := "https://api.n-py.com/resorts/" + resortID
	body, err := client.Get(ctx, u, map[string]string{"accept-version": "2"}, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseNPy(body)
}

func parseNPy(body []byte) (Report, error) {
	var raw struct {
		OpeningStatus *bool `json:"openingStatus"`
		UpdatedAt     int64 `json:"updatedAt"`
		SnowInfo      []struct {
			AltitudeInMeter int  `json:"altitudeInMeter"`
			DepthInCm       *int `json:"depthInCm"`
			LastSnowFall    *struct {
				DepthInCm *int  `json:"depthInCm"`
				Date      int64 `json:"date"`
			} `json:"lastSnowFall"`
		} `json:"snowInfo"`
		Lifts *struct {
			Overall *struct {
				Total  int `json:"total"`
				Opened int `json:"opened"`
			} `json:"overall"`
		} `json:"lifts"`
		AlpineSkiTrails *struct {
			Overall *struct {
				Total  int `json:"total"`
				Opened int `json:"opened"`
			} `json:"overall"`
			List []struct {
				Status         string   `json:"status"`
				LengthInMeters *float64 `json:"lengthInMeters"`
			} `json:"list"`
		} `json:"alpineSkiTrails"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Report{}, err
	}
	if raw.OpeningStatus == nil {
		return Report{State: StateNoReport, Note: "missing openingStatus"}, nil
	}
	rep := Report{State: StateClosed}
	if *raw.OpeningStatus {
		rep.State = StateOpen
	}
	if raw.UpdatedAt > 0 {
		rep.UpdatedAt = time.UnixMilli(raw.UpdatedAt).UTC().Format("2006-01-02 15:04Z")
	}

	lowAlt, highAlt := math.MaxInt, -1
	var latestSnowMS int64
	for _, s := range raw.SnowInfo {
		if s.DepthInCm != nil {
			if s.AltitudeInMeter < lowAlt {
				lowAlt = s.AltitudeInMeter
				rep.DepthBaseCM = intPtr(*s.DepthInCm)
			}
			if s.AltitudeInMeter > highAlt {
				highAlt = s.AltitudeInMeter
				rep.DepthTopCM = intPtr(*s.DepthInCm)
			}
		}
		if s.LastSnowFall != nil && s.LastSnowFall.Date > 0 {
			if s.LastSnowFall.Date > latestSnowMS {
				latestSnowMS = s.LastSnowFall.Date
				rep.LastSnowDate = time.UnixMilli(s.LastSnowFall.Date).UTC().Format("2006-01-02")
				if s.LastSnowFall.DepthInCm != nil {
					rep.RecentSnowCM = intPtr(*s.LastSnowFall.DepthInCm)
				} else {
					rep.RecentSnowCM = nil
				}
			} else if s.LastSnowFall.Date == latestSnowMS && s.LastSnowFall.DepthInCm != nil {
				if rep.RecentSnowCM == nil || *s.LastSnowFall.DepthInCm > *rep.RecentSnowCM {
					rep.RecentSnowCM = intPtr(*s.LastSnowFall.DepthInCm)
				}
			}
		}
	}
	if raw.Lifts != nil && raw.Lifts.Overall != nil {
		rep.OpenLifts = intPtr(raw.Lifts.Overall.Opened)
		rep.TotalLifts = intPtr(raw.Lifts.Overall.Total)
	}
	if raw.AlpineSkiTrails != nil {
		if raw.AlpineSkiTrails.Overall != nil {
			rep.OpenPistes = intPtr(raw.AlpineSkiTrails.Overall.Opened)
			rep.TotalPistes = intPtr(raw.AlpineSkiTrails.Overall.Total)
		}
		if len(raw.AlpineSkiTrails.List) > 0 {
			openM, totalM := 0.0, 0.0
			withLen, openTrails, openWithLen := 0, 0, 0
			for _, tr := range raw.AlpineSkiTrails.List {
				isOpen := strings.EqualFold(tr.Status, "OPEN")
				if isOpen {
					openTrails++
				}
				if tr.LengthInMeters != nil {
					withLen++
					totalM += *tr.LengthInMeters
					if isOpen {
						openWithLen++
						openM += *tr.LengthInMeters
					}
				}
			}
			if (openTrails > 0 && openWithLen > 0) || (openTrails == 0 && withLen == len(raw.AlpineSkiTrails.List)) {
				rep.OpenKM = floatPtr(round1(openM / 1000.0))
			}
			if withLen == len(raw.AlpineSkiTrails.List) && totalM > 0 {
				rep.TotalKM = floatPtr(round1(totalM / 1000.0))
			}
		}
	}
	return rep, nil
}
