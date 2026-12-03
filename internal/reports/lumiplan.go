package reports

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchLumiplan(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseLumiplan(string(body)), nil
}

var (
	reLumiplanUpdated = regexp.MustCompile(`Mis à jour le\s*(\d{2}/\d{2}/\d{4} à \d{2}:\d{2})`)
	reLumiplanBloc    = regexp.MustCompile(`<h2 class="bloc_title_text">[^<]+</h2><h2>- \d+ m</h2>`)
	reLumiplanDepth   = regexp.MustCompile(`(?s)image_neige\.svg.*?<span class="text">(\d+) cm</span>(?:\s*<span class="subtext">([^<]*)</span>)?`)
	reLumiplanFresh   = regexp.MustCompile(`(?s)calendrier_neige\.svg.*?<span class="text">(\d+) cm</span>\s*<span class="text_italic">([^<]*)</span>`)
	reLumiplanTitle   = regexp.MustCompile(`<div class="POI_title">\s*<div class="title">([^<]+)</div>`)
	reLumiplanType    = regexp.MustCompile(`image/type/([A-Z_]+)\.svg`)
)

func parseLumiplan(html string) Report {
	rep := Report{State: StateNoReport}
	if m := reLumiplanUpdated.FindStringSubmatch(html); len(m) == 2 {
		rep.UpdatedAt = strings.ReplaceAll(strings.TrimSpace(m[1]), " à ", " ")
	}

	type zone struct {
		depth *int
		qual  string
		fresh *int
		date  string
	}
	var zones []zone
	for _, card := range strings.Split(html, `<div class="meteo_card">`)[1:] {
		if !reLumiplanBloc.MatchString(card) {
			continue
		}
		var z zone
		if m := reLumiplanDepth.FindStringSubmatch(card); len(m) >= 2 {
			z.depth = parseOptInt(m[1])
			if len(m) == 3 {
				z.qual = strings.TrimSpace(m[2])
			}
		}
		if m := reLumiplanFresh.FindStringSubmatch(card); len(m) == 3 {
			z.fresh = parseOptInt(m[1])
			z.date = strings.TrimSpace(m[2])
		}
		if z.depth == nil && z.fresh == nil {
			continue
		}
		zones = append(zones, z)
	}

	var latestSnow time.Time
	for _, z := range zones {
		if z.date == "" {
			continue
		}
		if d, err := time.Parse("02/01/2006", z.date); err == nil && d.After(latestSnow) {
			latestSnow = d
			rep.LastSnowDate = z.date
		}
	}

	for _, z := range zones {
		if z.depth != nil {
			if rep.DepthBaseCM == nil || *z.depth < *rep.DepthBaseCM {
				rep.DepthBaseCM = z.depth
			}
			if rep.DepthTopCM == nil || *z.depth > *rep.DepthTopCM {
				rep.DepthTopCM = z.depth
				if z.qual != "" {
					rep.SnowQuality = z.qual
				}
			}
		}
		if z.fresh != nil && (rep.LastSnowDate == "" || z.date == "" || z.date == rep.LastSnowDate) && (rep.RecentSnowCM == nil || *z.fresh > *rep.RecentSnowCM) {
			rep.RecentSnowCM = z.fresh
		}
	}

	openLifts, totalLifts, openPistes, totalPistes := 0, 0, 0, 0
	titles := reLumiplanTitle.FindAllStringSubmatchIndex(html, -1)
	for i, m := range titles {
		title := html[m[2]:m[3]]
		end := len(html)
		if i+1 < len(titles) {
			end = titles[i+1][0]
		}
		section := html[m[1]:end]
		lifts := strings.HasPrefix(strings.TrimSpace(title), "Remontées")
		if !lifts && !strings.HasPrefix(strings.TrimSpace(title), "Pistes") {
			continue
		}
		for _, poi := range strings.Split(section, `class="POI_info"`)[1:] {
			opened := strings.Contains(poi, "lp_runway_trail_opened.svg")
			if lifts {
				totalLifts++
				if opened {
					openLifts++
				}
				continue
			}
			if tm := reLumiplanType.FindStringSubmatch(poi); len(tm) == 2 && strings.HasPrefix(tm[1], "DOWNHILL_SKIING") {
				totalPistes++
				if opened {
					openPistes++
				}
			}
		}
	}
	if totalLifts > 0 {
		rep.OpenLifts = intPtr(openLifts)
		rep.TotalLifts = intPtr(totalLifts)
	}
	if totalPistes > 0 {
		rep.OpenPistes = intPtr(openPistes)
		rep.TotalPistes = intPtr(totalPistes)
	}

	switch {
	case totalLifts == 0 && totalPistes == 0 && len(zones) == 0:
		return rep
	case totalLifts == 0 && totalPistes == 0:
		rep.Note = "snow depths only; opening data not published"
		return rep
	case openLifts > 0 || openPistes > 0:
		rep.State = StateOpen
	default:
		rep.State = StateClosed
	}
	return rep
}
