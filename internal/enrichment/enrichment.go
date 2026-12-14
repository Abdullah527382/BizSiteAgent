package enrichment

import (
	"time"

	"github.com/Abdullah527382/BizSiteAgent/internal/discovery"
	"github.com/Abdullah527382/BizSiteAgent/internal/model"
)

func FromCandidate(candidate discovery.Candidate, technologies []model.Technology, discoveredAt time.Time) model.Lead {
	return model.Lead{
		Name: candidate.Name, URL: candidate.URL, Location: candidate.Location,
		Category: candidate.Category, ContactPage: candidate.ContactPage, Phone: candidate.Phone,
		Technologies: technologies, DiscoveredAt: discoveredAt.UTC(),
	}
}
