package reports

import (
	"context"
	"regexp"
	"strings"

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
	reATENUpdated  = regexp.MustCompile(`Mise à jour\s*:\s*(\d{2}/\d{2}/\d{4} \d{2}:\d{2})`)
	reATENDepth    = regexp.MustCompile(`(?s)Hauteur de neige\s*<br>\s*<img[^>]*>\s*<br>\s*<span>(\d+)</span>`)
	reATENFresh    = regexp.MustCompile(`(?s)Dernière chute\s*<br>\s*<img[^>]*>\s*<br>\s*<span>(\d+)</span>`)
	reATENLastDate = regexp.MustCompile(`<div class="lastChute">([^<]*)</div>`)
	reATENQuality  = regexp.MustCompile(`(?s)Qualité neige\s*<br>\s*<img[^>]*>\s*<br>\s*<span>([^<]*)</span>`)
	reATENCounts   = regexp.MustCompile(`<b>(\d+)</b>\s*/\s*(\d+)\s*<br>\s*<div class="title">(Remontées|Pistes) ouvertes</div>`)
)

func parseATEN(html string) Report {
	rep := Report{State: StateNoReport}
	if m := reATENUpdated.FindStringSubmatch(html); len(m) == 2 {
		rep.UpdatedAt = strings.TrimSpace(m[1])
	}
	if m := reATENDepth.FindStringSubmatch(html); len(m) == 2 {
		rep.DepthBaseCM = parseOptInt(m[1])
		rep.DepthTopCM = parseOptInt(m[1])
	}
	if m := reATENFresh.FindStringSubmatch(html); len(m) == 2 {
		rep.RecentSnowCM = parseOptInt(m[1])
	}
	if m := reATENLastDate.FindStringSubmatch(html); len(m) == 2 {
		rep.LastSnowDate = strings.TrimSpace(m[1])
	}
	if m := reATENQuality.FindStringSubmatch(html); len(m) == 2 {
		rep.SnowQuality = strings.TrimSpace(m[1])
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
	if (rep.OpenLifts != nil && *rep.OpenLifts > 0) || (rep.OpenPistes != nil && *rep.OpenPistes > 0) {
		rep.State = StateOpen
	}
	return rep
}
