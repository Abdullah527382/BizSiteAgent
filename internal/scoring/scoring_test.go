package scoring

import (
	"strings"
	"testing"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func TestRankStableByScoreAndLimit(t *testing.T) {
	leads := []model.Lead{
		{Name: "B", Score: 50},
		{Name: "C", Score: 70},
		{Name: "A", Score: 70},
	}
	ranked := Rank(leads, 2)
	if len(ranked) != 2 || ranked[0].Name != "A" || ranked[1].Name != "C" {
		t.Fatalf("unexpected ranking: %+v", ranked)
	}
}

func TestScoreUsesPublicSignals(t *testing.T) {
	score, reasons := Score(discovery.Candidate{
		URL: "https://shop.wixsite.com", Category: "halal restaurant", Available: true,
	}, []model.Technology{{Name: "Wix", Confidence: "high"}})
	if score <= 0 || score > 100 || len(reasons) == 0 {
		t.Fatalf("unexpected score %d and reasons %#v", score, reasons)
	}
	foundSubdomain := false
	for _, reason := range reasons {
		foundSubdomain = foundSubdomain || strings.Contains(reason, "public platform subdomain")
	}
	if !foundSubdomain {
		t.Fatalf("platform subdomain should contribute to score: %#v", reasons)
	}
}
