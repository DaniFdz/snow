package reports

import (
	"context"
	"regexp"
	"strings"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

func fetchAltiservice(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseAltiservice(string(body)), nil
}

var (
	reAltiTop      = regexp.MustCompile(`<label>En haut</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiBottom   = regexp.MustCompile(`<label>En bas</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiLastSnow = regexp.MustCompile(`(?s)Dernière chute.*?<label>(\d{2}/\d{2}/\d{4})</label>\s*<p>(\d+)<em>cm</em></p>`)
	reAltiPistes   = regexp.MustCompile(`<label>Pistes ouvertes</label>\s*<p>(\d+)<em>/(\d+)</em></p>`)
	reAltiLifts    = regexp.MustCompile(`<label>Remontées ouvertes</label>\s*<p>(\d+)<em>/(\d+)</em></p>`)
)

func parseAltiservice(html string) Report {
	rep := Report{State: StateNoReport}
	if m := reAltiTop.FindStringSubmatch(html); len(m) == 2 {
		rep.DepthTopCM = parseOptInt(m[1])
	}
	if m := reAltiBottom.FindStringSubmatch(html); len(m) == 2 {
		rep.DepthBaseCM = parseOptInt(m[1])
	}
	if m := reAltiLastSnow.FindStringSubmatch(html); len(m) == 3 {
		rep.LastSnowDate = strings.TrimSpace(m[1])
		rep.RecentSnowCM = parseOptInt(m[2])
	}
	if m := reAltiPistes.FindStringSubmatch(html); len(m) == 3 {
		rep.OpenPistes = parseOptInt(m[1])
		rep.TotalPistes = parseOptInt(m[2])
	}
	if m := reAltiLifts.FindStringSubmatch(html); len(m) == 3 {
		rep.OpenLifts = parseOptInt(m[1])
		rep.TotalLifts = parseOptInt(m[2])
	}
	if rep.OpenPistes == nil && rep.OpenLifts == nil {
		return rep
	}
	rep.State = StateClosed
	if (rep.OpenPistes != nil && *rep.OpenPistes > 0) || (rep.OpenLifts != nil && *rep.OpenLifts > 0) {
		rep.State = StateOpen
	}
	return rep
}
