package reports

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchLumiplan(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseLumiplan(string(body), time.Now()), nil
}

var (
	reLumiplanBloc   = regexp.MustCompile(`<h2 class="bloc_title_text">[^<]+</h2><h2>- (\d+) m</h2>`)
	reLumiplanValue  = regexp.MustCompile(`<span class="text">(\d+) cm</span>`)
	reLumiplanQual   = regexp.MustCompile(`<span class="subtext">([^<]*)</span>`)
	reLumiplanDate   = regexp.MustCompile(`<span class="text_italic">([^<]*)</span>`)
	reLumiplanTitle  = regexp.MustCompile(`<div class="POI_title">\s*<div class="title">([^<]+)</div>`)
	reLumiplanType   = regexp.MustCompile(`image/type/([A-Z_]+)\.svg`)
	reLumiplanPicto  = regexp.MustCompile(`(?s)<div class="picto">(.*?)</div>`)
	reLumiplanStatus = regexp.MustCompile(`image/etats/lp_runway_trail_([a-z_]+)\.svg`)
	reLumiplanTotals = regexp.MustCompile(`(?s)image/type/(LIFTS|DOWNHILL_SKIING)\.svg[^>]*>.*?<span class="strong">(\d+)</span>\s*/(\d+)`)
	reLumiplanToday  = regexp.MustCompile(`Pour aujourd.hui (\p{L}+) (\d{1,2})`)
	frWeekdays       = map[string]time.Weekday{
		"dimanche": time.Sunday, "lundi": time.Monday, "mardi": time.Tuesday, "mercredi": time.Wednesday,
		"jeudi": time.Thursday, "vendredi": time.Friday, "samedi": time.Saturday,
	}
)

