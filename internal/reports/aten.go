package reports

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchATEN(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseATEN(string(body)), nil
}

var (
	reATENZone    = regexp.MustCompile(`^([^<]+) - (\d+) m</div>`)
	reATENDepth   = regexp.MustCompile(`(?s)Hauteur de neige\s*<br>\s*<img[^>]*>\s*<br>\s*<span>(\d+)</span>`)
	reATENFresh   = regexp.MustCompile(`(?s)Dernière chute\s*<br>\s*<img[^>]*>\s*<br>\s*<span>(\d+)</span>.*?<div class="lastChute">([^<]*)</div>`)
	reATENQuality = regexp.MustCompile(`(?s)Qualité neige\s*<br>\s*<img[^>]*>\s*<br>\s*<span>([^<]*)</span>`)
	reATENCounts  = regexp.MustCompile(`<b>(\d+)</b>\s*/\s*(\d+)\s*<br>\s*<div class="title">(Remontées|Pistes) ouvertes</div>`)
)

func parseATEN(html string) Report {
	rep := Report{State: StateNoReport}
	lowAlt, highAlt := 0, 0
	var latestSnow time.Time
	for _, chunk := range strings.Split(html, `<div class="zoneTitle">`)[1:] {
		zm := reATENZone.FindStringSubmatch(chunk)
		if len(zm) != 3 {
			continue
		}
		alt, err := strconv.Atoi(zm[2])
		if err != nil {
			continue
		}
		if m := reATENDepth.FindStringSubmatch(chunk); len(m) == 2 {
			if depth := parseOptInt(m[1]); depth != nil {
				if rep.DepthBaseCM == nil || alt < lowAlt {
					rep.DepthBaseCM = depth
					lowAlt = alt
				}
				if rep.DepthTopCM == nil || alt > highAlt {
					rep.DepthTopCM = depth
					highAlt = alt
					if q := reATENQuality.FindStringSubmatch(chunk); len(q) == 2 {
						rep.SnowQuality = strings.TrimSpace(q[1])
					}
				}
			}
		}
		if m := reATENFresh.FindStringSubmatch(chunk); len(m) == 3 {
			fields := strings.Fields(strings.TrimSpace(m[2]))
			if len(fields) > 0 {
				if d, err := time.Parse("02/01/2006", fields[0]); err == nil && d.After(latestSnow) {
					latestSnow = d
					rep.LastSnowDate = strings.TrimSpace(m[2])
					rep.RecentSnowCM = parseOptInt(m[1])
				}
			}
		}
	}

	for _, m := range reATENCounts.FindAllStringSubmatch(html, -1) {
		switch m[3] {
		case "Remontées":
			rep.OpenLifts = parseOptInt(m[1])
			rep.TotalLifts = parseOptInt(m[2])
		case "Pistes":
			rep.OpenPistes = parseOptInt(m[1])
			rep.TotalPistes = parseOptInt(m[2])
		}
	}
	if rep.OpenLifts == nil && rep.OpenPistes == nil {
		return rep
	}
	rep.State = StateClosed
	if (rep.OpenPistes != nil && *rep.OpenPistes > 0) || (rep.TotalPistes != nil && *rep.TotalPistes == 0 && rep.OpenLifts != nil && *rep.OpenLifts > 0) {
		rep.State = StateOpen
	}
	return rep
}
