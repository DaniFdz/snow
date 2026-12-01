package reports

import (
	"context"
	"regexp"
	"strings"

	"github.com/DaniFdz/snow-cli/internal/httpcache"
)

var (
	reSVGBlock     = regexp.MustCompile(`(?s)<svg[^>]*>.*?</svg>`)
	reGVBadge      = regexp.MustCompile(`(?s)aria-label="([^"]+)"[^>]*>\s*<span class="badge__internal-text">([^<]+)</span>`)
	reGVLastUpdate = regexp.MustCompile(`Last update:\s*([^<]+)`)
	reGVSlopes     = regexp.MustCompile(`(?s)<progress[^>]*id="slopes-progress"[^>]*>\s*(\d+)\s*/\s*(\d+)\s*</progress>`)
	reGVFacilities = regexp.MustCompile(`(?s)<progress[^>]*id="facilities-progress"[^>]*>\s*(\d+)\s*/\s*(\d+)\s*</progress>`)
)

func fetchGrandvalira(ctx context.Context, client *httpcache.Client, pageURL string) (Report, error) {
	body, err := client.Get(ctx, pageURL, nil, reportTTL)
	if err != nil {
		return Report{}, err
	}
	return parseGrandvalira(string(body)), nil
}

func parseGrandvalira(html string) Report {
	clean := reSVGBlock.ReplaceAllString(html, "")
	rep := Report{State: StateNoReport}
	if m := reGVLastUpdate.FindStringSubmatch(clean); len(m) == 2 {
		rep.UpdatedAt = strings.TrimSpace(m[1])
	}

	foundAny := false
	for _, m := range reGVBadge.FindAllStringSubmatch(clean, -1) {
		label := strings.ToLower(strings.TrimSpace(m[1]))
		val := strings.TrimSpace(m[2])
		switch {
		case strings.Contains(label, "snow thickness"):
			foundAny = true
			nums := reIntFirst.FindAllString(val, 2)
			if len(nums) == 2 {
				rep.DepthBaseCM = parseOptInt(nums[0])
				rep.DepthTopCM = parseOptInt(nums[1])
			} else if len(nums) == 1 {
				rep.DepthBaseCM = parseOptInt(nums[0])
				rep.DepthTopCM = parseOptInt(nums[0])
			}
		case strings.Contains(label, "skiable kilometers"):
			foundAny = true
			parts := strings.Split(val, "/")
			if len(parts) == 2 {
				rep.OpenKM = parseOptFloat(parts[0])
				rep.TotalKM = parseOptFloat(parts[1])
			}
		}
	}
	if m := reGVSlopes.FindStringSubmatch(clean); len(m) == 3 {
		foundAny = true
		rep.OpenPistes = parseOptInt(m[1])
		rep.TotalPistes = parseOptInt(m[2])
	}
	if m := reGVFacilities.FindStringSubmatch(clean); len(m) == 3 {
		foundAny = true
		rep.OpenLifts = parseOptInt(m[1])
		rep.TotalLifts = parseOptInt(m[2])
	}
	if !foundAny {
		return rep
	}
	rep.State = StateClosed
	if (rep.OpenKM != nil && *rep.OpenKM > 0) || (rep.OpenPistes != nil && *rep.OpenPistes > 0) {
		rep.State = StateOpen
	}
	return rep
}
