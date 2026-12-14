package scoring

import (
	"net/url"
	"sort"
	"strings"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func Score(candidate discovery.Candidate, technologies []model.Technology) (int, []string) {
	score := 0
	var reasons []string
	add := func(points int, reason string) {
		score += points
		reasons = append(reasons, reason)
	}
	if candidate.Available {
		add(10, "website fixture is available")
	} else {
		add(4, "website fixture is unavailable")
	}
	if u, err := url.Parse(candidate.URL); err == nil && u.Scheme == "https" {
		add(8, "website uses HTTPS")
	} else {
		add(2, "website does not use HTTPS")
	}
	category := strings.ToLower(candidate.Category)
	for _, relevant := range []string{"tradie", "restaurant", "cafe", "barber", "cleaning", "halal", "islamic"} {
		if strings.Contains(category, relevant) {
			add(15, "business category matches a target segment")
			break
		}
	}
	for _, tech := range technologies {
		switch tech.Name {
		case "Wix", "Base44", "Duda":
			add(12, "detected website builder may warrant migration assessment")
		case "WordPress":
			add(8, "detected self-hostable platform may warrant infrastructure assessment")
		}
		if tech.Confidence == "high" {
			add(5, "technology detection has multiple public evidence signals")
		} else if tech.Confidence == "medium" {
			add(3, "technology detection has corroborating public evidence")
		}
	}
	if u, err := url.Parse(candidate.URL); err == nil {
		host := strings.ToLower(u.Hostname())
		for _, platformDomain := range []string{"wixsite.com", "base44.com", "vercel.app", "dudamobile.com"} {
			if strings.HasSuffix(host, "."+platformDomain) {
				add(8, "public platform subdomain observed")
				break
			}
		}
	}
	if score > 100 {
		score = 100
	}
	return score, reasons
}

func Rank(leads []model.Lead, limit int) []model.Lead {
	ranked := append([]model.Lead(nil), leads...)
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Score != ranked[j].Score {
			return ranked[i].Score > ranked[j].Score
		}
		if ranked[i].Name != ranked[j].Name {
			return ranked[i].Name < ranked[j].Name
		}
		return ranked[i].URL < ranked[j].URL
	})
	if limit >= 0 && len(ranked) > limit {
		ranked = ranked[:limit]
	}
	return ranked
}