func parseLumiplan(html string, now time.Time) Report {
	rep := Report{State: StateNoReport}

	type zone struct {
		alt   int
		depth *int
		qual  string
		fresh *int
		date  string
	}
	var zones []zone
	for _, card := range strings.Split(html, `<div class="meteo_card`)[1:] {
		bm := reLumiplanBloc.FindStringSubmatch(card)
		if len(bm) != 2 {
			continue
		}
		alt, err := strconv.Atoi(bm[1])
		if err != nil {
			continue
		}
		z := zone{alt: alt}
		for _, block := range strings.Split(card, `<div class="meteo_matin">`)[1:] {
			depthIdx := strings.Index(block, "image_neige.svg")
			freshIdx := strings.Index(block, "calendrier_neige.svg")
			switch {
			case depthIdx >= 0 && (freshIdx < 0 || depthIdx < freshIdx):
				if m := reLumiplanValue.FindStringSubmatch(block); len(m) == 2 {
					z.depth = parseOptInt(m[1])
					if q := reLumiplanQual.FindStringSubmatch(block); len(q) == 2 {
						z.qual = strings.TrimSpace(q[1])
					}
				}
			case freshIdx >= 0:
				if m := reLumiplanValue.FindStringSubmatch(block); len(m) == 2 {
					z.fresh = parseOptInt(m[1])
				}
				if d := reLumiplanDate.FindStringSubmatch(block); len(d) == 2 {
					z.date = strings.TrimSpace(d[1])
				}
			}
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

	lowAlt, highAlt := 0, 0
	for _, z := range zones {
		if z.fresh != nil && (rep.LastSnowDate == "" || z.date == rep.LastSnowDate) && (rep.RecentSnowCM == nil || *z.fresh > *rep.RecentSnowCM) {
			rep.RecentSnowCM = z.fresh
		}
		if z.depth == nil {
			continue
		}
		if rep.DepthBaseCM == nil || z.alt < lowAlt {
			rep.DepthBaseCM = z.depth
			lowAlt = z.alt
		}
		if rep.DepthTopCM == nil || z.alt > highAlt {
			rep.DepthTopCM = z.depth
			highAlt = z.alt
			if z.qual != "" {
				rep.SnowQuality = z.qual
			}
		}
	}

	for _, m := range reLumiplanTotals.FindAllStringSubmatch(html, -1) {
		if m[1] == "LIFTS" && rep.OpenLifts == nil {
			rep.OpenLifts = parseOptInt(m[2])
			rep.TotalLifts = parseOptInt(m[3])
		} else if m[1] == "DOWNHILL_SKIING" && rep.OpenPistes == nil {
			rep.OpenPistes = parseOptInt(m[2])
			rep.TotalPistes = parseOptInt(m[3])
		}
	}

	if rep.OpenLifts == nil || rep.OpenPistes == nil {
		openLifts, totalLifts, openPistes, totalPistes := countLumiplanPOIs(html)
		if rep.OpenLifts == nil && totalLifts > 0 {
			rep.OpenLifts = intPtr(openLifts)
			rep.TotalLifts = intPtr(totalLifts)
		}
		if rep.OpenPistes == nil && totalPistes > 0 {
			rep.OpenPistes = intPtr(openPistes)
			rep.TotalPistes = intPtr(totalPistes)
		}
	}

	switch {
	case rep.OpenLifts == nil && rep.OpenPistes == nil && len(zones) == 0:
		return rep
	case rep.OpenLifts == nil && rep.OpenPistes == nil:
		if staleNote := lumiplanStaleNote(html, rep.LastSnowDate, now); staleNote != "" {
			return Report{State: StateNoReport, Note: staleNote}
		}
		rep.Note = "snow depths only; opening data not published"
		return rep
	case rep.OpenPistes != nil && *rep.OpenPistes > 0:
		rep.State = StateOpen
	case rep.TotalPistes == nil && rep.OpenLifts != nil && *rep.OpenLifts > 0:
		rep.State = StateOpen
	default:
		rep.State = StateClosed
	}
	return rep
}

func lumiplanStaleNote(html, lastSnow string, now time.Time) string {
	m := reLumiplanToday.FindStringSubmatch(html)
	if len(m) != 3 {
		return ""
	}
	weekday, ok := frWeekdays[strings.ToLower(m[1])]
	if !ok {
		return ""
	}
	day, err := strconv.Atoi(m[2])
	if err != nil {
		return ""
	}
	for _, delta := range []int{-1, 0, 1} {
		t := now.AddDate(0, 0, delta)
		if t.Weekday() == weekday && t.Day() == day {
			return ""
		}
	}
	note := "stale bulletin (forecast for " + strings.ToLower(m[1]) + " " + m[2] + ")"
	if lastSnow != "" {
		note += "; last snow " + lastSnow
	}
	return note
}

func countLumiplanPOIs(html string) (openLifts, totalLifts, openPistes, totalPistes int) {
	titles := reLumiplanTitle.FindAllStringSubmatchIndex(html, -1)
	for i, m := range titles {
		title := strings.TrimSpace(html[m[2]:m[3]])
		end := len(html)
		if i+1 < len(titles) {
			end = titles[i+1][0]
		}
		section := html[m[1]:end]
		lifts := strings.HasPrefix(title, "Remontées")
		if !lifts && !strings.HasPrefix(title, "Pistes") {
			continue
		}
		for _, poi := range strings.Split(section, `class="POI_info"`)[1:] {
			picto := reLumiplanPicto.FindStringSubmatch(poi)
			if picto == nil {
				continue
			}
			status := reLumiplanStatus.FindStringSubmatch(picto[1])
			if status == nil || status[1] == "out_period" {
				continue
			}
			open := status[1] == "opened"
			if lifts {
				totalLifts++
				if open {
					openLifts++
				}
				continue
			}
			if tm := reLumiplanType.FindStringSubmatch(poi); len(tm) == 2 && strings.HasPrefix(tm[1], "DOWNHILL_SKIING") {
				totalPistes++
				if open {
					openPistes++
				}
			}
		}
	}
	return
}
