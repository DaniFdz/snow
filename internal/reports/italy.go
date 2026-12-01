package reports

import (
	"context"
	"regexp"
	"strings"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

var (
	reLivignoRow  = regexp.MustCompile(`(?s)class="snow-data-row"[^>]*>.*?<p class="label"[^>]*>([^<]*)</p>.*?<p class="data"[^>]*>([^<]*)</p>`)
	reBormioLifts = regexp.MustCompile(`gp-impianti-counter"[^>]*>(\d+)\s*/\s*(\d+)<`)
	reBormioRow   = regexp.MustCompile(`(?s)<tr[^>]*>\s*<td[^>]*>\s*#\d+\s*-\s*([^<]*?)</td>\s*<td[^>]*>\s*(\d+)\s*cm\s*</td>\s*<td[^>]*>\s*(\d+)\s*cm\s*</td>\s*<td[^>]*>\s*(\d+)\s*cm\s*</td>`)
)

func fetchLivigno(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseLivigno(string(body)), nil
}

func parseLivigno(html string) Report {
	rep := Report{State: StateNoReport}
	found := false
	for _, m := range reLivignoRow.FindAllStringSubmatch(html, -1) {
		label := strings.TrimSpace(m[1])
		labelL := strings.ToLower(label)
		val := strings.TrimSpace(m[2])
		switch {
		case strings.Contains(labelL, "snow in the village"):
			found = true
			if n := reIntFirst.FindString(val); n != "" {
				rep.DepthBaseCM = parseOptInt(n)
			}
		case strings.Contains(labelL, "snow in altitude"):
			found = true
			if n := reIntFirst.FindString(val); n != "" {
				rep.DepthTopCM = parseOptInt(n)
			}
		case strings.Contains(labelL, "last snowfall"):
			found = true
			if rest := strings.TrimSpace(strings.TrimPrefix(label, "Last snowfall")); rest != "" {
				rep.LastSnowDate = rest
			}
		case strings.Contains(labelL, "fresh snow"):
			if n := reIntFirst.FindString(val); n != "" {
				rep.RecentSnowCM = parseOptInt(n)
			}
		case strings.Contains(labelL, "alpine skiing km"):
			found = true
			if n := reFloatFirst.FindString(val); n != "" {
				rep.OpenKM = parseOptFloat(n)
			}
		}
	}
	if !found {
		return rep
	}
	if rep.OpenKM != nil && *rep.OpenKM > 0 {
		rep.State = StateOpen
	} else {
		rep.State = StateClosed
	}
	return rep
}

func fetchBormio(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseBormio(string(body)), nil
}

func parseBormio(html string) Report {
	rep := Report{State: StateNoReport}
	m := reBormioLifts.FindStringSubmatch(html)
	if len(m) == 3 {
		rep.OpenLifts = parseOptInt(m[1])
		rep.TotalLifts = parseOptInt(m[2])
		if rep.OpenLifts != nil && *rep.OpenLifts > 0 {
			rep.State = StateOpen
		} else {
			rep.State = StateClosed
		}
	}
	// Limit to the first (current-season) snowfall table; archive tables follow below.
	firstTable := html
	if idx := strings.Index(html, "</table>"); idx > 0 {
		firstTable = html[:idx]
	}
	for _, row := range reBormioRow.FindAllStringSubmatch(firstTable, -1) {
		date := strings.TrimSpace(row[1])
		if date == "" {
			continue
		}
		top := parseOptInt(row[2])
		mid := parseOptInt(row[3])
		best := 0
		if top != nil && *top > best {
			best = *top
		}
		if mid != nil && *mid > best {
			best = *mid
		}
		if best > 0 {
			rep.LastSnowDate = date
			rep.RecentSnowCM = intPtr(best)
		}
	}
	return rep
}
