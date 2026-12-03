package reports

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchAltiservice(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseAltiservice(string(body), time.Now()), nil
}

var (
	reAltiTop         = regexp.MustCompile(`<label>En haut</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiBottom      = regexp.MustCompile(`<label>En bas</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiLastSnow    = regexp.MustCompile(`<label>(\d{2}/\d{2}/\d{4})</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiPistes      = regexp.MustCompile(`<label>Pistes ouvertes</label>\s*<p>(\d+)<em>/(\d+)</em></p>`)
	reAltiLifts       = regexp.MustCompile(`<label>Remontées ouvertes</label>\s*<p>(\d+)<em>/(\d+)</em></p>`)
	reAltiCrumb       = regexp.MustCompile(`(?s)<ol class="breadcrumb">(.*?)</ol>`)
	reAltiCrumbLink   = regexp.MustCompile(`<a href="[^"]*">([^<]+)</a>`)
	reAltiSeasonEntry = regexp.MustCompile(`(?s)<h3>([^<]+)</h3>\s*<p>Ouverture prévisionnelle de la station[^<]*</p>\s*<h5>Du ([^<]+) au ([^<]+)</h5>`)
	frMonths          = map[string]time.Month{
		"janvier": 1, "février": 2, "mars": 3, "avril": 4, "mai": 5, "juin": 6,
		"juillet": 7, "août": 8, "septembre": 9, "octobre": 10, "novembre": 11, "décembre": 12,
	}
)

func parseAltiservice(html string, now time.Time) Report {
	rep := Report{State: StateNoReport}
	if m := reAltiTop.FindStringSubmatch(html); len(m) == 2 {
		rep.DepthTopCM = parseOptInt(m[1])
	}
	if m := reAltiBottom.FindStringSubmatch(html); len(m) == 2 {
		rep.DepthBaseCM = parseOptInt(m[1])
	}
	if section := strings.SplitN(html, "Dernière chute", 2); len(section) == 2 {
		block := section[1]
		if end := strings.Index(block, `<div class="weather-item">`); end > 0 {
			block = block[:end]
		}
		if m := reAltiLastSnow.FindStringSubmatch(block); len(m) == 3 {
			rep.LastSnowDate = strings.TrimSpace(m[1])
			rep.RecentSnowCM = parseOptInt(m[2])
		}
	}
	if m := reAltiPistes.FindStringSubmatch(html); len(m) == 3 {
		rep.OpenPistes = parseOptInt(m[1])
		rep.TotalPistes = parseOptInt(m[2])
	}
	if m := reAltiLifts.FindStringSubmatch(html); len(m) == 3 {
		rep.OpenLifts = parseOptInt(m[1])
		rep.TotalLifts = parseOptInt(m[2])
	}

	if start, end, ok := altiserviceSeason(html); ok {
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		hasOpen := (rep.OpenPistes != nil && *rep.OpenPistes > 0) || (rep.OpenLifts != nil && *rep.OpenLifts > 0)
		switch {
		case today.Before(start):
			if hasOpen {
				return Report{State: StateClosed, Note: "published season starts " + start.Format("02/01/2006")}
			}
			rep.Note = "published season starts " + start.Format("02/01/2006")
		case today.After(end):
			if hasOpen {
				return Report{State: StateClosed, Note: "published season ended " + end.Format("02/01/2006")}
			}
			rep.Note = "published season ended " + end.Format("02/01/2006")
		}
	}

	if rep.OpenPistes == nil && rep.OpenLifts == nil {
		return rep
	}
	rep.State = StateClosed
	if (rep.OpenPistes != nil && *rep.OpenPistes > 0) || (rep.TotalPistes != nil && *rep.TotalPistes == 0 && rep.OpenLifts != nil && *rep.OpenLifts > 0) {
		rep.State = StateOpen
	}
	return rep
}

func altiserviceSeason(html string) (start, end time.Time, ok bool) {
	crumb := reAltiCrumb.FindStringSubmatch(html)
	if len(crumb) != 2 {
		return
	}
	links := reAltiCrumbLink.FindAllStringSubmatch(crumb[1], -1)
	if len(links) < 2 {
		return
	}
	station := strings.TrimSpace(links[1][1])
	for _, e := range reAltiSeasonEntry.FindAllStringSubmatch(html, -1) {
		if !strings.EqualFold(strings.TrimSpace(e[1]), station) {
			continue
		}
		s, okStart := parseFrenchDate(e[2])
		t, okEnd := parseFrenchDate(e[3])
		if okStart && okEnd {
			return s, t, true
		}
	}
	return
}

func parseFrenchDate(s string) (time.Time, bool) {
	parts := strings.Fields(strings.TrimSpace(s))
	if len(parts) != 3 {
		return time.Time{}, false
	}
	day, err := strconv.Atoi(parts[0])
	if err != nil {
		return time.Time{}, false
	}
	month, ok := frMonths[strings.ToLower(parts[1])]
	if !ok {
		return time.Time{}, false
	}
	year, err := strconv.Atoi(parts[2])
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC), true
}
