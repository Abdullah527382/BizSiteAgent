package enrichment

import (
	"testing"
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func TestFromCandidatePreservesPublicFields(t *testing.T) {
	stamp := time.Date(2026, 12, 14, 8, 0, 0, 0, time.FixedZone("AEDT", 11*60*60))
	candidate := discovery.Candidate{
		Name: "Example Cafe", URL: "https://cafe.example", Location: "Blacktown", Category: "cafe",
		ContactPage: "https://cafe.example/contact", Phone: "02 0000 0000",
	}
	technologies := []model.Technology{{Name: "Wix", Confidence: "high", Evidence: "fixture marker"}}
	lead := FromCandidate(candidate, technologies, stamp)
	if lead.Name != candidate.Name || lead.ContactPage != candidate.ContactPage || lead.Phone != candidate.Phone {
		t.Fatalf("public enrichment fields were not preserved: %+v", lead)
	}
	if !lead.DiscoveredAt.Equal(stamp) || lead.DiscoveredAt.Location() != time.UTC {
		t.Fatalf("discovery timestamp is not normalized to UTC: %v", lead.DiscoveredAt)
	}
	if len(lead.Technologies) != 1 || lead.Technologies[0] != technologies[0] {
		t.Fatalf("technology evidence was not preserved: %+v", lead.Technologies)
	}
}
